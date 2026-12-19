package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type GoodsScheduleInput struct {
	Model    string       `json:"model"`
	Line     CommerceLine `json:"line"`
	Start    time.Time    `json:"starts_at"`
	Interval int          `json:"interval_days"`
	Count    int          `json:"occurrences"`
}
type GoodsScheduleDemand struct {
	GoodsScheduleInput
	Buyer ids.ID `json:"buyer_ref"`
}
type GoodsProposal struct {
	Line    CommerceLine `json:"line"`
	Limit   int64        `json:"goods_ceiling_minor"`
	Expires time.Time    `json:"expires_at"`
}
type GoodsRelease struct {
	Sequence int       `json:"occurrence"`
	Checkout *ids.ID   `json:"checkout_id,omitempty"`
	Start    time.Time `json:"starts_at"`
	End      time.Time `json:"ends_at"`
	State    string    `json:"state"`
}
type GoodsSchedule struct {
	GoodsScheduleInput
	ID           ids.ID         `json:"id"`
	State        string         `json:"state"`
	Offer        *GoodsProposal `json:"offer,omitempty"`
	Terms        string         `json:"terms_digest,omitempty"`
	Substitution bool           `json:"substitution"`
	Releases     []GoodsRelease `json:"releases,omitempty"`
}
type GoodsScheduleAction struct {
	Action     string `json:"action"`
	Terms      string `json:"terms_digest,omitempty"`
	Occurrence int    `json:"occurrence,omitempty"`
}
type BuyerScheduleAction struct {
	GoodsScheduleAction
	ID    ids.ID `json:"id"`
	Buyer ids.ID `json:"buyer_ref"`
}
type ScheduleRelease struct {
	ID         ids.ID        `json:"id"`
	State      string        `json:"state"`
	Terms      string        `json:"terms_digest,omitempty"`
	Occurrence int           `json:"occurrence,omitempty"`
	Checkout   *ids.ID       `json:"checkout_id,omitempty"`
	Line       *CommerceLine `json:"line,omitempty"`
}
