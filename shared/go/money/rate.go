package money

import "errors"

// Rate applies basis points to nonnegative minor units, with an optional cap.
// The caller supplies the approved rounding rule and the calculation base.
type Rate struct {
	BPS      int    `json:"bps"`
	CapMinor int64  `json:"cap_minor,omitempty"`
	Rounding string `json:"rounding"`
}

func (r Rate) Apply(base int64) (int64, error) {
	if base < 0 || r.BPS < 0 || r.BPS > 10000 || r.CapMinor < 0 {
		return 0, errors.New("invalid rate, cap or base")
	}
	// Split before multiplying so the intermediate cannot overflow int64.
	bps := int64(r.BPS)
	amount := base / 10000 * bps
	remainder := base % 10000 * bps
	switch r.Rounding {
	case "DOWN":
	case "HALF_UP":
		remainder += 5000
	case "UP":
		remainder += 9999
	default:
		return 0, errors.New("unsupported rounding")
	}
	amount += remainder / 10000
	if r.CapMinor > 0 && amount > r.CapMinor {
		amount = r.CapMinor
	}
	return amount, nil
}
