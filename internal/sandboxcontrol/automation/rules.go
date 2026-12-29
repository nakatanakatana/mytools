// Package automation implements dynamic webhook endpoints, declarative trigger
// rules, Alertmanager event normalization, deduplication/cooldown, and Run tracking.
package automation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration wraps time.Duration for YAML string unmarshaling (e.g. "30m", "10s").
type Duration time.Duration

// UnmarshalYAML parses a Go duration string.
func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var raw string
	if err := value.Decode(&raw); err != nil {
		return err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		*d = 0
		return nil
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", raw, err)
	}
	*d = Duration(parsed)
	return nil
}

// Duration returns the underlying time.Duration.
func (d Duration) Duration() time.Duration {
	return time.Duration(d)
}

// RulesFile is the root YAML structure of trigger-rules.yaml.
type RulesFile struct {
	Rules []TriggerRule `yaml:"rules"`
}

// TriggerRule defines how normalized events trigger automated sandbox runs.
type TriggerRule struct {
	Name           string                 `yaml:"name"`
	Enabled        *bool                  `yaml:"enabled,omitempty"`
	Runner         string                 `yaml:"runner,omitempty"`
	Match          MatchSpec              `yaml:"match"`
	CloseOn        CloseSpec              `yaml:"close_on,omitempty"`
	Dedupe         DedupeSpec             `yaml:"dedupe,omitempty"`
	Sandbox        SandboxSpec            `yaml:"sandbox,omitempty"`
	InitialGrants  map[string]GrantPolicy `yaml:"initial_grants,omitempty"`
	ApprovalPolicy ApprovalPolicy         `yaml:"approval_policy,omitempty"`
	PromptTemplate string                 `yaml:"prompt_template,omitempty"`
}

// IsEnabled reports whether the rule is active (defaults to true when omitted).
func (r TriggerRule) IsEnabled() bool {
	return r.Enabled == nil || *r.Enabled
}

// IsDurableRunner reports whether this rule executes via pi-durable-runner.
func (r TriggerRule) IsDurableRunner() bool {
	return strings.EqualFold(strings.TrimSpace(r.Runner), "pi-durable")
}

// MatchSpec matches incoming normalized events.
type MatchSpec struct {
	Source    string `yaml:"source"`
	EventType string `yaml:"event_type"`
}

// CloseSpec defines which event_type closes/resolves active runs for the same dedupe_key.
type CloseSpec struct {
	EventType string `yaml:"event_type"`
}

// DedupeSpec controls deduplication, coalescing, and concurrency limits.
type DedupeSpec struct {
	Window         Duration `yaml:"window"`
	CoalesceWindow Duration `yaml:"coalesce_window"`
	MaxConcurrent  int      `yaml:"max_concurrent"`
}

// SandboxSpec configures the sandbox created for a triggered run.
type SandboxSpec struct {
	Template string   `yaml:"template"`
	Preset   string   `yaml:"preset"`
	Skills   []string `yaml:"skills"`
	TTL      Duration `yaml:"ttl"`
}

// GrantPolicy specifies initial credential-broker grants for one provider.
type GrantPolicy struct {
	Profile           string            `yaml:"profile,omitempty"`
	AllowedTools      []string          `yaml:"allowed_tools,omitempty"`
	AllowedNamespaces []string          `yaml:"allowed_namespaces,omitempty"`
	Repositories      []string          `yaml:"repositories,omitempty"`
	Permissions       map[string]string `yaml:"permissions,omitempty"`
}

// ApprovalPolicy configures Mode B escalation limits.
type ApprovalPolicy struct {
	AllowedEscalation    map[string][]string          `yaml:"allowed_escalation,omitempty"`
	EscalatedPermissions map[string]map[string]string `yaml:"escalated_permissions,omitempty"`
	GrantTTL             Duration                     `yaml:"grant_ttl,omitempty"`
	WaitTTL              Duration                     `yaml:"wait_ttl,omitempty"`
}

// LoadRulesFile reads and parses a trigger rules YAML file.
func LoadRulesFile(path string) ([]TriggerRule, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read trigger rules %q: %w", path, err)
	}
	return ParseRulesYAML(raw)
}

// ParseRulesYAML parses trigger-rules.yaml bytes and validates rule names/templates.
func ParseRulesYAML(raw []byte) ([]TriggerRule, error) {
	var file RulesFile
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse trigger rules YAML: %w", err)
	}
	seen := make(map[string]struct{}, len(file.Rules))
	for i := range file.Rules {
		r := &file.Rules[i]
		r.Name = strings.TrimSpace(r.Name)
		if r.Name == "" {
			return nil, fmt.Errorf("trigger rule at index %d has empty name", i)
		}
		if _, dup := seen[r.Name]; dup {
			return nil, fmt.Errorf("duplicate trigger rule name %q", r.Name)
		}
		seen[r.Name] = struct{}{}
		if r.PromptTemplate != "" {
			if _, err := template.New(r.Name).Parse(r.PromptTemplate); err != nil {
				return nil, fmt.Errorf("invalid prompt_template in rule %q: %w", r.Name, err)
			}
		}
	}
	return file.Rules, nil
}

// RenderPrompt renders rule.PromptTemplate against ev, or falls back to a concise default prompt.
func RenderPrompt(rule TriggerRule, ev NormalizedEvent) (string, error) {
	scopeJSON, _ := json.Marshal(ev.Scope)
	payloadPretty := "{}"
	if len(ev.Payload) > 0 {
		var buf bytes.Buffer
		if err := json.Indent(&buf, ev.Payload, "", "  "); err == nil {
			payloadPretty = buf.String()
		} else {
			payloadPretty = string(ev.Payload)
		}
	}
	var payloadObj any
	if len(ev.Payload) > 0 {
		_ = json.Unmarshal(ev.Payload, &payloadObj)
	}
	data := map[string]any{
		"source":       ev.Source,
		"event_type":   ev.EventType,
		"dedupe_key":   ev.DedupeKey,
		"title":        ev.Title,
		"severity":     ev.Severity,
		"scope":        string(scopeJSON),
		"scope_map":    ev.Scope,
		"payload_json": payloadPretty,
		"payload":      payloadObj,
	}

	tmplStr := strings.TrimSpace(rule.PromptTemplate)
	if tmplStr == "" {
		return fmt.Sprintf("Event triggered (%s / %s): %s\nSeverity: %s\nScope: %s\nDedupe Key: %s\n\nPayload:\n%s",
			ev.Source, ev.EventType, ev.Title, ev.Severity, string(scopeJSON), ev.DedupeKey, payloadPretty), nil
	}
	t, err := template.New(rule.Name).Option("missingkey=zero").Parse(tmplStr)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, data); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}
