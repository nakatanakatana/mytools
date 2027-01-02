// Command credential-broker runs the Envoy extAuthz credential broker
// (:9001) and its Admin API (:9002) for agent-sandbox workloads.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/admin"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/caller"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/config"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/extauthz"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/provider"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("credential-broker exited with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Parse()
	if err != nil {
		return fmt.Errorf("parse config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	kek, err := store.LoadKEK(cfg.KEK, cfg.KEKFile)
	if err != nil {
		return fmt.Errorf("load KEK: %w", err)
	}
	grants, err := store.Open(ctx, cfg.DBPath, kek)
	if err != nil {
		return fmt.Errorf("open grant store: %w", err)
	}
	defer func() { _ = grants.Close() }()
	if n, err := grants.DeleteExpired(ctx); err != nil {
		logger.Warn("initial expired-grant cleanup failed", "error", err)
	} else if n > 0 {
		logger.Info("expired grants removed", "count", n)
	}

	restCfg, err := kubeRESTConfig()
	if err != nil {
		return fmt.Errorf("load kubernetes config: %w", err)
	}
	kubeClient, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("create kubernetes client: %w", err)
	}
	dynamicClient, err := dynamic.NewForConfig(restCfg)
	if err != nil {
		return fmt.Errorf("create dynamic client: %w", err)
	}

	resolver, err := caller.NewInformerResolver(ctx, caller.Options{
		Client:       kubeClient,
		Namespace:    cfg.Namespace,
		ResyncPeriod: cfg.ResyncPeriod,
		OwnerGetter:  caller.NewDynamicSandboxOwnerGetter(dynamicClient),
		OnDelete: func(ctx context.Context, sandboxID string) error {
			logger.Info("sandbox deleted; revoking grants", "sandbox_id", sandboxID)
			return grants.DeleteSandbox(ctx, sandboxID)
		},
		Logger: logger,
	})
	if err != nil {
		return fmt.Errorf("init caller resolver: %w", err)
	}
	resolver.Start(ctx)
	syncCtx, syncCancel := context.WithTimeout(ctx, 30*time.Second)
	synced := resolver.WaitForSync(syncCtx)
	syncCancel()
	if !synced {
		return errors.New("pod informer did not sync")
	}
	logger.Info("pod informer synced", "namespace", cfg.Namespace)

	registry, err := buildProviders(cfg, grants)
	if err != nil {
		return err
	}
	authzServer, err := extauthz.New(extauthz.Options{
		Resolver:        resolver,
		Grants:          grants,
		Providers:       registry,
		RunnerAuthToken: cfg.RunnerAuthToken,
		Logger:          logger,
	})
	if err != nil {
		return fmt.Errorf("init extAuthz server: %w", err)
	}
	if cfg.AdminAuthToken == "" {
		logger.Warn("CREDENTIAL_BROKER_ADMIN_AUTH_TOKEN is empty; relying on cluster NetworkPolicy for Admin API authentication")
	}
	adminServer, err := admin.New(admin.Options{
		Store:     grants,
		Logger:    logger,
		AuthToken: cfg.AdminAuthToken,
		Ready: func(context.Context) error {
			if !resolver.Synced() {
				return errors.New("pod informer is not synced")
			}
			return nil
		},
	})
	if err != nil {
		return fmt.Errorf("init admin server: %w", err)
	}

	tlsCfg, err := loadTLSConfig(cfg)
	if err != nil {
		return fmt.Errorf("load TLS config: %w", err)
	}
	if tlsCfg == nil {
		logger.Warn("TLS is not configured for credential-broker; relying on cluster network isolation")
	}

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen gRPC %s: %w", cfg.GRPCAddr, err)
	}
	var grpcOpts []grpc.ServerOption
	if tlsCfg != nil {
		grpcOpts = append(grpcOpts, grpc.Creds(credentials.NewTLS(tlsCfg)))
	}
	grpcServer := grpc.NewServer(grpcOpts...)
	healthServer := authzServer.Register(grpcServer)

	httpServer := &http.Server{
		Addr:              cfg.AdminAddr,
		Handler:           adminServer,
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
	}

	g, gCtx := errgroup.WithContext(ctx)
	g.Go(func() error {
		logger.Info("starting extAuthz gRPC server", "addr", cfg.GRPCAddr, "tls", tlsCfg != nil)
		if err := grpcServer.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("gRPC server: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		logger.Info("starting Admin HTTP server", "addr", cfg.AdminAddr, "tls", tlsCfg != nil)
		var serveErr error
		if tlsCfg != nil {
			serveErr = httpServer.ListenAndServeTLS("", "")
		} else {
			serveErr = httpServer.ListenAndServe()
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return fmt.Errorf("admin server: %w", serveErr)
		}
		return nil
	})
	g.Go(func() error {
		return cleanupLoop(gCtx, grants, cfg.CleanupInterval, logger)
	})
	g.Go(func() error {
		<-gCtx.Done()
		logger.Info("shutting down credential-broker")
		healthServer.SetServingStatus("", healthv1.HealthCheckResponse_NOT_SERVING)
		healthServer.SetServingStatus("envoy.service.auth.v3.Authorization", healthv1.HealthCheckResponse_NOT_SERVING)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var errs []error
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			errs = append(errs, fmt.Errorf("admin shutdown: %w", err))
		}
		stopped := make(chan struct{})
		go func() {
			grpcServer.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-shutdownCtx.Done():
			grpcServer.Stop()
			errs = append(errs, errors.New("gRPC graceful shutdown timed out"))
		}
		return errors.Join(errs...)
	})
	return g.Wait()
}

func buildProviders(cfg config.Config, tokenStore provider.OAuthTokenStore) (*provider.Registry, error) {
	var providers []provider.Provider
	var privateKey []byte
	if cfg.GitHubPrivateKeyPath != "" {
		raw, err := os.ReadFile(cfg.GitHubPrivateKeyPath)
		if err != nil {
			return nil, fmt.Errorf("read GitHub App private key: %w", err)
		}
		privateKey = raw
	}
	github, err := provider.NewGitHub(provider.GitHubOptions{
		AppID:             cfg.GitHubAppID,
		InstallationID:    cfg.GitHubInstallationID,
		PrivateKeyPEM:     privateKey,
		APIBaseURL:        cfg.GitHubAPIURL,
		OAuthClientID:     cfg.GitHubOAuthClientID,
		OAuthClientSecret: cfg.GitHubOAuthClientSecret,
		OAuthTokenURL:     cfg.GitHubOAuthTokenURL,
		TokenStore:        tokenStore,
	})
	if err != nil {
		return nil, fmt.Errorf("init GitHub provider: %w", err)
	}
	slack, err := provider.NewSlack(provider.SlackOptions{
		ClientID:     cfg.SlackClientID,
		ClientSecret: cfg.SlackClientSecret,
		TokenURL:     cfg.SlackTokenURL,
		TokenStore:   tokenStore,
	})
	if err != nil {
		return nil, fmt.Errorf("init Slack provider: %w", err)
	}
	providers = append(providers, github, provider.NewGrafana(), slack, provider.NewK8s())
	if cfg.GCPWIFAudience != "" {
		gcp, err := provider.NewGCP(provider.GCPOptions{
			WIFAudience:       cfg.GCPWIFAudience,
			STSURL:            cfg.GCPSTSURL,
			IAMCredentialsURL: cfg.GCPIAMCredentialsURL,
			OIDCTokenSource:   provider.FileOIDCTokenSource{Path: cfg.GCPOIDCTokenFile},
		})
		if err != nil {
			return nil, fmt.Errorf("init GCP provider: %w", err)
		}
		providers = append(providers, gcp)
	}
	return provider.NewRegistry(providers...), nil
}

func cleanupLoop(ctx context.Context, grants *store.Store, interval time.Duration, logger *slog.Logger) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			n, err := grants.DeleteExpired(ctx)
			if err != nil {
				logger.Warn("expired-grant cleanup failed", "error", err)
				continue
			}
			if n > 0 {
				logger.Info("expired grants removed", "count", n)
			}
		}
	}
}

func loadTLSConfig(cfg config.Config) (*tls.Config, error) {
	if cfg.TLSCertFile == "" || cfg.TLSKeyFile == "" {
		return nil, nil
	}
	cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load keypair: %w", err)
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	}
	if cfg.TLSClientCAFile != "" {
		caPEM, err := os.ReadFile(cfg.TLSClientCAFile)
		if err != nil {
			return nil, fmt.Errorf("read client CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("parse client CA PEM: no certificates found")
		}
		tlsCfg.ClientCAs = pool
		tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return tlsCfg, nil
}

func kubeRESTConfig() (*rest.Config, error) {
	if path := os.Getenv("KUBECONFIG"); path != "" {
		return clientcmd.BuildConfigFromFlags("", path)
	}
	return rest.InClusterConfig()
}
