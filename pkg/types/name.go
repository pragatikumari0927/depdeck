package types

import "strings"

// ValidPackageName reports whether name is a supported npm package identity.
func ValidPackageName(name string) bool {
	if len(name) == 0 || len(name) > 214 || strings.ToLower(name) != name || strings.TrimSpace(name) != name {
		return false
	}
	parts := strings.Split(name, "/")
	if strings.HasPrefix(name, "@") {
		if len(parts) != 2 || len(parts[0]) < 2 || parts[1] == "" {
			return false
		}
		parts[0] = strings.TrimPrefix(parts[0], "@")
	} else if len(parts) != 1 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return false
		}
		for _, r := range part {
			isLower := r >= 'a' && r <= 'z'
			isDigit := r >= '0' && r <= '9'
			if !isLower && !isDigit && !strings.ContainsRune("._~-", r) {
				return false
			}
		}
	}
	return true
}
