package market

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Utility is a meter or a service account of a place.
type Utility struct {
	ID         ids.ID     `json:"id"`
	RecordID   ids.ID     `json:"record_id"`
	Kind       string     `json:"kind"`
	Supplier   string     `json:"supplier"`
	NumberTail string     `json:"number_ends_with"`
	Billing    string     `json:"billing"`
	Pays       string     `json:"who_pays"`
	ShareBps   int        `json:"my_share_bps"`
	ClosedAt   *time.Time `json:"closed_at"`
	OpenMinor  int64      `json:"open_minor"`
	Currency   *string    `json:"currency"`
	LastValue  *string    `json:"last_reading"`
	LastReadOn *string    `json:"last_read_on"`
	Version    int64      `json:"version"`
}

const utilityFields = `u.id,u.record_id,u.kind,u.supplier,u.number_tail,u.billing,u.pays,u.share_bps,u.closed_at,(SELECT coalesce(sum(b.mine_minor-b.paid_minor),0)::bigint FROM market_utility_bills b WHERE b.utility_id=u.id AND b.kind='BILL' AND b.state IN ('OPEN','DISPUTED')),(SELECT max(currency) FROM market_utility_bills b WHERE b.utility_id=u.id AND b.kind='BILL'),
 (SELECT value::text FROM market_utility_readings r WHERE r.utility_id=u.id AND NOT EXISTS (SELECT 1 FROM market_utility_readings x WHERE x.corrects_id=r.id) ORDER BY read_on DESC,id DESC LIMIT 1),(SELECT max(read_on)::text FROM market_utility_readings r WHERE r.utility_id=u.id),u.version`

// UtilityInput names a meter or service. Only the end of the number is kept.
type UtilityInput struct {
	RecordID   ids.ID `json:"record_id" schema:"required"`
	Kind       string `json:"kind" schema:"required,enum=ELECTRICITY|WATER|GAS|GENERATOR|INTERNET|WASTE|SECURITY|SERVICE_CHARGE|OTHER"`
	Supplier   string `json:"supplier" schema:"required,max=200"`
	NumberTail string `json:"number_ends_with" schema:"max=4"`
	Billing    string `json:"billing" schema:"required,enum=PREPAID|POSTPAID|INCLUDED_IN_RENT|SHARED"`
	Pays       string `json:"who_pays" schema:"required,enum=ME|OWNER|SHARED"`
	ShareBps   int    `json:"my_share_bps" schema:"max=10000"`
}

func (s *Service) utilityList(ctx context.Context, q database.Querier, account ids.ID, id *ids.ID) ([]Utility, error) {
	rows, err := q.Query(ctx, `SELECT `+utilityFields+` FROM market_utilities u WHERE u.account_id=$1 AND ($2::uuid IS NULL OR u.id=$2) ORDER BY u.id DESC LIMIT 100`, account, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Utility])
}

func (s *Service) utilities(ctx context.Context, c *Call) (Page[Utility], error) {
	list, err := s.utilityList(ctx, s.RT.Pool, c.Account, nil)
	return pageOf(list), err
}

func (s *Service) utility(ctx context.Context, q database.Querier, account, id ids.ID) (Utility, error) {
	list, err := s.utilityList(ctx, q, account, &id)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	if err != nil {
		return Utility{}, err
	}
	return list[0], nil
}

func (s *Service) addUtility(ctx context.Context, tx pgx.Tx, c *Call, in UtilityInput) (Done[Utility], error) {
	r, err := s.record(ctx, tx, c.Account, in.RecordID)
	if err != nil {
		return Done[Utility]{}, err
	}
	if r.Family != "TENANCY" && r.Family != "COMMERCIAL_LEASE" && r.Family != "PURCHASE" && r.Family != "LAND" {
		return Done[Utility]{}, bad("record_id", "Meters belong to a lease or a property of yours.")
	}
	if in.ShareBps == 0 && in.Pays != "OWNER" {
		in.ShareBps = 10000
	}
	id := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO market_utilities(id,account_id,record_id,kind,supplier,number_tail,billing,pays,share_bps) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, c.Account, in.RecordID, in.Kind, in.Supplier, in.NumberTail, in.Billing, in.Pays, in.ShareBps); err != nil {
		return Done[Utility]{}, err
	}
	u, err := s.utility(ctx, tx, c.Account, id)
	if err != nil {
		return Done[Utility]{}, err
	}
	return done(u, "market.utility.added", "utility", id, map[string]any{"kind": in.Kind})
}

func (s *Service) closeUtility(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[Utility], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Utility]{}, err
	}
	if _, err = s.utility(ctx, tx, c.Account, id); err != nil {
		return Done[Utility]{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE market_utilities SET closed_at=coalesce(closed_at,now()),version=version+1 WHERE id=$1`, id); err != nil {
		return Done[Utility]{}, err
	}
	u, err := s.utility(ctx, tx, c.Account, id)
	if err != nil {
		return Done[Utility]{}, err
	}
	return done(u, "market.utility.closed", "utility", id, nil)
}

// Reading is one value of a meter.
type Reading struct {
	ID         ids.ID    `json:"id"`
	Purpose    string    `json:"purpose"`
	Value      string    `json:"value"`
	Unit       string    `json:"unit"`
	MediaID    *ids.ID   `json:"photo_media_id"`
	ReadOn     string    `json:"read_on"`
	CorrectsID *ids.ID   `json:"corrects_id"`
	Used       *string   `json:"used_since_previous"`
	CreatedAt  time.Time `json:"created_at"`
}

// ReadingInput records a value with a photograph.
type ReadingInput struct {
	Purpose    string  `json:"purpose" schema:"required,enum=MOVE_IN|PERIODIC|MOVE_OUT"`
	Value      string  `json:"value" schema:"required,format=decimal"`
	Unit       string  `json:"unit" schema:"required,max=20"`
	MediaID    *ids.ID `json:"photo_media_id"`
	ReadOn     string  `json:"read_on" schema:"required,format=date"`
	CorrectsID *ids.ID `json:"corrects_id"`
}

func (s *Service) readingFile(ctx context.Context, c *Call, in ReadingInput, _ string) (None, error) {
	if in.MediaID == nil {
		return None{}, nil
	}
	return None{}, s.checkFiles(ctx, c, []ids.ID{*in.MediaID})
}

func (s *Service) readings(ctx context.Context, q database.Querier, utility ids.ID) ([]Reading, error) {
	rows, err := q.Query(ctx, `SELECT r.id,r.purpose,r.value::text,r.unit,r.media_id,r.read_on::text,r.corrects_id,
 CASE WHEN EXISTS (SELECT 1 FROM market_utility_readings x WHERE x.corrects_id=r.id) THEN NULL ELSE (r.value-(SELECT p.value FROM market_utility_readings p WHERE p.utility_id=r.utility_id AND p.unit=r.unit AND (p.read_on,p.id)<(r.read_on,r.id) AND p.id IS DISTINCT FROM r.corrects_id AND NOT EXISTS (SELECT 1 FROM market_utility_readings x WHERE x.corrects_id=p.id) ORDER BY p.read_on DESC,p.id DESC LIMIT 1))::text END,
 r.created_at FROM market_utility_readings r WHERE r.utility_id=$1 ORDER BY r.read_on DESC,r.id DESC LIMIT 200`, utility)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Reading])
}

func (s *Service) addReading(ctx context.Context, tx pgx.Tx, c *Call, in ReadingInput, _ None) (Done[UtilityPage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	if _, err = s.utility(ctx, tx, c.Account, id); err != nil {
		return Done[UtilityPage]{}, err
	}
	if on, e := time.Parse(time.DateOnly, in.ReadOn); e != nil || on.After(s.RT.Now()) {
		return Done[UtilityPage]{}, bad("read_on", "The reading cannot be in the future.")
	}
	// A meter counts up. A lower value is a correction or a new meter.
	var lower bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_utility_readings r WHERE r.utility_id=$1 AND r.unit=$2 AND r.read_on<=$3::text::date AND r.value>$4::text::numeric AND r.id IS DISTINCT FROM $5 AND NOT EXISTS (SELECT 1 FROM market_utility_readings x WHERE x.corrects_id=r.id))`, id, in.Unit, in.ReadOn, in.Value, in.CorrectsID).Scan(&lower); err != nil {
		return Done[UtilityPage]{}, err
	}
	if lower {
		return Done[UtilityPage]{}, apperrors.Unprocessable("READING_TOO_LOW", "An earlier reading is higher. Correct that reading, or add the new meter as another account.")
	}
	tag, err := tx.Exec(ctx, `INSERT INTO market_utility_readings(id,utility_id,purpose,value,unit,media_id,read_on,corrects_id) SELECT $1,$2,$3,$4::text::numeric,$5,$6,$7::text::date,$8 WHERE $8::uuid IS NULL OR EXISTS (SELECT 1 FROM market_utility_readings r WHERE r.id=$8 AND r.utility_id=$2 AND NOT EXISTS (SELECT 1 FROM market_utility_readings x WHERE x.corrects_id=r.id))`, ids.New(), id, in.Purpose, in.Value, in.Unit, in.MediaID, in.ReadOn, in.CorrectsID)
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[UtilityPage]{}, apperrors.Conflict("CORRECTION_NOT_POSSIBLE", "Correct the newest version of this reading.")
	}
	return s.utilityDone(ctx, tx, c.Account, id, "market.utility.read")
}

// Bill is a charge of a supplier, or a notice that the supply stops.
type Bill struct {
	ID         ids.ID    `json:"id"`
	Kind       string    `json:"kind"`
	Reference  string    `json:"reference"`
	From       string    `json:"period_from"`
	To         string    `json:"period_to"`
	TotalMinor int64     `json:"total_minor"`
	MineMinor  int64     `json:"my_part_minor"`
	PaidMinor  int64     `json:"paid_minor"`
	Currency   string    `json:"currency"`
	Estimated  bool      `json:"estimated"`
	DueOn      *string   `json:"due_on"`
	State      string    `json:"state"`
	MediaID    *ids.ID   `json:"bill_media_id"`
	ReceiptID  *ids.ID   `json:"receipt_media_id"`
	CaseID     *ids.ID   `json:"case_id"`
	Note       string    `json:"note"`
	Version    int64     `json:"version"`
	CreatedAt  time.Time `json:"created_at"`
}

const billFields = `b.id,b.kind,b.reference,b.period_from::text,b.period_to::text,b.total_minor,b.mine_minor,b.paid_minor,b.currency,b.estimated,b.due_on::text,b.state,b.media_id,b.receipt_id,b.case_id,b.note,b.version,b.created_at`

// UtilityPage is a meter with its readings and bills.
type UtilityPage struct {
	Utility  Utility   `json:"utility"`
	Readings []Reading `json:"readings"`
	Bills    []Bill    `json:"bills"`
	Payment  string    `json:"payment"`
}

const utilityPayment = "Pay your supplier as the bill says. The platform keeps your record and does not collect this money, unless the charge is part of your lease and appears under your payments."

func (s *Service) utilityPage(ctx context.Context, q database.Querier, account, id ids.ID) (UtilityPage, error) {
	out := UtilityPage{Payment: utilityPayment}
	var err error
	if out.Utility, err = s.utility(ctx, q, account, id); err != nil {
		return out, err
	}
	if out.Readings, err = s.readings(ctx, q, id); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT `+billFields+` FROM market_utility_bills b WHERE b.utility_id=$1 ORDER BY b.period_to DESC,b.id DESC LIMIT 200`, id)
	if err != nil {
		return out, err
	}
	out.Bills, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Bill])
	return out, err
}

func (s *Service) utilityDone(ctx context.Context, tx pgx.Tx, account, id ids.ID, action string) (Done[UtilityPage], error) {
	out, err := s.utilityPage(ctx, tx, account, id)
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	return done(out, action, "utility", id, nil)
}

func (s *Service) readUtility(ctx context.Context, c *Call) (UtilityPage, error) {
	id, err := c.ID("id")
	if err != nil {
		return UtilityPage{}, err
	}
	return s.utilityPage(ctx, s.RT.Pool, c.Account, id)
}

// BillInput records a bill or an interruption notice.
type BillInput struct {
	Kind       string  `json:"kind" schema:"required,enum=BILL|INTERRUPTION"`
	Reference  string  `json:"reference" schema:"max=80"`
	From       string  `json:"period_from" schema:"required,format=date"`
	To         string  `json:"period_to" schema:"required,format=date"`
	TotalMinor int64   `json:"total_minor" schema:"min=0"`
	Currency   string  `json:"currency" schema:"format=currency"`
	Estimated  bool    `json:"estimated"`
	DueOn      string  `json:"due_on" schema:"format=date"`
	MediaID    *ids.ID `json:"bill_media_id"`
	Note       string  `json:"note" schema:"max=1000"`
}

func (s *Service) billFile(ctx context.Context, c *Call, in BillInput, _ string) (None, error) {
	if in.MediaID == nil {
		return None{}, nil
	}
	return None{}, s.checkFiles(ctx, c, []ids.ID{*in.MediaID})
}

func (s *Service) addBill(ctx context.Context, tx pgx.Tx, c *Call, in BillInput, _ None) (Done[UtilityPage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	u, err := s.utility(ctx, tx, c.Account, id)
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	state, mine := "OPEN", in.TotalMinor/10000*int64(u.ShareBps)+in.TotalMinor%10000*int64(u.ShareBps)/10000
	switch {
	case in.Kind == "INTERRUPTION":
		state, in.TotalMinor, mine = "NOTICE", 0, 0
	case in.TotalMinor < 1 || in.Currency == "":
		return Done[UtilityPage]{}, bad("total_minor", "A bill needs its amount and currency.")
	}
	if in.Currency == "" {
		in.Currency = "NGN"
	}
	if in.To < in.From {
		return Done[UtilityPage]{}, bad("period_to", "The end is before the start.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO market_utility_bills(id,utility_id,kind,reference,period_from,period_to,total_minor,mine_minor,currency,estimated,due_on,state,media_id,note) VALUES($1,$2,$3,$4,$5::text::date,$6::text::date,$7,$8,$9,$10,nullif($11,'')::date,$12,$13,$14)`, ids.New(), id, in.Kind, in.Reference, in.From, in.To, in.TotalMinor, mine, in.Currency, in.Estimated, in.DueOn, state, in.MediaID, in.Note)
	if database.IsUniqueViolation(err, "market_utility_bills_once") {
		err = apperrors.Conflict("BILL_EXISTS", "This bill is recorded already.")
	}
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	return s.utilityDone(ctx, tx, c.Account, id, "market.utility.billed")
}

// BillPaidInput notes a payment to the supplier with its receipt.
type BillPaidInput struct {
	AmountMinor int64   `json:"amount_minor" schema:"required,min=1"`
	ReceiptID   *ids.ID `json:"receipt_media_id"`
	Version     int64   `json:"version" schema:"required,min=1"`
}

func (s *Service) billReceipt(ctx context.Context, c *Call, in BillPaidInput, _ string) (None, error) {
	if in.ReceiptID == nil {
		return None{}, nil
	}
	return None{}, s.checkFiles(ctx, c, []ids.ID{*in.ReceiptID})
}

func (s *Service) billPaid(ctx context.Context, tx pgx.Tx, c *Call, in BillPaidInput, _ None) (Done[UtilityPage], error) {
	bill, utility, err := s.myBill(ctx, tx, c)
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_utility_bills SET paid_minor=paid_minor+$2,receipt_id=coalesce($3,receipt_id),state=CASE WHEN state='OPEN' AND paid_minor+$2=mine_minor THEN 'PAID_OUTSIDE' ELSE state END,version=version+1 WHERE id=$1 AND version=$4 AND state IN ('OPEN','DISPUTED') AND paid_minor+$2<=mine_minor`, bill, in.AmountMinor, in.ReceiptID, in.Version)
	if err != nil {
		return Done[UtilityPage]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[UtilityPage]{}, apperrors.Conflict("SETTLEMENT_NOT_POSSIBLE", "The bill changed, is closed, or less is open than you noted.")
	}
	return s.utilityDone(ctx, tx, c.Account, utility, "market.utility.paid_outside")
}

func (s *Service) myBill(ctx context.Context, tx pgx.Tx, c *Call) (bill, utility ids.ID, err error) {
	if bill, err = c.ID("id"); err != nil {
		return bill, utility, err
	}
	err = tx.QueryRow(ctx, `SELECT b.utility_id FROM market_utility_bills b JOIN market_utilities u ON u.id=b.utility_id WHERE b.id=$1 AND u.account_id=$2 FOR UPDATE OF b`, bill, c.Account).Scan(&utility)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	return bill, utility, err
}

// BillDisputeInput challenges a bill, for example an estimate.
type BillDisputeInput struct {
	Statement string   `json:"statement" schema:"required,min=10,max=4000"`
	Evidence  []ids.ID `json:"evidence" schema:"items=10"`
}

func (s *Service) disputeFiles(ctx context.Context, c *Call, in BillDisputeInput, _ string) (None, error) {
	return None{}, s.checkFiles(ctx, c, in.Evidence)
}

func (s *Service) disputeBill(ctx context.Context, tx pgx.Tx, c *Call, in BillDisputeInput, _ None) (Done[CasePage], error) {
	bill, utility, err := s.myBill(ctx, tx, c)
	if err != nil {
		return Done[CasePage]{}, err
	}
	var record ids.ID
	if err = tx.QueryRow(ctx, `SELECT record_id FROM market_utilities WHERE id=$1`, utility).Scan(&record); err != nil {
		return Done[CasePage]{}, err
	}
	out, err := s.openCase(ctx, tx, c.Account, newCase{area: "UTILITY", category: "BILL", subject: "utility_bill", subjectID: &bill, record: &record, statement: in.Statement, evidence: in.Evidence})
	if err != nil {
		return Done[CasePage]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_utility_bills SET state='DISPUTED',case_id=$2,version=version+1 WHERE id=$1 AND kind='BILL' AND state IN ('OPEN','PAID_OUTSIDE')`, bill, out.Case.ID)
	if err != nil {
		return Done[CasePage]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[CasePage]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "This bill cannot be disputed now.")
	}
	return done(out, "market.utility.disputed", "utility_bill", bill, map[string]any{"case_id": out.Case.ID})
}
