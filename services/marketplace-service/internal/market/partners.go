package market

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Finance and insurance come from licensed partners. Marketplace shows terms,
// asks with the customer's consent and repeats the partner's decision. It is
// not a lender or an insurer, and an owner or a seller learns at most whether
// the financing condition is met.

// PartnerConsent is the text the customer agrees to before anything is sent.
const PartnerConsent = "2026-12-partner-request"

var (
	financeKinds   = []string{"INSTALMENT_RENT", "RENT_ADVANCE", "RENT_GUARANTEE", "DEPOSIT_SUPPORT", "MOVING_COSTS", "MORTGAGE"}
	insuranceKinds = []string{"TENANT_CONTENTS", "RENTER_LIABILITY", "RENT_PROTECTION", "DEPOSIT_PROTECTION", "EMERGENCY_ACCOMMODATION", "TITLE_RISK", "BUILDING", "MORTGAGE_PROTECTION", "TRANSACTION", "PROPERTY_CONDITION", "TRAVEL", "CANCELLATION", "GUEST_DAMAGE", "PERSONAL_PROPERTY"}
	partnerScopes  = []string{"IDENTITY", "CONTACT", "INCOME", "TRANSACTION", "DOCUMENTS"}
)

// ProductTerms are complete: what is not stated cannot be charged.
type ProductTerms struct {
	MinAmount int64 `json:"min_amount_minor" schema:"min=0"`
	MaxAmount int64 `json:"max_amount_minor" schema:"min=0"`
	MinMonths int   `json:"min_months" schema:"required,min=1,max=480"`
	MaxMonths int   `json:"max_months" schema:"required,min=1,max=480"`
	// Finance.
	AnnualRate int    `json:"annual_rate_bps" schema:"min=0,max=20000"`
	Fee        int64  `json:"fee_minor" schema:"min=0"`
	FeeRate    int    `json:"fee_bps" schema:"min=0,max=5000"`
	Deposit    int    `json:"required_deposit_bps" schema:"min=0,max=10000"`
	Early      string `json:"early_settlement" schema:"max=1000"`
	Missed     string `json:"missed_payment" schema:"max=1000"`
	// Insurance.
	Cover       int64    `json:"cover_minor" schema:"min=0"`
	Premium     int64    `json:"monthly_premium_minor" schema:"min=0"`
	Excess      int64    `json:"excess_minor" schema:"min=0"`
	Covers      []string `json:"covers" schema:"items=30"`
	Exclusions  []string `json:"exclusions" schema:"items=30"`
	Beneficiary string   `json:"beneficiary" schema:"max=300"`
	Claims      string   `json:"how_to_claim" schema:"max=1000"`

	Eligibility []string `json:"eligibility" schema:"items=30"`
	Documents   []string `json:"documents" schema:"items=30"`
}

func (t ProductTerms) check(area string) error {
	if t.MinMonths < 1 || t.MaxMonths < t.MinMonths || t.MaxMonths > 480 || t.MaxAmount < t.MinAmount || t.MinAmount < 0 || len(t.Eligibility) == 0 {
		return apperrors.InvalidRequest("State the amounts, the months and who can ask.")
	}
	if area == "FINANCE" && (t.MaxAmount == 0 || t.AnnualRate < 0 || t.Fee < 0 || t.FeeRate < 0 || len(t.Early) < 5 || len(t.Missed) < 5 || t.Premium != 0) {
		return apperrors.InvalidRequest("A finance product states its amounts, rate and fees, what early settlement costs and what happens after a missed payment.")
	}
	if area == "INSURANCE" && (t.Cover <= 0 || t.Premium <= 0 || t.Excess < 0 || len(t.Covers) == 0 || len(t.Exclusions) == 0 || len(t.Beneficiary) < 3 || len(t.Claims) < 5 || t.AnnualRate != 0 || t.Fee != 0 || t.FeeRate != 0) {
		return apperrors.InvalidRequest("An insurance product states cover, premium, excess, what is covered, what is excluded, who benefits and how to claim.")
	}
	return nil
}

// PartnerProduct is one product with its provider.
type PartnerProduct struct {
	ID       ids.ID       `json:"id"`
	Area     string       `json:"area" schema:"enum=FINANCE|INSURANCE"`
	Kind     string       `json:"kind"`
	Title    string       `json:"title"`
	Currency string       `json:"currency"`
	Terms    ProductTerms `json:"terms"`
	Partner  string       `json:"partner"`
	Licence  string       `json:"licence"`
	Checked  string       `json:"licence_checked_on"`
	Until    string       `json:"valid_until"`
	// CanApply is false while the partner is not connected: its terms can be
	// read and compared, and nothing can be sent.
	CanApply bool   `json:"can_apply"`
	Notice   string `json:"notice"`
	Country  string `json:"country"`
	gateway  string
	partner  ids.ID
}

const productFields = `p.id,o.area,p.kind,p.title,p.currency,p.terms,o.name,o.licence_body||' '||o.licence_number,o.licence_checked_on::text,least(p.valid_until,o.licence_until)::text,o.country_code,o.gateway,o.id`

func (s *Service) products(ctx context.Context, q database.Querier, where string, args ...any) ([]PartnerProduct, error) {
	rows, err := q.Query(ctx, `SELECT `+productFields+` FROM market_partner_products p JOIN market_partners o ON o.id=p.partner_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (PartnerProduct, error) {
		var v PartnerProduct
		err := row.Scan(&v.ID, &v.Area, &v.Kind, &v.Title, &v.Currency, &v.Terms, &v.Partner, &v.Licence, &v.Checked, &v.Until, &v.Country, &v.gateway, &v.partner)
		v.CanApply = s.Partners[v.gateway] != nil
		v.Notice = "Optional. The partner decides, not Marketplace and not the owner or the seller."
		return v, err
	})
}

// onOffer is what a customer can see: live terms of a partner whose licence
// was checked and still stands.
const onOffer = `p.state='LIVE' AND o.state='ACTIVE' AND p.valid_until>=current_date AND o.licence_until>=current_date`

func (s *Service) partnerProducts(area string) func(context.Context, *Call) (Page[PartnerProduct], error) {
	return func(ctx context.Context, c *Call) (Page[PartnerProduct], error) {
		kind, currency := strings.ToUpper(c.Q("kind")), strings.ToUpper(c.Q("currency"))
		if kind != "" && !slices.Contains(append(slices.Clone(financeKinds), insuranceKinds...), kind) {
			return Page[PartnerProduct]{}, bad("kind", "Choose one of "+strings.Join(append(slices.Clone(financeKinds), insuranceKinds...), ", ")+".")
		}
		list, err := s.products(ctx, s.RT.Pool, onOffer+` AND o.area=$1 AND ($2='' OR p.kind=$2) AND ($3='' OR p.currency=$3) ORDER BY p.kind,p.id LIMIT 200`, area, kind, currency)
		return pageOf(list), err
	}
}

// IllustrationInput asks what up to six products would cost.
type IllustrationInput struct {
	Products []ids.ID `json:"product_ids" schema:"required,items=6"`
	Amount   int64    `json:"amount_minor" schema:"required,min=1"`
	Months   int      `json:"months" schema:"required,min=1,max=480"`
}

// Illustration is a calculation and no offer. The monthly amount never stands
// without the total.
type Illustration struct {
	Product  PartnerProduct `json:"product"`
	Fits     bool           `json:"fits"`
	Reasons  []string       `json:"reasons"`
	Borrowed int64          `json:"borrowed_minor"`
	Deposit  int64          `json:"required_deposit_minor"`
	Monthly  int64          `json:"monthly_minor"`
	Last     int64          `json:"last_instalment_minor"`
	Months   int            `json:"months"`
	Interest int64          `json:"interest_minor"`
	Fees     int64          `json:"fees_minor"`
	Total    int64          `json:"total_cost_minor"`
	Extra    int64          `json:"cost_above_amount_minor"`
	Notice   string         `json:"notice"`
}

// illustrate works in whole minor units: every instalment is rounded up and
// the last one settles the rest, so that the parts always add up.
func illustrate(p PartnerProduct, amount int64, months int) Illustration {
	t := p.Terms
	out := Illustration{Product: p, Months: months, Reasons: []string{}, Notice: "A calculation and not an offer. The partner decides about terms and eligibility."}
	if months < t.MinMonths || months > t.MaxMonths {
		out.Reasons = append(out.Reasons, fmt.Sprintf("Between %d and %d months.", t.MinMonths, t.MaxMonths))
	}
	if p.Area == "INSURANCE" {
		if amount > t.Cover {
			out.Reasons = append(out.Reasons, "The cover is lower than the amount.")
		}
		out.Monthly, out.Last, out.Total = t.Premium, t.Premium, t.Premium*int64(months)
		out.Extra, out.Fits = out.Total, len(out.Reasons) == 0
		return out
	}
	out.Deposit = (amount*int64(t.Deposit) + 9999) / 10000
	left := amount - out.Deposit
	if left < t.MinAmount || left > t.MaxAmount || left < 1 {
		out.Reasons = append(out.Reasons, "The amount is outside what the partner finances.")
	}
	out.Fits = len(out.Reasons) == 0
	if left < 1 {
		return out
	}
	out.Borrowed, out.Fees = left, t.Fee+(left*int64(t.FeeRate)+9999)/10000
	rate := float64(t.AnnualRate) / 120000
	out.Monthly = (left + int64(months) - 1) / int64(months)
	if rate > 0 {
		out.Monthly = int64(math.Ceil(float64(left) * rate / (1 - math.Pow(1+rate, -float64(months)))))
	}
	for i := 1; i <= months; i++ {
		interest := int64(math.Round(float64(left) * rate))
		pay := min(out.Monthly, left+interest)
		if i == months {
			pay = left + interest
		}
		out.Interest += interest
		left += interest - pay
		out.Last = pay
	}
	out.Extra = out.Interest + out.Fees
	out.Total = amount + out.Extra
	return out
}

func (s *Service) illustrations(ctx context.Context, _ *Call, in IllustrationInput) (Page[Illustration], error) {
	if in.Amount > 1_000_000_000_000_00 {
		return Page[Illustration]{}, bad("amount_minor", "The amount is too high.")
	}
	list, err := s.products(ctx, s.RT.Pool, onOffer+` AND p.id=ANY($1) ORDER BY p.id`, in.Products)
	if err != nil {
		return Page[Illustration]{}, err
	}
	if len(list) == 0 {
		return Page[Illustration]{}, apperrors.NotFound("PRODUCT_NOT_FOUND", "These products are not offered.")
	}
	out := make([]Illustration, 0, len(list))
	for _, p := range list {
		if p.Currency != list[0].Currency {
			return Page[Illustration]{}, apperrors.InvalidRequest("Compare products of one currency.")
		}
		out = append(out, illustrate(p, in.Amount, in.Months))
	}
	return pageOf(out), nil
}

// ---------------------------------------------------------------- requests

// PartnerOffer is the partner's binding offer or the policy, word for word.
type PartnerOffer struct {
	Amount   int64  `json:"amount_minor"`
	Months   int    `json:"months"`
	Monthly  int64  `json:"monthly_minor"`
	Fees     int64  `json:"fees_minor"`
	Total    int64  `json:"total_cost_minor"`
	Terms    string `json:"terms"`
	Expires  string `json:"expires_on"`
	StartsOn string `json:"starts_on"`
	EndsOn   string `json:"ends_on"`
	Document string `json:"document_reference"`
}

// PartnerDue is one instalment as the partner booked it.
type PartnerDue struct {
	On     string `json:"on"`
	Amount int64  `json:"amount_minor"`
	State  string `json:"state" schema:"enum=DUE|PAID|MISSED|WAIVED"`
}

// PartnerClaim is a claim as the insurer sees it.
type PartnerClaim struct {
	Reference string `json:"reference"`
	Incident  string `json:"incident_on"`
	State     string `json:"state"`
	Decision  string `json:"decision"`
	Payout    int64  `json:"payout_minor"`
}

// PartnerView is all that a partner says about a request.
type PartnerView struct {
	Reference string         `json:"reference"`
	State     string         `json:"state"`
	Message   string         `json:"message"`
	Offer     *PartnerOffer  `json:"offer"`
	Schedule  []PartnerDue   `json:"schedule"`
	Settle    *int64         `json:"early_settlement_minor"`
	Claims    []PartnerClaim `json:"claims"`
}

var partnerStates = []string{"SUBMITTED", "NEED_INFORMATION", "OFFERED", "ACCEPTED", "ACTIVE", "SETTLED", "EXPIRED", "DECLINED", "WITHDRAWN"}

func (v PartnerView) valid() bool {
	if v.Reference == "" || len(v.Reference) > 200 || !slices.Contains(partnerStates, v.State) || len(v.Message) > 4000 || len(v.Schedule) > 480 || len(v.Claims) > 100 {
		return false
	}
	// An offer without its total cost is never shown.
	return v.State != "OFFERED" || v.Offer != nil && v.Offer.Total > 0 && v.Offer.Months > 0
}

// PartnerAsk is all that leaves Marketplace for a new request: the parts the
// customer agreed to, and no more.
type PartnerAsk struct {
	Request  ids.ID   `json:"request_id"`
	Product  ids.ID   `json:"product_id"`
	Kind     string   `json:"kind"`
	Amount   int64    `json:"amount_minor"`
	Currency string   `json:"currency"`
	Months   int      `json:"months"`
	Consent  string   `json:"consent_version"`
	Scopes   []string `json:"scopes"`
	Name     string   `json:"name,omitempty"`
	Email    string   `json:"email,omitempty"`
	Phone    string   `json:"phone,omitempty"`
	Income   int64    `json:"monthly_income_minor,omitempty"`
	About    string   `json:"about,omitempty"`
	Files    []string `json:"documents,omitempty"`
}

// PartnerAct is a later step of the customer.
type PartnerAct struct {
	Action   string   `json:"action"`
	Text     string   `json:"text,omitempty"`
	Incident string   `json:"incident_on,omitempty"`
	Files    []string `json:"documents,omitempty"`
}

// Partner is the connection to one partner. There is none by default: without
// an agreement and credentials nothing can be asked.
type Partner interface {
	Ask(ctx context.Context, key string, in PartnerAsk) (PartnerView, error)
	Read(ctx context.Context, reference string) (PartnerView, error)
	Act(ctx context.Context, reference, key string, in PartnerAct) (PartnerView, error)
}

// PartnerGateway speaks to a partner over HTTPS. Every call is signed with
// the secret of that partner.
type PartnerGateway struct {
	URL, Secret string
	Client      *http.Client
}

// LoadPartners reads {"name":{"url":"https://…","secret":"…"}}. Empty means
// that no partner is connected.
func LoadPartners(raw string) (map[string]Partner, error) {
	out := map[string]Partner{}
	if raw == "" {
		return out, nil
	}
	var in map[string]struct {
		URL    string `json:"url"`
		Secret string `json:"secret"`
	}
	if json.Unmarshal([]byte(raw), &in) != nil {
		return nil, errors.New("the partner connections are not valid JSON")
	}
	for name, v := range in {
		u, err := url.Parse(v.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || len(v.Secret) < 32 || name == "" {
			return nil, fmt.Errorf("partner connection %q needs an https address and a secret of at least 32 characters", name)
		}
		out[name] = &PartnerGateway{URL: strings.TrimSuffix(v.URL, "/"), Secret: v.Secret, Client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	}
	return out, nil
}

func (g *PartnerGateway) do(ctx context.Context, method, path, key string, body any) (PartnerView, error) {
	var out PartnerView
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return out, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, g.URL+path, bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	at := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(g.Secret))
	_, _ = mac.Write([]byte(at + "\n" + method + "\n" + path + "\n" + key + "\n" + string(raw)))
	req.Header.Set("X-Signature-Time", at)
	req.Header.Set("X-Signature", hex.EncodeToString(mac.Sum(nil)))
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	unavailable := apperrors.Unavailable("The partner does not answer. Nothing was changed; try again later.")
	res, err := g.Client.Do(req)
	if err != nil {
		return out, unavailable
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case err != nil || res.StatusCode >= 500 || res.StatusCode >= 300 && res.StatusCode < 400 || res.StatusCode == 401 || res.StatusCode == 403:
		return out, unavailable
	case res.StatusCode >= 400:
		return out, apperrors.Conflict("PARTNER_REFUSED", "The partner does not take this step.")
	case json.Unmarshal(data, &out) != nil || !out.valid():
		return PartnerView{}, unavailable
	}
	return out, nil
}

// Ask sends a new request.
func (g *PartnerGateway) Ask(ctx context.Context, key string, in PartnerAsk) (PartnerView, error) {
	return g.do(ctx, http.MethodPost, "/requests", key, in)
}

// Read asks for the present state.
func (g *PartnerGateway) Read(ctx context.Context, reference string) (PartnerView, error) {
	return g.do(ctx, http.MethodGet, "/requests/"+url.PathEscape(reference), "", nil)
}

// Act passes a step of the customer on.
func (g *PartnerGateway) Act(ctx context.Context, reference, key string, in PartnerAct) (PartnerView, error) {
	return g.do(ctx, http.MethodPost, "/requests/"+url.PathEscape(reference)+"/actions", key, in)
}

// PartnerStep is one entry of the history.
type PartnerStep struct {
	Actor  string    `json:"actor" schema:"enum=CUSTOMER|PARTNER|PLATFORM"`
	Action string    `json:"action"`
	State  string    `json:"state"`
	Note   string    `json:"note"`
	At     time.Time `json:"at"`
}

// PartnerRequest is one application or policy of the customer.
type PartnerRequest struct {
	ID       ids.ID         `json:"id"`
	Product  PartnerProduct `json:"product"`
	Record   *ids.ID        `json:"record_id"`
	Amount   int64          `json:"amount_minor"`
	Months   int            `json:"months"`
	Scopes   []string       `json:"scopes"`
	Consent  time.Time      `json:"consent_at"`
	Ended    *time.Time     `json:"consent_ended_at"`
	Tell     bool           `json:"tell_holder"`
	State    string         `json:"state" schema:"enum=SUBMITTED|NEED_INFORMATION|OFFERED|ACCEPTED|ACTIVE|SETTLED|EXPIRED|DECLINED|WITHDRAWN"`
	Partner  PartnerView    `json:"partner_says"`
	Actions  []string       `json:"next_actions"`
	Version  int64          `json:"version"`
	Checked  time.Time      `json:"read_from_partner_at"`
	Created  time.Time      `json:"created_at"`
	Steps    []PartnerStep  `json:"steps"`
	account  ids.ID
	told     string
	product  ids.ID
	provider Partner
}

func (r PartnerRequest) next() []string {
	insurance := r.Product.Area == "INSURANCE"
	var out []string
	switch r.State {
	case "SUBMITTED":
		out = []string{"WITHDRAW"}
	case "NEED_INFORMATION":
		out = []string{"ANSWER", "WITHDRAW"}
	case "OFFERED":
		out = []string{"ACCEPT", "WITHDRAW"}
	case "ACCEPTED":
		out = []string{"DISPUTE"}
	case "ACTIVE":
		out = []string{"SETTLE_EARLY", "REPORT_DIFFICULTY", "DISPUTE"}
		if insurance {
			out = []string{"CLAIM", "ADD_EVIDENCE", "CANCEL_POLICY", "COMPLAIN"}
		}
	case "EXPIRED":
		if insurance {
			// The insurer decides about an incident of the insured time.
			out = []string{"CLAIM", "ADD_EVIDENCE", "COMPLAIN"}
		}
	case "SETTLED", "DECLINED":
		out = []string{"DISPUTE"}
		if insurance {
			out = []string{"COMPLAIN"}
		}
	}
	if r.Ended == nil && r.State != "WITHDRAWN" {
		out = append(out, "END_CONSENT")
	}
	return append([]string{}, out...)
}

func (s *Service) partnerRequests(ctx context.Context, q database.Querier, where string, args ...any) ([]PartnerRequest, error) {
	rows, err := q.Query(ctx, `SELECT r.id,r.record_id,r.amount_minor,r.months,r.scopes,r.consent_at,r.consent_ended_at,r.tell_holder,r.state,r.view,r.version,r.checked_at,r.created_at,r.account_id,r.told,r.product_id FROM market_partner_requests r WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (PartnerRequest, error) {
		var v PartnerRequest
		return v, row.Scan(&v.ID, &v.Record, &v.Amount, &v.Months, &v.Scopes, &v.Consent, &v.Ended, &v.Tell, &v.State, &v.Partner, &v.Version, &v.Checked, &v.Created, &v.account, &v.told, &v.product)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		p, err := s.products(ctx, q, `p.id=$1`, list[i].product)
		if err != nil {
			return nil, err
		}
		list[i].Product, list[i].provider = p[0], s.Partners[p[0].gateway]
		list[i].Actions, list[i].Steps = list[i].next(), []PartnerStep{}
	}
	return list, nil
}

func (s *Service) partnerRequest(ctx context.Context, q database.Querier, account, id ids.ID) (PartnerRequest, error) {
	list, err := s.partnerRequests(ctx, q, `r.id=$1 AND r.account_id=$2`, id, account)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("REQUEST_NOT_FOUND", "There is no such request.")
	}
	if err != nil {
		return PartnerRequest{}, err
	}
	out := list[0]
	rows, err := q.Query(ctx, `SELECT actor,action,state,note,at FROM market_partner_steps WHERE request_id=$1 ORDER BY id`, id)
	if err != nil {
		return out, err
	}
	out.Steps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PartnerStep])
	return out, err
}

func (s *Service) myPartnerRequests(ctx context.Context, c *Call) (Page[PartnerRequest], error) {
	list, err := s.partnerRequests(ctx, s.RT.Pool, `r.account_id=$1 ORDER BY r.id DESC LIMIT 100`, c.Account)
	return pageOf(list), err
}

// onePartnerRequest reads the partner again. If it does not answer, the last
// known state stands with the time it was read.
func (s *Service) onePartnerRequest(ctx context.Context, c *Call) (PartnerRequest, error) {
	id, err := c.ID("id")
	if err != nil {
		return PartnerRequest{}, err
	}
	r, err := s.partnerRequest(ctx, s.RT.Pool, c.Account, id)
	if err != nil || s.RT.Now().Sub(r.Checked) < 30*time.Second {
		return r, err
	}
	if err = s.refreshPartner(ctx, r); err != nil {
		s.RT.Log.Warn("partner request not refreshed", "code", apperrors.CodeOf(err))
		return r, nil
	}
	return s.partnerRequest(ctx, s.RT.Pool, c.Account, id)
}

// PartnerRequestInput asks a partner. scopes and consent_version are the
// customer's consent; tell_holder lets the owner or seller know whether the
// condition is met, and nothing more.
type PartnerRequestInput struct {
	Product ids.ID   `json:"product_id" schema:"required"`
	Record  *ids.ID  `json:"record_id"`
	Amount  int64    `json:"amount_minor" schema:"required,min=1"`
	Months  int      `json:"months" schema:"required,min=1,max=480"`
	Scopes  []string `json:"scopes" schema:"required,items=5"`
	Consent string   `json:"consent_version" schema:"required"`
	Tell    bool     `json:"tell_holder"`
	Income  int64    `json:"monthly_income_minor" schema:"min=0"`
	Files   []ids.ID `json:"documents" schema:"items=10"`
}

type asked struct {
	id   ids.ID
	view PartnerView
}

var errNotConnected = apperrors.New(http.StatusServiceUnavailable, "PARTNER_NOT_CONNECTED", "This partner cannot be asked through Marketplace yet. Nothing was sent.")

func (s *Service) askPartner(ctx context.Context, c *Call, in PartnerRequestInput, key string) (asked, error) {
	if in.Consent != PartnerConsent {
		return asked{}, apperrors.InvalidRequest("Read and agree to the present consent text " + PartnerConsent + " first.")
	}
	for i, x := range in.Scopes {
		if !slices.Contains(partnerScopes, x) || slices.Contains(in.Scopes[:i], x) {
			return asked{}, bad("scopes", "Choose from "+strings.Join(partnerScopes, ", ")+".")
		}
	}
	has := func(x string) bool { return slices.Contains(in.Scopes, x) }
	if in.Income > 0 && !has("INCOME") || len(in.Files) > 0 && !has("DOCUMENTS") || in.Record != nil && !has("TRANSACTION") {
		return asked{}, apperrors.New(http.StatusForbidden, "CONSENT_REQUIRED", "Agree to share income, documents or the transaction before you add them.")
	}
	if in.Tell && in.Record == nil {
		return asked{}, apperrors.InvalidRequest("Name the record whose owner or seller may be told.")
	}
	list, err := s.products(ctx, s.RT.Pool, onOffer+` AND p.id=$1`, in.Product)
	if err != nil {
		return asked{}, err
	}
	if len(list) == 0 {
		return asked{}, apperrors.NotFound("PRODUCT_NOT_FOUND", "This product is not offered.")
	}
	p := list[0]
	if v := illustrate(p, in.Amount, in.Months); !v.Fits {
		return asked{}, apperrors.Conflict("PRODUCT_DOES_NOT_FIT", strings.Join(v.Reasons, " "))
	}
	partner := s.Partners[p.gateway]
	if partner == nil {
		return asked{}, errNotConnected
	}
	out := asked{id: ids.New()}
	ask := PartnerAsk{Request: out.id, Product: p.ID, Kind: p.Kind, Amount: in.Amount, Currency: p.Currency, Months: in.Months, Consent: in.Consent, Scopes: in.Scopes, Income: in.Income}
	if in.Record != nil {
		r, err := s.record(ctx, s.RT.Pool, c.Account, *in.Record)
		if err != nil {
			return asked{}, err
		}
		ask.About = r.Family + ": " + r.Title
	}
	var name, email, phone string
	if err = s.RT.Pool.QueryRow(ctx, `SELECT coalesce(display_name,''),coalesce(email,''),coalesce(phone,'') FROM domain_accounts WHERE id=$1`, c.Account).Scan(&name, &email, &phone); err != nil {
		return asked{}, err
	}
	if has("IDENTITY") {
		ask.Name = name
	}
	if has("CONTACT") {
		ask.Email, ask.Phone = email, phone
	}
	if ask.Files, err = s.partnerFiles(ctx, c.Account, in.Files); err != nil {
		return asked{}, err
	}
	out.view, err = partner.Ask(ctx, key, ask)
	if err == nil && !out.view.valid() {
		err = apperrors.Unavailable("The partner's answer could not be read.")
	}
	return out, err
}

// partnerFiles are links of a few minutes to clean files of the customer.
func (s *Service) partnerFiles(ctx context.Context, account ids.ID, files []ids.ID) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if err := s.RT.VerifyEvidence(ctx, account, files); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		raw, err := s.RT.MediaLink(ctx, f, "PARTNER_REQUEST")
		if err != nil {
			return nil, err
		}
		var link struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(raw, &link) != nil || link.URL == "" {
			return nil, apperrors.Unavailable("A document cannot be shared at the moment.")
		}
		out = append(out, link.URL)
	}
	return out, nil
}

func (s *Service) partnerStep(ctx context.Context, tx pgx.Tx, id ids.ID, actor, action, state, note string) error {
	_, err := tx.Exec(ctx, `INSERT INTO market_partner_steps(id,request_id,actor,action,state,note,at) VALUES($1,$2,$3,$4,$5,left($6,2000),$7)`, ids.New(), id, actor, action, state, note, s.RT.Now())
	return err
}

func (s *Service) keepPartnerRequest(ctx context.Context, tx pgx.Tx, c *Call, in PartnerRequestInput, a asked) (Done[PartnerRequest], error) {
	now := s.RT.Now()
	_, err := tx.Exec(ctx, `INSERT INTO market_partner_requests(id,account_id,product_id,record_id,amount_minor,months,scopes,consent_version,consent_at,tell_holder,partner_reference,state,view,checked_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$9,$9,$9)`,
		a.id, c.Account, in.Product, in.Record, in.Amount, in.Months, in.Scopes, in.Consent, now, in.Tell, a.view.Reference, a.view.State, a.view)
	if database.IsUniqueViolation(err, "market_partner_requests_once") {
		err = apperrors.Conflict("REQUEST_EXISTS", "You asked for this already.")
	}
	if err == nil {
		err = s.partnerStep(ctx, tx, a.id, "CUSTOMER", "ASKED", a.view.State, "Agreed to share: "+strings.Join(in.Scopes, ", "))
	}
	var out PartnerRequest
	if err == nil {
		out, err = s.partnerRequest(ctx, tx, c.Account, a.id)
	}
	if err != nil {
		return Done[PartnerRequest]{}, err
	}
	return done(out, "market.partner_request.asked", "partner_request", a.id, map[string]any{"kind": out.Product.Kind, "scopes": in.Scopes, "consent_version": in.Consent})
}

// PartnerActionInput is a step of the customer. CLAIM names the day of the
// incident; whether it is covered is the insurer's decision alone.
type PartnerActionInput struct {
	Version  int64    `json:"version" schema:"required"`
	Action   string   `json:"action" schema:"required,enum=ANSWER|ACCEPT|WITHDRAW|SETTLE_EARLY|REPORT_DIFFICULTY|DISPUTE|CLAIM|ADD_EVIDENCE|CANCEL_POLICY|COMPLAIN|END_CONSENT"`
	Text     string   `json:"text" schema:"max=4000"`
	Incident string   `json:"incident_on"`
	Files    []ids.ID `json:"documents" schema:"items=10"`
}

func (s *Service) actOnPartner(ctx context.Context, c *Call, in PartnerActionInput, key string) (PartnerView, error) {
	id, err := c.ID("id")
	if err != nil {
		return PartnerView{}, err
	}
	r, err := s.partnerRequest(ctx, s.RT.Pool, c.Account, id)
	if err != nil {
		return PartnerView{}, err
	}
	if r.Version != in.Version || !slices.Contains(r.Actions, in.Action) {
		return PartnerView{}, apperrors.Conflict("REQUEST_CHANGED", "Read the request again; this step is not possible now.")
	}
	if in.Action == "ACCEPT" || in.Action == "SETTLE_EARLY" {
		if err = s.confirmed(ctx, c); err != nil {
			return PartnerView{}, err
		}
	}
	if slices.Contains([]string{"ANSWER", "DISPUTE", "CLAIM", "COMPLAIN", "REPORT_DIFFICULTY"}, in.Action) && len(strings.TrimSpace(in.Text)) < 3 {
		return PartnerView{}, bad("text", "Describe it in your words.")
	}
	if in.Action == "CLAIM" {
		day, err := time.Parse(time.DateOnly, in.Incident)
		if err != nil || day.After(s.RT.Now()) {
			return PartnerView{}, bad("incident_on", "Name the day of the incident.")
		}
	} else if in.Incident != "" {
		return PartnerView{}, bad("incident_on", "Only a claim names an incident.")
	}
	if len(in.Files) > 0 && (r.Ended != nil || !slices.Contains(r.Scopes, "DOCUMENTS")) {
		return PartnerView{}, apperrors.New(http.StatusForbidden, "CONSENT_REQUIRED", "You did not agree to share documents with this partner.")
	}
	if r.provider == nil {
		if in.Action == "END_CONSENT" {
			// Ending the consent never depends on the partner.
			return r.Partner, nil
		}
		return PartnerView{}, errNotConnected
	}
	files, err := s.partnerFiles(ctx, c.Account, in.Files)
	if err != nil {
		return PartnerView{}, err
	}
	v, err := r.provider.Act(ctx, r.Partner.Reference, key, PartnerAct{Action: in.Action, Text: strings.TrimSpace(in.Text), Incident: in.Incident, Files: files})
	if err != nil && in.Action == "END_CONSENT" {
		return r.Partner, nil
	}
	if err == nil && (!v.valid() || v.Reference != r.Partner.Reference) {
		err = apperrors.Unavailable("The partner's answer could not be read.")
	}
	return v, err
}

func (s *Service) keepPartnerAction(ctx context.Context, tx pgx.Tx, c *Call, in PartnerActionInput, v PartnerView) (Done[PartnerRequest], error) {
	id, err := c.ID("id")
	if err != nil {
		return Done[PartnerRequest]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_partner_requests SET state=$4,view=$5,checked_at=$6,updated_at=$6,version=version+1,consent_ended_at=CASE WHEN $7 THEN coalesce(consent_ended_at,$6) ELSE consent_ended_at END WHERE id=$1 AND account_id=$2 AND version=$3`,
		id, c.Account, in.Version, v.State, v, s.RT.Now(), in.Action == "END_CONSENT" || in.Action == "WITHDRAW")
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("REQUEST_CHANGED", "Read the request again.")
	}
	if err == nil {
		err = s.partnerStep(ctx, tx, id, "CUSTOMER", in.Action, v.State, in.Text)
	}
	var out PartnerRequest
	if err == nil {
		out, err = s.partnerRequest(ctx, tx, c.Account, id)
	}
	if err != nil {
		return Done[PartnerRequest]{}, err
	}
	return done(out, "market.partner_request.step", "partner_request", id, map[string]any{"action": in.Action, "state": v.State})
}

// refreshPartner reads the partner and keeps what changed.
func (s *Service) refreshPartner(ctx context.Context, r PartnerRequest) error {
	if r.provider == nil {
		return errNotConnected
	}
	v, err := r.provider.Read(ctx, r.Partner.Reference)
	if err != nil {
		return err
	}
	if !v.valid() || v.Reference != r.Partner.Reference {
		return apperrors.Unavailable("The partner's answer could not be read.")
	}
	return pgx.BeginFunc(ctx, s.RT.Pool, func(tx pgx.Tx) error {
		before, _ := json.Marshal(r.Partner)
		after, _ := json.Marshal(v)
		if bytes.Equal(before, after) {
			_, err := tx.Exec(ctx, `UPDATE market_partner_requests SET checked_at=$2 WHERE id=$1`, r.ID, s.RT.Now())
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE market_partner_requests SET state=$3,view=$4,checked_at=$5,updated_at=$5,version=version+1 WHERE id=$1 AND version=$2`, r.ID, r.Version, v.State, v, s.RT.Now())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err = s.partnerStep(ctx, tx, r.ID, "PARTNER", "UPDATED", v.State, v.Message); err != nil {
			return err
		}
		kind := "UPDATE"
		if v.State == "OFFERED" || v.State == "NEED_INFORMATION" {
			kind = "ACTION_NEEDED"
		}
		return raise(ctx, tx, r.account, kind, "partner:"+r.ID.String()+":"+itoa(r.Version+1), nil, "partner_request", &r.ID, r.Product.Title, map[string]any{"state": v.State, "previous_state": r.State}, true)
	})
}

// condition is all that an owner or a seller may learn.
func (r PartnerRequest) condition() string {
	switch {
	case !r.Tell || r.Record == nil:
		return ""
	case r.Ended != nil || r.State == "WITHDRAWN":
		return "NO_LONGER_SHARED"
	case r.State == "ACCEPTED" || r.State == "ACTIVE" || r.State == "SETTLED":
		return "MET"
	case r.State == "DECLINED" || r.State == "EXPIRED":
		return "NOT_MET"
	}
	return "PENDING"
}

// SweepPartners reads open requests again and tells an owner or seller the
// status that the customer agreed to share.
func (s *Service) SweepPartners(ctx context.Context) error {
	list, err := s.partnerRequests(ctx, s.RT.Pool, `r.state NOT IN ('SETTLED','DECLINED','WITHDRAWN') AND r.consent_ended_at IS NULL AND r.checked_at<$1 ORDER BY r.checked_at LIMIT 20`, s.RT.Now().Add(-10*time.Minute))
	if err != nil {
		return err
	}
	for _, r := range list {
		if r.provider == nil {
			continue
		}
		if e := s.refreshPartner(ctx, r); e != nil {
			s.RT.Log.Warn("partner request not refreshed", "code", apperrors.CodeOf(e))
			if _, err = s.RT.Pool.Exec(ctx, `UPDATE market_partner_requests SET checked_at=checked_at+interval '5 minutes' WHERE id=$1`, r.ID); err != nil {
				return err
			}
		}
	}
	if s.Properties == nil {
		return nil
	}
	if list, err = s.partnerRequests(ctx, s.RT.Pool, `r.tell_holder AND r.record_id IS NOT NULL AND r.told<>CASE WHEN r.consent_ended_at IS NOT NULL OR r.state='WITHDRAWN' THEN 'NO_LONGER_SHARED' WHEN r.state IN ('ACCEPTED','ACTIVE','SETTLED') THEN 'MET' WHEN r.state IN ('DECLINED','EXPIRED') THEN 'NOT_MET' ELSE 'PENDING' END ORDER BY r.updated_at LIMIT 50`); err != nil {
		return err
	}
	for _, r := range list {
		say := r.condition()
		rec, err := s.record(ctx, s.RT.Pool, r.account, *r.Record)
		if err == nil {
			err = s.call(ctx, r.account, ids.Nil, http.MethodPost, deskPrefix+"/financing-status", "financing:"+r.ID.String()+":"+itoa(r.Version), map[string]any{"request_id": r.ID, "source_domain": domainOf(rec.Source), "kind": rec.Kind, "record_id": rec.SourceID, "status": say}, nil)
		}
		if err != nil {
			var e *apperrors.Error
			if !errors.As(err, &e) || e.Status >= 500 {
				s.RT.Log.Warn("financing status not told", "code", apperrors.CodeOf(err))
				continue
			}
			// The record is gone at its source: there is nobody to tell.
		}
		if _, err = s.RT.Pool.Exec(ctx, `UPDATE market_partner_requests SET told=$2 WHERE id=$1`, r.ID, say); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- staff

// PartnerInput records a partner whose licence was checked at its regulator.
type PartnerInput struct {
	Name    string `json:"name" schema:"required,min=2,max=200"`
	Country string `json:"country" schema:"required,min=2,max=2"`
	Area    string `json:"area" schema:"required,enum=FINANCE|INSURANCE"`
	Body    string `json:"licence_body" schema:"required,min=2,max=200"`
	Number  string `json:"licence_number" schema:"required,min=2,max=100"`
	Checked string `json:"licence_checked_on" schema:"required"`
	Until   string `json:"licence_until" schema:"required"`
	Gateway string `json:"gateway" schema:"max=40"`
}

// PartnerRow is a partner as staff see it.
type PartnerRow struct {
	ID ids.ID `json:"id"`
	PartnerInput
	State     string `json:"state" schema:"enum=ACTIVE|SUSPENDED"`
	Version   int64  `json:"version"`
	Connected bool   `json:"connected"`
}

func (s *Service) partners(ctx context.Context, q database.Querier, where string, args ...any) ([]PartnerRow, error) {
	rows, err := q.Query(ctx, `SELECT id,name,country_code,area,licence_body,licence_number,licence_checked_on::text,licence_until::text,gateway,state,version FROM market_partners WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (PartnerRow, error) {
		var v PartnerRow
		err := row.Scan(&v.ID, &v.Name, &v.Country, &v.Area, &v.Body, &v.Number, &v.Checked, &v.Until, &v.Gateway, &v.State, &v.Version)
		v.Connected = s.Partners[v.Gateway] != nil
		return v, err
	})
}

func (s *Service) onePartner(ctx context.Context, tx pgx.Tx, id ids.ID, action string, meta map[string]any) (Done[PartnerRow], error) {
	list, err := s.partners(ctx, tx, `id=$1`, id)
	if err != nil {
		return Done[PartnerRow]{}, err
	}
	return done(list[0], "market.partner."+action, "partner", id, meta)
}

func staffOnly(c *Call) error {
	if c.Account.IsZero() {
		return apperrors.PermissionDenied("Name the member of staff.")
	}
	return nil
}

func (s *Service) recordPartner(ctx context.Context, tx pgx.Tx, c *Call, in PartnerInput) (Done[PartnerRow], error) {
	checked, err := time.Parse(time.DateOnly, in.Checked)
	until, err2 := time.Parse(time.DateOnly, in.Until)
	if err != nil || err2 != nil || checked.After(s.RT.Now()) || !until.After(s.RT.Now()) {
		return Done[PartnerRow]{}, apperrors.InvalidRequest("Say when the licence was checked at its regulator and how long it runs.")
	}
	if err = staffOnly(c); err != nil {
		return Done[PartnerRow]{}, err
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO market_partners(id,name,country_code,area,licence_body,licence_number,licence_checked_on,licence_until,gateway,recorded_by) VALUES($1,$2,upper($3),$4,$5,$6,$7,$8,$9,$10)`, id, in.Name, in.Country, in.Area, in.Body, in.Number, checked, until, in.Gateway, c.Account)
	if database.IsUniqueViolation(err, "") {
		err = apperrors.Conflict("PARTNER_EXISTS", "This licence is recorded already.")
	}
	if err != nil {
		return Done[PartnerRow]{}, err
	}
	return s.onePartner(ctx, tx, id, "recorded", map[string]any{"licence_body": in.Body})
}

// PartnerStateInput suspends a partner or brings it back.
type PartnerStateInput struct {
	Version int64  `json:"version" schema:"required"`
	State   string `json:"state" schema:"required,enum=ACTIVE|SUSPENDED"`
	Reason  string `json:"reason" schema:"required,min=5,max=500"`
}

func (s *Service) setPartner(ctx context.Context, tx pgx.Tx, c *Call, in PartnerStateInput) (Done[PartnerRow], error) {
	id, err := c.ID("id")
	if err == nil {
		err = staffOnly(c)
	}
	if err != nil {
		return Done[PartnerRow]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_partners SET state=$3,version=version+1 WHERE id=$1 AND version=$2 AND state<>$3`, id, in.Version, in.State)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("PARTNER_CHANGED", "Read the partner again.")
	}
	if err != nil {
		return Done[PartnerRow]{}, err
	}
	return s.onePartner(ctx, tx, id, "state_changed", map[string]any{"state": in.State, "reason": in.Reason})
}

// ProductInput publishes the terms of one product.
type ProductInput struct {
	Partner  ids.ID       `json:"partner_id" schema:"required"`
	Kind     string       `json:"kind" schema:"required"`
	Title    string       `json:"title" schema:"required,min=3,max=200"`
	Currency string       `json:"currency" schema:"required,min=3,max=3"`
	Terms    ProductTerms `json:"terms" schema:"required"`
	Until    string       `json:"valid_until" schema:"required"`
}

func (s *Service) publishProduct(ctx context.Context, tx pgx.Tx, c *Call, in ProductInput) (Done[PartnerProduct], error) {
	var zero Done[PartnerProduct]
	if err := staffOnly(c); err != nil {
		return zero, err
	}
	list, err := s.partners(ctx, tx, `id=$1 AND state='ACTIVE' AND licence_until>=current_date`, in.Partner)
	if err != nil {
		return zero, err
	}
	if len(list) == 0 {
		return zero, apperrors.NotFound("PARTNER_NOT_FOUND", "There is no such partner with a current licence.")
	}
	kinds := financeKinds
	if list[0].Area == "INSURANCE" {
		kinds = insuranceKinds
	}
	until, err := time.Parse(time.DateOnly, in.Until)
	if err != nil || !until.After(s.RT.Now()) || !slices.Contains(kinds, in.Kind) {
		return zero, apperrors.InvalidRequest("Choose a kind of this partner's area (" + strings.Join(kinds, ", ") + ") and an end in the future.")
	}
	if err = in.Terms.check(list[0].Area); err != nil {
		return zero, err
	}
	id := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO market_partner_products(id,partner_id,kind,title,currency,terms,valid_until,recorded_by) VALUES($1,$2,$3,$4,upper($5),$6,$7,$8)`, id, in.Partner, in.Kind, in.Title, in.Currency, in.Terms, until, c.Account); err != nil {
		return zero, err
	}
	out, err := s.products(ctx, tx, `p.id=$1`, id)
	if err != nil {
		return zero, err
	}
	return done(out[0], "market.partner_product.published", "partner_product", id, map[string]any{"kind": in.Kind})
}

func (s *Service) withdrawProduct(ctx context.Context, tx pgx.Tx, c *Call, in ReasonInput) (Done[PartnerProduct], error) {
	id, err := c.ID("id")
	if err == nil {
		err = staffOnly(c)
	}
	if err != nil {
		return Done[PartnerProduct]{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE market_partner_products SET state='WITHDRAWN' WHERE id=$1 AND state='LIVE'`, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.NotFound("PRODUCT_NOT_FOUND", "This product is not offered.")
	}
	var out []PartnerProduct
	if err == nil {
		out, err = s.products(ctx, tx, `p.id=$1`, id)
	}
	if err != nil {
		return Done[PartnerProduct]{}, err
	}
	return done(out[0], "market.partner_product.withdrawn", "partner_product", id, map[string]any{"reason": in.Reason})
}

func (s *Service) partnerRoutes() []Route {
	const finance, cover, staff = "Financing", "Insurance and protection", "Partners"
	filters := []option{everyone, q("kind", "One kind of product"), q("currency", "Three letters")}
	return []Route{
		get("/finance/products", finance, "Optional finance of licensed partners with complete terms", s.partnerProducts("FINANCE"), filters...),
		get("/insurance/products", cover, "Optional insurance of licensed partners: cover, price, what is excluded and who benefits", s.partnerProducts("INSURANCE"), filters...),
		route("POST", "/partner-products/illustrations", finance, "What one to six products would cost in full, side by side. A calculation and no offer", typeOf[IllustrationInput](), typeOf[Page[Illustration]](), ask(s, s.illustrations), keyless, everyone),
		get("/partner-requests", finance, "My finance applications and policies", s.myPartnerRequests),
		get("/partner-requests/{id}", finance, "One application or policy as the partner sees it now, with instalments, claims and its history", s.onePartnerRequest),
		remote(s, "POST", "/partner-requests", finance, "Ask a partner. Only what scopes names is shared, under consent_version "+PartnerConsent+". The partner's decision stands apart from the owner's or seller's", s.askPartner, s.keepPartnerRequest, created),
		remote(s, "POST", "/partner-requests/{id}/actions", finance, "One of next_actions. An incident is always referred to the insurer, also after the policy ended. Ending the consent works even when the partner does not answer", s.actOnPartner, s.keepPartnerAction),

		get("/marketplace/partners", staff, "Partners and their licences", func(ctx context.Context, _ *Call) (Page[PartnerRow], error) {
			list, err := s.partners(ctx, s.RT.Pool, `true ORDER BY name,id LIMIT 200`)
			return pageOf(list), err
		}, internal),
		command(s, "POST", "/marketplace/partners", staff, "Record a partner whose licence was checked at its regulator", s.recordPartner, internal, created),
		command(s, "POST", "/marketplace/partners/{id}/state", staff, "Suspend a partner or bring it back", s.setPartner, internal),
		command(s, "POST", "/marketplace/partner-products", staff, "Publish the terms of a product. Other terms are another product", s.publishProduct, internal, created),
		command(s, "POST", "/marketplace/partner-products/{id}/withdraw", staff, "Withdraw a product. Requests that were made go on", s.withdrawProduct, internal),
	}
}
