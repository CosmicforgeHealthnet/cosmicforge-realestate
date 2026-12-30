package api

import (
	"net/url"
	"strconv"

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
