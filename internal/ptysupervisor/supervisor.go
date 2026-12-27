package ptysupervisor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// StatusSnapshot is returned by GET /status.
type StatusSnapshot struct {
	State          ProgramState `json:"state"`
	App            string       `json:"app,omitempty"`
	Kind           string       `json:"kind,omitempty"`
	Msg            string       `json:"msg,omitempty"`
	UpdatedAt      time.Time    `json:"updated_at"`
	IdleSeconds    int64        `json:"idle_seconds"`
	CanSuspend     bool         `json:"can_suspend"`
	HasResumeState bool         `json:"has_resume_state"`
	Running        bool         `json:"running"`
	PID            int          `json:"pid,omitempty"`
}

// Options configures a Supervisor.
type Options struct {
	Command        []string
	AllowedBins    []string
	WorkDir        string
	ConfigDir      string
	RuntimeDir     string
	HomeDir        string
	ResumePath     string
	IdleThreshold  time.Duration
	ScrollbackSize int
	Logger         *slog.Logger
	Now            func() time.Time
}

type subscriber struct {
	ch chan []byte
}

// Supervisor runs an allowlisted TUI binary in a PTY, broadcasts output to
// WebSocket subscribers, and tracks OSC 7501 / OSC 7577 sequences.
type Supervisor struct {
	defaultArgv   []string
	allowedBins   []string
	workDir       string
	configDir     string
	runtimeDir    string
	homeDir       string
	resumeStore   *ResumeStore
	idleThreshold time.Duration
	ring          *RingBuffer
	logger        *slog.Logger
	now           func() time.Time

	mu             sync.Mutex
	profile        ProfileConfig
	enabledMCP     []string
	pendingReload  bool
	ptmx           *os.File
	cmd            *exec.Cmd
	osc7577Token   string
	running        bool
	pid            int
	state          ProgramState
	app            string
	kind           string
	msg            string
	stateUpdatedAt time.Time
	hasResume      bool
	subs           map[*subscriber]struct{}
	cols           uint16
	rows           uint16
}

// New creates a Supervisor after validating options.
func New(opts Options) (*Supervisor, error) {
	if len(opts.AllowedBins) == 0 {
		opts.AllowedBins = []string{"pi"}
	}
	if len(opts.Command) == 0 {
		opts.Command = []string{"pi"}
	}
	if err := ValidateArgv(opts.Command, opts.AllowedBins); err != nil {
		return nil, fmt.Errorf("invalid command: %w", err)
	}
	if opts.IdleThreshold <= 0 {
		opts.IdleThreshold = 30 * time.Minute
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.HomeDir == "" {
		opts.HomeDir = os.Getenv("HOME")
	}
	if opts.ResumePath == "" && opts.HomeDir != "" {
		opts.ResumePath = filepath.Join(opts.HomeDir, ".local", "state", "pty-supervisor", "resume.json")
	}
	rs := NewResumeStore(opts.ResumePath, opts.AllowedBins)
	now := opts.Now().UTC()
	st, err := rs.Load()
	hasResume := err == nil && st != nil

	if opts.RuntimeDir == "" {
		opts.RuntimeDir = "/etc/pi-runtime"
	}
	initProfile := loadRuntimeProfile(opts.RuntimeDir)

	return &Supervisor{
		defaultArgv:    append([]string(nil), opts.Command...),
		allowedBins:    append([]string(nil), opts.AllowedBins...),
		workDir:        opts.WorkDir,
		configDir:      opts.ConfigDir,
		runtimeDir:     opts.RuntimeDir,
		homeDir:        opts.HomeDir,
		resumeStore:    rs,
		idleThreshold:  opts.IdleThreshold,
		ring:           NewRingBuffer(opts.ScrollbackSize),
		logger:         opts.Logger,
		now:            opts.Now,
		profile:        initProfile,
		state:          StateIdle,
		stateUpdatedAt: now,
		hasResume:      hasResume,
		subs:           map[*subscriber]struct{}{},
		cols:           120,
		rows:           40,
	}, nil
}

// Run supervises the child process until ctx is cancelled.
func (s *Supervisor) Run(ctx context.Context) error {
	if err := s.syncAgentConfig(); err != nil {
		s.logger.Warn("failed to sync agent config files", "error", err)
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			s.logger.Warn("supervised process exited", "error", err)
		} else {
			s.logger.Info("supervised process exited cleanly; restarting")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Supervisor) runOnce(ctx context.Context) error {
	argv := s.defaultArgv
	cwd := s.workDir
	if persisted, err := s.resumeStore.Load(); err != nil {
		s.logger.Warn("ignoring invalid persisted resume state", "error", err)
	} else if persisted != nil {
		argv = persisted.Argv
		if persisted.Cwd != "" {
			if info, statErr := os.Stat(persisted.Cwd); statErr == nil && info.IsDir() {
				cwd = persisted.Cwd
			}
		}
		s.logger.Info("resuming session from OSC 7577 state", "bin", argv[0])
	}

	token, err := randomHexToken(32)
	if err != nil {
		return fmt.Errorf("generate OSC7577_TOKEN: %w", err)
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	env := filteredEnv(os.Environ(), "OSC7577_TOKEN")
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor", "OSC7577_TOKEN="+token)
	cmd.Env = env

	s.mu.Lock()
	winSize := &pty.Winsize{Cols: s.cols, Rows: s.rows}
	s.mu.Unlock()

	ptmx, err := pty.StartWithSize(cmd, winSize)
	if err != nil {
		return fmt.Errorf("start pty %q: %w", argv[0], err)
	}

	s.mu.Lock()
	s.ptmx = ptmx
	s.cmd = cmd
	s.osc7577Token = token
	s.running = true
	if cmd.Process != nil {
		s.pid = cmd.Process.Pid
	}
	s.state = StateIdle
	s.stateUpdatedAt = s.now().UTC()
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.ptmx = nil
		s.cmd = nil
		s.osc7577Token = ""
		s.running = false
		s.pid = 0
		s.mu.Unlock()
		_ = ptmx.Close()
	}()

	stopDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if cmd.Process != nil {
				pid := cmd.Process.Pid
				// pty.StartWithSize sets Setsid, so pid is also the process group ID.
				_ = syscall.Kill(-pid, syscall.SIGTERM)
				_ = cmd.Process.Signal(syscall.SIGTERM)
				select {
				case <-stopDone:
					return
				case <-time.After(3 * time.Second):
					_ = syscall.Kill(-pid, syscall.SIGKILL)
					_ = cmd.Process.Kill()
				}
			}
		case <-stopDone:
		}
	}()
	defer close(stopDone)

	scanner := NewOSCScanner(s.handleOSC)
	buf := make([]byte, 8192)
	for {
		n, readErr := ptmx.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.ring.Write(chunk)
			scanner.Write(chunk)
			s.broadcast(chunk)
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) && !errors.Is(readErr, syscall.EIO) {
				s.logger.Debug("pty read ended", "error", readErr)
			}
			break
		}
	}

	return cmd.Wait()
}

func (s *Supervisor) handleOSC(code int, body string) {
	now := s.now().UTC()
	switch code {
	case 7501:
		ev, err := ParseOSC7501(body)
		if err != nil {
			s.logger.Debug("ignored invalid OSC 7501", "error", err)
			return
		}
		s.mu.Lock()
		if ev.State == StateClear {
			s.state = StateIdle
			s.app = ""
			s.kind = ""
			s.msg = ""
		} else {
			s.state = ev.State
			if ev.App != "" {
				s.app = ev.App
			}
			s.kind = ev.Kind
			s.msg = ev.Msg
		}
		s.stateUpdatedAt = now
		shouldReload := s.pendingReload && s.state != StateWorking
		var reloadCmd *exec.Cmd
		if shouldReload {
			s.pendingReload = false
			reloadCmd = s.cmd
		}
		s.mu.Unlock()
		if shouldReload {
			terminateProcessGroup(reloadCmd)
		}
	case 7577:
		s.mu.Lock()
		token := s.osc7577Token
		s.mu.Unlock()
		ev, err := ParseAndVerifyOSC7577(body, token, now, s.allowedBins)
		if err != nil {
			s.logger.Warn("rejected OSC 7577 payload", "error", err)
			return
		}
		if ev.Clear {
			if err := s.resumeStore.Clear(); err != nil {
				s.logger.Warn("failed to clear resume state", "error", err)
				return
			}
			s.mu.Lock()
			s.hasResume = false
			s.mu.Unlock()
			return
		}
		if err := s.resumeStore.Save(ResumeState{
			Argv:      ev.Argv,
			Cwd:       ev.Cwd,
			UpdatedAt: now,
		}); err != nil {
			s.logger.Warn("failed to persist OSC 7577 resume state", "error", err)
			return
		}
		s.mu.Lock()
		s.hasResume = true
		s.mu.Unlock()
		s.logger.Info("persisted verified OSC 7577 resume command", "bin", ev.Argv[0])
	}
}

// ErrPTYNotRunning is returned when input is sent before the supervised PTY is active.
var ErrPTYNotRunning = errors.New("pty is not running")

// WriteInput forwards user keystrokes to the active PTY.
func (s *Supervisor) WriteInput(p []byte) error {
	s.mu.Lock()
	ptmx := s.ptmx
	s.mu.Unlock()
	if ptmx == nil {
		return ErrPTYNotRunning
	}
	_, err := ptmx.Write(p)
	return err
}

// SendPrompt injects a prompt string into the active PTY. Multi-line prompts are
// wrapped in bracketed paste sequences so interactive TUIs treat them as a single
// input block. When submit is true, a carriage return is appended to submit the prompt.
func (s *Supervisor) SendPrompt(prompt string, submit bool) (int, error) {
	if strings.TrimSpace(prompt) == "" {
		return 0, errors.New("prompt must not be empty")
	}
	s.mu.Lock()
	ptmx := s.ptmx
	s.mu.Unlock()
	if ptmx == nil {
		return 0, ErrPTYNotRunning
	}

	var payload []byte
	if strings.ContainsAny(prompt, "\r\n") {
		payload = make([]byte, 0, len(prompt)+16)
		payload = append(payload, "\x1b[200~"...)
		payload = append(payload, prompt...)
		payload = append(payload, "\x1b[201~"...)
	} else {
		payload = []byte(prompt)
	}

	n, err := ptmx.Write(payload)
	if err != nil {
		return n, err
	}
	if submit {
		m, err := ptmx.Write([]byte{'\r'})
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// Resize updates the active PTY window dimensions.
func (s *Supervisor) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return nil
	}
	s.mu.Lock()
	s.cols = cols
	s.rows = rows
	ptmx := s.ptmx
	s.mu.Unlock()
	if ptmx == nil {
		return nil
	}
	return pty.Setsize(ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

// Subscribe registers a listener and returns an initial scrollback snapshot,
// output channel, and unsubscribe function.
func (s *Supervisor) Subscribe() ([]byte, <-chan []byte, func()) {
	sub := &subscriber{ch: make(chan []byte, 256)}
	snapshot := s.ring.Bytes()
	s.mu.Lock()
	s.subs[sub] = struct{}{}
	s.mu.Unlock()
	unsub := func() {
		s.mu.Lock()
		delete(s.subs, sub)
		s.mu.Unlock()
	}
	return snapshot, sub.ch, unsub
}

func (s *Supervisor) broadcast(chunk []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sub := range s.subs {
		select {
		case sub.ch <- chunk:
		default:
			// Drop slow client chunk rather than stalling the PTY reader.
		}
	}
}

// Status returns the current OSC 7501 status and idle suspend eligibility.
func (s *Supervisor) Status() StatusSnapshot {
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	idle := int64(now.Sub(s.stateUpdatedAt).Seconds())
	if idle < 0 {
		idle = 0
	}
	canSuspend := s.state != StateWorking && now.Sub(s.stateUpdatedAt) >= s.idleThreshold
	return StatusSnapshot{
		State:          s.state,
		App:            s.app,
		Kind:           s.kind,
		Msg:            s.msg,
		UpdatedAt:      s.stateUpdatedAt,
		IdleSeconds:    idle,
		CanSuspend:     canSuspend,
		HasResumeState: s.hasResume,
		Running:        s.running,
		PID:            s.pid,
	}
}

// ProfileCatalog returns the active profile along with available presets and skills.
func (s *Supervisor) ProfileCatalog() ProfileCatalog {
	s.mu.Lock()
	active := s.profile
	s.mu.Unlock()
	return ProfileCatalog{
		Active:           active,
		AvailablePresets: listAvailablePresets(s.configDir),
		AvailableSkills:  listAvailableSkills(s.configDir),
	}
}

// ApplyProfile updates the active AGENTS.md/skills profile, re-syncs ~/.pi/agent/,
// and optionally restarts the supervised child process so the new profile takes effect.
func (s *Supervisor) ApplyProfile(cfg ProfileConfig, restart bool) error {
	cfg.Preset = strings.TrimSpace(cfg.Preset)
	cfg.ExtraAgentsMD = strings.TrimSpace(cfg.ExtraAgentsMD)
	if cfg.Preset != "" && cfg.Preset != "default" {
		if _, err := readPresetAgentsMD(s.configDir, cfg.Preset); err != nil {
			return err
		}
	}
	cleanedSkills := make([]string, 0, len(cfg.Skills))
	for _, raw := range cfg.Skills {
		if name := strings.TrimSpace(raw); name != "" {
			if err := validateIdentifier("skill", name); err != nil {
				return err
			}
			cleanedSkills = append(cleanedSkills, name)
		}
	}
	cfg.Skills = cleanedSkills

	s.mu.Lock()
	s.profile = cfg
	cmd := s.cmd
	s.mu.Unlock()

	if err := s.syncAgentConfig(); err != nil {
		return err
	}
	if restart && cmd != nil && cmd.Process != nil {
		terminateProcessGroup(cmd)
	}
	return nil
}

// SyncMCP updates the granted MCP server list in ~/.pi/agent/mcp.json and
// softly reloads the supervised process when idle (or defers reload until
// OSC 7501 leaves the working state).
func (s *Supervisor) SyncMCP(enabled []string) (reloaded bool, deferred bool, err error) {
	cleaned := make([]string, 0, len(enabled))
	seen := make(map[string]struct{}, len(enabled))
	for _, raw := range enabled {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if err := validateIdentifier("mcp", name); err != nil {
			return false, false, err
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		cleaned = append(cleaned, name)
	}

	s.mu.Lock()
	s.enabledMCP = cleaned
	isWorking := s.state == StateWorking
	cmd := s.cmd
	if isWorking {
		s.pendingReload = true
	} else {
		s.pendingReload = false
	}
	s.mu.Unlock()

	if err := s.syncAgentConfig(); err != nil {
		return false, false, err
	}
	if isWorking {
		return false, true, nil
	}
	if cmd != nil && cmd.Process != nil {
		terminateProcessGroup(cmd)
		return true, false, nil
	}
	return false, false, nil
}

func terminateProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	_ = cmd.Process.Signal(syscall.SIGTERM)
}

func (s *Supervisor) syncAgentConfig() error {
	if s.configDir == "" || s.homeDir == "" {
		return nil
	}
	agentDir := filepath.Join(s.homeDir, ".pi", "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"models.json", "settings.json"} {
		src := filepath.Join(s.configDir, name)
		data, err := os.ReadFile(src)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if name == "models.json" {
			data = expandSandboxEnv(data)
		}
		dst := filepath.Join(agentDir, name)
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return err
		}
	}

	s.mu.Lock()
	prof := s.profile
	enabledMCP := append([]string(nil), s.enabledMCP...)
	s.mu.Unlock()

	if mcpData, err := filterMCPConfig(filepath.Join(s.configDir, "mcp.json"), enabledMCP); err != nil {
		return err
	} else if len(mcpData) > 0 {
		if err := os.WriteFile(filepath.Join(agentDir, "mcp.json"), mcpData, 0o600); err != nil {
			return err
		}
	}

	var sections []string
	if baseRaw, err := os.ReadFile(filepath.Join(s.configDir, "AGENTS.md")); err == nil {
		if trimmed := strings.TrimSpace(string(baseRaw)); trimmed != "" {
			sections = append(sections, trimmed)
		}
	}
	if presetMD, err := readPresetAgentsMD(s.configDir, prof.Preset); err != nil {
		s.logger.Warn("failed to load AGENTS.md preset", "preset", prof.Preset, "error", err)
	} else if presetMD != "" {
		sections = append(sections, presetMD)
	}
	if prof.ExtraAgentsMD != "" {
		sections = append(sections, prof.ExtraAgentsMD)
	}
	agentsDst := filepath.Join(agentDir, "AGENTS.md")
	if len(sections) > 0 {
		combined := strings.Join(sections, "\n\n---\n\n") + "\n"
		if err := os.WriteFile(agentsDst, []byte(combined), 0o600); err != nil {
			return err
		}
	}

	if err := syncSkills(s.configDir, agentDir, prof.Skills); err != nil {
		return err
	}
	return nil
}

func expandSandboxEnv(raw []byte) []byte {
	s := string(raw)
	if id := os.Getenv("SANDBOX_ID"); id != "" {
		s = strings.ReplaceAll(s, "$SANDBOX_ID", id)
	}
	if tmpl := os.Getenv("SANDBOX_TEMPLATE"); tmpl != "" {
		s = strings.ReplaceAll(s, "$SANDBOX_TEMPLATE", tmpl)
	}
	return []byte(s)
}

func randomHexToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func filteredEnv(env []string, dropKey string) []string {
	prefix := dropKey + "="
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if len(entry) >= len(prefix) && entry[:len(prefix)] == prefix {
			continue
		}
		out = append(out, entry)
	}
	return out
}
