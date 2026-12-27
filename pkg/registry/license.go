package registry

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/pragatikumari0927/depdeck/internal/jsonfields"
)

// legacyLicense reads old npm licenses arrays one item at a time. Keep only
// distinct, nonblank type strings in declaration order, never their URLs.
func legacyLicense(raw json.RawMessage) string {
	if len(raw) == 0 || raw[0] != '[' {
		return ""
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return ""
	}
	seen := make(map[string]bool)
	var types []string
	var item json.RawMessage
	for dec.More() {
		if err := dec.Decode(&item); err != nil {
			return ""
		}
		var value json.RawMessage
		if err := jsonfields.Object(bytes.NewReader(item), map[string]any{"type": &value}); err != nil {
			continue
		}
		name := strings.TrimSpace(licenseString(value))
		if name != "" && !seen[name] {
			seen[name] = true
			types = append(types, name)
		}
	}
	return strings.Join(types, " OR ")
}

// An older projection dropped licenses arrays. Reuse it until expiry, then
// request a complete document only if a version could be missing a license.
func (p *packument) needsLicenseRefresh() bool {
	if p.LicensesChecked {
		return false
	}
	for _, v := range p.Versions {
		if v != nil && licenseString(v.License) == "" {
			return true
		}
	}
	return false
}
