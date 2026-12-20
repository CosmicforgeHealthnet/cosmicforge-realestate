package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/credentials"
	"time"
)

func totp(secret []byte, at time.Time, offset int64) string {
	return credentials.TOTP{}.Code(secret, credentials.Step(at)+offset)
}
