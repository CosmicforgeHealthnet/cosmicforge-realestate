package domainkit

import (
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"regexp"
	"strings"
)

// CategoryRate replaces the component rate, including its rounding and cap.
// The policy still owns bearer, basis, approval and contract reference.
type CategoryRate struct {
	Key  string     `json:"category_key"`
	Rate money.Rate `json:"rate"`
}

var commerceCategoryKey = regexp.MustCompile(`^(vendor|artisan)/[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*$`)

func CategoryRateScope(key, contract, product, component string) bool {
	if key == "MIXED_GOODS_SERVICES" && product == "PACKAGE" && (contract == "SUPPLY_AND_INSTALL" || contract == "SUPPLY_AND_MAINTAIN") {
		return component == "GOODS" || component == "LABOUR"
	}
	return product == "GOODS" && component == "GOODS" && (key == "VENDOR_GOODS" && contract == "READY_STOCK" || key == "VENDOR_WHOLESALE" && contract == "WHOLESALE")
}

func ValidCategoryKey(kind, key string) bool {
	return len(key) <= 200 && commerceCategoryKey.MatchString(key) && (kind == "GOODS" && strings.HasPrefix(key, "vendor/") || kind == "LABOUR" && strings.HasPrefix(key, "artisan/"))
}

func ValidCategoryRates(key, contract, product, kind string, rates []CategoryRate) bool {
	if len(rates) == 0 {
		return true
	}
	if len(rates) > 100 || !CategoryRateScope(key, contract, product, kind) {
		return false
	}
	seen := make(map[string]bool, len(rates))
	for _, r := range rates {
		if _, e := r.Rate.Apply(0); e != nil || !ValidCategoryKey(kind, r.Key) || seen[r.Key] {
			return false
		}
		seen[r.Key] = true
	}
	return true
}

// Refuse a missing or cross-role category on a differentiated policy.
// Unscoped legacy quotes continue to resolve only undifferentiated rates.
func CategoryRateFor(kind, category string, base money.Rate, rates []CategoryRate) (money.Rate, error) {
	if len(rates) == 0 {
		return base, nil
	}
	if !ValidCategoryKey(kind, category) {
		return money.Rate{}, errors.New("verified category required")
	}
	for _, r := range rates {
		if r.Key == category {
			return r.Rate, nil
		}
	}
	return base, nil
}
