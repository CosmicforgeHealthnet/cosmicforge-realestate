package domainkit

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

type ServiceMeasure struct {
	Version int64
	Region  string
	Unit    string
	Milli   int64
}

var previewQuantity = regexp.MustCompile(`^[0-9]{1,7}(\.[0-9]{1,3})?$`)

// Quantities use decimal text with at most three fractional digits. Work
// entirely in integers, even for an area or volume expressed in cubic units.
func PreviewMeasure(v url.Values) (ServiceMeasure, error) {
	var in ServiceMeasure
	invalid := apperrors.InvalidRequest("Choose a current service version, region and positive quantity up to one million with up to three decimals.")
	for key, val := range v {
		switch key {
		case "service_version", "region", "unit", "quantity", "lat_e1", "lon_e1", "property_type":
		default:
			return in, invalid
		}
		if len(val) != 1 || strings.TrimSpace(val[0]) == "" {
			return in, invalid
		}
	}
	n, e := strconv.ParseInt(v.Get("service_version"), 10, 64)
	in.Version = n
	in.Region = strings.ToUpper(strings.TrimSpace(v.Get("region")))
	in.Unit = strings.TrimSpace(v.Get("unit"))
	if e != nil || n < 1 || in.Region == "" || len(in.Region) > 80 || len(in.Unit) > 80 {
		return in, invalid
	}
	raw := v.Get("quantity")
	if raw == "" {
		raw = "1"
	}
	if !previewQuantity.MatchString(raw) {
		return in, invalid
	}
	whole, fraction, _ := strings.Cut(raw, ".")
	in.Milli, e = strconv.ParseInt(whole+(fraction + "000")[:3], 10, 64)
	if e != nil || in.Milli < 1 || in.Milli > 1000000000 {
		return in, invalid
	}
	return in, nil
}

type ServicePreview struct {
	Service PublicService `json:"service"`
	Region  string        `json:"region"`
	Unit    string        `json:"unit"`
	Milli   int64         `json:"quantity_thousandths"`
	Basis   string        `json:"basis"`
	// Zero is omitted when an assessment or scope quote is still required.
	Estimate int64  `json:"estimate_minor,omitempty"`
	Rounded  bool   `json:"rounded_up,omitempty"`
	Binding  bool   `json:"binding"`
	Quote    bool   `json:"quote_required"`
	Approval string `json:"approval_required"`
}

func (in ServiceMeasure) EstimateFor(s PublicService) (ServicePreview, error) {
	out := ServicePreview{Service: s, Region: in.Region, Milli: in.Milli, Unit: "VISIT", Basis: "LABOUR_ESTIMATE", Quote: true, Approval: "ITEMIZED_QUOTE"}
	invalid := apperrors.InvalidRequest("Use the published billing unit and a supported quantity.")
	if in.Version != s.Version || s.Currency != "NGN" || in.Milli < 1 || in.Milli > 1000000000 {
		return out, invalid
	}
	switch s.Model {
	case "QUOTE_ONLY":
		if in.Milli != 1000 || in.Unit != "" || s.Rate != 0 {
			return out, invalid
		}
		out.Basis = "QUOTE_ONLY"
		return out, nil
	case "CALLOUT", "ASSESSMENT":
		if in.Milli != 1000 {
			return out, invalid
		}
		out.Basis = s.Model + "_FEE_ONLY"
	case "FIXED", "RECURRING":
		if s.Mode == "RECURRING" && in.Milli%1000 == 0 && in.Milli <= 52000 {
			out.Basis = "RECURRING_ESTIMATE"
			out.Quote = false
			out.Approval = "DATED_SCHEDULE"
		} else if s.Mode == "RECURRING" || in.Milli != 1000 {
			return out, invalid
		} else if s.Mode == "BOOKING" && s.Model == "FIXED" {
			out.Basis = "BOOKING_ESTIMATE"
			out.Quote = false
			out.Approval = "BOOKING_TERMS"
		}
	case "PER_UNIT", "PER_AREA":
		out.Unit = strings.TrimSpace(s.Unit)
		if out.Unit == "" || in.Unit == "" {
			return out, invalid
		}
		out.Basis = "MEASURED_ESTIMATE"
	case "HOURLY":
		out.Unit = "HOUR"
	case "DAILY":
		out.Unit = "DAY"
	case "PACKAGE":
		if in.Milli%1000 != 0 {
			return out, invalid
		}
		out.Unit = "PACKAGE"
		out.Basis = "PACKAGE_ESTIMATE"
	default:
		return out, invalid
	}
	if in.Unit != "" && !strings.EqualFold(in.Unit, out.Unit) {
		return out, invalid
	}
	if s.Rate <= 0 || s.Rate > 9007199254740991*1000/in.Milli {
		return out, invalid
	}
	if (s.Assessment || s.Mode == "ASSESSMENT") && s.Model != "ASSESSMENT" && s.Model != "CALLOUT" {
		out.Basis = "ASSESSMENT_REQUIRED"
		out.Quote = true
		out.Approval = "ITEMIZED_QUOTE"
		return out, nil
	}
	product := s.Rate * in.Milli
	out.Estimate = (product + 999) / 1000
	out.Rounded = product%1000 != 0
	return out, nil
}
