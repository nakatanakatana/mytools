package automation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// NormalizedEvent is the source-agnostic event envelope consumed by trigger rules.
type NormalizedEvent struct {
	Source    string            `json:"source"`
	EventType string            `json:"event_type"`
	DedupeKey string            `json:"dedupe_key"`
	Title     string            `json:"title"`
	Severity  string            `json:"severity"`
	Scope     map[string]string `json:"scope,omitempty"`
	Payload   json.RawMessage   `json:"payload,omitempty"`
}

type alertmanagerWebhook struct {
	Version           string              `json:"version"`
	GroupKey          string              `json:"groupKey"`
	Status            string              `json:"status"`
	Receiver          string              `json:"receiver"`
	GroupLabels       map[string]string   `json:"groupLabels"`
	CommonLabels      map[string]string   `json:"commonLabels"`
	CommonAnnotations map[string]string   `json:"commonAnnotations"`
	ExternalURL       string              `json:"externalURL"`
	Alerts            []alertmanagerAlert `json:"alerts"`
}

type alertmanagerAlert struct {
	Status      string            `json:"status"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	Fingerprint string            `json:"fingerprint"`
}

// ParseAlertmanagerWebhook normalizes a Mimir/Prometheus Alertmanager webhook payload.
func ParseAlertmanagerWebhook(raw []byte) (NormalizedEvent, error) {
	var am alertmanagerWebhook
	if err := json.Unmarshal(raw, &am); err != nil {
		return NormalizedEvent{}, fmt.Errorf("decode alertmanager webhook: %w", err)
	}
	if am.Status == "" && len(am.Alerts) == 0 && am.GroupKey == "" {
		return NormalizedEvent{}, errors.New("not a valid alertmanager webhook payload")
	}

	eventType := "alert.firing"
	if strings.EqualFold(am.Status, "resolved") {
		eventType = "alert.resolved"
	}

	labels := mergeLabels(am.CommonLabels, am.GroupLabels)
	if len(am.Alerts) > 0 {
		for k, v := range am.Alerts[0].Labels {
			if _, ok := labels[k]; !ok && v != "" {
				labels[k] = v
			}
		}
	}

	dedupeKey := strings.TrimSpace(am.GroupKey)
	if dedupeKey != "" {
		dedupeKey = "alertmanager:" + dedupeKey
	} else {
		dedupeKey = "alertmanager:" + deterministicLabelKey(labels)
	}

	alertName := strings.TrimSpace(labels["alertname"])
	ns := strings.TrimSpace(labels["namespace"])
	title := alertName
	if title == "" {
		title = strings.TrimSpace(am.CommonAnnotations["summary"])
	}
	if title == "" && len(am.Alerts) > 0 {
		title = strings.TrimSpace(am.Alerts[0].Annotations["summary"])
	}
	if title == "" {
		title = "Alertmanager Alert"
	}
	if ns != "" && alertName != "" {
		title = fmt.Sprintf("%s (%s)", alertName, ns)
	}

	severity := strings.TrimSpace(labels["severity"])
	if severity == "" {
		severity = "warning"
	}

	scope := map[string]string{}
	for _, key := range []string{"namespace", "cluster", "node", "pod", "instance", "job"} {
		if v := strings.TrimSpace(labels[key]); v != "" {
			scope[key] = v
		}
	}

	return NormalizedEvent{
		Source:    "alertmanager",
		EventType: eventType,
		DedupeKey: dedupeKey,
		Title:     title,
		Severity:  severity,
		Scope:     scope,
		Payload:   append(json.RawMessage(nil), raw...),
	}, nil
}

// NormalizeEvent parses either an Alertmanager payload or a pre-normalized JSON event.
func NormalizeEvent(allowedSource string, raw []byte) (NormalizedEvent, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return NormalizedEvent{}, fmt.Errorf("invalid JSON payload: %w", err)
	}

	_, hasEventType := probe["event_type"]
	_, hasAlerts := probe["alerts"]
	_, hasGroupKey := probe["groupKey"]

	if (allowedSource == "alertmanager" && !hasEventType) || (!hasEventType && (hasAlerts || hasGroupKey)) {
		return ParseAlertmanagerWebhook(raw)
	}

	var ev NormalizedEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return NormalizedEvent{}, fmt.Errorf("decode normalized event: %w", err)
	}
	ev.Source = strings.TrimSpace(ev.Source)
	ev.EventType = strings.TrimSpace(ev.EventType)
	if ev.Source == "" && allowedSource != "" {
		ev.Source = allowedSource
	}
	if ev.Source == "" || ev.EventType == "" {
		return NormalizedEvent{}, errors.New("event requires source and event_type")
	}
	if ev.Title == "" {
		ev.Title = ev.EventType
	}
	if ev.DedupeKey == "" {
		sum := sha256.Sum256(raw)
		ev.DedupeKey = ev.Source + ":" + hex.EncodeToString(sum[:8])
	}
	if len(ev.Payload) == 0 {
		ev.Payload = append(json.RawMessage(nil), raw...)
	}
	return ev, nil
}

func mergeLabels(a, b map[string]string) map[string]string {
	out := make(map[string]string, len(a)+len(b))
	for k, v := range b {
		if v != "" {
			out[k] = v
		}
	}
	for k, v := range a {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func deterministicLabelKey(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(labels[k])
		b.WriteByte(';')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}
