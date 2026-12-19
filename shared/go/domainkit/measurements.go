package domainkit

import (
	"math/big"
	"strings"
)

// Factors are integers in each dimension's smallest supported base unit.
// Months are calendar periods. They cannot be treated as a fixed day count.
type measure struct {
	dimension string
	factor    int64
	scale     int
}

var measures = map[string]measure{
	"PIECE": {"count", 1, 0}, "PAIR": {"count", 2, 0},
	"BAG": {"bag", 1, 0}, "ROLL": {"roll", 1, 0}, "SHEET": {"sheet", 1, 0}, "SET": {"set", 1, 0},
	"PACK": {"pack", 1, 0}, "CARTON": {"carton", 1, 0}, "PALLET": {"pallet", 1, 0},
	"KG": {"mass", 1, 6}, "TONNE": {"mass", 1000, 6},
	"M": {"length", 1, 6}, "M2": {"area", 1, 6},
	"ML": {"volume", 1, 6}, "L": {"volume", 1000, 6}, "M3": {"volume", 1000000, 6},
	"HOUR": {"time", 1, 0}, "DAY": {"time", 24, 0}, "WEEK": {"time", 168, 0}, "MONTH": {"month", 1, 0},
}

// UnitDefinition exposes the exact factor and precision used by ConvertStock.
// Pack sizes are product-specific and cannot be inferred from this registry.
type UnitDefinition struct {
	Code       string `json:"code"`
	Dimension  string `json:"dimension"`
	Scale      int    `json:"decimal_places"`
	BaseFactor int64  `json:"base_factor"`
}

func StockUnit(code string) (UnitDefinition, bool) {
	spec, ok := measures[code]
	if !ok {
		return UnitDefinition{}, false
	}
	return UnitDefinition{Code: code, Dimension: spec.dimension, Scale: spec.scale, BaseFactor: spec.factor}, true
}

type UnitConversion struct {
	From        string `json:"from_unit"`
	To          string `json:"to_unit"`
	Quantity    string `json:"from_quantity"`
	Result      string `json:"to_quantity"`
	Numerator   string `json:"numerator"`
	Denominator string `json:"denominator"`
	Pack        string `json:"pack_quantity,omitempty"`
}

// ConvertStock never rounds a requested physical quantity. An explicit pack
// count applies only to pieces in the published sale unit, never to mass or
// volume. The caller must take pack from the versioned product.
func ConvertStock(qty, from, to, pack string) (UnitConversion, bool) {
	a, ok := measures[from]
	b, known := measures[to]
	if !ok || !known || !ValidStockQuantity(qty, from) {
		return UnitConversion{}, false
	}
	rate := big.NewRat(a.factor, b.factor)
	if a.dimension != b.dimension {
		if from != "PIECE" || (to != "PACK" && to != "CARTON" && to != "PALLET") || !ValidStockQuantity(pack, "PIECE") {
			return UnitConversion{}, false
		}
		count, _ := new(big.Rat).SetString(pack)
		rate.Inv(count)
	}
	amount, _ := new(big.Rat).SetString(qty)
	amount.Mul(amount, rate)
	result := amount.FloatString(b.scale)
	if b.scale != 0 {
		result = strings.TrimRight(strings.TrimRight(result, "0"), ".")
	}
	restored, ok := new(big.Rat).SetString(result)
	if !ok || restored.Cmp(amount) != 0 || !ValidStockQuantity(result, to) {
		return UnitConversion{}, false
	}
	return UnitConversion{From: from, To: to, Quantity: qty, Result: result, Numerator: rate.Num().String(), Denominator: rate.Denom().String(), Pack: pack}, true
}
