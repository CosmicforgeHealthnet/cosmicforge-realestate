package api

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"net/url"
	"strconv"
	"strings"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// PageBounds preserves the endpoint's previous default and caps work per page.
func PageBounds(q url.Values, maximum int) (int, int, error) {
	limit, offset := maximum, 0
	for key, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		if q.Has(key) {
			n, err := strconv.Atoi(q.Get(key))
			if len(q[key]) != 1 || err != nil || n < 0 || n > 10000000 || key == "limit" && (n < 1 || n > maximum) {
				return 0, 0, apperrors.InvalidRequest("Use a limit of 1–" + strconv.Itoa(maximum) + " and an offset of 0–10000000.")
			}
			*dst = n
		}
	}
	return limit, offset, nil
}

// BeforePage parses a descending (created_at,id) continuation. A cursor
// selects a position only. Every query must reapply its authorisation scope.
func BeforePage(q url.Values, maximum int) (int, *time.Time, *ids.ID, error) {
	limit := maximum
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
	}
	if err != nil || len(q["limit"]) > 1 || limit < 1 || limit > maximum {
		return 0, nil, nil, apperrors.InvalidRequest("Choose a page size from 1 to " + strconv.Itoa(maximum) + ".")
	}
	if !q.Has("cursor") {
		return limit, nil, nil, nil
	}
	stamp, id, ok := strings.Cut(q.Get("cursor"), "|")
	at, e := time.Parse(time.RFC3339Nano, stamp)
	v, x := ids.ParseV7(id)
	if !ok || len(q["cursor"]) != 1 || e != nil || x != nil || at.Year() < 1 {
		return 0, nil, nil, apperrors.InvalidRequest("Choose a valid page cursor.")
	}
	return limit, &at, &v, nil
}

func BeforeCursor(at time.Time, id ids.ID) *string {
	value := at.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return &value
}
