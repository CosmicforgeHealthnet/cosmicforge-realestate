// Package vendor implements pricing rules shared by checkout, procurement and POS.
package vendor

import (
	"math/big"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// Each tier covers the interval after the preceding threshold through its
// inclusive upper bound. Only the last tier may be unbounded.
type VolumeTier struct {
	Through string `json:"through_qty,omitempty"`
	Price   int64  `json:"unit_price_minor"`
}

// VolumeSchedule contains the terms selected for one SKU and audience.
// The caller remains responsible for authorization and current availability.
type VolumeSchedule struct {
	Mode         string
	Unit         string
	Tiers        []VolumeTier
	Minimum      string
	Wholesale    bool
	Starts, Ends *time.Time
}

// Validate checks the selling period, minimum and ordered tier limits.
func (b VolumeSchedule) Validate() error {
	if (b.Mode != "ALL_UNITS" && b.Mode != "MARGINAL") || len(b.Tiers) == 0 || len(b.Tiers) > 100 {
		return apperrors.InvalidRequest("Choose ALL_UNITS or MARGINAL with one to 100 tiers.")
	}
	if b.Wholesale && b.Minimum == "" || b.Minimum != "" && !domainkit.ValidStockQuantity(b.Minimum, b.Unit) {
		return apperrors.InvalidRequest("Specify a minimum quantity in the SKU unit.")
	}
	if b.Starts != nil && b.Ends != nil && !b.Ends.After(*b.Starts) {
		return apperrors.InvalidRequest("The selling period must end after it starts.")
	}
	last := new(big.Rat)
	for i, tier := range b.Tiers {
		if tier.Price <= 0 {
			return apperrors.InvalidRequest("Tier prices must be positive minor-unit amounts.")
		}
		if i == len(b.Tiers)-1 && tier.Through == "" {
			continue
		}
		if !domainkit.ValidStockQuantity(tier.Through, b.Unit) {
			return apperrors.InvalidRequest("Use positive tier thresholds in the SKU unit.")
		}
		limit, _ := new(big.Rat).SetString(tier.Through)
		if limit.Cmp(last) <= 0 {
			return apperrors.InvalidRequest("Tier thresholds must increase strictly.")
		}
		if i == len(b.Tiers)-1 && b.Minimum != "" {
			minimum, _ := new(big.Rat).SetString(b.Minimum)
			if limit.Cmp(minimum) < 0 {
				return apperrors.InvalidRequest("The final quantity must include the minimum order.")
			}
		}
		last = limit
	}
	return nil
}

// Subtotal applies the validated schedule in the original SKU unit.
func (b VolumeSchedule) Subtotal(quantity string) (int64, error) {
	if err := b.Validate(); err != nil {
		return 0, err
	}
	if !domainkit.ValidStockQuantity(quantity, b.Unit) {
		return 0, apperrors.InvalidRequest("Enter a positive quantity in the SKU unit.")
	}
	qty, _ := new(big.Rat).SetString(quantity)
	if b.Minimum != "" {
		minQty, _ := new(big.Rat).SetString(b.Minimum)
		if qty.Cmp(minQty) < 0 {
			return 0, apperrors.Unprocessable("MINIMUM_ORDER", "The requested quantity is below the minimum order.")
		}
	}
	previous, total := new(big.Rat), new(big.Rat)
	for _, tier := range b.Tiers {
		end := qty
		if tier.Through != "" {
			limit, _ := new(big.Rat).SetString(tier.Through)
			if limit.Cmp(qty) < 0 {
				end = limit
			}
		}
		if b.Mode == "MARGINAL" {
			units := new(big.Rat).Sub(end, previous)
			total.Add(total, units.Mul(units, big.NewRat(tier.Price, 1)))
		}
		if end.Cmp(qty) == 0 {
			if b.Mode == "ALL_UNITS" {
				total.Mul(qty, big.NewRat(tier.Price, 1))
			}
			// Sum exact tier amounts before rounding half up once per line.
			total.Add(total, big.NewRat(1, 2))
			minor := new(big.Int).Quo(total.Num(), total.Denom())
			if !minor.IsInt64() || minor.Sign() <= 0 {
				return 0, apperrors.InvalidRequest("The subtotal is outside the supported monetary range.")
			}
			return minor.Int64(), nil
		}
		previous = end
	}
	return 0, apperrors.Unprocessable("VOLUME_LIMIT", "The requested quantity exceeds the maximum tier.")
}
