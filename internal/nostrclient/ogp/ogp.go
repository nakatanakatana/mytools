package ogp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"golang.org/x/net/html"
)

const (
	maxBodyBytes   = 512 * 1024
	fetchTimeout   = 5 * time.Second
	cacheSize      = 512
	positiveTTL    = 30 * time.Minute
	negativeTTL    = 5 * time.Minute
	maxRedirects   = 5
	userAgentValue = "mytools-nostr-client/1.0 (+https://github.com/nakatanakatana/mytools)"
)

var (
	// ErrInvalidURL is returned when the URL is malformed or uses a non-HTTP(S) scheme.
	ErrInvalidURL = errors.New("invalid url")
	// ErrBlockedHost is returned when a URL resolves to a local, private, or Tailscale IP.
	ErrBlockedHost = errors.New("blocked host")
)

var (
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	tailscaleV6     = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
	xStatusPathRe   = regexp.MustCompile(`^/(?:i/web|([^/]+))/status/(\d+)`)
)

// Metadata holds extracted Open Graph metadata for a URL.
type Metadata struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
	SiteName    string `json:"siteName,omitempty"`
}

type cacheEntry struct {
	meta      Metadata
	err       error
	expiresAt time.Time
}

// Fetcher fetches and caches OGP metadata with SSRF protections.
type Fetcher struct {
	client *http.Client
	cache  *lru.Cache[string, cacheEntry]
	mu     sync.Mutex
}

// NewFetcher creates an SSRF-safe OGP Fetcher.
func NewFetcher() *Fetcher {
	cache, err := lru.New[string, cacheEntry](cacheSize)
	if err != nil {
		panic(err)
	}
	return &Fetcher{
		client: newSafeHTTPClient(),
		cache:  cache,
	}
}

// IsBlockedIP reports whether ip belongs to loopback, private, link-local,
// multicast, unspecified, CGNAT/Tailscale, or other non-global ranges.
func IsBlockedIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() ||
		addr.IsPrivate() ||
		addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() {
		return true
	}
	if cgnatPrefix.Contains(addr) || tailscaleV6.Contains(addr) || benchmarkPrefix.Contains(addr) {
		return true
	}
	return false
}

func validateTargetURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, ErrInvalidURL
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".ts.net") {
		return nil, ErrBlockedHost
	}
	if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip) {
		return nil, ErrBlockedHost
	}
	return u, nil
}

func newSafeHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   4 * time.Second,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, ErrBlockedHost
			}
			var allowedIP net.IP
			for _, ipAddr := range ips {
				if IsBlockedIP(ipAddr.IP) {
					return nil, ErrBlockedHost
				}
				if allowedIP == nil {
					allowedIP = ipAddr.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(allowedIP.String(), port))
		},
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   4 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   fetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if _, err := validateTargetURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

// Fetch retrieves OGP metadata for rawURL.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (Metadata, error) {
	parsed, err := validateTargetURL(rawURL)
	if err != nil {
		return Metadata{}, err
	}
	normalized := parsed.String()

	f.mu.Lock()
	if entry, ok := f.cache.Get(normalized); ok && time.Now().Before(entry.expiresAt) {
		f.mu.Unlock()
		return entry.meta, entry.err
	}
	f.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	// Special-case x.com / twitter.com status URLs since X serves a JS shell without tweet OGP.
	if user, statusID, ok := parseXStatusURL(parsed); ok {
		if meta, xErr := f.fetchXMetadata(reqCtx, normalized, user, statusID); xErr == nil {
			f.putCache(normalized, meta, nil, positiveTTL)
			return meta, nil
		}
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, normalized, nil)
	if err != nil {
		return Metadata{}, ErrInvalidURL
	}
	req.Header.Set("User-Agent", userAgentValue)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1")

	resp, err := f.client.Do(req)
	if err != nil {
		f.putCache(normalized, Metadata{}, err, negativeTTL)
		return Metadata{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("upstream status %d", resp.StatusCode)
		f.putCache(normalized, Metadata{}, statusErr, negativeTTL)
		return Metadata{}, statusErr
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "application/xhtml+xml") {
		meta := Metadata{URL: resp.Request.URL.String()}
		f.putCache(normalized, meta, nil, negativeTTL)
		return meta, nil
	}

	meta := ParseHTML(io.LimitReader(resp.Body, maxBodyBytes), resp.Request.URL)
	ttl := positiveTTL
	if meta.Title == "" && meta.Description == "" && meta.Image == "" {
		ttl = negativeTTL
	}
	f.putCache(normalized, meta, nil, ttl)
	return meta, nil
}

func (f *Fetcher) putCache(key string, meta Metadata, err error, ttl time.Duration) {
	f.mu.Lock()
	f.cache.Add(key, cacheEntry{
		meta:      meta,
		err:       err,
		expiresAt: time.Now().Add(ttl),
	})
	f.mu.Unlock()
}

func parseXStatusURL(u *url.URL) (user, statusID string, ok bool) {
	host := strings.ToLower(u.Hostname())
	switch host {
	case "x.com", "www.x.com", "mobile.x.com",
		"twitter.com", "www.twitter.com", "mobile.twitter.com",
		"fxtwitter.com", "www.fxtwitter.com",
		"vxtwitter.com", "www.vxtwitter.com",
		"fixupx.com", "www.fixupx.com":
	default:
		return "", "", false
	}
	m := xStatusPathRe.FindStringSubmatch(u.Path)
	if len(m) != 3 {
		return "", "", false
	}
	user = m[1]
	if user == "" {
		user = "i"
	}
	return user, m[2], true
}

func (f *Fetcher) fetchXMetadata(ctx context.Context, originalURL, user, statusID string) (Metadata, error) {
	// 1. Primary: FxTwitter JSON API (returns full text, author, and media thumbnails)
	fxCtx, fxCancel := context.WithTimeout(ctx, 4*time.Second)
	defer fxCancel()
	fxURL := fmt.Sprintf("https://api.fxtwitter.com/%s/status/%s", url.PathEscape(user), url.PathEscape(statusID))
	if meta, err := f.fetchFxTwitter(fxCtx, fxURL, originalURL); err == nil {
		return meta, nil
	}

	// 2. Fallback: official X oEmbed API
	oeCtx, oeCancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
	defer oeCancel()
	oembedURL := "https://publish.x.com/oembed?omit_script=true&url=" + url.QueryEscape(originalURL)
	return f.fetchXOEmbed(oeCtx, oembedURL, originalURL)
}

func (f *Fetcher) fetchFxTwitter(ctx context.Context, apiURL, originalURL string) (Metadata, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Metadata{}, err
	}
	req.Header.Set("User-Agent", userAgentValue)
	req.Header.Set("Accept", "application/json")

	resp, err := f.client.Do(req)
	if err != nil {
		return Metadata{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Metadata{}, fmt.Errorf("fxtwitter status %d", resp.StatusCode)
	}
	return parseFxTwitterJSON(io.LimitReader(resp.Body, maxBodyBytes), originalURL)
}

type fxTwitterResponse struct {
	Tweet *struct {
		Text   string `json:"text"`
		Author struct {
			Name       string `json:"name"`
			ScreenName string `json:"screen_name"`
			AvatarURL  string `json:"avatar_url"`
		} `json:"author"`
		Media *struct {
			Photos []struct {
				URL string `json:"url"`
			} `json:"photos"`
			Videos []struct {
				ThumbnailURL string `json:"thumbnail_url"`
			} `json:"videos"`
		} `json:"media"`
	} `json:"tweet"`
}

func parseFxTwitterJSON(r io.Reader, originalURL string) (Metadata, error) {
	var parsed fxTwitterResponse
	if err := json.NewDecoder(r).Decode(&parsed); err != nil {
		return Metadata{}, err
	}
	if parsed.Tweet == nil {
		return Metadata{}, errors.New("empty tweet payload")
	}
	t := parsed.Tweet
	title := strings.TrimSpace(t.Author.Name)
	if t.Author.ScreenName != "" {
		if title != "" {
			title = fmt.Sprintf("%s (@%s)", title, t.Author.ScreenName)
		} else {
			title = "@" + t.Author.ScreenName
		}
	}

	var image string
	if t.Media != nil {
		if len(t.Media.Photos) > 0 && t.Media.Photos[0].URL != "" {
			image = t.Media.Photos[0].URL
		} else if len(t.Media.Videos) > 0 && t.Media.Videos[0].ThumbnailURL != "" {
			image = t.Media.Videos[0].ThumbnailURL
		}
	}

	return Metadata{
		URL:         originalURL,
		SiteName:    "X",
		Title:       title,
		Description: strings.TrimSpace(t.Text),
		Image:       image,
	}, nil
}

func (f *Fetcher) fetchXOEmbed(ctx context.Context, apiURL, originalURL string) (Metadata, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Metadata{}, err
	}
	req.Header.Set("User-Agent", userAgentValue)
	req.Header.Set("Accept", "application/json")

	resp, err := f.client.Do(req)
	if err != nil {
		return Metadata{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Metadata{}, fmt.Errorf("oembed status %d", resp.StatusCode)
	}
	return parseXOEmbedJSON(io.LimitReader(resp.Body, maxBodyBytes), originalURL)
}

func parseXOEmbedJSON(r io.Reader, originalURL string) (Metadata, error) {
	var payload struct {
		AuthorName string `json:"author_name"`
		HTML       string `json:"html"`
	}
	if err := json.NewDecoder(r).Decode(&payload); err != nil {
		return Metadata{}, err
	}
	text := extractTextFromBlockquote(payload.HTML)
	if payload.AuthorName == "" && text == "" {
		return Metadata{}, errors.New("empty oembed payload")
	}
	return Metadata{
		URL:         originalURL,
		SiteName:    "X",
		Title:       payload.AuthorName,
		Description: text,
	}, nil
}

func extractTextFromBlockquote(snippet string) string {
	z := html.NewTokenizer(strings.NewReader(snippet))
	var b strings.Builder
	inP := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return strings.TrimSpace(b.String())
		case html.StartTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "p":
				inP = true
			case "br":
				if inP {
					b.WriteByte('\n')
				}
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) == "p" {
				return strings.TrimSpace(b.String())
			}
		case html.TextToken:
			if inP {
				b.Write(z.Text())
			}
		}
	}
}

func finalizeMetadata(meta Metadata, fallbackTitle, fallbackDesc string, baseURL *url.URL) Metadata {
	if meta.Title == "" {
		meta.Title = strings.TrimSpace(fallbackTitle)
	}
	if meta.Description == "" {
		meta.Description = strings.TrimSpace(fallbackDesc)
	}
	if meta.Image != "" && baseURL != nil {
		if ref, err := url.Parse(meta.Image); err == nil {
			resolved := baseURL.ResolveReference(ref)
			if resolved.Scheme == "http" || resolved.Scheme == "https" {
				meta.Image = resolved.String()
			} else {
				meta.Image = ""
			}
		}
	}
	return meta
}

// ParseHTML extracts Open Graph metadata and fallback title/description from HTML.
func ParseHTML(r io.Reader, baseURL *url.URL) Metadata {
	meta := Metadata{}
	if baseURL != nil {
		meta.URL = baseURL.String()
	}

	var fallbackTitle string
	var fallbackDesc string
	inTitle := false

	z := html.NewTokenizer(r)
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return finalizeMetadata(meta, fallbackTitle, fallbackDesc, baseURL)

		case html.StartTagToken, html.SelfClosingTagToken:
			nameBytes, hasAttr := z.TagName()
			tagName := string(nameBytes)
			if tagName == "title" && tt == html.StartTagToken {
				inTitle = true
				continue
			}
			if tagName == "body" {
				// Stop scanning once we enter <body>; OGP tags live in <head>.
				return finalizeMetadata(meta, fallbackTitle, fallbackDesc, baseURL)
			}
			if tagName != "meta" || !hasAttr {
				continue
			}

			var prop, name, content string
			for {
				k, v, more := z.TagAttr()
				key := strings.ToLower(string(k))
				val := string(v)
				switch key {
				case "property":
					prop = strings.ToLower(strings.TrimSpace(val))
				case "name":
					name = strings.ToLower(strings.TrimSpace(val))
				case "content":
					content = strings.TrimSpace(val)
				}
				if !more {
					break
				}
			}
			if content == "" {
				continue
			}
			switch prop {
			case "og:title":
				if meta.Title == "" {
					meta.Title = content
				}
			case "og:description":
				if meta.Description == "" {
					meta.Description = content
				}
			case "og:image":
				if meta.Image == "" {
					meta.Image = content
				}
			case "og:site_name":
				if meta.SiteName == "" {
					meta.SiteName = content
				}
			}
			switch name {
			case "twitter:title":
				if meta.Title == "" {
					meta.Title = content
				}
			case "twitter:description", "description":
				if fallbackDesc == "" {
					fallbackDesc = content
				}
			case "twitter:image":
				if meta.Image == "" {
					meta.Image = content
				}
			}

		case html.EndTagToken:
			nameBytes, _ := z.TagName()
			if string(nameBytes) == "title" {
				inTitle = false
			}

		case html.TextToken:
			if inTitle && fallbackTitle == "" {
				fallbackTitle = string(z.Text())
			}
		}
	}
}
