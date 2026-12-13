package ptysupervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ResumeState holds the verified command persisted from OSC 7577.
type ResumeState struct {
	Argv      []string  `json:"argv"`
	Cwd       string    `json:"cwd,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ResumeStore persists verified OSC 7577 resume commands on disk.
type ResumeStore struct {
	path        string
	allowedBins []string
}

// NewResumeStore creates a ResumeStore backed by path.
func NewResumeStore(path string, allowedBins []string) *ResumeStore {
	return &ResumeStore{
		path:        path,
		allowedBins: append([]string(nil), allowedBins...),
	}
}

// Load reads and re-validates the persisted ResumeState. Returns (nil, nil) if absent.
func (s *ResumeStore) Load() (*ResumeState, error) {
	if s == nil || s.path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read resume state: %w", err)
	}
	var st ResumeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("decode resume state: %w", err)
	}
	if err := ValidateArgv(st.Argv, s.allowedBins); err != nil {
		return nil, fmt.Errorf("invalid persisted resume argv: %w", err)
	}
	return &st, nil
}

// Save atomically persists a validated ResumeState.
func (s *ResumeStore) Save(st ResumeState) error {
	if s == nil || s.path == "" {
		return nil
	}
	if err := ValidateArgv(st.Argv, s.allowedBins); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("mkdir resume dir: %w", err)
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write resume temp file: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename resume state: %w", err)
	}
	return nil
}

// Clear removes any persisted ResumeState.
func (s *ResumeStore) Clear() error {
	if s == nil || s.path == "" {
		return nil
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
