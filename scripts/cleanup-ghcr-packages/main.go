package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIBaseURL  = "https://api.github.com"
	defaultRegistryURL = "https://ghcr.io"
	manifestAccept     = "application/vnd.oci.image.index.v1+json, " +
		"application/vnd.docker.distribution.manifest.list.v2+json, " +
		"application/vnd.oci.image.manifest.v1+json, " +
		"application/vnd.docker.distribution.manifest.v2+json"
)

type packageVersion struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	UpdatedAt time.Time       `json:"updated_at"`
	Metadata  packageMetadata `json:"metadata"`
}

type packageMetadata struct {
	Container containerMetadata `json:"container"`
}

type containerMetadata struct {
	Tags []string `json:"tags"`
}

type manifestIndex struct {
	Manifests []manifestDescriptor `json:"manifests"`
}

type manifestDescriptor struct {
	Digest string `json:"digest"`
}

type cleaner struct {
	httpClient  *http.Client
	apiBaseURL  string
	registryURL string
	owner       string
	accountType string
	token       string
	now         func() time.Time
	out         io.Writer
}

func (c *cleaner) logf(format string, args ...any) {
	w := c.out
	if w == nil {
		w = os.Stdout
	}
	_, _ = fmt.Fprintf(w, format+"\n", args...)
}

func (c *cleaner) versionsBasePath(pkg string) (string, error) {
	escapedOwner := url.PathEscape(c.owner)
	escapedPkg := url.PathEscape(pkg)
	switch c.accountType {
	case "user":
		return fmt.Sprintf("/users/%s/packages/container/%s/versions", escapedOwner, escapedPkg), nil
	case "org":
		return fmt.Sprintf("/orgs/%s/packages/container/%s/versions", escapedOwner, escapedPkg), nil
	default:
		return "", fmt.Errorf("unsupported account-type %q (want user or org)", c.accountType)
	}
}

func (c *cleaner) listVersions(ctx context.Context, pkg string) ([]packageVersion, error) {
	basePath, err := c.versionsBasePath(pkg)
	if err != nil {
		return nil, err
	}
	nextURL := strings.TrimRight(c.apiBaseURL, "/") + basePath + "?per_page=100"

	var all []packageVersion
	for nextURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, fmt.Errorf("create list versions request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("list versions for %s: %w", pkg, err)
		}

		var page []packageVersion
		decodeErr := func() error {
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				return fmt.Errorf("list versions for %s: HTTP %d: %s", pkg, resp.StatusCode, strings.TrimSpace(string(body)))
			}
			if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
				return fmt.Errorf("decode versions for %s: %w", pkg, err)
			}
			return nil
		}()
		if decodeErr != nil {
			return nil, decodeErr
		}

		all = append(all, page...)
		nextURL = parseNextLink(resp.Header.Get("Link"))
	}
	return all, nil
}

func parseNextLink(header string) string {
	for part := range strings.SplitSeq(header, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		start := strings.IndexByte(part, '<')
		end := strings.IndexByte(part, '>')
		if start >= 0 && end > start+1 {
			return part[start+1 : end]
		}
	}
	return ""
}

func (c *cleaner) fetchRegistryToken(ctx context.Context, pkg string) (string, error) {
	scope := fmt.Sprintf("repository:%s/%s:pull", strings.ToLower(c.owner), pkg)
	tokenURL := fmt.Sprintf("%s/token?service=ghcr.io&scope=%s", strings.TrimRight(c.registryURL, "/"), url.QueryEscape(scope))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenURL, nil)
	if err != nil {
		return "", fmt.Errorf("create registry token request: %w", err)
	}
	req.SetBasicAuth(c.owner, c.token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch registry token for %s: %w", pkg, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("fetch registry token for %s: HTTP %d: %s", pkg, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tokenResp struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", fmt.Errorf("decode registry token for %s: %w", pkg, err)
	}
	if tokenResp.Token == "" {
		return "", fmt.Errorf("empty registry token for %s", pkg)
	}
	return tokenResp.Token, nil
}

func (c *cleaner) collectReferencedDigests(ctx context.Context, pkg string, taggedDigests []string) (map[string]struct{}, error) {
	protected := make(map[string]struct{})
	if len(taggedDigests) == 0 {
		return protected, nil
	}

	regToken, err := c.fetchRegistryToken(ctx, pkg)
	if err != nil {
		return nil, err
	}

	visited := make(map[string]struct{})
	queue := append([]string(nil), taggedDigests...)
	for len(queue) > 0 {
		digest := queue[0]
		queue = queue[1:]
		if _, seen := visited[digest]; seen {
			continue
		}
		visited[digest] = struct{}{}

		children, err := c.fetchChildManifestDigests(ctx, pkg, digest, regToken)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if child == "" {
				continue
			}
			protected[child] = struct{}{}
			if _, seen := visited[child]; !seen {
				queue = append(queue, child)
			}
		}
	}
	return protected, nil
}

func (c *cleaner) fetchChildManifestDigests(ctx context.Context, pkg, digest, regToken string) ([]string, error) {
	manifestURL := fmt.Sprintf("%s/v2/%s/%s/manifests/%s",
		strings.TrimRight(c.registryURL, "/"),
		url.PathEscape(strings.ToLower(c.owner)),
		url.PathEscape(pkg),
		url.PathEscape(digest),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create manifest request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+regToken)
	req.Header.Set("Accept", manifestAccept)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch manifest %s@%s: %w", pkg, digest, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("fetch manifest %s@%s: HTTP %d: %s", pkg, digest, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var idx manifestIndex
	if err := json.NewDecoder(resp.Body).Decode(&idx); err != nil {
		return nil, fmt.Errorf("decode manifest %s@%s: %w", pkg, digest, err)
	}

	children := make([]string, 0, len(idx.Manifests))
	for _, desc := range idx.Manifests {
		if desc.Digest != "" {
			children = append(children, desc.Digest)
		}
	}
	return children, nil
}

func (c *cleaner) deleteVersion(ctx context.Context, pkg string, id int64) error {
	basePath, err := c.versionsBasePath(pkg)
	if err != nil {
		return err
	}
	deleteURL := strings.TrimRight(c.apiBaseURL, "/") + basePath + "/" + strconv.FormatInt(id, 10)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, deleteURL, nil)
	if err != nil {
		return fmt.Errorf("create delete version request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("delete version %d of %s: %w", id, pkg, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("delete version %d of %s: HTTP %d: %s", id, pkg, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func selectVersionsToDelete(versions []packageVersion, protected map[string]struct{}, cutoff time.Time) []packageVersion {
	var targets []packageVersion
	for _, v := range versions {
		if len(v.Metadata.Container.Tags) > 0 {
			continue
		}
		if v.UpdatedAt.IsZero() || !v.UpdatedAt.Before(cutoff) {
			continue
		}
		if _, ok := protected[v.Name]; ok {
			continue
		}
		targets = append(targets, v)
	}
	return targets
}

func (c *cleaner) cleanupPackage(ctx context.Context, pkg string, cutOff time.Duration, dryRun bool) (int, error) {
	versions, err := c.listVersions(ctx, pkg)
	if err != nil {
		return 0, err
	}

	var taggedDigests []string
	for _, v := range versions {
		if len(v.Metadata.Container.Tags) > 0 && v.Name != "" {
			taggedDigests = append(taggedDigests, v.Name)
		}
	}

	protected, err := c.collectReferencedDigests(ctx, pkg, taggedDigests)
	if err != nil {
		return 0, fmt.Errorf("protect referenced manifests for %s: %w", pkg, err)
	}

	cutoff := c.now().Add(-cutOff)
	targets := selectVersionsToDelete(versions, protected, cutoff)
	for _, v := range targets {
		if dryRun {
			c.logf("[dry-run] would delete %s id=%d digest=%s updated_at=%s", pkg, v.ID, v.Name, v.UpdatedAt.Format(time.RFC3339))
			continue
		}
		if err := c.deleteVersion(ctx, pkg, v.ID); err != nil {
			return 0, err
		}
		c.logf("deleted %s id=%d digest=%s updated_at=%s", pkg, v.ID, v.Name, v.UpdatedAt.Format(time.RFC3339))
	}

	c.logf("package %s: total=%d protected_children=%d targets=%d dry_run=%t", pkg, len(versions), len(protected), len(targets), dryRun)
	return len(targets), nil
}

func parsePackageList(raw string) []string {
	var pkgs []string
	for part := range strings.FieldsFuncSeq(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\t'
	}) {
		if part != "" {
			pkgs = append(pkgs, part)
		}
	}
	return pkgs
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("cleanup-ghcr-packages", flag.ContinueOnError)
	owner := fs.String("owner", "", "GitHub user or organization owning the packages")
	accountType := fs.String("account-type", "user", "GitHub account type: user or org")
	packagesRaw := fs.String("packages", "", "Comma- or space-separated list of container package names")
	cutOffDays := fs.Int("cut-off-days", 7, "Delete untagged versions older than this many days")
	dryRun := fs.Bool("dry-run", false, "Log versions that would be deleted without deleting them")
	if err := fs.Parse(args); err != nil {
		return err
	}

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		return errors.New("GITHUB_TOKEN environment variable is required")
	}
	if *owner == "" {
		return errors.New("--owner is required")
	}
	pkgs := parsePackageList(*packagesRaw)
	if len(pkgs) == 0 {
		return errors.New("--packages is required")
	}
	if *cutOffDays < 0 {
		return errors.New("--cut-off-days must be >= 0")
	}

	c := &cleaner{
		httpClient:  &http.Client{Timeout: 30 * time.Second},
		apiBaseURL:  defaultAPIBaseURL,
		registryURL: defaultRegistryURL,
		owner:       *owner,
		accountType: *accountType,
		token:       token,
		now:         time.Now,
		out:         os.Stdout,
	}

	var errs []error
	cutOff := time.Duration(*cutOffDays) * 24 * time.Hour
	for _, pkg := range pkgs {
		if _, err := c.cleanupPackage(ctx, pkg, cutOff, *dryRun); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", pkg, err))
		}
	}
	return errors.Join(errs...)
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
