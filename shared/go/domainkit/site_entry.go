package domainkit

import (
	"strings"
	"unicode"
)

// ValidSiteEntry limits instructions to a short on-site route and the role
// to ask for in person. No phone numbers, links, passcodes or direct handles.
func ValidSiteEntry(authorize bool, code, directions, contact string) bool {
	if directions == "" && contact == "" {
		return true
	}
	if !authorize || code == "" || len(directions) < 3 || len(directions) > 220 || strings.TrimSpace(directions) != directions || strings.Contains(strings.ToLower(directions), strings.ToLower(code)) {
		return false
	}
	switch contact {
	case "FRONT_DESK", "SITE_OFFICE", "SECURITY_POST", "DUTY_MANAGER":
	default:
		return false
	}
	digits := 0
	letters := 0
	for _, ch := range directions {
		switch {
		case unicode.IsLetter(ch):
			letters++
		case ch >= '0' && ch <= '9':
			digits++
		case strings.ContainsRune(" ,-'", ch):
		default:
			return false
		}
	}
	return digits <= 3 && letters >= 3
}
