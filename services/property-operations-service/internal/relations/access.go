package relations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Codes keeps entry codes encrypted.
type Codes interface {
	KeyID() string
	Seal(plain, about []byte) []byte
	Open(key string, sealed, about []byte) ([]byte, error)
}

// Pass is how a customer gets into a place for one record. NOW is worked out
// from the record at the moment of reading: a pass never outlives it.
type Pass struct {
	ID       ids.ID `json:"id"`
	Source   string `json:"source_domain"`
	Kind     string `json:"kind"`
	Record   ids.ID `json:"record_id"`
	Property ids.ID `json:"property_id"`
	Title    string `json:"title"`
	Purpose  string `json:"purpose"`
	Method   string `json:"method"`
	Device   string `json:"device"`
	// Fallback is what to do when the device does not work.
	Fallback  string      `json:"manual_fallback"`
	HasCode   bool        `json:"has_code"`
	OneTime   bool        `json:"one_time"`
	StartsAt  time.Time   `json:"starts_at"`
	EndsAt    time.Time   `json:"ends_at"`
	State     string      `json:"state"`
	ResetDue  bool        `json:"reset_due"`
	FailedAt  *time.Time  `json:"device_failed_at"`
	Version   int64       `json:"version"`
	CreatedAt time.Time   `json:"created_at"`
	History   []PassEvent `json:"history" db:"-"`
}

// PassEvent is one entry of the access history.
type PassEvent struct {
	By     string    `json:"by"`
	Action string    `json:"action"`
	Note   string    `json:"note"`
	At     time.Time `json:"at"`
}

// PassInput gives a customer access for one record.
type PassInput struct {
	Record   ids.ID    `json:"record_id"`
	Kind     string    `json:"kind"`
	Property ids.ID    `json:"property_id"`
	Purpose  string    `json:"purpose"`
	Method   string    `json:"method"`
	Device   string    `json:"device"`
	Code     string    `json:"code"`
	Fallback string    `json:"manual_fallback"`
	OneTime  bool      `json:"one_time"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// PassStep is one thing that happened to a pass.
type PassStep struct {
	Version int64  `json:"version"`
	Action  string `json:"action"`
	Note    string `json:"note"`
}

const passFields = `p.id,p.source_domain,p.kind,p.record_id,p.property_id,p.title,p.purpose,p.method,p.device,p.fallback,p.code_sealed IS NOT NULL,p.one_time,p.starts_at,p.ends_at,
 CASE WHEN p.state<>'ISSUED' THEN p.state WHEN d.id IS NULL OR $5>=p.ends_at OR $5>=d.ends_at OR NOT property_operations.record_admits(d.state) THEN 'ENDED' WHEN $5<p.starts_at THEN 'NOT_YET' ELSE 'VALID' END,
 p.reset_due,p.device_failed_at,p.version,p.created_at
 FROM property_operations.access_passes p LEFT JOIN LATERAL (SELECT x.id,x.state,x.ends_at FROM property_operations.deal_customer_records(p.customer_id) x WHERE x.source_domain=p.source_domain AND x.kind=p.kind AND x.id=p.record_id) d ON true
 WHERE (CASE WHEN $1='CUSTOMER' THEN p.customer_id=$2 ELSE EXISTS (SELECT FROM property_operations.place_holder(p.source_domain,p.property_id) h WHERE h.account_id=$3 OR h.organisation_id=$4) END)`

func passes(ctx context.Context, q database.Querier, p Party, now time.Time, where string, args ...any) ([]Pass, error) {
	rows, err := q.Query(ctx, `SELECT `+passFields+` AND `+where, append(append(p.args(), now), args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Pass, error) {
		v := Pass{History: []PassEvent{}}
		return v, row.Scan(&v.ID, &v.Source, &v.Kind, &v.Record, &v.Property, &v.Title, &v.Purpose, &v.Method, &v.Device, &v.Fallback, &v.HasCode, &v.OneTime, &v.StartsAt, &v.EndsAt, &v.State, &v.ResetDue, &v.FailedAt, &v.Version, &v.CreatedAt)
	})
}

// Passes are the passes of a customer, or of one place for its holder.
func Passes(ctx context.Context, q database.Querier, p Party, property ids.ID, now time.Time) ([]Pass, error) {
	return passes(ctx, q, p, now, `($6::uuid='00000000-0000-0000-0000-000000000000' OR p.property_id=$6) ORDER BY p.id DESC LIMIT 200`, property)
}

// FindPass is one pass with its history.
func FindPass(ctx context.Context, q database.Querier, p Party, id ids.ID, now time.Time) (Pass, error) {
	list, err := passes(ctx, q, p, now, `p.id=$6`, id)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("ACCESS_NOT_FOUND", "There is no such access.")
	}
	if err != nil {
		return Pass{}, err
	}
	out := list[0]
	out.History, err = all[PassEvent](ctx, q, `SELECT actor_role,action,note,created_at FROM property_operations.access_pass_events WHERE pass_id=$1 ORDER BY id`, id)
	return out, err
}

func passEvent(ctx context.Context, tx pgx.Tx, id ids.ID, role string, actor ids.ID, action, note string, now time.Time) error {
	var who *ids.ID
	if !actor.IsZero() {
		who = &actor
	}
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.access_pass_events(id,pass_id,actor_role,actor_id,action,note,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), id, role, who, action, note, now)
	return err
}

// electronic methods can fail; somebody must know what to do then.
var electronic = []string{"CODE", "DIGITAL_KEY", "LOCKBOX"}

// brief purposes are visits: nobody gets access for longer than a day.
var brief = []string{"VIEWING", "MAINTENANCE", "MOVE_IN", "MOVE_OUT"}

// lived are places where somebody lives or stays now.
var lived = []string{"tenancy", "shortlet"}

// GivePass lets the customer of an agreed record in, for no longer than the
// record allows. It returns the pass and the customer.
func GivePass(ctx context.Context, tx pgx.Tx, p Party, codes Codes, in PassInput, now time.Time) (Pass, ids.ID, error) {
	in.Device, in.Code, in.Fallback = strings.TrimSpace(in.Device), strings.TrimSpace(in.Code), strings.TrimSpace(in.Fallback)
	var none Pass
	switch {
	case !slices.Contains([]string{"VIEWING", "CHECK_IN", "OCCUPANCY", "MAINTENANCE", "MOVE_IN", "MOVE_OUT"}, in.Purpose), !slices.Contains([]string{"CODE", "DIGITAL_KEY", "KEY", "CARD", "LOCKBOX", "IN_PERSON"}, in.Method):
		return none, ids.Nil, apperrors.InvalidRequest("Name the purpose and the method.")
	case (in.Method == "CODE" || in.Method == "LOCKBOX") != (in.Code != ""), len(in.Code) > 64, len(in.Device) > 200, len(in.Fallback) > 1000:
		return none, ids.Nil, apperrors.InvalidRequest("A code belongs to a keypad or a lockbox, and to nothing else.")
	case slices.Contains(electronic, in.Method) && len(in.Fallback) < 5:
		return none, ids.Nil, apperrors.InvalidRequest("Say what the customer does when the device fails.")
	case !in.EndsAt.After(in.StartsAt) || !in.EndsAt.After(now):
		return none, ids.Nil, apperrors.InvalidRequest("The access needs a start and a later end.")
	}
	source := "individual-owner"
	if !p.Org.IsZero() {
		source = "business-operations"
	}
	var customer ids.ID
	var title, state string
	var ends *time.Time
	err := tx.QueryRow(ctx, `SELECT c.customer,left(coalesce(d.title,''),300),d.state,d.ends_at FROM property_operations.record_customer($1,$2,$3,$4) c CROSS JOIN LATERAL (SELECT * FROM property_operations.deal_customer_records(c.customer) x WHERE x.source_domain=$1 AND x.kind=$2 AND x.id=$3) d
 WHERE EXISTS (SELECT FROM property_operations.place_holder($1,$4) h WHERE h.account_id=$5 OR h.organisation_id=$6) LIMIT 1`, source, in.Kind, in.Record, in.Property, p.Account, p.Org).Scan(&customer, &title, &state, &ends)
	if errors.Is(err, pgx.ErrNoRows) {
		return none, ids.Nil, apperrors.NotFound("RECORD_NOT_FOUND", "No customer has such a record at this property.")
	}
	if err != nil {
		return none, ids.Nil, err
	}
	var admits bool
	if err = tx.QueryRow(ctx, `SELECT property_operations.record_admits($1)`, state).Scan(&admits); err != nil {
		return none, ids.Nil, err
	}
	if !admits || ends != nil && !now.Before(*ends) {
		return none, ids.Nil, apperrors.Conflict("ACCESS_NOT_ALLOWED", "Access belongs to an agreed visit, stay, lease or job that did not end.")
	}
	limit := in.StartsAt.AddDate(1, 0, 0)
	if slices.Contains(brief, in.Purpose) {
		limit = in.StartsAt.Add(24 * time.Hour)
	}
	if ends != nil && ends.Before(limit) {
		limit = *ends
	}
	if in.EndsAt.After(limit) {
		return none, ids.Nil, apperrors.Conflict("ACCESS_TOO_LONG", "The access cannot last longer than what was agreed, until "+limit.UTC().Format(time.RFC3339)+".")
	}
	id := ids.New()
	var sealed []byte
	var key string
	if in.Code != "" {
		sealed, key = codes.Seal([]byte(in.Code), about(id)), codes.KeyID()
	}
	if _, err = tx.Exec(ctx, `INSERT INTO property_operations.access_passes(id,customer_id,source_domain,kind,record_id,property_id,title,purpose,method,device,code_sealed,code_key,fallback,one_time,starts_at,ends_at,checked_at,created_at,updated_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$17,$17)`, id, customer, source, in.Kind, in.Record, in.Property, title, in.Purpose, in.Method, in.Device, sealed, key, in.Fallback, in.OneTime, in.StartsAt, in.EndsAt, now); err != nil {
		return none, ids.Nil, err
	}
	if err = passEvent(ctx, tx, id, Holder, p.Actor, "ISSUED", "", now); err != nil {
		return none, ids.Nil, err
	}
	out, err := FindPass(ctx, tx, p, id, now)
	return out, customer, err
}

func about(id ids.ID) []byte { return []byte("access-pass:" + id.String()) }

// PassCode is shown to the customer while the pass is valid.
type PassCode struct {
	Pass Pass   `json:"access"`
	Code string `json:"code"`
}

// OpenCode shows the code and notes that it was read.
func OpenCode(ctx context.Context, tx pgx.Tx, p Party, codes Codes, id ids.ID, now time.Time) (PassCode, error) {
	v, err := FindPass(ctx, tx, p, id, now)
	if err != nil {
		return PassCode{}, err
	}
	if v.State != "VALID" || !v.HasCode {
		return PassCode{}, apperrors.Conflict("ACCESS_NOT_VALID", "There is a code only while the access is valid.")
	}
	var sealed []byte
	var key string
	if err = tx.QueryRow(ctx, `SELECT code_sealed,code_key FROM property_operations.access_passes WHERE id=$1 AND state='ISSUED' FOR UPDATE`, id).Scan(&sealed, &key); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.Conflict("ACCESS_NOT_VALID", "There is a code only while the access is valid.")
		}
		return PassCode{}, err
	}
	plain, err := codes.Open(key, sealed, about(id))
	if err != nil {
		return PassCode{}, apperrors.Unavailable("The code cannot be read. Use the manual fallback.")
	}
	if err = passEvent(ctx, tx, id, Customer, p.Actor, "CODE_SHOWN", "", now); err != nil {
		return PassCode{}, err
	}
	v, err = FindPass(ctx, tx, p, id, now)
	return PassCode{Pass: v, Code: string(plain)}, err
}

// StepPass records what a side did. A lost key or a known code ends the pass
// at once. A holder cannot lock out who lives in the place: they give another
// way in first. After the pass ended, only the reset of the device is left.
func StepPass(ctx context.Context, tx pgx.Tx, p Party, id ids.ID, in PassStep, now time.Time) (Pass, ids.ID, error) {
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 1000 {
		return Pass{}, ids.Nil, apperrors.InvalidRequest("Write up to 1000 characters.")
	}
	if _, err := tx.Exec(ctx, `SELECT FROM property_operations.access_passes WHERE id=$1 FOR UPDATE`, id); err != nil {
		return Pass{}, ids.Nil, err
	}
	v, err := FindPass(ctx, tx, p, id, now)
	if err != nil {
		return Pass{}, ids.Nil, err
	}
	if v.Version != in.Version {
		return Pass{}, ids.Nil, apperrors.Conflict("ACCESS_CHANGED", "Read the access again.")
	}
	live := v.State == "VALID" || v.State == "NOT_YET"
	set, may := "", live
	switch p.Side + " " + in.Action {
	case "CUSTOMER USED":
		may = v.State == "VALID"
		if v.OneTime {
			set = "state='USED',reset_due=code_sealed IS NOT NULL"
		}
	case "CUSTOMER LEFT", "HOLDER HANDED_OVER":
	case "CUSTOMER RETURNED", "HOLDER RETURNED":
		may = v.Method == "KEY" || v.Method == "CARD"
		if p.Side == Holder {
			set = "reset_due=false,state=CASE WHEN state='ISSUED' THEN 'ENDED' ELSE state END"
		}
	case "CUSTOMER LOST", "CUSTOMER COMPROMISED", "HOLDER COMPROMISED":
		set = "state='COMPROMISED',reset_due=method<>'IN_PERSON'"
	case "CUSTOMER DEVICE_FAILED", "HOLDER DEVICE_FAILED":
		set = "device_failed_at=coalesce(device_failed_at,$2)"
	case "HOLDER MANUAL_ACCESS":
		// Somebody opened the door by hand.
	case "HOLDER DEVICE_WORKS":
		may, set = v.FailedAt != nil, "device_failed_at=NULL"
	case "HOLDER REVOKE":
		if len(in.Note) < 5 {
			return Pass{}, ids.Nil, apperrors.InvalidRequest("Say why the access ends.")
		}
		if may && slices.Contains(lived, v.Kind) {
			var other bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.access_passes o WHERE o.id<>$1 AND o.source_domain=$2 AND o.kind=$3 AND o.record_id=$4 AND o.state='ISSUED' AND o.device_failed_at IS NULL AND o.starts_at<=$5 AND o.ends_at>=$6)`, id, v.Source, v.Kind, v.Record, now, v.EndsAt).Scan(&other); err != nil {
				return Pass{}, ids.Nil, err
			}
			if !other {
				return Pass{}, ids.Nil, apperrors.Conflict("REPLACEMENT_REQUIRED", "Somebody lives or stays here. Give them another way in until the same end first.")
			}
		}
		set = "state='REVOKED',reset_due=method<>'IN_PERSON'"
	case "HOLDER RESET_DONE":
		may, set = v.ResetDue && !live, "reset_due=false"
	default:
		return Pass{}, ids.Nil, apperrors.InvalidRequest("This side cannot record that.")
	}
	if !may {
		return Pass{}, ids.Nil, apperrors.Conflict("ACCESS_NOT_VALID", "This cannot be recorded for the access as it is now.")
	}
	if set != "" {
		set += ","
	}
	var customer ids.ID
	if err = tx.QueryRow(ctx, `UPDATE property_operations.access_passes SET `+set+`version=version+1,updated_at=$2 WHERE id=$1 RETURNING customer_id`, id, now).Scan(&customer); err != nil {
		return Pass{}, ids.Nil, err
	}
	if err = passEvent(ctx, tx, id, p.Side, p.Actor, in.Action, in.Note, now); err != nil {
		return Pass{}, ids.Nil, err
	}
	v, err = FindPass(ctx, tx, p, id, now)
	return v, customer, err
}

// EndPasses closes passes whose visit, stay or lease ended, also when it
// ended early, and asks the holder to reset the device. It returns them with
// their customers.
func EndPasses(ctx context.Context, tx pgx.Tx, now time.Time) (map[ids.ID]ids.ID, error) {
	rows, err := tx.Query(ctx, `WITH due AS (SELECT id,customer_id,source_domain,kind,record_id,ends_at FROM property_operations.access_passes WHERE state='ISSUED' AND (checked_at<$1::timestamptz-interval '5 minutes' OR ends_at<=$1) ORDER BY ends_at<=$1 DESC,checked_at LIMIT 100 FOR UPDATE SKIP LOCKED),
 over AS (SELECT due.id FROM due LEFT JOIN LATERAL (SELECT x.state,x.ends_at FROM property_operations.deal_customer_records(due.customer_id) x WHERE x.source_domain=due.source_domain AND x.kind=due.kind AND x.id=due.record_id) d ON true
  WHERE due.ends_at<=$1 OR d.state IS NULL OR d.ends_at<=$1 OR NOT property_operations.record_admits(d.state)),
 seen AS (UPDATE property_operations.access_passes p SET checked_at=$1,state=CASE WHEN o.id IS NULL THEN p.state ELSE 'ENDED' END,reset_due=CASE WHEN o.id IS NULL THEN p.reset_due ELSE p.method<>'IN_PERSON' END,
  version=p.version+CASE WHEN o.id IS NULL THEN 0 ELSE 1 END,updated_at=CASE WHEN o.id IS NULL THEN p.updated_at ELSE $1 END FROM due LEFT JOIN over o ON o.id=due.id WHERE p.id=due.id RETURNING p.id,p.customer_id,p.state)
 SELECT id,customer_id FROM seen WHERE state='ENDED'`, now)
	if err != nil {
		return nil, err
	}
	out := map[ids.ID]ids.ID{}
	var id, customer ids.ID
	if _, err = pgx.ForEachRow(rows, []any{&id, &customer}, func() error { out[id] = customer; return nil }); err != nil {
		return nil, err
	}
	for id := range out {
		if err = passEvent(ctx, tx, id, "PLATFORM", ids.Nil, "ENDED", "The time or the agreement ended.", now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Financing says whether the financing condition of a deal is met.
type Financing struct {
	Request   ids.ID    `json:"request_id"`
	Source    string    `json:"source_domain"`
	Kind      string    `json:"kind"`
	Record    ids.ID    `json:"record_id"`
	Property  ids.ID    `json:"property_id"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

const financingFields = `request_id,source_domain,kind,record_id,property_id,status,updated_at`

// TellFinancing keeps the status that the customer agreed to share.
func TellFinancing(ctx context.Context, tx pgx.Tx, who ids.ID, in Financing, now time.Time) (Financing, error) {
	if !slices.Contains([]string{"PENDING", "MET", "NOT_MET", "NO_LONGER_SHARED"}, in.Status) || in.Request.IsZero() {
		return Financing{}, apperrors.InvalidRequest("Name the request and one of the four statuses.")
	}
	rows, err := tx.Query(ctx, `INSERT INTO property_operations.financing_statuses AS f(request_id,customer_id,source_domain,kind,record_id,property_id,status,updated_at)
 SELECT $1,$2,d.source_domain,d.kind,d.id,d.property_id,$6,$7 FROM property_operations.deal_customer_records($2) d WHERE d.source_domain=$3 AND d.kind=$4 AND d.id=$5 AND d.property_id IS NOT NULL LIMIT 1
 ON CONFLICT (request_id) DO UPDATE SET status=excluded.status,updated_at=excluded.updated_at WHERE f.customer_id=excluded.customer_id AND f.record_id=excluded.record_id RETURNING `+financingFields, in.Request, who, in.Source, in.Kind, in.Record, in.Status, now)
	if err != nil {
		return Financing{}, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Financing])
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("RECORD_NOT_FOUND", "There is no such record.")
	}
	return out, err
}

// Financings are the statuses at one place, for its holder.
func Financings(ctx context.Context, q database.Querier, p Party, property ids.ID) ([]Financing, error) {
	return all[Financing](ctx, q, `SELECT `+financingFields+` FROM property_operations.financing_statuses f WHERE f.property_id=$3 AND EXISTS (SELECT FROM property_operations.place_holder(f.source_domain,f.property_id) h WHERE h.account_id=$1 OR h.organisation_id=$2) ORDER BY f.updated_at DESC,f.request_id LIMIT 200`, p.Account, p.Org, property)
}
