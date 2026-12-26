// Command nostr-client serves the embedded SolidJS mobile Nostr client
// as a single self-contained Go binary.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nakatanakatana/mytools/internal/nostrclient/config"
	"github.com/nakatanakatana/mytools/internal/nostrclient/server"
	"github.com/nakatanakatana/mytools/internal/nostrclient/web"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(os.Args[1:], logger); err != nil {
		logger.Error("nostr-client exited with error", "error", err)
		os.Exit(1)
	}
}

func run(args []string, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	fs := flag.NewFlagSet("nostr-client", flag.ContinueOnError)
	fs.StringVar(&cfg.ListenAddr, "addr", cfg.ListenAddr, "HTTP listen address")
	fs.StringVar(&cfg.DevProxyURL, "dev-proxy", cfg.DevProxyURL, "Proxy non-API requests to Vite dev server URL")
	if err := fs.Parse(args); err != nil {
		return err
	}

	handler, err := server.NewHandler(server.Options{
		Config:      cfg,
		FrontendFS:  web.DistFS(),
		DevProxyURL: cfg.DevProxyURL,
	})
	if err != nil {
		return fmt.Errorf("init handler: %w", err)
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting nostr-client server", "addr", cfg.ListenAddr, "dev_proxy", cfg.DevProxyURL)
		if serveErr := httpServer.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case serveErr := <-errCh:
		return serveErr
	}
}
