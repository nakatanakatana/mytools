package ptysupervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var safeIdentifierRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// ProfileConfig selects the AGENTS.md preset, enabled skills, and optional
// task-specific AGENTS.md instructions for a sandbox.
type ProfileConfig struct {
	Preset        string   `json:"preset,omitempty"`
	Skills        []string `json:"skills,omitempty"`
	ExtraAgentsMD string   `json:"extra_agents_md,omitempty"`
}

// ProfileCatalog describes the active profile and available presets/skills from ConfigDir.
type ProfileCatalog struct {
	Active           ProfileConfig `json:"active"`
	AvailablePresets []string      `json:"available_presets,omitempty"`
	AvailableSkills  []string      `json:"available_skills,omitempty"`
}

func validateIdentifier(kind, val string) error {
	if !safeIdentifierRe.MatchString(val) {
		return fmt.Errorf("invalid %s name %q", kind, val)
	}
	return nil
}

// loadRuntimeProfile reads initial profile hints from a Downward API directory
// (e.g. /etc/pi-runtime/{pi-preset,pi-skills,pi-extra-agents-md}) if present.
func loadRuntimeProfile(runtimeDir string) ProfileConfig {
	var cfg ProfileConfig
	if runtimeDir == "" {
		return cfg
	}
	if raw, err := os.ReadFile(filepath.Join(runtimeDir, "pi-preset")); err == nil {
		cfg.Preset = strings.TrimSpace(string(raw))
	}
	if raw, err := os.ReadFile(filepath.Join(runtimeDir, "pi-skills")); err == nil {
		for _, part := range strings.Split(string(raw), ",") {
			if name := strings.TrimSpace(part); name != "" {
				cfg.Skills = append(cfg.Skills, name)
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(runtimeDir, "pi-extra-agents-md")); err == nil {
		cfg.ExtraAgentsMD = strings.TrimSpace(string(raw))
	}
	return cfg
}

// listAvailablePresets discovers presets from both:
//   - <configDir>/presets/<name>/AGENTS.md
//   - <configDir>/preset-<name>.md
func listAvailablePresets(configDir string) []string {
	if configDir == "" {
		return nil
	}
	seen := map[string]struct{}{}
	if entries, err := os.ReadDir(configDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, "preset-") && strings.HasSuffix(name, ".md") {
				id := strings.TrimSuffix(strings.TrimPrefix(name, "preset-"), ".md")
				if safeIdentifierRe.MatchString(id) {
					seen[id] = struct{}{}
				}
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(configDir, "presets")); err == nil {
		for _, e := range entries {
			if !e.IsDir() || !safeIdentifierRe.MatchString(e.Name()) {
				continue
			}
			if _, err := os.Stat(filepath.Join(configDir, "presets", e.Name(), "AGENTS.md")); err == nil {
				seen[e.Name()] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// listAvailableSkills discovers skills from both:
//   - <configDir>/skills/<name>/SKILL.md
//   - <configDir>/skill-<name>.md
func listAvailableSkills(configDir string) []string {
	if configDir == "" {
		return nil
	}
	seen := map[string]struct{}{}
	if entries, err := os.ReadDir(configDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, "skill-") && strings.HasSuffix(name, ".md") {
				id := strings.TrimSuffix(strings.TrimPrefix(name, "skill-"), ".md")
				if safeIdentifierRe.MatchString(id) {
					seen[id] = struct{}{}
				}
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(configDir, "skills")); err == nil {
		for _, e := range entries {
			if !e.IsDir() || !safeIdentifierRe.MatchString(e.Name()) {
				continue
			}
			if _, err := os.Stat(filepath.Join(configDir, "skills", e.Name(), "SKILL.md")); err == nil {
				seen[e.Name()] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func readPresetAgentsMD(configDir, preset string) (string, error) {
	if preset == "" || preset == "default" {
		return "", nil
	}
	if err := validateIdentifier("preset", preset); err != nil {
		return "", err
	}
	candidates := []string{
		filepath.Join(configDir, "presets", preset, "AGENTS.md"),
		filepath.Join(configDir, "preset-"+preset+".md"),
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err == nil {
			return strings.TrimSpace(string(data)), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("preset %q not found", preset)
}

func syncSkills(configDir, agentDir string, selected []string) error {
	skillsDst := filepath.Join(agentDir, "skills")
	if err := os.RemoveAll(skillsDst); err != nil {
		return err
	}
	available := listAvailableSkills(configDir)
	if len(available) == 0 {
		return nil
	}

	var toInstall []string
	if len(selected) == 0 {
		toInstall = available
	} else {
		availSet := make(map[string]struct{}, len(available))
		for _, s := range available {
			availSet[s] = struct{}{}
		}
		for _, raw := range selected {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			if err := validateIdentifier("skill", name); err != nil {
				return err
			}
			if _, ok := availSet[name]; !ok {
				return fmt.Errorf("skill %q not found", name)
			}
			toInstall = append(toInstall, name)
		}
	}
	if len(toInstall) == 0 {
		return nil
	}
	if err := os.MkdirAll(skillsDst, 0o755); err != nil {
		return err
	}

	for _, name := range toInstall {
		srcDir := filepath.Join(configDir, "skills", name)
		if info, err := os.Stat(srcDir); err == nil && info.IsDir() {
			if err := copyDir(srcDir, filepath.Join(skillsDst, name)); err != nil {
				return err
			}
			continue
		}
		flatSrc := filepath.Join(configDir, "skill-"+name+".md")
		data, err := os.ReadFile(flatSrc)
		if err != nil {
			return err
		}
		dstDir := filepath.Join(skillsDst, name)
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dstDir, "SKILL.md"), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// MCPSyncRequest updates the set of granted MCP servers written to ~/.pi/agent/mcp.json.
type MCPSyncRequest struct {
	EnabledMCP []string `json:"enabled_mcp"`
}

// filterMCPConfig reads the catalog mcp.json from srcPath and emits a JSON document
// containing only servers listed in enabled. When enabled is empty, {"mcpServers":{}}
// is returned so ungranted MCP servers do not emit 403 startup warnings.
func filterMCPConfig(srcPath string, enabled []string) ([]byte, error) {
	raw, err := os.ReadFile(srcPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse catalog mcp.json: %w", err)
	}
	allow := make(map[string]struct{}, len(enabled))
	for _, name := range enabled {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			allow[trimmed] = struct{}{}
		}
	}
	filtered := map[string]any{}
	if servers, ok := doc["mcpServers"].(map[string]any); ok {
		for name, cfg := range servers {
			if _, permitted := allow[name]; permitted {
				filtered[name] = cfg
			}
		}
	}
	doc["mcpServers"] = filtered
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
}
