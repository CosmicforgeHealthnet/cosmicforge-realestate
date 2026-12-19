package onboarding

import (
	"errors"
	"slices"
	"strings"
	"testing"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

func TestRegistrationNormalization(t *testing.T) {
	forms := BusinessForms()
	if !slices.Equal(forms, []string{"COMPANY", "SOLE_PROPRIETORSHIP", "PARTNERSHIP", "OTHER"}) {
		t.Fatalf("unexpected intake choices %v", forms)
	}
	original := Registration{Name: "  Studio West ", Country: " ng ", Registry: " cac ", Number: " rc-33/b ", Form: "COMPANY"}
	normalized, err := original.Normalize("BUSINESS", nil)
	want := Registration{Name: "Studio West", Country: "NG", Registry: "CAC", Number: "RC-33/B", Form: "COMPANY"}
	if err != nil || normalized != want {
		t.Fatalf("omitted form produced %+v, %v", normalized, err)
	}
	for _, form := range forms {
		got, err := original.Normalize("BUSINESS", &form)
		want.Form = form
		if err != nil || got != want {
			t.Fatalf("%s produced %+v, %v", form, got, err)
		}
	}
	forms[0] = "FAKE"
	if _, err := original.Normalize("BUSINESS", &forms[0]); err == nil {
		t.Fatal("mutating published choices changed intake rules")
	}
	individual := Registration{Name: strings.Repeat("\u00e9", 160), Country: "  "}
	got, err := individual.Normalize("INDIVIDUAL", nil)
	if err != nil || got.Country != "" || got.Name != individual.Name {
		t.Fatalf("valid individual rejected: %v", err)
	}
}

func TestRegistrationRejections(t *testing.T) {
	empty, company := "", "COMPANY"
	valid := Registration{Name: "Studio West", Country: "NG", Registry: "CAC", Number: "RC-33/B"}
	for _, tc := range []struct {
		name, legal  string
		registration Registration
		form         *string
	}{
		{"explicit empty form", "BUSINESS", valid, &empty},
		{"individual form", "INDIVIDUAL", Registration{Name: "Sam"}, &company},
		{"individual registry", "INDIVIDUAL", Registration{Name: "Sam", Registry: "CAC"}, nil},
		{"short name", "INDIVIDUAL", Registration{Name: " \u00e9 "}, nil},
		{"long name", "INDIVIDUAL", Registration{Name: strings.Repeat("a", 161)}, nil},
		{"bad country", "BUSINESS", Registration{Name: "West", Country: "NGA", Registry: "CAC", Number: "RC23"}, nil},
		{"bad registry", "BUSINESS", Registration{Name: "West", Country: "NG", Registry: "3AC", Number: "RC23"}, nil},
		{"bad number", "BUSINESS", Registration{Name: "West", Country: "NG", Registry: "CAC", Number: "RC 23"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.registration.Normalize(tc.legal, tc.form)
			var invalid *apperrors.Error
			if !errors.As(err, &invalid) || invalid.Status != 400 || invalid.Code != apperrors.CodeInvalidRequest {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestRegistryNumberBoundaries(t *testing.T) {
	for _, number := range []string{"", "Z", "-Z", "A B", "W.7", strings.Repeat("a", 65)} {
		if _, ok := NormalizeNumber(number); ok {
			t.Fatalf("accepted %q", number)
		}
	}
	for _, number := range []string{" 7b ", "rc-33/b", strings.Repeat("a", 64)} {
		value, ok := NormalizeNumber(number)
		if !ok || value != strings.ToUpper(strings.TrimSpace(number)) {
			t.Fatalf("input %q produced %q, %t", number, value, ok)
		}
	}
}
