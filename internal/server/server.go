// Package server は HTTP のハンドラーをまとめる。
//
// ポータルの API は、Kubernetes の API より簡単な形にしている。利用者は Kubernetes の認証情報や
// リソースの書き方を知らなくても、HTTP と JSON だけで開発環境を作ったり消したりできる。
//
//	GET    /api/environments         環境の一覧
//	POST   /api/environments         環境を作る(本文は environments.Environment の JSON。name と app だけを使う)
//	GET    /api/environments/{name}  環境の状態
//	DELETE /api/environments/{name}  環境を消す
//	GET    /                         画面
package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"training-pfe/bespoke-dev-portal-service/internal/environments"
)

//go:embed web
var webFiles embed.FS

// maxBodyBytes は、POST の本文の上限。
const maxBodyBytes = 64 << 10

// NewHandler は、サービスのすべてのエンドポイントを登録したハンドラーを返す。
func NewHandler(store environments.Store, logger *slog.Logger) http.Handler {
	h := &handler{store: store, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/environments", h.list)
	mux.HandleFunc("POST /api/environments", h.create)
	mux.HandleFunc("GET /api/environments/{name}", h.get)
	mux.HandleFunc("DELETE /api/environments/{name}", h.delete)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "UP"})
	})
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err) // 埋め込んだファイルの構成の誤り(ビルドの時点で決まる)
	}
	mux.Handle("GET /", http.FileServerFS(web))
	return mux
}

type handler struct {
	store  environments.Store
	logger *slog.Logger
}

// errorResponse は、エラーのときの応答。
type errorResponse struct {
	Error string `json:"error"`
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	envs, err := h.store.List(r.Context())
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envs)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	env, err := h.store.Get(r.Context(), r.PathValue("name"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, env)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var req environments.Environment
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{"本文を JSON として読めません: " + err.Error()})
		return
	}
	req.Status = nil
	env, err := h.store.Create(r.Context(), req)
	if err != nil {
		h.writeError(w, err)
		return
	}
	h.logger.Info("environment created", "name", env.Name, "app", env.App.Enabled)
	w.Header().Set("Location", "/api/environments/"+env.Name)
	writeJSON(w, http.StatusCreated, env)
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := h.store.Delete(r.Context(), name); err != nil {
		h.writeError(w, err)
		return
	}
	h.logger.Info("environment deleted", "name", name)
	w.WriteHeader(http.StatusAccepted)
}

// writeError は、Store のエラーを HTTP のステータスにする。
func (h *handler) writeError(w http.ResponseWriter, err error) {
	var invalid *environments.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, http.StatusBadRequest, errorResponse{invalid.Message})
	case errors.Is(err, environments.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{err.Error()})
	case errors.Is(err, environments.ErrAlreadyExists):
		writeJSON(w, http.StatusConflict, errorResponse{err.Error()})
	default:
		h.logger.Error("request failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{"内部エラー: " + err.Error()})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
