// Command bespoke-dev-portal-service は、開発環境を払い出す自作の開発者ポータル。
//
// 利用者からの HTTP の要求を、プラットフォームの API(Environment)の作成や削除に置き換える。
// Kubernetes には、クラスターの中ではサービスアカウントで、手元(make run)では ~/.kube/config で接続する。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"training-pfe/bespoke-dev-portal-service/internal/environments"
	"training-pfe/bespoke-dev-portal-service/internal/server"
)

const (
	serviceName            = "bespoke-dev-portal-service"
	defaultPort            = "8084"
	defaultNamespacePrefix = "env-"
	// cleanupInterval は、消した環境の名前空間を片付ける間隔。
	cleanupInterval = 15 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	port := getenv("PORT", defaultPort)
	namespacePrefix := getenv("NAMESPACE_PREFIX", defaultNamespacePrefix)

	config, source, err := kubeConfig(os.Getenv("KUBE_CONTEXT"))
	if err != nil {
		return err
	}
	client, err := dynamic.NewForConfig(config)
	if err != nil {
		return fmt.Errorf("クライアントを作れません(Kubernetes): %w", err)
	}
	store := environments.NewKubernetesStore(client, namespacePrefix, serviceName)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           server.NewHandler(store, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go cleanup(ctx, store, logger)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "service", serviceName, "addr", srv.Addr,
			"namespacePrefix", namespacePrefix, "kubernetes", config.Host, "credentials", source)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// cleanup は、消した環境の名前空間を定期的に片付ける(中のリソースが消えてから名前空間を消す)。
func cleanup(ctx context.Context, store *environments.KubernetesStore, logger *slog.Logger) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := store.CleanupNamespaces(ctx, logger); err != nil {
				logger.Warn("namespace cleanup failed", "error", err)
			}
		}
	}
}

// kubeConfig は、Kubernetes への接続の設定を返す。クラスターの中ではサービスアカウントを使い、
// そうでなければ kubeconfig(KUBECONFIG か ~/.kube/config)の context(空なら current-context)を使う。
func kubeConfig(kubeContext string) (*rest.Config, string, error) {
	if kubeContext == "" {
		if config, err := rest.InClusterConfig(); err == nil {
			return config, "in-cluster", nil
		}
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	overrides := &clientcmd.ConfigOverrides{CurrentContext: kubeContext}
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides).ClientConfig()
	if err != nil {
		return nil, "", fmt.Errorf("接続の設定を読めません(Kubernetes。kubeconfig か、クラスターの中のサービスアカウントが要ります): %w", err)
	}
	return config, "kubeconfig", nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
