package usecases

import (
	"net/url"
	"strconv"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Filter the actor's existing scoped inbox before applying its row bound.
func jobFilters(q url.Values) (string, []any, error) {
	invalid := apperrors.InvalidRequest("Choose a valid service, region, property type, urgency, deadline or budget range.")
	var service *ids.ID
	if s := q.Get("service_id"); s != "" {
		v, e := ids.ParseV7(s)
		if e != nil {
			return "", nil, invalid
		}
		service = &v
	}
	region, property := q.Get("region"), q.Get("property_type")
	if region != "" && !regionRE.MatchString(region) || len(property) > 64 {
		return "", nil, invalid
	}
	var urgency *bool
	if s := q.Get("urgent"); s != "" {
		if s != "true" && s != "false" {
			return "", nil, invalid
		}
		flag := s == "true"
		urgency = &flag
	}
	var low, high *int64
	for key, dst := range map[string]**int64{"min_budget_minor": &low, "max_budget_minor": &high} {
		if s := q.Get(key); s != "" {
			n, e := strconv.ParseInt(s, 10, 64)
			if e != nil || n < 0 || n > 9000000000000000 {
				return "", nil, invalid
			}
			*dst = &n
		}
	}
	if low != nil && high != nil && *low > *high {
		return "", nil, invalid
	}
	var until *time.Time
	if s := q.Get("deadline_before"); s != "" {
		at, e := time.Parse(time.RFC3339, s)
		if e != nil {
			return "", nil, invalid
		}
		until = &at
	}
	return ` AND ($3::uuid IS NULL OR j.service_id=$3) AND ($4::text='' OR j.demand->>'region'=$4)
 AND ($5::text='' OR j.demand->>'property_type'=$5) AND ($6::boolean IS NULL OR (j.demand ? 'urgent')=$6)
 AND ($7::bigint IS NULL OR (j.demand->>'budget_minor')::bigint>=$7)
 AND ($8::bigint IS NULL OR (j.demand->>'budget_minor')::bigint<=$8)
 AND ($9::timestamptz IS NULL OR (j.demand->>'deadline')::timestamptz<$9)`, []any{service, region, property, urgency, low, high, until}, nil
}
