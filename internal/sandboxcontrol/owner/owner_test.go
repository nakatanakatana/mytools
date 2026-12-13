package owner

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLabelValue(t *testing.T) {
	tests := []struct {
		name     string
		identity string
	}{
		{name: "plain username", identity: "alice"},
		{name: "email", identity: "alice@example.com"},
		{name: "long email", identity: strings.Repeat("a", 70) + "@example.com"},
		{name: "invalid characters", identity: "Alice Smith/../x"},
		{name: "underscore and dot", identity: "alice_smith.dev"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := LabelValue(tc.identity)
			if got == "" {
				t.Fatalf("LabelValue(%q) returned empty", tc.identity)
			}
			if len(got) > 63 {
				t.Fatalf("LabelValue(%q) = %q has %d chars, want <= 63", tc.identity, got, len(got))
			}
			if got != LabelValue(tc.identity) {
				t.Fatalf("LabelValue(%q) is not deterministic", tc.identity)
			}
			if !isValidLabelValue(got) {
				t.Fatalf("LabelValue(%q) = %q is not a valid Kubernetes label value", tc.identity, got)
			}
		})
	}

	if got := LabelValue(""); got != "" {
		t.Fatalf("LabelValue(\"\") = %q, want empty", got)
	}
	if got := LabelValue("alice"); got != "alice" {
		t.Fatalf("LabelValue(\"alice\") = %q, want alice", got)
	}
	if LabelValue("Alice") != LabelValue("alice") {
		t.Fatal("identity matching must be case-insensitive")
	}
	if LabelValue("alice@example.com") == LabelValue("alice-example.com") {
		t.Fatal("distinct identities with the same sanitized form must not collide")
	}
}

func TestCheck(t *testing.T) {
	resourceOwner := LabelValue("alice@example.com")

	if err := Check(resourceOwner, "alice@example.com"); err != nil {
		t.Fatalf("matching owner rejected: %v", err)
	}
	if err := Check(resourceOwner, "bob@example.com"); err == nil {
		t.Fatal("mismatched owner accepted")
	} else if !IsForbidden(err) {
		t.Fatalf("mismatch error = %v, want forbidden", err)
	}
	if err := Check("", "alice@example.com"); !IsForbidden(err) {
		t.Fatalf("unowned resource error = %v, want forbidden", err)
	}
	if err := Check(resourceOwner, ""); !IsForbidden(err) {
		t.Fatalf("missing requester error = %v, want forbidden", err)
	}
}

func TestFromRequest(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	if got := FromRequest(req); got != "" {
		t.Fatalf("FromRequest without header = %q, want empty", got)
	}
	req.Header.Set(HeaderUserLogin, " alice@example.com ")
	if got := FromRequest(req); got != "alice@example.com" {
		t.Fatalf("FromRequest = %q, want trimmed identity", got)
	}
}

func isValidLabelValue(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	alnum := func(c byte) bool {
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
	}
	if !alnum(s[0]) || !alnum(s[len(s)-1]) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !alnum(c) && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}
