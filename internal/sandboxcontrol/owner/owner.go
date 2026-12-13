// Package owner defines sandbox ownership metadata and access checks.
package owner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const (
	// Label is stamped on every Sandbox, SandboxClaim, and VolumeSnapshot created by sandbox-control.
	Label = "sandbox.nakatanakatana.app/owner"

	// HeaderUserLogin carries the authenticated Tailscale/OIDC identity.
	HeaderUserLogin = "Tailscale-User-Login"
)

// ErrForbidden marks an owner mismatch or missing identity. Callers map it to HTTP 403.
var ErrForbidden = errors.New("forbidden")

// IsForbidden reports whether err is an ownership denial.
func IsForbidden(err error) bool {
	return errors.Is(err, ErrForbidden)
}

// Check verifies that requester is the owner of a resource stamped with resourceOwner.
// Unowned resources and missing identities are denied.
func Check(resourceOwner, requester string) error {
	requested := LabelValue(requester)
	if requested == "" {
		return fmt.Errorf("%w: missing authenticated identity", ErrForbidden)
	}
	stored := LabelValue(resourceOwner)
	if stored == "" {
		return fmt.Errorf("%w: resource has no owner", ErrForbidden)
	}
	if stored != requested {
		return fmt.Errorf("%w: resource belongs to another user", ErrForbidden)
	}
	return nil
}

// FromRequest returns the trimmed Tailscale/OIDC identity from the request.
func FromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Header.Get(HeaderUserLogin))
}

// LabelValue converts an arbitrary identity into a valid Kubernetes label value.
// Identities that are not already valid are shortened and suffixed with a hash so
// distinct inputs cannot collide after sanitization.
func LabelValue(identity string) string {
	id := strings.ToLower(strings.TrimSpace(identity))
	if id == "" {
		return ""
	}
	base := sanitizeLabelValue(id)
	if base == id && len(base) <= 63 {
		return base
	}

	sum := sha256.Sum256([]byte(id))
	suffix := hex.EncodeToString(sum[:])[:8]
	maxBase := 63 - len(suffix) - 1
	if len(base) > maxBase {
		base = base[:maxBase]
	}
	base = strings.Trim(base, "-_.")
	if base == "" {
		base = "owner"
	}
	return base + "-" + suffix
}

func sanitizeLabelValue(in string) string {
	var b strings.Builder
	b.Grow(len(in))
	for i := 0; i < len(in); i++ {
		c := in[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteByte(c)
		case c == '-', c == '_', c == '.':
			b.WriteByte(c)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_.")
}
