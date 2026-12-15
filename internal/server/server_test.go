package server_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"training-pfe/bespoke-dev-portal-service/internal/environments"
	"training-pfe/bespoke-dev-portal-service/internal/server"
)

// memoryStore は、テスト用のメモリ上の Store。
type memoryStore struct {
	envs map[string]environments.Environment
}

func (s *memoryStore) List(context.Context) ([]environments.Environment, error) {
	list := []environments.Environment{}
	for _, e := range s.envs {
		list = append(list, e)
	}
	return list, nil
}

func (s *memoryStore) Get(_ context.Context, name string) (environments.Environment, error) {
	e, ok := s.envs[name]
	if !ok {
		return environments.Environment{}, environments.ErrNotFound
	}
	return e, nil
}

func (s *memoryStore) Create(_ context.Context, env environments.Environment) (environments.Environment, error) {
	if err := env.Validate(); err != nil {
		return environments.Environment{}, err
	}
	if _, ok := s.envs[env.Name]; ok {
		return environments.Environment{}, environments.ErrAlreadyExists
	}
	env.Status = &environments.Status{Message: "作成中"}
	s.envs[env.Name] = env
	return env, nil
}

func (s *memoryStore) Delete(_ context.Context, name string) error {
	if _, ok := s.envs[name]; !ok {
		return environments.ErrNotFound
	}
	delete(s.envs, name)
	return nil
}

func newServer(t *testing.T) (*httptest.Server, *memoryStore) {
	t.Helper()
	store := &memoryStore{envs: map[string]environments.Environment{
		"dev1": {Name: "dev1", App: environments.App{Enabled: true}, Status: &environments.Status{Ready: true}},
	}}
	srv := httptest.NewServer(server.NewHandler(store, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv, store
}

// result は、応答のうちテストで見る部分(本文は読み終えて閉じてある)。
type result struct {
	StatusCode int
	Header     http.Header
}

func do(t *testing.T, method, url, body string) (result, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return result{StatusCode: res.StatusCode, Header: res.Header}, string(b)
}

func TestCreateListDelete(t *testing.T) {
	srv, store := newServer(t)

	res, body := do(t, http.MethodPost, srv.URL+"/api/environments", `{"name":"feature-x","app":{"enabled":true,"tags":{"status":"sha-1a2b3c4"}}}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("POST: status = %d, body = %s", res.StatusCode, body)
	}
	if got := res.Header.Get("Location"); got != "/api/environments/feature-x" {
		t.Errorf("Location = %q", got)
	}
	if got := store.envs["feature-x"].App.Tags["status"]; got != "sha-1a2b3c4" {
		t.Errorf("作った環境のタグ = %q", got)
	}

	res, body = do(t, http.MethodGet, srv.URL+"/api/environments", "")
	var envs []environments.Environment
	if err := json.Unmarshal([]byte(body), &envs); err != nil || res.StatusCode != http.StatusOK || len(envs) != 2 {
		t.Fatalf("GET 一覧: status = %d, body = %s, err = %v", res.StatusCode, body, err)
	}

	res, _ = do(t, http.MethodGet, srv.URL+"/api/environments/feature-x", "")
	if res.StatusCode != http.StatusOK {
		t.Errorf("GET 1 件: status = %d", res.StatusCode)
	}

	res, _ = do(t, http.MethodDelete, srv.URL+"/api/environments/feature-x", "")
	if res.StatusCode != http.StatusAccepted {
		t.Errorf("DELETE: status = %d", res.StatusCode)
	}
	if _, ok := store.envs["feature-x"]; ok {
		t.Error("DELETE の後も環境が残っている")
	}
}

func TestErrors(t *testing.T) {
	srv, _ := newServer(t)
	tests := []struct {
		name, method, path, body string
		want                     int
		wantError                string
	}{
		{"同じ名前", http.MethodPost, "/api/environments", `{"name":"dev1","app":{"enabled":true}}`, http.StatusConflict, "すでにあります"},
		{"不正な名前", http.MethodPost, "/api/environments", `{"name":"Dev_1","app":{"enabled":true}}`, http.StatusBadRequest, "英小文字"},
		{"JSON でない", http.MethodPost, "/api/environments", `name=dev2`, http.StatusBadRequest, "JSON"},
		{"知らない項目", http.MethodPost, "/api/environments", `{"name":"dev2","size":"large"}`, http.StatusBadRequest, "JSON"},
		{"無い環境", http.MethodGet, "/api/environments/none", "", http.StatusNotFound, "見つかりません"},
		{"無い環境の削除", http.MethodDelete, "/api/environments/none", "", http.StatusNotFound, "見つかりません"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, body := do(t, tt.method, srv.URL+tt.path, tt.body)
			if res.StatusCode != tt.want || !strings.Contains(body, tt.wantError) {
				t.Errorf("status = %d, body = %s, want %d と %q", res.StatusCode, body, tt.want, tt.wantError)
			}
		})
	}
}

func TestStaticAndHealth(t *testing.T) {
	srv, _ := newServer(t)
	for path, want := range map[string]string{
		"/":          "開発環境ポータル",
		"/app.js":    "/api/environments",
		"/healthz":   `"UP"`,
		"/style.css": "body",
	} {
		res, body := do(t, http.MethodGet, srv.URL+path, "")
		if res.StatusCode != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("GET %s: status = %d, want 200 と %q を含む本文", path, res.StatusCode, want)
		}
	}
	res, _ := do(t, http.MethodPost, srv.URL+"/healthz", "")
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz: status = %d, want 405", res.StatusCode)
	}
}
