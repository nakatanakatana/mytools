// Command k8s-ops-mcp runs the Streamable HTTP MCP server for read-only
// (Tier 0) and future tiered Kubernetes/Flux/ESO/cert-manager/Rook-Ceph operations.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nakatanakatana/mytools/internal/k8sops"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("k8s-ops-mcp exited with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	listenAddr := strings.TrimSpace(os.Getenv("K8S_OPS_MCP_LISTEN_ADDR"))
	if listenAddr == "" {
		listenAddr = ":8000"
	}
	maxTier := 0
	if rawTier := strings.TrimSpace(os.Getenv("K8S_OPS_MCP_MAX_TIER")); rawTier != "" {
		v, err := strconv.Atoi(rawTier)
		if err != nil || v < 0 {
			return fmt.Errorf("invalid K8S_OPS_MCP_MAX_TIER %q", rawTier)
		}
		maxTier = v
	}

	restCfg, err := kubeRESTConfig()
	if err != nil {
		return fmt.Errorf("load kubernetes config: %w", err)
	}
	kubeClient, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("create kubernetes client: %w", err)
	}
	dynClient, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("create dynamic client: %w", err)
	}

	authToken := strings.TrimSpace(os.Getenv("K8S_OPS_MCP_AUTH_TOKEN"))
	requireAllowedNamespaces := strings.EqualFold(strings.TrimSpace(os.Getenv("K8S_OPS_MCP_REQUIRE_ALLOWED_NAMESPACES")), "true")
	disableLocalhostProtection := strings.EqualFold(strings.TrimSpace(os.Getenv("K8S_OPS_MCP_DISABLE_LOCALHOST_PROTECTION")), "true")
	if authToken == "" {
		logger.Warn("K8S_OPS_MCP_AUTH_TOKEN is empty; relying on cluster NetworkPolicy for authentication")
	}

	tools := k8sops.AllTools(k8sops.KubeClients{
		Kube:    kubeClient,
		Dynamic: dynClient,
	})
	mcpSrv := k8sops.NewServer(k8sops.Options{
		MaxTier:                    maxTier,
		Tools:                      tools,
		AuthToken:                  authToken,
		RequireAllowedNamespaces:   requireAllowedNamespaces,
		DisableLocalhostProtection: disableLocalhostProtection,
		Ready: func(ctx context.Context) error {
			_, err := kubeClient.Discovery().ServerVersion()
			return err
		},
		Logger: logger,
	})

	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           mcpSrv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting k8s-ops-mcp server", "addr", listenAddr, "max_tier", maxTier, "tools", len(tools))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down k8s-ops-mcp server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("http shutdown: %w", err)
		}
		return <-errCh
	}
}

func kubeRESTConfig() (*rest.Config, error) {
	if path := os.Getenv("KUBECONFIG"); path != "" {
		return clientcmd.BuildConfigFromFlags("", path)
	}
	return rest.InClusterConfig()
}
