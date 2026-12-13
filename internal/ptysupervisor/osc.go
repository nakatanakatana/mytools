// Package ptysupervisor supervises an allowlisted agent TUI inside a PTY,
// relays terminal I/O over WebSocket, and tracks OSC 7501 / OSC 7577 sequences.
package ptysupervisor

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxOSCBytes       = 4096
	maxOSC7501MsgLen  = 2048
	maxOSC7501AppLen  = 32
	osc7577TimeWindow = 60 * time.Second
)

// ProgramState represents the OSC 7501 execution state.
type ProgramState string

const (
	StateIdle    ProgramState = "idle"
	StateWorking ProgramState = "working"
	StateDone    ProgramState = "done"
	StateBlocked ProgramState = "blocked"
	StateError   ProgramState = "error"
	StateClear   ProgramState = "clear"
)

// OSC7501Event is a parsed Program Status Protocol report.
type OSC7501Event struct {
	State ProgramState `json:"state"`
	App   string       `json:"app,omitempty"`
	Msg   string       `json:"msg,omitempty"`
	Kind  string       `json:"kind,omitempty"`
}

// OSC7577Event is a verified Program Resume Protocol report.
type OSC7577Event struct {
	PID   int      `json:"pid,omitempty"`
	Time  int64    `json:"time"`
	Argv  []string `json:"argv,omitempty"`
	Cwd   string   `json:"cwd,omitempty"`
	Clear bool     `json:"clear,omitempty"`
}

// OSCScanner extracts OSC 7501 and OSC 7577 payloads from a raw PTY byte stream.
type OSCScanner struct {
	state oscScanState
	buf   []byte
	onOSC func(code int, body string)
}

type oscScanState int

const (
	scanNormal oscScanState = iota
	scanESC
	scanOSC
	scanOSCESC
)

// NewOSCScanner creates a streaming scanner that invokes onOSC for each complete OSC sequence.
func NewOSCScanner(onOSC func(code int, body string)) *OSCScanner {
	return &OSCScanner{onOSC: onOSC}
}

// Write feeds raw PTY bytes into the scanner.
func (s *OSCScanner) Write(p []byte) {
	for _, b := range p {
		switch s.state {
		case scanNormal:
			if b == 0x1b {
				s.state = scanESC
			}
		case scanESC:
			if b == ']' {
				s.buf = s.buf[:0]
				s.state = scanOSC
			} else if b != 0x1b {
				s.state = scanNormal
			}
		case scanOSC:
			if b == 0x07 {
				s.emit()
				s.state = scanNormal
			} else if b == 0x1b {
				s.state = scanOSCESC
			} else {
				if len(s.buf) <= maxOSCBytes {
					s.buf = append(s.buf, b)
				}
			}
		case scanOSCESC:
			if b == '\\' {
				s.emit()
				s.state = scanNormal
			} else if b == ']' {
				s.buf = s.buf[:0]
				s.state = scanOSC
			} else {
				s.state = scanNormal
			}
		}
	}
}

func (s *OSCScanner) emit() {
	if s.onOSC == nil || len(s.buf) == 0 || len(s.buf) > maxOSCBytes {
		s.buf = s.buf[:0]
		return
	}
	raw := string(s.buf)
	s.buf = s.buf[:0]
	codeStr, body, ok := strings.Cut(raw, ";")
	if !ok {
		return
	}
	code, err := strconv.Atoi(codeStr)
	if err != nil {
		return
	}
	if code == 7501 || code == 7577 {
		s.onOSC(code, body)
	}
}

// ParseOSC7501 parses an OSC 7501 body (colon- or semicolon-separated key=value pairs).
func ParseOSC7501(body string) (OSC7501Event, error) {
	if len(body) > maxOSCBytes {
		return OSC7501Event{}, errors.New("osc7501 payload exceeds limit")
	}
	sep := ":"
	if strings.Contains(body, ";") && !strings.Contains(body, ":") {
		sep = ";"
	}
	var ev OSC7501Event
	for part := range strings.SplitSeq(body, sep) {
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch k {
		case "state":
			ev.State = ProgramState(v)
		case "app":
			if len(v) > maxOSC7501AppLen {
				return OSC7501Event{}, errors.New("osc7501 app exceeds limit")
			}
			ev.App = v
		case "kind":
			ev.Kind = v
		case "msg":
			decoded, err := decodeBase64Flexible(v)
			if err != nil {
				return OSC7501Event{}, fmt.Errorf("osc7501 decode msg: %w", err)
			}
			if len(decoded) > maxOSC7501MsgLen {
				return OSC7501Event{}, errors.New("osc7501 msg exceeds limit")
			}
			ev.Msg = string(decoded)
		}
	}
	switch ev.State {
	case StateIdle, StateWorking, StateDone, StateBlocked, StateError, StateClear:
		return ev, nil
	default:
		return OSC7501Event{}, fmt.Errorf("osc7501 invalid state %q", ev.State)
	}
}

// ParseAndVerifyOSC7577 parses and cryptographically verifies an OSC 7577 payload.
func ParseAndVerifyOSC7577(body, token string, now time.Time, allowedBins []string) (OSC7577Event, error) {
	if token == "" {
		return OSC7577Event{}, errors.New("osc7577 token not configured")
	}
	if len(body) > maxOSCBytes {
		return OSC7577Event{}, errors.New("osc7577 payload exceeds limit")
	}
	sep := ";"
	if !strings.Contains(body, ";") && strings.Contains(body, ":") {
		sep = ":"
	}
	macMarker := sep + "mac="
	idx := strings.LastIndex(body, macMarker)
	if idx <= 0 {
		return OSC7577Event{}, errors.New("osc7577 missing mac field")
	}
	payloadBody := body[:idx]
	macHex := body[idx+len(macMarker):]

	if !verifyOSC7577MAC(payloadBody, token, macHex) {
		return OSC7577Event{}, errors.New("osc7577 mac verification failed")
	}

	var ev OSC7577Event
	var hasTime bool
	for part := range strings.SplitSeq(payloadBody, sep) {
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch k {
		case "pid":
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return OSC7577Event{}, errors.New("osc7577 invalid pid")
			}
			ev.PID = n
		case "time":
			ts, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return OSC7577Event{}, errors.New("osc7577 invalid time")
			}
			ev.Time = ts
			hasTime = true
		case "clear":
			ev.Clear = v == "1" || strings.EqualFold(v, "true")
		case "cwd":
			decoded, err := decodeBase64Flexible(v)
			if err == nil && len(decoded) > 0 && bytes.IndexByte(decoded, 0) < 0 {
				ev.Cwd = string(decoded)
			} else {
				ev.Cwd = v
			}
		case "argv":
			argv, err := decodeOSC7577Argv(v)
			if err != nil {
				return OSC7577Event{}, fmt.Errorf("osc7577 decode argv: %w", err)
			}
			ev.Argv = argv
		}
	}

	if hasTime {
		delta := now.UTC().Sub(time.Unix(ev.Time, 0).UTC())
		if delta < -osc7577TimeWindow || delta > osc7577TimeWindow {
			return OSC7577Event{}, errors.New("osc7577 timestamp outside allowed window")
		}
	}
	if ev.Clear {
		return ev, nil
	}
	if err := ValidateArgv(ev.Argv, allowedBins); err != nil {
		return OSC7577Event{}, err
	}
	return ev, nil
}

// ComputeOSC7577MAC returns the lowercase hex SHA-256 MAC for an OSC 7577 payload body.
func ComputeOSC7577MAC(payloadBody, token string) string {
	sum := sha256.Sum256([]byte(payloadBody + ":" + token))
	return hex.EncodeToString(sum[:])
}

func verifyOSC7577MAC(payloadBody, token, gotHex string) bool {
	gotHex = strings.ToLower(strings.TrimSpace(gotHex))
	if len(gotHex) != 64 {
		return false
	}
	expected := ComputeOSC7577MAC(payloadBody, token)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(gotHex)) == 1
}

// ValidateArgv ensures argv[0] is on the permitted allowlist and contains no null bytes.
func ValidateArgv(argv, allowedBins []string) error {
	if len(argv) == 0 {
		return errors.New("argv must not be empty")
	}
	for _, a := range argv {
		if strings.ContainsRune(a, 0) {
			return errors.New("argv contains null byte")
		}
	}
	bin := filepath.Base(argv[0])
	if argv[0] != bin && !filepath.IsAbs(argv[0]) {
		return fmt.Errorf("relative binary path %q is not allowed", argv[0])
	}
	if !slices.Contains(allowedBins, bin) {
		return fmt.Errorf("binary %q is not in allowlist %v", bin, allowedBins)
	}
	return nil
}

func decodeOSC7577Argv(raw string) ([]string, error) {
	if raw == "" {
		return nil, errors.New("empty argv")
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		decoded, err := decodeBase64Flexible(part)
		if err != nil {
			return nil, err
		}
		out = append(out, string(decoded))
	}
	if len(out) == 0 {
		return nil, errors.New("empty argv")
	}
	return out, nil
}

func decodeBase64Flexible(raw string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(raw); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("invalid base64")
}
