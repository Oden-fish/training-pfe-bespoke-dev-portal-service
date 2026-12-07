// Package server は HTTP のハンドラーをまとめる。
package server

import (
	"encoding/json"
	"net/http"
)

// HelloResponse は GET /hello の応答。
type HelloResponse struct {
	Service string `json:"service"`
	Message string `json:"message"`
}

// NewHandler は、サービスのすべてのエンドポイントを登録したハンドラーを返す。
func NewHandler(service string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, HelloResponse{Service: service, Message: "Hello, World"})
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "UP"})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
