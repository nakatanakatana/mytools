// Command sandbox-control runs the Web-only control plane, preview reverse proxy,
// and automatic idle-suspend monitor for Kubernetes agent-sandbox resources.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/automation"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/githubauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/idlesuspend"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/proxy"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/pushnotify"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/routerauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/slackauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/statusclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/web"
	"golang.org/x/sync/errgroup"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(os.Args[1:], logger); err != nil {
		logger.Error("sandbox-control exited with error", "error", err)
		os.Exit(1)
	}
}

func run(args []string, logger *slog.Logger) error {
	cfg, err := config.Parse(args)
	if err != nil {
		return fmt.Errorf("parse config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	kubeClient, err := k8s.NewFromKubeconfig(cfg.Kubeconfig, cfg.Namespace)
	if err != nil {
		return fmt.Errorf("init kubernetes client: %w", err)
	}

	grantBroker, err := brokerclient.New(cfg.CredentialBrokerAdminURL, nil)
	if err != nil {
		return fmt.Errorf("init credential-broker client: %w", err)
	}
	svc := service.New(cfg, kubeClient, grantBroker)
	svc.SetLogger(logger)

	ghAuth := githubauth.NewManager(githubauth.Options{
		ClientID: cfg.GitHubAppClientID,
		Broker:   grantBroker,
		Logger:   logger,
	})
	defer ghAuth.Close()

	var tokenMinter proxy.SandboxTokenMinter
	if cfg.RouterScopedTokenPrivateKeyPath != "" {
		signingKey, err := routerauth.LoadSigningKey(cfg.RouterScopedTokenPrivateKeyPath)
		if err != nil {
			return fmt.Errorf("load sandbox-router signing key: %w", err)
		}
		minter, err := routerauth.NewMinter(signingKey, cfg.RouterScopedTokenKeyID, cfg.RouterScopedTokenTTL)
		if err != nil {
			return fmt.Errorf("init sandbox-router token minter: %w", err)
		}
		tokenMinter = minter
		logger.Info("sandbox-router scoped-token minting enabled", "key_id", cfg.RouterScopedTokenKeyID, "ttl", cfg.RouterScopedTokenTTL)
	} else {
		logger.Warn("sandbox-router scoped-token minting disabled; set --router-scoped-token-private-key-path when sandbox-router uses --authz-mode=scoped-token")
	}

	statusCli := statusclient.New(cfg.RouterURL, cfg.Namespace, cfg.OpenCodePort, tokenMinter, nil)
	svc.SetProfileApplier(statusCli)
	svc.SetMCPSyncer(statusCli)

	webHandler, err := web.NewServer(svc, ghAuth, tokenMinter)
	if err != nil {
		return fmt.Errorf("init web server: %w", err)
	}
	webHandler.SetStatusFetcher(statusCli)

	slackAuth := slackauth.NewManager(slackauth.Options{
		ClientID:     cfg.SlackClientID,
		ClientSecret: cfg.SlackClientSecret,
		UserScopes:   cfg.SlackOAuthUserScopes,
		Broker:       grantBroker,
		Logger:       logger,
	})
	if slackAuth.Enabled() {
		webHandler.SetSlackAuth(slackAuth)
		logger.Info("slack oauth web login enabled")
	}

	var pushSvc *pushnotify.Service
	if cfg.PushEnabled {
		ps, err := pushnotify.New(pushnotify.Options{
			DataDir:         cfg.PushDataDir,
			VAPIDPublicKey:  cfg.VAPIDPublicKey,
			VAPIDPrivateKey: cfg.VAPIDPrivateKey,
			VAPIDSubject:    cfg.VAPIDSubject,
			Logger:          logger,
		})
		if err != nil {
			logger.Warn("web push notifications disabled due to init error", "error", err)
		} else {
			pushSvc = ps
			webHandler.SetPushService(pushSvc)
			logger.Info("web push notifications enabled", "data_dir", cfg.PushDataDir)
		}
	}

	var autoEngine *automation.Engine
	autoDBPath := cfg.AutomationDBPath
	if autoDBPath == "" && cfg.PushDataDir != "" {
		autoDBPath = filepath.Join(cfg.PushDataDir, "automation.db")
	}
	if autoDBPath != "" || cfg.TriggerRulesPath != "" || cfg.AlertmanagerHookID != "" {
		autoStore, err := automation.OpenStore(ctx, autoDBPath)
		if err != nil {
			return fmt.Errorf("open automation store: %w", err)
		}
		defer func() { _ = autoStore.Close() }()

		var rules []automation.TriggerRule
		if cfg.TriggerRulesPath != "" {
			loaded, err := automation.LoadRulesFile(cfg.TriggerRulesPath)
			if err != nil {
				return fmt.Errorf("load trigger rules: %w", err)
			}
			rules = loaded
			logger.Info("loaded trigger rules", "path", cfg.TriggerRulesPath, "count", len(rules))
		}

		var pushBroadcaster automation.PushBroadcaster
		if pushSvc != nil {
			pushBroadcaster = pushSvc
		}
		var durableClient automation.DurableRunnerClient
		if cfg.PiDurableRunnerURL != "" {
			durableClient = automation.NewHTTPDurableRunnerClient(cfg.PiDurableRunnerURL, cfg.RunnerAuthToken)
			logger.Info("pi-durable-runner enabled", "url", cfg.PiDurableRunnerURL)
		}
		var brokerGrants automation.BrokerGrantClient
		if grantBroker != nil {
			brokerGrants = grantBroker
		}
		ae, err := automation.NewEngine(automation.EngineOptions{
			Store:     autoStore,
			Rules:     rules,
			Sandboxes: svc,
			Broker:    brokerGrants,
			Durable:   durableClient,
			Lookup:    kubeClient,
			Prompts:   statusCli,
			Push:      pushBroadcaster,
			Owner:     cfg.AutomationOwner,
			Logger:    logger,
		})
		if err != nil {
			return fmt.Errorf("init automation engine: %w", err)
		}
		if err := ae.EnsureInitialAlertmanagerHook(ctx, cfg.AlertmanagerHookID, cfg.AlertmanagerHookToken); err != nil {
			return fmt.Errorf("register initial alertmanager hook: %w", err)
		}
		if cfg.AlertmanagerHookID != "" && cfg.AlertmanagerHookToken != "" {
			logger.Info("registered initial alertmanager dynamic hook", "hook_id", cfg.AlertmanagerHookID)
		}
		autoEngine = ae
		webHandler.SetAutomation(autoEngine)
		webHandler.SetSandboxProxy(statusCli)
	}

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           webHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	g, gCtx := errgroup.WithContext(ctx)

	g.Go(func() error {
		logger.Info("starting HTTP server (Web-only)", "addr", cfg.HTTPAddr, "namespace", cfg.Namespace, "router_url", cfg.RouterURL)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	})

	if cfg.IdleSuspendEnabled {
		monitor := idlesuspend.New(svc, statusCli, cfg.IdleSuspendInterval, logger)
		g.Go(func() error {
			logger.Info("starting automatic idle-suspend monitor", "interval", cfg.IdleSuspendInterval)
			return monitor.Run(gCtx)
		})
	}

	if pushSvc != nil {
		pushMonitor := pushnotify.NewMonitor(kubeClient, statusCli, pushSvc, cfg.OpenCodePort, cfg.PushPollInterval, logger)
		g.Go(func() error {
			logger.Info("starting web push status monitor", "interval", cfg.PushPollInterval)
			pushMonitor.Run(gCtx)
			return nil
		})
	}

	if autoEngine != nil {
		g.Go(func() error {
			logger.Info("starting automation hook/run monitor")
			autoEngine.RunMonitor(gCtx, 15*time.Second)
			return nil
		})
	}

	g.Go(func() error {
		<-gCtx.Done()
		logger.Info("shutting down sandbox-control")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	})

	return g.Wait()
}
