package market

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Ways into a place are kept by Property Operations, whose owner or company
// operates the locks. Marketplace never keeps a code.

const entryPath = deskPrefix + "/access"

// WayIn is a way into a place for one of my records. It ends with the record,
// also when that ends early.
type WayIn struct {
	ID       ids.ID      `json:"id"`
	Record   *ids.ID     `json:"record_id"`
	Kind     string      `json:"kind"`
	Source   string      `json:"source" schema:"enum=OWNER|COMPANY"`
	Title    string      `json:"title"`
	Purpose  string      `json:"purpose" schema:"enum=VIEWING|CHECK_IN|OCCUPANCY|MAINTENANCE|MOVE_IN|MOVE_OUT"`
	Method   string      `json:"method" schema:"enum=CODE|DIGITAL_KEY|KEY|CARD|LOCKBOX|IN_PERSON"`
	Device   string      `json:"device"`
	Fallback string      `json:"manual_fallback"`
	HasCode  bool        `json:"has_code"`
	OneTime  bool        `json:"one_time"`
	StartsAt time.Time   `json:"starts_at"`
	EndsAt   time.Time   `json:"ends_at"`
	State    string      `json:"state" schema:"enum=NOT_YET|VALID|USED|COMPROMISED|REVOKED|ENDED"`
	FailedAt *time.Time  `json:"device_failed_at"`
	Version  int64       `json:"version"`
	Created  time.Time   `json:"created_at"`
	History  []WayInStep `json:"history"`
}

// WayInStep is one entry of the access history.
type WayInStep struct {
	By     string    `json:"by" schema:"enum=CUSTOMER|HOLDER|PLATFORM"`
	Action string    `json:"action"`
	Note   string    `json:"note"`
	At     time.Time `json:"at"`
}

// WayInCode is shown while the access is valid, and never kept here.
type WayInCode struct {
	WayIn WayIn  `json:"access"`
	Code  string `json:"code"`
}

type sourceWayIn struct {
	WayIn
	Domain string `json:"source_domain"`
	Of     ids.ID `json:"record_id"`
}

// named is the record that another service names by its own id.
func (s *Service) named(ctx context.Context, account ids.ID, domain, kind string, of ids.ID) *ids.ID {
	source := "OWNER"
	if domain == "business-operations" {
		source = "COMPANY"
	}
	var id ids.ID
	if s.RT.Pool.QueryRow(ctx, `SELECT id FROM market_records WHERE account_id=$1 AND source=$2 AND kind=$3 AND source_id=$4`, account, source, kind, of).Scan(&id) != nil {
		return nil
	}
	return &id
}

func (s *Service) entry(ctx context.Context, account ids.ID, in sourceWayIn) WayIn {
	out := in.WayIn
	out.Record, out.Source = nil, "OWNER"
	if in.Domain == "business-operations" {
		out.Source = "COMPANY"
	}
	out.Record = s.named(ctx, account, in.Domain, out.Kind, in.Of)
	if out.History == nil {
		out.History = []WayInStep{}
	}
	return out
}

func (s *Service) entries(ctx context.Context, c *Call) (Page[WayIn], error) {
	var in Page[sourceWayIn]
	if err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, entryPath, "", nil, &in); err != nil {
		return Page[WayIn]{}, err
	}
	out := make([]WayIn, 0, len(in.Items))
	for _, v := range in.Items {
		out = append(out, s.entry(ctx, c.Account, v))
	}
	return pageOf(out), nil
}

func (s *Service) oneEntry(ctx context.Context, c *Call) (WayIn, error) {
	id, err := c.ID("id")
	if err != nil {
		return WayIn{}, err
	}
	var in sourceWayIn
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, entryPath+"/"+url.PathEscape(id.String()), "", nil, &in); err != nil {
		return WayIn{}, err
	}
	return s.entry(ctx, c.Account, in), nil
}

func (s *Service) entryCode(ctx context.Context, c *Call, _ None) (WayInCode, error) {
	id, err := c.ID("id")
	if err != nil {
		return WayInCode{}, err
	}
	var in struct {
		WayIn sourceWayIn `json:"access"`
		Code  string      `json:"code"`
	}
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, entryPath+"/"+id.String()+"/code", "code:"+ids.New().String(), map[string]any{}, &in); err != nil {
		return WayInCode{}, err
	}
	return WayInCode{WayIn: s.entry(ctx, c.Account, in.WayIn), Code: in.Code}, nil
}

// WayInStepInput says what happened. LOST and COMPROMISED close the access at
// once.
type WayInStepInput struct {
	Version int64  `json:"version" schema:"required"`
	Action  string `json:"action" schema:"required,enum=USED|LEFT|RETURNED|LOST|COMPROMISED|DEVICE_FAILED"`
	Note    string `json:"note" schema:"max=1000"`
}

func (s *Service) stepEntry(ctx context.Context, c *Call, in WayInStepInput, key string) (WayIn, error) {
	id, err := c.ID("id")
	if err != nil {
		return WayIn{}, err
	}
	var out sourceWayIn
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, entryPath+"/"+id.String()+"/steps", key, in, &out); err != nil {
		return WayIn{}, err
	}
	return s.entry(ctx, c.Account, out), nil
}

func (s *Service) entryRoutes() []Route {
	const tag = "Access to places"
	return []Route{
		get("/access", tag, "My ways into places: codes, keys, cards and lockboxes, for which record and until when", s.entries),
		get("/access/{id}", tag, "One way in with its history", s.oneEntry),
		route("POST", "/access/{id}/code", tag, "Show the code while the access is valid. Every look is in the history", nil, typeOf[WayInCode](), ask(s, s.entryCode), keyless),
		remote(s, "POST", "/access/{id}/steps", tag, "Say what happened. A lost key or a known code closes the access at once; for a failed device manual_fallback says what to do", s.stepEntry, func(_ context.Context, _ pgx.Tx, _ *Call, in WayInStepInput, v WayIn) (Done[WayIn], error) {
			return done(v, "market.access.step", "access", v.ID, map[string]any{"action": in.Action})
		}),
	}
}
