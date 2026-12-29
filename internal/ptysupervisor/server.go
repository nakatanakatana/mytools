package ptysupervisor

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
)

//go:embed web/index.html
var webFS embed.FS

// Server exposes the Web terminal UI, WebSocket PTY relay, and status/health endpoints.
type Server struct {
	sup          *Supervisor
	staticDir    string
	workspaceDir string
	logger       *slog.Logger
	mux          *http.ServeMux
}

// NewServer builds the HTTP handler for pty-supervisor.
func NewServer(sup *Supervisor, staticDir string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		sup:       sup,
		staticDir: staticDir,
		logger:    logger,
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("GET /status", s.handleStatus)
	s.mux.HandleFunc("GET /profile", s.handleGetProfile)
	s.mux.HandleFunc("POST /profile", s.handlePostProfile)
	s.mux.HandleFunc("POST /mcp/sync", s.handleMCPSync)
	s.mux.HandleFunc("POST /prompt", s.handlePostPrompt)
	s.mux.HandleFunc("POST /exec", s.handlePostExec)
	s.mux.HandleFunc("POST /fs/read", s.handlePostFSRead)
	s.mux.HandleFunc("POST /fs/write", s.handlePostFSWrite)
	s.mux.HandleFunc("GET /ws/pty", s.handleWSPty)
	if s.staticDir != "" {
		if info, err := os.Stat(s.staticDir); err == nil && info.IsDir() {
			s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(s.staticDir))))
		}
	}
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	st := s.sup.Status()
	w.Header().Set("Content-Type", "application/json")
	if !st.Running {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"starting"}`))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ready"}`))
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.sup.Status())
}

func (s *Server) handleGetProfile(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.sup.ProfileCatalog())
}

func (s *Server) handlePostProfile(w http.ResponseWriter, r *http.Request) {
	var cfg ProfileConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&cfg); err != nil {
		http.Error(w, "invalid profile JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.sup.ApplyProfile(cfg, true); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.sup.ProfileCatalog())
}

func (s *Server) handleMCPSync(w http.ResponseWriter, r *http.Request) {
	var req MCPSyncRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid mcp sync JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	reloaded, deferred, err := s.sup.SyncMCP(req.EnabledMCP)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"reloaded":    reloaded,
		"deferred":    deferred,
		"enabled_mcp": req.EnabledMCP,
	})
}

// PromptRequest is the JSON payload accepted by POST /prompt.
type PromptRequest struct {
	Prompt string `json:"prompt"`
	Submit *bool  `json:"submit,omitempty"`
}

// PromptResponse is the JSON payload returned by POST /prompt.
type PromptResponse struct {
	Accepted bool `json:"accepted"`
	Bytes    int  `json:"bytes"`
}

func (s *Server) handlePostPrompt(w http.ResponseWriter, r *http.Request) {
	var req PromptRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid prompt JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		http.Error(w, "prompt must not be empty", http.StatusBadRequest)
		return
	}
	submit := true
	if req.Submit != nil {
		submit = *req.Submit
	}
	written, err := s.sup.SendPrompt(req.Prompt, submit)
	if err != nil {
		if errors.Is(err, ErrPTYNotRunning) {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(PromptResponse{
		Accepted: true,
		Bytes:    written,
	})
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(webFS, "web/index.html")
	if err != nil {
		http.Error(w, "missing terminal page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

type wsControlMessage struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

func (s *Server) handleWSPty(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Protected upstream by sandbox-control + sandbox-router scoped-token.
	})
	if err != nil {
		s.logger.Debug("websocket accept failed", "error", err)
		return
	}
	defer func() { _ = conn.CloseNow() }()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	snapshot, outCh, unsub := s.sup.Subscribe()
	defer unsub()

	if len(snapshot) > 0 {
		writeCtx, writeCancel := context.WithTimeout(ctx, 10*time.Second)
		err := conn.Write(writeCtx, websocket.MessageBinary, snapshot)
		writeCancel()
		if err != nil {
			return
		}
	}

	// Writer goroutine: PTY -> WebSocket
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case chunk := <-outCh:
				writeCtx, writeCancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(writeCtx, websocket.MessageBinary, chunk)
				writeCancel()
				if err != nil {
					return
				}
			}
		}
	}()

	// Reader loop: WebSocket -> PTY
	for {
		msgType, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		switch msgType {
		case websocket.MessageBinary:
			if err := s.sup.WriteInput(data); err != nil {
				s.logger.Debug("pty write failed", "error", err)
			}
		case websocket.MessageText:
			var ctrl wsControlMessage
			if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" {
				_ = s.sup.Resize(ctrl.Cols, ctrl.Rows)
				continue
			}
			_ = s.sup.WriteInput(data)
		}
	}
}
