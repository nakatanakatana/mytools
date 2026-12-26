package ogp

import (
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	tests := []struct {
		ip      string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"192.168.1.10", true},
		{"169.254.169.254", true},
		{"100.64.0.1", true},   // Tailscale / CGNAT
		{"100.100.100.100", true},
		{"fd7a:115c:a1e0::1", true}, // Tailscale IPv6
		{"::1", true},
		{"fe80::1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"2606:4700:4700::1111", false},
	}

	for _, tt := range tests {
		ip := net.ParseIP(tt.ip)
		if got := IsBlockedIP(ip); got != tt.blocked {
			t.Errorf("IsBlockedIP(%s) = %v, want %v", tt.ip, got, tt.blocked)
		}
	}
}

func TestValidateTargetURL(t *testing.T) {
	blocked := []string{
		"http://localhost:8080/",
		"https://nostr-relay.mora-egret.ts.net/",
		"http://100.64.1.2/secret",
		"http://192.168.0.1/",
		"file:///etc/passwd",
		"javascript:alert(1)",
	}
	for _, raw := range blocked {
		if _, err := validateTargetURL(raw); err == nil {
			t.Errorf("validateTargetURL(%q) = nil, want error", raw)
		}
	}

	if _, err := validateTargetURL("https://example.com/article"); err != nil {
		t.Errorf("validateTargetURL(public) unexpected error: %v", err)
	}
}

func TestParseHTML(t *testing.T) {
	htmlDoc := `<!doctype html>
<html>
<head>
  <title>Fallback Title</title>
  <meta property="og:title" content="OG Title" />
  <meta property="og:description" content="OG Desc" />
  <meta property="og:image" content="/images/card.png" />
  <meta property="og:site_name" content="Example Site" />
</head>
<body><p>Hello</p></body>
</html>`
	base, _ := url.Parse("https://example.com/posts/1")
	got := ParseHTML(strings.NewReader(htmlDoc), base)

	if got.Title != "OG Title" {
		t.Fatalf("Title = %q, want OG Title", got.Title)
	}
	if got.Description != "OG Desc" {
		t.Fatalf("Description = %q, want OG Desc", got.Description)
	}
	if got.Image != "https://example.com/images/card.png" {
		t.Fatalf("Image = %q", got.Image)
	}
	if got.SiteName != "Example Site" {
		t.Fatalf("SiteName = %q", got.SiteName)
	}
}

func TestParseXStatusURL(t *testing.T) {
	u, _ := url.Parse("https://x.com/jack/status/20?s=46")
	user, id, ok := parseXStatusURL(u)
	if !ok || user != "jack" || id != "20" {
		t.Fatalf("got (%q, %q, %v), want (jack, 20, true)", user, id, ok)
	}

	u2, _ := url.Parse("https://mobile.twitter.com/alice/status/1234567890")
	user2, id2, ok2 := parseXStatusURL(u2)
	if !ok2 || user2 != "alice" || id2 != "1234567890" {
		t.Fatalf("got (%q, %q, %v), want (alice, 1234567890, true)", user2, id2, ok2)
	}

	uWeb, _ := url.Parse("https://x.com/i/web/status/9876543210")
	userWeb, idWeb, okWeb := parseXStatusURL(uWeb)
	if !okWeb || userWeb != "i" || idWeb != "9876543210" {
		t.Fatalf("got (%q, %q, %v), want (i, 9876543210, true)", userWeb, idWeb, okWeb)
	}

	u3, _ := url.Parse("https://x.com/home")
	if _, _, ok3 := parseXStatusURL(u3); ok3 {
		t.Fatalf("expected non-status URL to return false")
	}
}

func TestParseFxTwitterJSON(t *testing.T) {
	raw := `{
		"tweet": {
			"text": "just setting up my twttr",
			"author": {
				"name": "jack",
				"screen_name": "jack",
				"avatar_url": "https://pbs.twimg.com/avatar.jpg"
			},
			"media": {
				"photos": [{"url": "https://pbs.twimg.com/photo.jpg"}]
			}
		}
	}`
	meta, err := parseFxTwitterJSON(strings.NewReader(raw), "https://x.com/jack/status/20")
	if err != nil {
		t.Fatalf("parseFxTwitterJSON error: %v", err)
	}
	if meta.Title != "jack (@jack)" || meta.Description != "just setting up my twttr" || meta.Image != "https://pbs.twimg.com/photo.jpg" {
		t.Fatalf("unexpected meta: %+v", meta)
	}
}

func TestParseXOEmbedJSON(t *testing.T) {
	raw := `{
		"author_name": "jack",
		"html": "<blockquote class=\"twitter-tweet\"><p lang=\"en\">just setting up my twttr</p>&mdash; jack</blockquote>"
	}`
	meta, err := parseXOEmbedJSON(strings.NewReader(raw), "https://x.com/jack/status/20")
	if err != nil {
		t.Fatalf("parseXOEmbedJSON error: %v", err)
	}
	if meta.Title != "jack" || meta.Description != "just setting up my twttr" {
		t.Fatalf("unexpected meta: %+v", meta)
	}
}
