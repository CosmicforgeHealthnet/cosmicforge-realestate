package domainkit

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// CustomerPreference is an explicit opt-in to show the seller a private
// aftercare preference for this order. A previous order may be named only
// to reuse a still-active alias at the same seller.
type CustomerPreference struct {
	Order    ids.ID     `json:"order_id"`
	Version  int64      `json:"version"`
	Decision string     `json:"decision"`
	Channel  string     `json:"channel,omitempty"`
	Expires  *time.Time `json:"expires_at,omitempty"`
	Previous *ids.ID    `json:"link_order_id,omitempty"`
}

func (p CustomerPreference) Valid(now time.Time) bool {
	if p.Order.ValidateV7() != nil || p.Version < 0 || p.Version > 9000000000000000 {
		return false
	}
	switch p.Decision {
	case "GRANT":
		return (p.Channel == "NONE" || p.Channel == "IN_APP") && p.Expires != nil && p.Expires.After(now) && !p.Expires.After(now.AddDate(1, 0, 0)) &&
			(p.Previous == nil || p.Previous.ValidateV7() == nil && *p.Previous != p.Order)
	case "REVOKE":
		return p.Version > 0 && p.Channel == "" && p.Expires == nil && p.Previous == nil
	}
	return false
}

type BuyerPreferenceCommand struct {
	CommerceHoldRequest
	CustomerPreference
}

type CustomerPreferenceStatus struct {
	Order   ids.ID     `json:"order_id"`
	Version int64      `json:"version"`
	State   string     `json:"state"`
	Channel string     `json:"channel,omitempty"`
	Expires *time.Time `json:"expires_at,omitempty"`
}

func (s CustomerPreferenceStatus) Matches(p CustomerPreference) bool {
	if s.Order != p.Order || s.Version != p.Version+1 {
		return false
	}
	if p.Decision == "REVOKE" {
		return s.State == "REVOKED" && s.Channel == "" && s.Expires == nil
	}
	return p.Decision == "GRANT" && s.State == "ACTIVE" && p.Channel == s.Channel && s.Expires != nil && p.Expires != nil && s.Expires.Equal(p.Expires.UTC().Truncate(time.Microsecond))
}
func (s CustomerPreferenceStatus) Valid(now time.Time) bool {
	if s.Order.ValidateV7() != nil || s.Version < 0 {
		return false
	}
	switch s.State {
	case "ACTIVE":
		return s.Version > 0 && s.Expires != nil && s.Expires.After(now) && (s.Channel == "NONE" || s.Channel == "IN_APP")
	case "REVOKED", "EXPIRED":
		return s.Version > 0 && s.Expires == nil && s.Channel == ""
	case "UNSET":
		return s.Version == 0 && s.Expires == nil && s.Channel == ""
	}
	return false
}
