package authz

import (
	"strings"

	"pams/internal/apperr"
)

// CheckGrant enforces the escalation guard: a caller may only put permissions
// they themselves hold into a role, or assign a role whose permissions they
// hold. This stops, say, a user with roles:manage from minting an Admin.
func CheckGrant(actor *Principal, perms []Permission) error {
	if actor == nil {
		return errUnauthenticated
	}
	missing := actor.Perms.Missing(perms)
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, len(missing))
	for i, p := range missing {
		names[i] = string(p)
	}
	return apperr.Forbidden("you cannot grant permissions you do not hold: " + strings.Join(names, ", "))
}

// ParsePermissions validates permission keys from a request.
func ParsePermissions(keys []string) ([]Permission, error) {
	out := make([]Permission, 0, len(keys))
	seen := map[string]bool{}
	for _, k := range keys {
		if !IsValid(k) {
			return nil, apperr.Invalid(map[string]string{"permissions": "unknown permission: " + k})
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, Permission(k))
		}
	}
	return out, nil
}
