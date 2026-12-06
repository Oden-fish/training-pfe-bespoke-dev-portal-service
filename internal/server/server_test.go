package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"training-pfe/bespoke-dev-portal-service/internal/server"
)

func TestHello(t *testing.T) {
	srv := httptest.NewServer(server.NewHandler("test-service"))
	t.Cleanup(srv.Close)

	res, err := http.Get(srv.URL + "/hello")
	if err != nil {
		t.Fatalf("GET /hello: %v", err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", res.StatusCode, http.StatusOK)
	}
	if got := res.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want %q", got, "application/json")
	}

	var body server.HelloResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := server.HelloResponse{Service: "test-service", Message: "Hello, World"}
	if body != want {
		t.Errorf("body = %+v, want %+v", body, want)
	}
}

func TestRoutes(t *testing.T) {
	handler := server.NewHandler("test-service")

	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"health", http.MethodGet, "/healthz", http.StatusOK},
		{"unknown path", http.MethodGet, "/unknown", http.StatusNotFound},
		{"wrong method", http.MethodPost, "/hello", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.want {
				t.Errorf("%s %s: status = %d, want %d", tt.method, tt.path, rec.Code, tt.want)
			}
		})
	}
}
