package businesshttp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ListingPlace says where a stay is and what it offers, in the words that
// customers search by. Staff state it; nothing here is a verification.
type ListingPlace struct {
	PropertyType  string   `json:"property_type"`
	RoomType      string   `json:"room_type,omitempty"`
	City          string   `json:"city"`
	StateRegion   string   `json:"state_region"`
	CountryCode   string   `json:"country_code"`
	AreaLabel     string   `json:"area_label,omitempty"`
	Latitude      *float64 `json:"latitude,omitempty"`
	Longitude     *float64 `json:"longitude,omitempty"`
	Bedrooms      *int     `json:"bedrooms,omitempty"`
	Bathrooms     *int     `json:"bathrooms,omitempty"`
	ParkingSpaces *int     `json:"parking_spaces,omitempty"`
	PetsAllowed   *bool    `json:"pets_allowed,omitempty"`
	InstantBook   *bool    `json:"instant_book,omitempty"`
	MealPlan      string   `json:"meal_plan,omitempty"`
	Cancellation  string   `json:"cancellation,omitempty"`
	Accessibility []string `json:"accessibility,omitempty"`
}

var (
	stayTypes     = []string{"HOTEL", "RESORT", "GUEST_HOUSE", "LODGE", "CHALET", "SHORT_LET_APARTMENT", "SERVICED_APARTMENT", "VACATION_HOME", "VILLA"}
	mealPlans     = []string{"", "ROOM_ONLY", "BREAKFAST", "HALF_BOARD", "FULL_BOARD", "ALL_INCLUSIVE"}
	cancellations = []string{"", "FREE", "PARTIAL", "NON_REFUNDABLE"}
)

func (p ListingPlace) validate() error {
	count := func(n *int, most int) bool { return n == nil || *n >= 0 && *n <= most }
	if !slices.Contains(stayTypes, p.PropertyType) || !slices.Contains(mealPlans, p.MealPlan) || !slices.Contains(cancellations, p.Cancellation) ||
		!opsText(p.City, 2, 120) || !opsText(p.StateRegion, 2, 120) || len(p.CountryCode) != 2 || strings.ToUpper(p.CountryCode) != p.CountryCode || len(p.AreaLabel) > 160 || len(p.RoomType) > 80 ||
		(p.Latitude == nil) != (p.Longitude == nil) || p.Latitude != nil && (*p.Latitude < -90 || *p.Latitude > 90 || *p.Longitude < -180 || *p.Longitude > 180) ||
		!count(p.Bedrooms, 100) || !count(p.Bathrooms, 100) || !count(p.ParkingSpaces, 1000) || len(p.Accessibility) > 20 {
		return apperrors.InvalidRequest("A place needs its type, city, state, two-letter country and values within their limits.")
	}
	for _, v := range p.Accessibility {
		if !opsText(v, 2, 80) {
			return apperrors.InvalidRequest("Name each accessibility feature.")
		}
	}
	return nil
}

// marketplacePresentation adds what Marketplace shows beside the content: who
// offers the stay, how long the authority was checked for, and the photos.
func (h *Handler) marketplacePresentation(ctx context.Context, q database.Querier, c CommercialChannelConnection, listing ids.ID, body map[string]any) error {
	var by struct {
		Name     string     `json:"organisation_name"`
		Property string     `json:"property_name"`
		Timezone string     `json:"timezone"`
		Verified bool       `json:"authority_verified"`
		Since    *time.Time `json:"authority_verified_at"`
		Until    *time.Time `json:"authority_expires_at"`
	}
	if err := q.QueryRow(ctx, `SELECT o.name,n.name,n.timezone,coalesce(v.provider_status='VERIFIED' AND v.node_version=n.version AND (v.expires_at IS NULL OR v.expires_at>$3),false),v.provider_updated_at,v.expires_at
 FROM inventory_nodes n JOIN organisations o ON o.id=n.organisation_id LEFT JOIN LATERAL (SELECT * FROM inventory_verification_links l WHERE l.organisation_id=n.organisation_id AND l.node_id=n.id ORDER BY l.id DESC LIMIT 1) v ON true WHERE n.organisation_id=$1 AND n.id=$2`,
		c.OrganisationID, c.PropertyID, h.Auth.Service.Now()).Scan(&by.Name, &by.Property, &by.Timezone, &by.Verified, &by.Since, &by.Until); err != nil {
		return err
	}
	if !by.Verified {
		by.Since, by.Until = nil, nil
	}
	raw, err := json.Marshal(body["content"])
	if err != nil {
		return err
	}
	var content CommercialContent
	if err = json.Unmarshal(raw, &content); err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT l.media_id FROM unnest($2::uuid[]) WITH ORDINALITY u(id,n) JOIN inventory_media_links l ON l.organisation_id=$1 AND l.id=u.id ORDER BY u.n`, c.OrganisationID, content.MediaLinkIDs)
	if err != nil {
		return err
	}
	media, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	if media == nil {
		media = []ids.ID{}
	}
	body["offered_by"], body["media"] = by, media
	return nil
}
