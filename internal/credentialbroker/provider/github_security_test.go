package provider

import (
	"errors"
	"net/http"
	"testing"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

func TestCheckGitHubReadOnlyRejectsBypassAttempts(t *testing.T) {
	roGrant := &store.Grant{
		Provider: GitHubName,
		Profile:  "github-ro",
	}

	cases := []struct {
		name    string
		method  string
		path    string
		allowed bool
	}{
		{name: "valid git-upload-pack POST", method: http.MethodPost, path: "/github/org/repo.git/git-upload-pack", allowed: true},
		{name: "valid info/refs upload-pack GET", method: http.MethodGet, path: "/github/org/repo.git/info/refs?service=git-upload-pack", allowed: true},
		{name: "valid github-api GET", method: http.MethodGet, path: "/github-api/repos/org/repo", allowed: true},
		{name: "percent-encoded git-receive-pack POST", method: http.MethodPost, path: "/github/org/repo.git/git-%72eceive-pack", allowed: false},
		{name: "query string git-upload-pack bypass on git-receive-pack", method: http.MethodPost, path: "/github/org/repo.git/git-%72eceive-pack?x=git-upload-pack", allowed: false},
		{name: "percent-encoded service=git-receive-pack GET", method: http.MethodGet, path: "/github/org/repo.git/info/refs?service=git-%72eceive-pack", allowed: false},
		{name: "POST to non-upload-pack under /github/ with query", method: http.MethodPost, path: "/github/org/repo/issues?git-upload-pack", allowed: false},
		{name: "POST to /github-api/", method: http.MethodPost, path: "/github-api/repos/org/repo/issues", allowed: false},
		{name: "malformed percent encoding", method: http.MethodPost, path: "/github/org/repo.git/%zz/git-upload-pack", allowed: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkGitHubReadOnly(roGrant, Request{Method: tc.method, Path: tc.path})
			if tc.allowed && err != nil {
				t.Fatalf("expected allowed, got error: %v", err)
			}
			if !tc.allowed && !errors.Is(err, ErrDenied) {
				t.Fatalf("expected ErrDenied, got: %v", err)
			}
		})
	}
}
