package environments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var (
	// GVR は、プラットフォームの API の Environment(training-pfe-platform-apis)。
	GVR = schema.GroupVersionResource{Group: "platform.example.com", Version: "v1alpha1", Resource: "environments"}
	// NamespaceGVR は、Kubernetes の名前空間。
	NamespaceGVR = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}

	// remainingGVRs は、環境を消した後に、名前空間を消す前に無くなっているのを待つリソース。
	// 名前空間ごと消すと、これらの削除の順序(Crossplane の Usage)が守られず、Kafka のトピックが消えずに残って止まるため。
	remainingGVRs = []schema.GroupVersionResource{
		{Group: "helm.m.crossplane.io", Version: "v1beta1", Resource: "releases"},
		{Group: "platform.example.com", Version: "v1alpha1", Resource: "messagebrokers"},
		{Group: "kafka.strimzi.io", Version: "v1", Resource: "kafkatopics"},
	}
)

const (
	// ManagedByLabel は、ポータルが作った名前空間と環境に付けるラベル。
	ManagedByLabel = "app.kubernetes.io/managed-by"
	// EnvironmentLabel は、ポータルが作った名前空間に付けるラベル(環境の名前)。
	EnvironmentLabel = "platform.example.com/environment"
)

// KubernetesStore は、Kubernetes の API(Environment の XR)で環境を扱う。
//
// vCluster は 1 つの名前空間に 1 つしか作れないので、環境ごとに名前空間(<namespacePrefix><環境の名前>)を作り、
// その中に Environment を作る。環境を消すときは Environment だけを消し、中のリソースが消えた後に
// CleanupNamespaces が名前空間を消す。
type KubernetesStore struct {
	client          dynamic.Interface
	namespacePrefix string
	managedBy       string
}

// NewKubernetesStore は Store を返す。namespacePrefix は環境の名前空間の名前の前に付ける文字列、
// managedBy は、作った名前空間と環境に付けるラベル(ManagedByLabel)の値。
func NewKubernetesStore(client dynamic.Interface, namespacePrefix, managedBy string) *KubernetesStore {
	return &KubernetesStore{client: client, namespacePrefix: namespacePrefix, managedBy: managedBy}
}

// Namespace は、環境の名前空間の名前を返す。
func (s *KubernetesStore) Namespace(name string) string {
	return s.namespacePrefix + name
}

func (s *KubernetesStore) managedSelector() string {
	return ManagedByLabel + "=" + s.managedBy
}

// List は、ポータルで作った環境を名前の順に返す。
func (s *KubernetesStore) List(ctx context.Context) ([]Environment, error) {
	list, err := s.client.Resource(GVR).List(ctx, metav1.ListOptions{LabelSelector: s.managedSelector()})
	if err != nil {
		return nil, fmt.Errorf("環境の一覧を取得できません: %w", err)
	}
	envs := make([]Environment, 0, len(list.Items))
	for i := range list.Items {
		envs = append(envs, fromUnstructured(&list.Items[i]))
	}
	sort.Slice(envs, func(i, j int) bool { return envs[i].Name < envs[j].Name })
	return envs, nil
}

// Get は、名前を指定して環境を返す。
func (s *KubernetesStore) Get(ctx context.Context, name string) (Environment, error) {
	obj, err := s.client.Resource(GVR).Namespace(s.Namespace(name)).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return Environment{}, ErrNotFound
	}
	if err != nil {
		return Environment{}, fmt.Errorf("環境 %s を取得できません: %w", name, err)
	}
	return fromUnstructured(obj), nil
}

// Create は、環境の名前空間と Environment を作る。作った直後は Status が準備中。
func (s *KubernetesStore) Create(ctx context.Context, env Environment) (Environment, error) {
	if err := env.Validate(); err != nil {
		return Environment{}, err
	}
	if err := s.ensureNamespace(ctx, env.Name); err != nil {
		return Environment{}, err
	}
	obj, err := s.client.Resource(GVR).Namespace(s.Namespace(env.Name)).Create(ctx, s.toUnstructured(env), metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return Environment{}, ErrAlreadyExists
	}
	if apierrors.IsInvalid(err) {
		// XRD のスキーマ(CEL のルールなど)で拒否された
		return Environment{}, &ValidationError{err.Error()}
	}
	if err != nil {
		return Environment{}, fmt.Errorf("環境 %s を作れません: %w", env.Name, err)
	}
	return fromUnstructured(obj), nil
}

// ensureNamespace は、環境の名前空間を作る。前の環境の名前空間が残っていれば(後片付けの前)、そのまま使う。
func (s *KubernetesStore) ensureNamespace(ctx context.Context, name string) error {
	nsName := s.Namespace(name)
	ns := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Namespace",
		"metadata": map[string]any{
			"name":   nsName,
			"labels": map[string]any{ManagedByLabel: s.managedBy, EnvironmentLabel: name},
		},
	}}
	_, err := s.client.Resource(NamespaceGVR).Create(ctx, ns, metav1.CreateOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("名前空間 %s を作れません: %w", nsName, err)
	}
	existing, err := s.client.Resource(NamespaceGVR).Get(ctx, nsName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("名前空間 %s を取得できません: %w", nsName, err)
	}
	switch {
	case existing.GetLabels()[ManagedByLabel] != s.managedBy:
		// ポータル以外で作った名前空間は使わない
		return &ValidationError{fmt.Sprintf("名前空間 %s がすでにあります(ポータルで作ったものではありません)。別の名前にしてください", nsName)}
	case existing.GetDeletionTimestamp() != nil:
		return &ValidationError{fmt.Sprintf("同じ名前の前の環境(名前空間 %s)を消しているところです。消えてから作り直してください", nsName)}
	}
	return nil
}

// Delete は、環境を消す。環境の中のアプリとデータもすべて消える。名前空間は CleanupNamespaces が後で消す。
func (s *KubernetesStore) Delete(ctx context.Context, name string) error {
	err := s.client.Resource(GVR).Namespace(s.Namespace(name)).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("環境 %s を消せません: %w", name, err)
	}
	return nil
}

// CleanupNamespaces は、ポータルで作った名前空間のうち、環境が消え、中のリソース(remainingGVRs)も
// 無くなったものを消す。消した名前空間の名前を返す。定期的に呼ぶ。
func (s *KubernetesStore) CleanupNamespaces(ctx context.Context, logger *slog.Logger) ([]string, error) {
	namespaces, err := s.client.Resource(NamespaceGVR).List(ctx, metav1.ListOptions{LabelSelector: s.managedSelector()})
	if err != nil {
		return nil, fmt.Errorf("名前空間の一覧を取得できません: %w", err)
	}
	var deleted []string
	var errs []error
	for _, ns := range namespaces.Items {
		if ns.GetDeletionTimestamp() != nil {
			continue
		}
		name := ns.GetName()
		empty, err := s.isEmpty(ctx, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !empty {
			continue
		}
		if err := s.client.Resource(NamespaceGVR).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, fmt.Errorf("名前空間 %s を消せません: %w", name, err))
			continue
		}
		logger.Info("environment namespace deleted", "namespace", name)
		deleted = append(deleted, name)
	}
	return deleted, errors.Join(errs...)
}

// isEmpty は、名前空間に環境も、後片付けを待つリソースも無いかを返す。
func (s *KubernetesStore) isEmpty(ctx context.Context, namespace string) (bool, error) {
	for _, gvr := range append([]schema.GroupVersionResource{GVR}, remainingGVRs...) {
		list, err := s.client.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{Limit: 1})
		if apierrors.IsNotFound(err) {
			// その種類(CRD)がクラスターに無い
			continue
		}
		if err != nil {
			return false, fmt.Errorf("名前空間 %s の %s を確認できません: %w", namespace, gvr.Resource, err)
		}
		if len(list.Items) > 0 {
			return false, nil
		}
	}
	return true, nil
}

// toUnstructured は、ポータルの Environment を XR の形にする。
func (s *KubernetesStore) toUnstructured(env Environment) *unstructured.Unstructured {
	app := map[string]any{"enabled": env.App.Enabled}
	if env.App.ChartVersion != "" {
		app["chartVersion"] = env.App.ChartVersion
	}
	if len(env.App.Tags) > 0 {
		tags := map[string]any{}
		for service, tag := range env.App.Tags {
			tags[service] = tag
		}
		app["tags"] = tags
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": GVR.GroupVersion().String(),
		"kind":       "Environment",
		"metadata": map[string]any{
			"name":      env.Name,
			"namespace": s.Namespace(env.Name),
			"labels":    map[string]any{ManagedByLabel: s.managedBy},
		},
		"spec": map[string]any{"app": app},
	}}
}

// fromUnstructured は、XR をポータルの Environment の形にする。
func fromUnstructured(obj *unstructured.Unstructured) Environment {
	env := Environment{Name: obj.GetName()}
	env.App.Enabled, _, _ = unstructured.NestedBool(obj.Object, "spec", "app", "enabled")
	env.App.ChartVersion, _, _ = unstructured.NestedString(obj.Object, "spec", "app", "chartVersion")
	if tags, found, _ := unstructured.NestedStringMap(obj.Object, "spec", "app", "tags"); found && len(tags) > 0 {
		env.App.Tags = tags
	}

	status := &Status{Namespace: obj.GetNamespace(), Deleting: obj.GetDeletionTimestamp() != nil}
	status.ConnectCommand, _, _ = unstructured.NestedString(obj.Object, "status", "connectCommand")
	status.URL, _, _ = unstructured.NestedString(obj.Object, "status", "url")
	status.ChartVersion, _, _ = unstructured.NestedString(obj.Object, "status", "chartVersion")
	conditions, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	for _, c := range conditions {
		cond, ok := c.(map[string]any)
		if !ok || cond["type"] != "Ready" {
			continue
		}
		status.Ready = cond["status"] == "True"
		if !status.Ready {
			// 例: Unready resources: app, vcluster
			status.Message, _ = cond["message"].(string)
		}
	}
	switch {
	case status.Deleting:
		status.Ready = false
		status.Message = "削除中"
	case !status.Ready && status.Message == "":
		status.Message = "作成中"
	}
	env.Status = status
	return env
}
