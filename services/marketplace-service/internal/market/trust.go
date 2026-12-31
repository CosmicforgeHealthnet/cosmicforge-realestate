package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// TrustFacts are the few facts of an item. No document number belongs here.
type TrustFacts struct {
	Employment  string `json:"employment_type,omitempty" schema:"enum=EMPLOYED|SELF_EMPLOYED|STUDENT|RETIRED|UNEMPLOYED|OTHER"`
	Occupation  string `json:"occupation,omitempty" schema:"max=120"`
	IncomeFrom  *int64 `json:"monthly_income_from_minor,omitempty" schema:"min=0"`
	IncomeTo    *int64 `json:"monthly_income_to_minor,omitempty" schema:"min=0"`
	AmountMinor *int64 `json:"amount_minor,omitempty" schema:"min=0"`
	Currency    string `json:"currency,omitempty" schema:"format=currency"`
	From        string `json:"from,omitempty" schema:"format=date"`
	Until       string `json:"until,omitempty" schema:"format=date"`
	Statement   string `json:"statement,omitempty" schema:"max=1000"`
	Country     string `json:"country,omitempty" schema:"max=2"`
}

// TrustItem is one thing that a customer can show about themselves.
type TrustItem struct {
	ID        ids.ID     `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Issuer    string     `json:"issuer"`
	Facts     TrustFacts `json:"facts"`
	Documents int        `json:"documents"`
	Basis     string     `json:"basis"`
	State     string     `json:"state"`
	Reason    string     `json:"reason_code"`
	CheckedBy string     `json:"decision_basis"`
	CheckedAt *time.Time `json:"checked_at"`
	IssuedOn  *string    `json:"issued_on"`
	ExpiresAt *time.Time `json:"expires_at"`
	Referee   string     `json:"referee_name"`
	Answer    string     `json:"referee_statement"`
	Version   int64      `json:"version"`
	UpdatedAt time.Time  `json:"updated_at"`
	Meaning   string     `json:"meaning"`
}

const trustFields = `t.id,t.kind,t.title,t.issuer,t.facts,cardinality(t.media),t.basis,CASE WHEN t.expires_at<=now() AND t.state IN ('ACTIVE','VERIFIED') THEN 'EXPIRED' ELSE t.state END,t.reason_code,t.decision_basis,t.checked_at,t.issued_on::text,t.expires_at,t.referee_name,t.referee_answer,t.version,t.updated_at,''`

// meaning says what an item proves and what it does not.
func (t TrustItem) meaning() string {
	switch {
	case t.State == "EXPIRED":
		return "This has expired and proves nothing now."
	case t.State == "CHALLENGED":
		return "This is being corrected or challenged. Do not rely on it."
	case t.Basis == "VERIFIED" && t.CheckedBy == "DOCUMENT_REVIEW":
		return "Staff compared the documents. No official register answered."
	case t.Basis == "VERIFIED" && t.CheckedBy == "AUTHORITATIVE_SOURCE":
		return "The official register or the issuer answered on the date shown."
	case t.Basis == "VERIFIED" && t.CheckedBy == "PROVIDER_CHECK":
		return "A checking company compared the information on the date shown."
	case t.Basis == "VERIFIED":
		return "A test check; it proves nothing."
	case t.Basis == "REFEREE" && t.State == "ACTIVE":
		return "The person named confirmed this. The platform did not check who they are."
	case t.Basis == "DOCUMENT":
		return "The customer added a document. Nobody checked it."
	}
	return "The customer stated this. Nobody checked it."
}

func (s *Service) trustItems(ctx context.Context, q database.Querier, sql string, args ...any) ([]TrustItem, error) {
	rows, err := q.Query(ctx, `SELECT `+trustFields+` FROM market_trust_items t WHERE `+sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[TrustItem])
	for i := range out {
		out[i].Meaning = out[i].meaning()
	}
	if out == nil {
		out = []TrustItem{}
	}
	return out, err
}

// HistoryLine counts what the platform itself recorded. It holds no address
// and no other party.
type HistoryLine struct {
	Kind      string     `json:"kind"`
	Completed int64      `json:"completed"`
	Ongoing   int64      `json:"ongoing"`
	Since     *time.Time `json:"since"`
}

// TrustPassport is what a customer has to show and to whom they show it.
type TrustPassport struct {
	Items   []TrustItem   `json:"items"`
	History []HistoryLine `json:"platform_history"`
	Shares  []TrustShare  `json:"shares"`
	Limits  string        `json:"limits"`
}

const trustLimits = "The history counts only what was completed on this platform. A missing record means nothing about a person. There is no list of refused or unwanted customers."

func (s *Service) history(ctx context.Context, q database.Querier, account ids.ID, only []string) ([]HistoryLine, error) {
	rows, err := q.Query(ctx, `WITH x AS (
 SELECT CASE WHEN family IN ('TENANCY') OR kind='commercial_deal' THEN 'LEASES' WHEN family='STAY' THEN 'STAYS' ELSE 'PURCHASES' END AS kind,state,created_at FROM market_records WHERE account_id=$1 AND (family IN ('TENANCY','STAY','PURCHASE') OR kind='commercial_deal')
 UNION ALL SELECT 'STAYS',state,created_at FROM checkouts WHERE account_id=$1
 UNION ALL SELECT 'PAYMENTS','COMPLETED',created_at FROM checkouts WHERE account_id=$1 AND financial_state='VERIFIED')
 SELECT kind,count(*) FILTER (WHERE state IN ('ENDED','COMPLETED','CLOSED','CHECKED_OUT','HANDED_OVER','SETTLED')),count(*) FILTER (WHERE state IN ('ACTIVE','NOTICE_GIVEN','OCCUPIED','CHECKED_IN','IN_STAY')),min(created_at) FILTER (WHERE state NOT IN ('CANCELLED','WITHDRAWN','EXPIRED','REJECTED','DECLINED','QUOTED','DRAFT')) FROM x
 WHERE ($2::text[] IS NULL OR kind=ANY($2)) GROUP BY 1 ORDER BY 1`, account, only)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HistoryLine])
	if out == nil {
		out = []HistoryLine{}
	}
	return out, err
}

func (s *Service) trustPassport(ctx context.Context, c *Call) (TrustPassport, error) {
	out := TrustPassport{Limits: trustLimits}
	s.readChecks(ctx, c.Account)
	var err error
	if out.Items, err = s.trustItems(ctx, s.RT.Pool, `t.account_id=$1 AND t.state<>'WITHDRAWN' ORDER BY t.id DESC LIMIT 200`, c.Account); err != nil {
		return out, err
	}
	if out.History, err = s.history(ctx, s.RT.Pool, c.Account, nil); err != nil {
		return out, err
	}
	out.Shares, err = s.trustShares(ctx, s.RT.Pool, c.Account, nil)
	return out, err
}

// TrustInput adds or changes an item.
type TrustInput struct {
	Kind      string     `json:"kind" schema:"required,enum=EMPLOYMENT|INCOME|GUARANTOR|RENTAL_REFERENCE|LICENCE|FUNDS|OTHER"`
	Title     string     `json:"title" schema:"required,max=200"`
	Issuer    string     `json:"issuer" schema:"max=200"`
	Facts     TrustFacts `json:"facts"`
	Media     []ids.ID   `json:"evidence" schema:"items=10"`
	IssuedOn  string     `json:"issued_on" schema:"format=date"`
	ExpiresOn string     `json:"expires_on" schema:"format=date"`
	Version   int64      `json:"version"`
}

func (s *Service) checkFiles(ctx context.Context, c *Call, files []ids.ID) error {
	return s.RT.VerifyEvidence(ctx, c.Account, files)
}

func (s *Service) addTrust(ctx context.Context, tx pgx.Tx, c *Call, in TrustInput, _ None) (Done[TrustItem], error) {
	id, basis := ids.New(), "STATED"
	if len(in.Media) > 0 {
		basis = "DOCUMENT"
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM market_trust_items WHERE account_id=$1 AND state<>'WITHDRAWN'`, c.Account).Scan(&n); err != nil {
		return Done[TrustItem]{}, err
	}
	if n >= 100 {
		return Done[TrustItem]{}, apperrors.Conflict("LIST_FULL", "Remove an item before you add another.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO market_trust_items(id,account_id,kind,title,issuer,facts,media,basis,state,issued_on,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'ACTIVE',nullif($9,'')::date,nullif($10,'')::date)`, id, c.Account, in.Kind, in.Title, in.Issuer, in.Facts, append([]ids.ID{}, in.Media...), basis, in.IssuedOn, in.ExpiresOn); err != nil {
		return Done[TrustItem]{}, err
	}
	return s.trustDone(ctx, tx, id, "market.trust.added")
}

func (s *Service) trustDone(ctx context.Context, tx pgx.Tx, id ids.ID, action string) (Done[TrustItem], error) {
	list, err := s.trustItems(ctx, tx, `t.id=$1`, id)
	if err != nil || len(list) == 0 {
		return Done[TrustItem]{}, errors.Join(err, pgx.ErrNoRows)
	}
	return done(list[0], action, "trust_item", id, map[string]any{"kind": list[0].Kind, "state": list[0].State})
}

func (s *Service) changeTrust(ctx context.Context, tx pgx.Tx, c *Call, in TrustInput, _ None) (Done[TrustItem], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[TrustItem]{}, err
	}
	// A referee or a check spoke about the earlier content, so a changed item
	// starts again as the customer's own statement.
	tag, err := tx.Exec(ctx, `UPDATE market_trust_items SET title=$4,issuer=$5,facts=$6,media=$7,basis=CASE WHEN cardinality($7::uuid[])>0 THEN 'DOCUMENT' ELSE 'STATED' END,state='ACTIVE',reason_code='',issued_on=nullif($8,'')::date,expires_at=nullif($9,'')::date,referee_token=NULL,referee_until=NULL,referee_name='',referee_answer='',version=version+1,updated_at=now()
 WHERE id=$1 AND account_id=$2 AND version=$3 AND kind=$10 AND basis<>'VERIFIED' AND state NOT IN ('WITHDRAWN','UNDER_REVIEW','CHALLENGED')`, id, c.Account, in.Version, in.Title, in.Issuer, in.Facts, append([]ids.ID{}, in.Media...), in.IssuedOn, in.ExpiresOn, in.Kind)
	if err != nil {
		return Done[TrustItem]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[TrustItem]{}, s.missing(ctx, tx, "market_trust_items", id)
	}
	return s.trustDone(ctx, tx, id, "market.trust.changed")
}

func (s *Service) removeTrust(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[Removed], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[Removed]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_trust_items SET state='WITHDRAWN',referee_token=NULL,version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND state NOT IN ('WITHDRAWN','CHALLENGED','UNDER_REVIEW')`, id, c.Account)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("ACTION_NOT_POSSIBLE", "This is gone already, or it is under review.")
	}
	if err != nil {
		return Done[Removed]{}, err
	}
	return done(Removed{true}, "market.trust.removed", "trust_item", id, nil)
}

// ------------------------------------------------------------ verification

// CheckInput asks for a check of the person or of their company.
type CheckInput struct {
	Kind     string      `json:"kind" schema:"required,enum=IDENTITY|BUSINESS"`
	Document string      `json:"document_type" schema:"required,enum=PASSPORT|DRIVERS_LICENCE|NATIONAL_ID|VOTERS_CARD|BUSINESS_REGISTRATION|TAX_CERTIFICATE|BOARD_RESOLUTION|OTHER"`
	Title    string      `json:"title" schema:"required,max=200"`
	Evidence []CheckFile `json:"evidence" schema:"required,items=10"`
	Consent  bool        `json:"consent"`
	Replaces *ids.ID     `json:"replaces_id"`
}

// CheckFile is a document or a photograph for the check.
type CheckFile struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
	Kind    string `json:"kind" schema:"required,enum=ID_DOCUMENT_FRONT|ID_DOCUMENT_BACK|SELFIE|REGISTRATION_CERTIFICATE|TAX_CERTIFICATE|DIRECTORS|BENEFICIAL_OWNERS|AUTHORITY_LETTER|OTHER"`
}

func (s *Service) verifyDo(ctx context.Context, account ids.ID, method, path, key string, body, out any) error {
	if s.Verification == nil {
		return apperrors.Unavailable("Checks are not available at the moment.")
	}
	v := requestcontext.From(ctx)
	v.Actor, v.OrganizationID = requestcontext.Actor{ID: account, Domain: string(platform.DomainMarketplace)}, ids.Nil
	var env struct{ Data json.RawMessage }
	if err := s.Verification.Do(requestcontext.With(ctx, v), httpx.Request{Method: method, Path: "/internal/v1/verifications" + path, Body: body, IdempotencyKey: key}, &env); err != nil {
		return httpx.ToAppError(err)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(env.Data, out)
}

// openCheck creates, evidences and submits a case at the Verification
// service. Every step has its own stable key, so that a repeated request
// continues the same case.
func (s *Service) openCheck(ctx context.Context, c *Call, in CheckInput, key string) (ids.ID, error) {
	if !in.Consent {
		return ids.Nil, apperrors.Unprocessable("CONSENT_REQUIRED", "Agree that your documents are checked for this purpose.")
	}
	files := []ids.ID{}
	for _, f := range in.Evidence {
		files = append(files, f.MediaID)
	}
	if err := s.RT.VerifyEvidence(ctx, c.Account, files); err != nil {
		return ids.Nil, err
	}
	for _, f := range files {
		if err := s.RT.ShareMediaWith(ctx, f, platform.VerificationService); err != nil {
			return ids.Nil, err
		}
	}
	subject := "USER"
	if in.Kind == "BUSINESS" {
		subject = "BUSINESS"
	}
	var v struct {
		ID ids.ID `json:"verification_id"`
	}
	if err := s.verifyDo(ctx, c.Account, http.MethodPost, "", key, map[string]any{"verification_type": in.Kind, "caller_reference": key[:32], "subject": map[string]any{"subject_type": subject, "subject_domain": platform.DomainMarketplace, "subject_id": c.Account}, "provider_metadata": map[string]string{"document_type": in.Document}}, &v); err != nil {
		return ids.Nil, err
	}
	if v.ID.ValidateV7() != nil {
		return ids.Nil, apperrors.Unavailable("Checks are not available at the moment.")
	}
	path := "/" + v.ID.String()
	for _, f := range in.Evidence {
		if err := s.verifyDo(ctx, c.Account, http.MethodPost, path+"/evidence", remoteKey(c.Account, key, "evidence", f.MediaID.String()), map[string]any{"media_id": f.MediaID, "evidence_type": f.Kind}, nil); err != nil {
			return ids.Nil, err
		}
	}
	if err := s.verifyDo(ctx, c.Account, http.MethodPost, path+"/submit", remoteKey(c.Account, key, "submit", ""), nil, nil); err != nil {
		return ids.Nil, err
	}
	if err := s.verifyDo(ctx, c.Account, http.MethodPost, path+"/process", remoteKey(c.Account, key, "process", ""), nil, nil); err != nil {
		// The case is submitted; the Verification service processes it later.
		s.RT.Log.Warn("check not processed yet", "code", apperrors.CodeOf(err))
	}
	return v.ID, nil
}

func (s *Service) keepCheck(ctx context.Context, tx pgx.Tx, c *Call, in CheckInput, verification ids.ID) (Done[TrustItem], error) {
	id := ids.New()
	media := []ids.ID{}
	for _, f := range in.Evidence {
		media = append(media, f.MediaID)
	}
	if in.Replaces != nil {
		tag, err := tx.Exec(ctx, `UPDATE market_trust_items SET state='WITHDRAWN',version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND kind=$3 AND state NOT IN ('UNDER_REVIEW','WITHDRAWN','CHALLENGED')`, *in.Replaces, c.Account, in.Kind)
		if err != nil {
			return Done[TrustItem]{}, err
		}
		if tag.RowsAffected() == 0 {
			return Done[TrustItem]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "The item that this replaces is not open for a new check.")
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO market_trust_items(id,account_id,kind,title,facts,media,basis,state,verification_id) VALUES($1,$2,$3,$4,$5,$6,'DOCUMENT','UNDER_REVIEW',$7)`, id, c.Account, in.Kind, in.Title, map[string]string{}, media, verification); err != nil {
		return Done[TrustItem]{}, err
	}
	if err := consent(ctx, tx, c.Account, "VERIFICATION", "The platform's Verification service", "trust_item", &id, []string{"identity documents", "photograph", "company documents"}, "Your documents are used to check who you are or whom you act for. Staff may read them. They are kept for the required period and shown to nobody else.", nil); err != nil {
		return Done[TrustItem]{}, err
	}
	return s.trustDone(ctx, tx, id, "market.trust.check_requested")
}

type checkRow struct {
	ID, Account, Verification ids.ID
	Kind                      string
}

// readChecks asks the Verification service how open checks stand. The
// decision there counts, never a message.
func (s *Service) readChecks(ctx context.Context, account ids.ID) {
	if s.Verification == nil {
		return
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT id,account_id,verification_id,kind FROM market_trust_items WHERE verification_id IS NOT NULL AND state IN ('UNDER_REVIEW','VERIFIED') AND ($1::uuid IS NULL OR account_id=$1) ORDER BY state,updated_at LIMIT 50`, optionalID(account))
	if err != nil {
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[checkRow])
	if err != nil {
		return
	}
	for _, x := range list {
		if err := s.readCheck(ctx, x); err != nil {
			s.RT.Log.Warn("check not read", "code", apperrors.CodeOf(err))
			return
		}
	}
}

func optionalID(id ids.ID) *ids.ID {
	if id.IsZero() {
		return nil
	}
	return &id
}

func (s *Service) readCheck(ctx context.Context, x checkRow) error {
	var v struct {
		ID      ids.ID     `json:"verification_id"`
		Type    string     `json:"verification_type"`
		Status  string     `json:"status"`
		Reason  string     `json:"reason_code"`
		Basis   *string    `json:"decision_basis"`
		Decided *time.Time `json:"decided_at"`
		Expires *time.Time `json:"expires_at"`
		Subject struct {
			Domain platform.Domain `json:"subject_domain"`
			ID     ids.ID          `json:"subject_id"`
		} `json:"subject"`
	}
	if err := s.verifyDo(ctx, x.Account, http.MethodGet, "/"+x.Verification.String(), "", nil, &v); err != nil {
		return err
	}
	if v.ID != x.Verification || v.Type != x.Kind || v.Subject.Domain != platform.DomainMarketplace || v.Subject.ID != x.Account {
		return apperrors.Unprocessable("VERIFICATION_MISMATCH", "The check belongs to somebody else.")
	}
	if !slices.Contains([]string{"VERIFIED", "REJECTED", "EXPIRED"}, v.Status) {
		return nil
	}
	basis := ""
	if v.Basis != nil {
		basis = *v.Basis
	}
	return inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE market_trust_items SET state=$2,basis=CASE WHEN $2='VERIFIED' OR $2='EXPIRED' AND basis='VERIFIED' THEN 'VERIFIED' ELSE 'DOCUMENT' END,reason_code=$3,decision_basis=CASE WHEN $4='' THEN decision_basis ELSE $4 END,checked_at=$5,expires_at=$6,version=version+1,updated_at=now() WHERE id=$1 AND state IN ('UNDER_REVIEW','VERIFIED') AND (state<>$2 OR expires_at IS DISTINCT FROM $6)`, x.ID, v.Status, v.Reason, basis, v.Decided, v.Expires)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return raise(ctx, tx, x.Account, "CHECK_"+v.Status, "check:"+x.ID.String()+":"+v.Status, nil, "trust_item", &x.ID, x.Kind, map[string]any{"reason_code": v.Reason, "expires_at": v.Expires}, true)
	})
}

// SweepChecks reads open checks and says when an item is about to expire.
func (s *Service) SweepChecks(ctx context.Context) error {
	s.readChecks(requestcontext.WithRequestID(ctx, ids.New().String()), ids.Nil)
	rows, err := s.RT.Pool.Query(ctx, `SELECT id,account_id,id,title FROM market_trust_items t WHERE state IN ('ACTIVE','VERIFIED') AND expires_at BETWEEN now() AND now()+interval '30 days' AND NOT EXISTS (SELECT 1 FROM market_alerts a WHERE a.account_id=t.account_id AND a.dedupe_key='expiring:'||t.id||':'||t.version) LIMIT 100`)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[checkRow])
	if err != nil || len(list) == 0 {
		return err
	}
	return inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error {
		for _, x := range list {
			var version int64
			var at time.Time
			if err := tx.QueryRow(ctx, `SELECT version,expires_at FROM market_trust_items WHERE id=$1`, x.ID).Scan(&version, &at); err != nil {
				return err
			}
			if err := raise(ctx, tx, x.Account, "DOCUMENT_EXPIRING", "expiring:"+x.ID.String()+":"+itoa(version), nil, "trust_item", &x.ID, x.Kind, map[string]any{"expires_at": at}, true); err != nil {
				return err
			}
		}
		return nil
	})
}

// --------------------------------------------------------------- referees

// RefereeInput asks somebody to confirm an item.
type RefereeInput struct {
	Name string `json:"name" schema:"required,min=2,max=200"`
	Days int    `json:"expires_in_days" schema:"max=30"`
}

// RefereeLink is the link for the referee, shown once.
type RefereeLink struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Item      TrustItem `json:"item"`
}

func (s *Service) askReferee(ctx context.Context, tx pgx.Tx, c *Call, in RefereeInput) (Done[RefereeLink], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[RefereeLink]{}, err
	}
	if in.Days == 0 {
		in.Days = 14
	}
	out := RefereeLink{Token: security.RandomToken(32), ExpiresAt: s.RT.Now().UTC().AddDate(0, 0, in.Days).Truncate(time.Second)}
	tag, err := tx.Exec(ctx, `UPDATE market_trust_items SET basis='REFEREE',state='WAITING_FOR_REFEREE',referee_token=$3,referee_until=$4,referee_name=$5,referee_answer='',version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND kind IN ('RENTAL_REFERENCE','EMPLOYMENT','GUARANTOR') AND basis<>'VERIFIED' AND state IN ('ACTIVE','WAITING_FOR_REFEREE','DECLINED_BY_REFEREE')`, id, c.Account, security.SHA256Hex([]byte(out.Token)), out.ExpiresAt, in.Name)
	if err != nil {
		return Done[RefereeLink]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[RefereeLink]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "Only a reference, an employment or a guarantor can be confirmed by somebody else.")
	}
	d, err := s.trustDone(ctx, tx, id, "market.trust.referee_asked")
	out.Item = d.Body
	return Done[RefereeLink]{Body: out, Audit: d.Audit}, err
}

// RefereeAsk is what a referee reads: the statement and who asks.
type RefereeAsk struct {
	Customer string     `json:"customer_name"`
	Kind     string     `json:"kind"`
	Title    string     `json:"title"`
	Facts    TrustFacts `json:"facts"`
	Notice   string     `json:"notice"`
}

const refereeNotice = "Your name and your answer are shown to the customer and to those with whom they share this item. You may decline. The customer can challenge an answer that is wrong."

func (s *Service) refereeAsk(ctx context.Context, q database.Querier, token string) (ids.ID, RefereeAsk, error) {
	var id ids.ID
	out := RefereeAsk{Notice: refereeNotice}
	err := q.QueryRow(ctx, `SELECT t.id,a.display_name,t.kind,t.title,t.facts FROM market_trust_items t JOIN domain_accounts a ON a.id=t.account_id AND a.status='ACTIVE' WHERE t.referee_token=$1 AND t.referee_until>now() AND t.state='WAITING_FOR_REFEREE'`, security.SHA256Hex([]byte(token))).Scan(&id, &out.Customer, &out.Kind, &out.Title, &out.Facts)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("LINK_NOT_VALID", "This link does not work any more. Ask for a new one.")
	}
	return id, out, err
}

func (s *Service) readRefereeAsk(w http.ResponseWriter, r *http.Request) {
	var in TokenInput
	if err := httpx.DecodeJSON(w, r, &in, 4<<10); err != nil {
		s.reply(w, r, nil, err)
		return
	}
	_, out, err := s.refereeAsk(r.Context(), s.RT.Pool, in.Token)
	s.reply(w, r, out, err)
}

// RefereeAnswer confirms or declines.
type RefereeAnswer struct {
	Token     string `json:"token" schema:"required,min=20,max=200"`
	Confirm   bool   `json:"confirm"`
	Name      string `json:"name" schema:"required,min=2,max=200"`
	Statement string `json:"statement" schema:"max=1000"`
}

func (s *Service) answerReferee(w http.ResponseWriter, r *http.Request) {
	var in RefereeAnswer
	err := httpx.DecodeJSON(w, r, &in, 8<<10)
	if err == nil && (len(strings.TrimSpace(in.Name)) < 2 || len(in.Name) > 200 || len(in.Statement) > 1000) {
		err = apperrors.InvalidRequest("Your name and an answer of up to 1000 characters are required.")
	}
	if err == nil {
		err = inTx(r.Context(), s, func(ctx context.Context, tx pgx.Tx) error {
			id, _, err := s.refereeAsk(ctx, tx, in.Token)
			if err != nil {
				return err
			}
			state := "ACTIVE"
			if !in.Confirm {
				state = "DECLINED_BY_REFEREE"
			}
			// The link works once: whoever answers second finds nothing.
			var account ids.ID
			err = tx.QueryRow(ctx, `UPDATE market_trust_items SET state=$2,referee_name=$3,referee_answer=$4,referee_token=NULL,referee_until=NULL,checked_at=now(),version=version+1,updated_at=now() WHERE id=$1 AND state='WAITING_FOR_REFEREE' RETURNING account_id`, id, state, in.Name, in.Statement).Scan(&account)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperrors.NotFound("LINK_NOT_VALID", "This link does not work any more. Ask for a new one.")
			}
			if err != nil {
				return err
			}
			return raise(ctx, tx, account, "REFEREE_ANSWERED", "referee:"+id.String()+":"+security.SHA256Hex([]byte(in.Token))[:16], nil, "trust_item", &id, in.Name, map[string]any{"confirmed": in.Confirm}, true)
		})
	}
	s.reply(w, r, map[string]any{"recorded": true}, err)
}

// ChallengeInput disputes an item, a check or a referee's answer.
type ChallengeInput struct {
	Category  string   `json:"category" schema:"required,enum=CORRECTION|VERIFICATION_APPEAL|REFERENCE_CHALLENGE"`
	Statement string   `json:"statement" schema:"required,min=10,max=4000"`
	Evidence  []ids.ID `json:"evidence" schema:"items=10"`
}

func (s *Service) challengeTrust(ctx context.Context, tx pgx.Tx, c *Call, in ChallengeInput, _ None) (Done[CasePage], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[CasePage]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_trust_items SET state='CHALLENGED',version=version+1,updated_at=now() WHERE id=$1 AND account_id=$2 AND state IN ('ACTIVE','VERIFIED','REJECTED','EXPIRED','DECLINED_BY_REFEREE') AND ($3<>'VERIFICATION_APPEAL' OR verification_id IS NOT NULL) AND ($3<>'REFERENCE_CHALLENGE' OR basis='REFEREE')`, id, c.Account, in.Category)
	if err != nil {
		return Done[CasePage]{}, err
	}
	if tag.RowsAffected() == 0 {
		return Done[CasePage]{}, apperrors.Conflict("ACTION_NOT_POSSIBLE", "This item cannot be challenged in that way now.")
	}
	out, err := s.openCase(ctx, tx, c.Account, newCase{area: "TRUST", category: in.Category, subject: "trust_item", subjectID: &id, statement: in.Statement, evidence: in.Evidence})
	if err != nil {
		return Done[CasePage]{}, err
	}
	return done(out, "market.trust.challenged", "trust_item", id, map[string]any{"case_id": out.Case.ID, "category": in.Category})
}

// ----------------------------------------------------------------- shares

// TrustShare is a permission to look.
type TrustShare struct {
	ID        ids.ID     `json:"id"`
	Recipient string     `json:"recipient"`
	Purpose   string     `json:"purpose"`
	Items     []ids.ID   `json:"item_ids"`
	History   []string   `json:"history"`
	Documents bool       `json:"documents"`
	State     string     `json:"state"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at"`
	Reads     int64      `json:"times_opened"`
	LastRead  *time.Time `json:"last_opened_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func (s *Service) trustShares(ctx context.Context, q database.Querier, account ids.ID, id *ids.ID) ([]TrustShare, error) {
	rows, err := q.Query(ctx, `SELECT h.id,h.recipient,h.purpose,h.items,h.history,h.documents,CASE WHEN h.revoked_at IS NOT NULL THEN 'REVOKED' WHEN h.expires_at<=now() THEN 'EXPIRED' ELSE 'ACTIVE' END,h.expires_at,h.revoked_at,(SELECT count(*) FROM market_trust_reads r WHERE r.share_id=h.id AND r.action='OPENED'),(SELECT max(at) FROM market_trust_reads r WHERE r.share_id=h.id),h.created_at FROM market_trust_shares h WHERE h.account_id=$1 AND ($2::uuid IS NULL OR h.id=$2) ORDER BY h.id DESC LIMIT 100`, account, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[TrustShare])
	if out == nil {
		out = []TrustShare{}
	}
	return out, err
}

// TrustShareInput chooses what is shown, to whom, why and for how long.
type TrustShareInput struct {
	Recipient string   `json:"recipient" schema:"required,min=2,max=200"`
	Purpose   string   `json:"purpose" schema:"required,enum=RENTAL_APPLICATION|PURCHASE|COMMERCIAL_LEASE|STAY|FINANCING|INSURANCE|PROFESSIONAL_SERVICE|OTHER"`
	Items     []ids.ID `json:"item_ids" schema:"items=30"`
	History   []string `json:"history" schema:"enum=LEASES|STAYS|PURCHASES|PAYMENTS,items=4"`
	Documents bool     `json:"documents"`
	Hours     int      `json:"expires_in_hours" schema:"required,min=1,max=2160"`
	Consent   bool     `json:"consent"`
}

// NewTrustShare carries the link, shown once.
type NewTrustShare struct {
	Share TrustShare `json:"share"`
	Token string     `json:"token"`
}

func (s *Service) shareTrust(ctx context.Context, tx pgx.Tx, c *Call, in TrustShareInput) (Done[NewTrustShare], error) {
	if !in.Consent {
		return Done[NewTrustShare]{}, apperrors.Unprocessable("CONSENT_REQUIRED", "Confirm what you share, with whom and for how long.")
	}
	if len(in.Items)+len(in.History) == 0 {
		return Done[NewTrustShare]{}, bad("item_ids", "Choose what to share.")
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM market_trust_items WHERE account_id=$1 AND id=ANY($2) AND (state='VERIFIED' OR state='ACTIVE') AND (expires_at IS NULL OR expires_at>now())`, c.Account, append([]ids.ID{}, in.Items...)).Scan(&n); err != nil {
		return Done[NewTrustShare]{}, err
	}
	if n != len(in.Items) {
		return Done[NewTrustShare]{}, apperrors.Unprocessable("ITEM_NOT_SHAREABLE", "An item is expired, under review, challenged or not yours.")
	}
	out := NewTrustShare{Token: security.RandomToken(32)}
	id, until := ids.New(), s.RT.Now().UTC().Add(time.Duration(in.Hours)*time.Hour)
	if _, err := tx.Exec(ctx, `INSERT INTO market_trust_shares(id,account_id,recipient,purpose,items,history,documents,token_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, c.Account, in.Recipient, in.Purpose, append([]ids.ID{}, in.Items...), append([]string{}, in.History...), in.Documents, security.SHA256Hex([]byte(out.Token)), until); err != nil {
		return Done[NewTrustShare]{}, err
	}
	data := append([]string{}, in.History...)
	if in.Documents {
		data = append(data, "DOCUMENTS")
	}
	if len(in.Items) > 0 {
		data = append(data, "TRUST_ITEMS")
	}
	if err := consent(ctx, tx, c.Account, in.Purpose, in.Recipient, "trust_share", &id, data, "The holder of the link sees the chosen items until the date shown. You can end this at any time and see every opening.", &until); err != nil {
		return Done[NewTrustShare]{}, err
	}
	list, err := s.trustShares(ctx, tx, c.Account, &id)
	if err != nil {
		return Done[NewTrustShare]{}, err
	}
	out.Share = list[0]
	return done(out, "market.trust.shared", "trust_share", id, map[string]any{"purpose": in.Purpose, "items": len(in.Items), "documents": in.Documents, "expires_at": until})
}

func (s *Service) revokeTrustShare(ctx context.Context, tx pgx.Tx, c *Call, _ None) (Done[TrustShare], error) {
	id, err := c.ID("share_id")
	if err != nil {
		return Done[TrustShare]{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE market_trust_shares SET revoked_at=coalesce(revoked_at,now()) WHERE id=$1 AND account_id=$2`, id, c.Account); err != nil {
		return Done[TrustShare]{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE market_consents SET withdrawn_at=coalesce(withdrawn_at,now()) WHERE account_id=$1 AND subject_kind='trust_share' AND subject_id=$2`, c.Account, id); err != nil {
		return Done[TrustShare]{}, err
	}
	list, err := s.trustShares(ctx, tx, c.Account, &id)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
	}
	if err != nil {
		return Done[TrustShare]{}, err
	}
	return done(list[0], "market.trust.share_revoked", "trust_share", id, nil)
}

// TrustRead is one look at a share.
type TrustRead struct {
	Action string    `json:"action"`
	ItemID *ids.ID   `json:"item_id"`
	Reader string    `json:"reader"`
	At     time.Time `json:"at"`
}

func (s *Service) trustReads(ctx context.Context, c *Call) (Page[TrustRead], error) {
	id, err := c.ID("share_id")
	if err != nil {
		return Page[TrustRead]{}, err
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT r.action,r.item_id,r.reader,r.at FROM market_trust_reads r JOIN market_trust_shares h ON h.id=r.share_id WHERE h.id=$1 AND h.account_id=$2 ORDER BY r.id DESC LIMIT 200`, id, c.Account)
	if err != nil {
		return Page[TrustRead]{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[TrustRead])
	return pageOf(list), err
}

// SharedPassport is what the holder of a link sees.
type SharedPassport struct {
	Customer  string        `json:"customer_name"`
	Recipient string        `json:"shared_with"`
	Purpose   string        `json:"purpose"`
	ExpiresAt time.Time     `json:"expires_at"`
	Items     []TrustItem   `json:"items"`
	History   []HistoryLine `json:"platform_history"`
	Documents []SharedFile  `json:"documents"`
	Limits    string        `json:"limits"`
}

// SharedFile names a document that may be opened through its own call.
type SharedFile struct {
	ItemID  ids.ID `json:"item_id"`
	MediaID ids.ID `json:"media_id"`
}

// SharedInput opens a share; the document call also names the file.
type SharedInput struct {
	Token   string  `json:"token" schema:"required,min=20,max=200"`
	Reader  string  `json:"reader_name" schema:"required,min=2,max=200"`
	MediaID *ids.ID `json:"media_id"`
}

type share struct {
	id, account ids.ID
	page        SharedPassport
	items       []ids.ID
	history     []string
	documents   bool
}

func (s *Service) openShare(ctx context.Context, tx pgx.Tx, token string) (share, error) {
	var x share
	err := tx.QueryRow(ctx, `SELECT h.id,h.account_id,a.display_name,h.recipient,h.purpose,h.expires_at,h.items,h.history,h.documents FROM market_trust_shares h JOIN domain_accounts a ON a.id=h.account_id AND a.status='ACTIVE' WHERE h.token_hash=$1 AND h.revoked_at IS NULL AND h.expires_at>now() FOR SHARE OF h`, security.SHA256Hex([]byte(token))).
		Scan(&x.id, &x.account, &x.page.Customer, &x.page.Recipient, &x.page.Purpose, &x.page.ExpiresAt, &x.items, &x.history, &x.documents)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("LINK_NOT_VALID", "This link does not work any more. Ask for a new one.")
	}
	return x, err
}

func (s *Service) sharedInput(w http.ResponseWriter, r *http.Request) (SharedInput, error) {
	var in SharedInput
	if err := httpx.DecodeJSON(w, r, &in, 4<<10); err != nil {
		return in, err
	}
	if in.Reader = strings.TrimSpace(in.Reader); len(in.Reader) < 2 || len(in.Reader) > 200 {
		return in, bad("reader_name", "Say who you are. The customer sees who opened this.")
	}
	return in, nil
}

func (s *Service) sharedPassport(w http.ResponseWriter, r *http.Request) {
	in, err := s.sharedInput(w, r)
	var out SharedPassport
	if err == nil {
		err = inTx(r.Context(), s, func(ctx context.Context, tx pgx.Tx) error {
			x, err := s.openShare(ctx, tx, in.Token)
			if err != nil {
				return err
			}
			out = x.page
			out.Limits, out.Documents = trustLimits, []SharedFile{}
			// An item that was challenged, replaced or withdrawn since is gone.
			if out.Items, err = s.trustItems(ctx, tx, `t.account_id=$1 AND t.id=ANY($2) AND t.state IN ('ACTIVE','VERIFIED','EXPIRED','CHALLENGED') ORDER BY t.id`, x.account, x.items); err != nil {
				return err
			}
			if len(x.history) > 0 {
				if out.History, err = s.history(ctx, tx, x.account, x.history); err != nil {
					return err
				}
			}
			if x.documents {
				rows, err := tx.Query(ctx, `SELECT t.id,m FROM market_trust_items t,unnest(t.media) m WHERE t.account_id=$1 AND t.id=ANY($2) AND t.kind NOT IN ('IDENTITY','BUSINESS') AND t.state IN ('ACTIVE','VERIFIED') AND (t.expires_at IS NULL OR t.expires_at>now())`, x.account, x.items)
				if err != nil {
					return err
				}
				if out.Documents, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SharedFile]); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `INSERT INTO market_trust_reads(id,share_id,action,reader) VALUES($1,$2,'OPENED',$3)`, ids.New(), x.id, in.Reader)
			return err
		})
	}
	private(w)
	s.reply(w, r, out, err)
}

// FileLink opens one file for a few minutes.
type FileLink struct {
	Media   ids.ID    `json:"media_id"`
	URL     string    `json:"url"`
	Method  string    `json:"method" schema:"enum=GET"`
	Expires time.Time `json:"expires_at"`
	Size    string    `json:"size" schema:"enum=ORIGINAL|THUMBNAIL|SMALL|LARGE"`
	Marked  bool      `json:"marked"`
}

// handedOver is a link for somebody who is not the owner of a document. A
// picture says when it was opened and by whom or for which opening, so that a
// copy that travels on can be traced. No name is written on it.
func (s *Service) handedOver(ctx context.Context, media, reader ids.ID) (json.RawMessage, error) {
	ref := reader.String()
	return s.RT.MediaCopy(ctx, media, "VIEW", "", "Shared copy "+s.RT.Now().UTC().Format("2006-01-02 15:04")+" UTC / "+strings.ToUpper(ref[len(ref)-8:]))
}

// sharedDocument gives a link of a few minutes to one file. Identity papers
// are never handed on: the result of their check is what is shared.
func (s *Service) sharedDocument(w http.ResponseWriter, r *http.Request) {
	in, err := s.sharedInput(w, r)
	if err == nil && in.MediaID == nil {
		err = bad("media_id", "Name the document.")
	}
	var link json.RawMessage
	opening := ids.New()
	if err == nil {
		err = inTx(r.Context(), s, func(ctx context.Context, tx pgx.Tx) error {
			x, err := s.openShare(ctx, tx, in.Token)
			if err != nil {
				return err
			}
			var item ids.ID
			err = tx.QueryRow(ctx, `SELECT id FROM market_trust_items WHERE account_id=$1 AND id=ANY($2) AND $3=ANY(media) AND $4 AND kind NOT IN ('IDENTITY','BUSINESS') AND state IN ('ACTIVE','VERIFIED') AND (expires_at IS NULL OR expires_at>now()) LIMIT 1`, x.account, x.items, *in.MediaID, x.documents).Scan(&item)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperrors.NotFound("NOT_FOUND", "This document is not shared with you.")
			}
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO market_trust_reads(id,share_id,action,item_id,reader) VALUES($1,$2,'DOCUMENT_LINK',$3,$4)`, opening, x.id, item, in.Reader)
			return err
		})
	}
	if err == nil {
		link, err = s.handedOver(r.Context(), *in.MediaID, opening)
	}
	private(w)
	s.reply(w, r, link, err)
}
