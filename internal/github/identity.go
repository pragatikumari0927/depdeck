// Package github looks up public repository stars for opted-in npm Cards.
package github

import (
	"regexp"
	"strings"
)

var identity = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,37}[a-zA-Z0-9])?/[a-zA-Z0-9._-]{1,100}$`)

// Identity validates a bare owner/name pair, including API and cache data.
func Identity(s string) string {
	if !identity.MatchString(s) || strings.HasSuffix(s, "/.") || strings.HasSuffix(s, "/..") {
		return ""
	}
	return strings.ToLower(s)
}

// Declaration accepts only the three literal forms allowed by ADR-0032.
// Never parse a network destination out of a package declaration.
func Declaration(raw string) string {
	if len(raw) > 512 {
		return ""
	}
	for _, prefix := range []string{"https://github.com/", "git+https://github.com/", "github:"} {
		if path, ok := strings.CutPrefix(raw, prefix); ok {
			return Identity(strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git"))
		}
	}
	return ""
}
