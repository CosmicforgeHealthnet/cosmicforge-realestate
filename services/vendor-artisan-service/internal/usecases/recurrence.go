package usecases

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/artisan/recurring"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

func repeatSchedule(rule domainkit.RepeatRule, start time.Time, zone string, rate int64) (*domainkit.ServiceSchedule, error) {
	invalid := apperrors.InvalidRequest("Choose 2 to 52 visits, a valid local time, checklist and response terms.")
	if !jobText(rule.Checklist) || !jobText(rule.SLA) {
		return nil, invalid
	}
	plan, ok := recurring.Schedule(rule, start, zone, rate)
	if !ok {
		return nil, invalid
	}
	return plan, nil
}
