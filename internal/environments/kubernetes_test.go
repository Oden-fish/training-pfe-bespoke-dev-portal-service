package environments_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"

	"training-pfe/bespoke-dev-portal-service/internal/environments"
)

const managedBy = "test-portal"

var (
	releaseGVR = schema.GroupVersionResource{Group: "helm.m.crossplane.io", Version: "v1beta1", Resource: "releases"}
	listKinds  = map[schema.GroupVersionResource]string{
		environments.GVR:          "EnvironmentList",
		environments.NamespaceGVR: "NamespaceList",
		releaseGVR:                "ReleaseList",
		{Group: "platform.example.com", Version: "v1alpha1", Resource: "messagebrokers"}: "MessageBrokerList",
		{Group: "kafka.strimzi.io", Version: "v1", Resource: "kafkatopics"}:              "KafkaTopicList",
	}
	discard = slog.New(slog.NewTextHandler(io.Discard, nil))
)

// newStore は、偽の Kubernetes の API を使う Store を返す。objects は最初からあるリソース。
func newStore(t *testing.T, objects ...runtime.Object) (*environments.KubernetesStore, *fake.FakeDynamicClient) {
	t.Helper()
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds, objects...)
	return environments.NewKubernetesStore(client, "env-", managedBy), client
}

func object(apiVersion, kind, namespace, name string, labels map[string]any) *unstructured.Unstructured {
	metadata := map[string]any{"name": name}
	if namespace != "" {
		metadata["namespace"] = namespace
	}
	if labels != nil {
		metadata["labels"] = labels
	}
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": metadata}}
}

func managedNamespace(name string) *unstructured.Unstructured {
	return object("v1", "Namespace", "", name, map[string]any{environments.ManagedByLabel: managedBy})
}

// readyEnvironment は、ポータルで作り、準備ができた Environment(Crossplane が status を書いた後の XR)。
func readyEnvironment(name string) *unstructured.Unstructured {
	obj := object("platform.example.com/v1alpha1", "Environment", "env-"+name, name, map[string]any{environments.ManagedByLabel: managedBy})
	obj.Object["spec"] = map[string]any{"app": map[string]any{
		"enabled": true,
		"tags":    map[string]any{"status": "sha-abcdef0"},
	}}
	obj.Object["status"] = map[string]any{
		"connectCommand": "vcluster connect " + name + " -n env-" + name,
		"url":            "http://env-" + name + ".localhost:8080/",
		"chartVersion":   "1.0.0",
		"conditions": []any{
			map[string]any{"type": "Synced", "status": "True"},
			map[string]any{"type": "Ready", "status": "True", "reason": "Available"},
		},
	}
	return obj
}

func TestListConvertsStatus(t *testing.T) {
	creating := readyEnvironment("a-creating")
	_ = unstructured.SetNestedSlice(creating.Object, []any{
		map[string]any{"type": "Ready", "status": "False", "message": "Unready resources: app"},
	}, "status", "conditions")
	// ポータル以外で作った環境は、一覧に出さない
	other := object("platform.example.com/v1alpha1", "Environment", "team-b", "other", nil)
	store, _ := newStore(t, readyEnvironment("b-ready"), creating, other)

	envs, err := store.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(envs) != 2 || envs[0].Name != "a-creating" || envs[1].Name != "b-ready" {
		t.Fatalf("List = %+v, want a-creating と b-ready(名前の順)", envs)
	}

	want := environments.Environment{
		Name: "b-ready",
		App:  environments.App{Enabled: true, Tags: map[string]string{"status": "sha-abcdef0"}},
		Status: &environments.Status{
			Ready:          true,
			Namespace:      "env-b-ready",
			ConnectCommand: "vcluster connect b-ready -n env-b-ready",
			URL:            "http://env-b-ready.localhost:8080/",
			ChartVersion:   "1.0.0",
		},
	}
	if !reflect.DeepEqual(envs[1], want) {
		t.Errorf("ready = %+v, want %+v", envs[1], want)
	}
	if got := envs[0].Status; got.Ready || got.Message != "Unready resources: app" {
		t.Errorf("creating の Status = %+v, want 準備中で理由つき", got)
	}
}

func TestCreateMakesNamespaceAndEnvironment(t *testing.T) {
	store, client := newStore(t)
	ctx := context.Background()

	created, err := store.Create(ctx, environments.Environment{
		Name: "feature-x",
		App: environments.App{
			Enabled:      true,
			ChartVersion: "0.0.0-sha-1234567",
			Tags:         map[string]string{"portal": "sha-0000001"},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Name != "feature-x" || created.Status.Ready || created.Status.Message != "作成中" || created.Status.Namespace != "env-feature-x" {
		t.Errorf("Create の戻り値 = %+v, want 作成中の feature-x", created)
	}

	ns, err := client.Resource(environments.NamespaceGVR).Get(ctx, "env-feature-x", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("名前空間を取得できない: %v", err)
	}
	wantLabels := map[string]string{environments.ManagedByLabel: managedBy, environments.EnvironmentLabel: "feature-x"}
	if !reflect.DeepEqual(ns.GetLabels(), wantLabels) {
		t.Errorf("名前空間のラベル = %v, want %v", ns.GetLabels(), wantLabels)
	}

	obj, err := client.Resource(environments.GVR).Namespace("env-feature-x").Get(ctx, "feature-x", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("作った XR を取得できない: %v", err)
	}
	wantSpec := map[string]any{"app": map[string]any{
		"enabled":      true,
		"chartVersion": "0.0.0-sha-1234567",
		"tags":         map[string]any{"portal": "sha-0000001"},
	}}
	if !reflect.DeepEqual(obj.Object["spec"], wantSpec) {
		t.Errorf("spec = %#v, want %#v", obj.Object["spec"], wantSpec)
	}
	if got := obj.GetLabels()[environments.ManagedByLabel]; got != managedBy {
		t.Errorf("ラベル %s = %q, want %s", environments.ManagedByLabel, got, managedBy)
	}
}

func TestCreateErrors(t *testing.T) {
	terminating := managedNamespace("env-old")
	now := metav1.Now()
	terminating.SetDeletionTimestamp(&now)
	store, _ := newStore(t,
		managedNamespace("env-dev1"), readyEnvironment("dev1"),
		object("v1", "Namespace", "", "env-taken", nil), // ポータル以外で作った名前空間
		terminating,
	)
	ctx := context.Background()
	var invalid *environments.ValidationError

	if _, err := store.Create(ctx, environments.Environment{Name: "dev1", App: environments.App{Enabled: true}}); !errors.Is(err, environments.ErrAlreadyExists) {
		t.Errorf("同じ名前: err = %v, want ErrAlreadyExists", err)
	}
	if _, err := store.Create(ctx, environments.Environment{Name: "Bad_Name"}); !errors.As(err, &invalid) {
		t.Errorf("不正な名前: err = %v, want ValidationError", err)
	}
	if _, err := store.Create(ctx, environments.Environment{Name: "taken"}); !errors.As(err, &invalid) {
		t.Errorf("ポータル以外の名前空間: err = %v, want ValidationError", err)
	}
	if _, err := store.Create(ctx, environments.Environment{Name: "old"}); !errors.As(err, &invalid) {
		t.Errorf("削除中の名前空間: err = %v, want ValidationError", err)
	}
}

func TestCreateReusesLeftoverNamespace(t *testing.T) {
	// 前の環境を消した後、後片付けの前に同じ名前で作り直す
	store, _ := newStore(t, managedNamespace("env-dev1"))
	if _, err := store.Create(context.Background(), environments.Environment{Name: "dev1", App: environments.App{Enabled: true}}); err != nil {
		t.Errorf("Create: %v", err)
	}
}

func TestGetAndDelete(t *testing.T) {
	store, _ := newStore(t, managedNamespace("env-dev1"), readyEnvironment("dev1"))
	ctx := context.Background()

	if _, err := store.Get(ctx, "dev1"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if err := store.Delete(ctx, "dev1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(ctx, "dev1"); !errors.Is(err, environments.ErrNotFound) {
		t.Errorf("消した後の Get: err = %v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, "dev1"); !errors.Is(err, environments.ErrNotFound) {
		t.Errorf("無いものの Delete: err = %v, want ErrNotFound", err)
	}
}

func TestDeletingStatus(t *testing.T) {
	obj := readyEnvironment("dev1")
	now := metav1.Now()
	obj.SetDeletionTimestamp(&now)
	store, _ := newStore(t, obj)

	env, err := store.Get(context.Background(), "dev1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !env.Status.Deleting || env.Status.Ready || env.Status.Message != "削除中" {
		t.Errorf("Status = %+v, want 削除中", env.Status)
	}
}

func TestCleanupNamespaces(t *testing.T) {
	store, client := newStore(t,
		// 環境がある: 残す
		managedNamespace("env-active"), readyEnvironment("active"),
		// 環境は消えたが、Helm の Release が残っている(後片付けの途中): 残す
		managedNamespace("env-deleting"), object(releaseGVR.GroupVersion().String(), "Release", "env-deleting", "deleting-app", nil),
		// 空: 消す
		managedNamespace("env-empty"),
		// ポータル以外で作った名前空間: 空でも残す
		object("v1", "Namespace", "", "team-b", nil),
	)
	ctx := context.Background()

	deleted, err := store.CleanupNamespaces(ctx, discard)
	if err != nil {
		t.Fatalf("CleanupNamespaces: %v", err)
	}
	if !reflect.DeepEqual(deleted, []string{"env-empty"}) {
		t.Errorf("消した名前空間 = %v, want [env-empty]", deleted)
	}
	list, _ := client.Resource(environments.NamespaceGVR).List(ctx, metav1.ListOptions{})
	var names []string
	for _, ns := range list.Items {
		names = append(names, ns.GetName())
	}
	if want := []string{"env-active", "env-deleting", "team-b"}; !reflect.DeepEqual(names, want) {
		t.Errorf("残った名前空間 = %v, want %v", names, want)
	}
}
