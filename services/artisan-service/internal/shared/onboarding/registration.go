// Package onboarding validates legal details shared by vendor and artisan intake.
package onboarding

import (
	"regexp"
	"slices"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

var (
	registryCountryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	registryCodePattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)
	registryNumberPattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/-]{1,63}$`)
)

// BusinessForms returns the supported choices in registration display order.
func BusinessForms() []string {
	return []string{"COMPANY", "SOLE_PROPRIETORSHIP", "PARTNERSHIP", "OTHER"}
}

// NormalizeNumber applies the same registry rules to initial and corrected filings.
func NormalizeNumber(number string) (string, bool) {
	number = strings.ToUpper(strings.TrimSpace(number))
	return number, registryNumberPattern.MatchString(number)
}

type Registration struct {
	Name, Country, Registry, Number, Form string
}

// Normalize keeps the existing form when an older client omits the field.
// An explicit selection must be one of the supported business forms.
func (r Registration) Normalize(legalType string, requestedForm *string) (Registration, error) {
	if requestedForm != nil {
		if legalType != "BUSINESS" || !slices.Contains(BusinessForms(), *requestedForm) {
			return Registration{}, apperrors.InvalidRequest("Choose a supported business form on a Business workspace.")
		}
		r.Form = *requestedForm
	}
	r.Name = strings.TrimSpace(r.Name)
	r.Country = strings.ToUpper(strings.TrimSpace(r.Country))
	r.Registry = strings.ToUpper(strings.TrimSpace(r.Registry))
	number, valid := NormalizeNumber(r.Number)
	r.Number = number
	if length := len([]rune(r.Name)); length < 2 || length > 160 {
		return Registration{}, apperrors.InvalidRequest("A legal name between 2 and 160 characters is required.")
	}
	if legalType == "BUSINESS" {
		if !registryCountryPattern.MatchString(r.Country) || !registryCodePattern.MatchString(r.Registry) || !valid {
			return Registration{}, apperrors.InvalidRequest("Enter a registration country, registry and registration number.")
		}
	} else if r.Country != "" || r.Registry != "" || r.Number != "" {
		return Registration{}, apperrors.InvalidRequest("Business registry details are only valid for a Business workspace.")
	}
	return r, nil
}
