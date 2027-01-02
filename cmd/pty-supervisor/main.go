// Command pty-supervisor supervises an allowlisted coding agent TUI inside a PTY
// and exposes a Web terminal, WebSocket PTY relay, and OSC 7501/7577 status API.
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
	"strings"
	"syscall"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"golang.org/x/sync/errgroup"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(os.Args[1:], logger); err != nil {
		logger.Error("pty-supervisor exited with error", "error", err)
		os.Exit(1)
	}
}

func run(args []string, logger *slog.Logger) error {
	var (
		listenAddr    = envOrDefault("PTY_SUPERVISOR_ADDR", ":4096")
		workDir       = envOrDefault("PTY_SUPERVISOR_WORKDIR", "/workspace")
		configDir     = envOrDefault("PTY_SUPERVISOR_CONFIG_DIR", "/etc/pi")
		staticDir     = envOrDefault("PTY_SUPERVISOR_STATIC_DIR", "/opt/pty-supervisor/static")
		resumePath    = os.Getenv("PTY_SUPERVISOR_RESUME_PATH")
		allowedCSV    = envOrDefault("PTY_SUPERVISOR_ALLOWED_BINS", "pi")
		authToken     = strings.TrimSpace(os.Getenv("PTY_SUPERVISOR_AUTH_TOKEN"))
		idleThreshold = envDurationOrDefault("PTY_SUPERVISOR_IDLE_THRESHOLD", 30*time.Minute)
	)

	fs := flag.NewFlagSet("pty-supervisor", flag.ContinueOnError)
	fs.StringVar(&listenAddr, "addr", listenAddr, "HTTP listen address")
	fs.StringVar(&workDir, "workdir", workDir, "Working directory for the supervised process")
	fs.StringVar(&configDir, "config-dir", configDir, "Directory containing pi config files (models.json, mcp.json)")
	fs.StringVar(&staticDir, "static-dir", staticDir, "Directory containing bundled xterm.js static assets")
	fs.StringVar(&resumePath, "resume-path", resumePath, "Path to persist verified OSC 7577 resume.json")
	fs.StringVar(&allowedCSV, "allowed-bins", allowedCSV, "Comma-separated allowlist of permitted binaries")
	fs.StringVar(&authToken, "auth-token", authToken, "Optional shared secret required for non-health HTTP/WS requests")
	fs.DurationVar(&idleThreshold, "idle-threshold", idleThreshold, "Idle duration after which can_suspend becomes true")
	if err := fs.Parse(args); err != nil {
		return err
	}

	command := fs.Args()
	if len(command) == 0 {
		command = []string{"pi"}
	}
	var allowed []string
	for part := range strings.SplitSeq(allowedCSV, ",") {
		if p := strings.TrimSpace(part); p != "" {
			allowed = append(allowed, p)
		}
	}

	sup, err := ptysupervisor.New(ptysupervisor.Options{
		Command:       command,
		AllowedBins:   allowed,
		WorkDir:       workDir,
		ConfigDir:     configDir,
		ResumePath:    resumePath,
		IdleThreshold: idleThreshold,
		Logger:        logger,
	})
	if err != nil {
		return fmt.Errorf("init supervisor: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	httpHandler := ptysupervisor.NewServer(sup, staticDir, logger)
	if authToken != "" {
		httpHandler.SetAuthToken(authToken)
	} else {
		logger.Warn("PTY_SUPERVISOR_AUTH_TOKEN is empty; relying on sandbox-router and NetworkPolicy")
	}

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           httpHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	g, gCtx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return sup.Run(gCtx)
	})
	g.Go(func() error {
		logger.Info("starting pty-supervisor HTTP server", "addr", listenAddr, "command", command)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		<-gCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	})
	return g.Wait()
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envDurationOrDefault(key string, def time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return def
}
