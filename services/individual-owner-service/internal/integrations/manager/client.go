// Package manager is individual-owner-service's client for the
// property-manager-service internal appointment API
// (contracts/internal/openapi/property-manager-service-domain.yaml).
// property-manager-service owns manager profiles, published prices, quotes,
// appointments and agreements; this service owns the owner's authority over
// the property and the canonical manager assignment. The owner actor is
// carried in the signed service delegation, so PM scopes every quote,
// appointment and agreement to that owner.
package manager

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// ScopeItem is one property attested by the owner service.
type ScopeItem struct {
	PropertyID       ids.ID   `json:"property_id"`
	PropertyCategory string   `json:"property_category"`
	RegionCode       string   `json:"region_code"`
	UnitIDs          []ids.ID `json:"unit_ids"`
}

// QuoteRequest asks PM to lock a quote.
type QuoteRequest struct {
	ProfileID                  ids.ID      `json:"profile_id"`
	PriceBookID                ids.ID      `json:"price_book_id"`
	ExpectedPriceBookVersionID *ids.ID     `json:"expected_price_book_version_id,omitempty"`
	Scope                      []ScopeItem `json:"scope"`
	Addons                     []string    `json:"addons,omitempty"`
	BillingStart               string      `json:"billing_start"`
	TermMonths                 int         `json:"term_months"`
}

// Quote is the PM quote readback (opaque fields are passed through).
type Quote struct {
	ID         ids.ID          `json:"id"`
	ProfileID  ids.ID          `json:"profile_id"`
	Scope      []ScopeItem     `json:"scope"`
	State      string          `json:"state"`
	TotalMinor int64           `json:"total_minor"`
	Currency   string          `json:"currency"`
	Raw        json.RawMessage `json:"-"`
}

// Appointment is the PM appointment readback.
type Appointment struct {
	ID          ids.ID          `json:"id"`
	QuoteID     ids.ID          `json:"quote_id"`
	State       string          `json:"state"`
	AgreementID *ids.ID         `json:"agreement_id"`
	Quote       *Quote          `json:"quote"`
	Raw         json.RawMessage `json:"-"`
}

// Agreement is the PM agreement readback.
type Agreement struct {
	ID               ids.ID          `json:"id"`
	AppointmentID    ids.ID          `json:"appointment_id"`
	State            string          `json:"state"`
	StartsOn         string          `json:"starts_on"`
	EndsOn           string          `json:"ends_on"`
	Digest           string          `json:"digest"`
	ManagerAccountID *ids.ID         `json:"manager_account_id"`
	FirmID           *ids.ID         `json:"firm_id"`
	Terms            json.RawMessage `json:"terms"`
	Raw              json.RawMessage `json:"-"`
}

// Binding records the owner's canonical assignment for a scoped property.
type Binding struct {
	SourceAssignmentID ids.ID `json:"source_assignment_id"`
	PropertyID         ids.ID `json:"property_id"`
	PermissionVersion  int    `json:"permission_version"`
	Status             string `json:"status"`
}

// AmendmentRequest is the owner party's amendment: the full new scope the
// owner service attests to, add-ons, term (months from the agreement start),
// price book (same manager and service) and effective date.
type AmendmentRequest struct {
	PriceBookID *ids.ID     `json:"price_book_id,omitempty"`
	Scope       []ScopeItem `json:"scope"`
	Addons      []string    `json:"addons,omitempty"`
	TermMonths  int         `json:"term_months"`
	EffectiveOn string      `json:"effective_on"`
	Reason      string      `json:"reason"`
}

// Amendment is the PM amendment readback.
type Amendment struct {
	ID                 ids.ID          `json:"id"`
	AgreementID        ids.ID          `json:"agreement_id"`
	State              string          `json:"state"`
	Digest             string          `json:"digest"`
	Changes            []string        `json:"changes"`
	EffectiveOn        string          `json:"effective_on"`
	AddedPropertyIDs   []ids.ID        `json:"added_property_ids"`
	RemovedPropertyIDs []ids.ID        `json:"removed_property_ids"`
	Terms              json.RawMessage `json:"terms"`
	Quote              *Quote          `json:"quote"`
	Raw                json.RawMessage `json:"-"`
}

// API is the appointment API used by the owner service.
type API interface {
	Directory(ctx context.Context, q url.Values) (json.RawMessage, error)
	Profile(ctx context.Context, id ids.ID) (json.RawMessage, error)
	CreateQuote(ctx context.Context, in QuoteRequest, key string) (Quote, error)
	GetQuote(ctx context.Context, id ids.ID) (Quote, error)
	CreateAppointment(ctx context.Context, quoteID ids.ID, key string) (Appointment, error)
	GetAppointment(ctx context.Context, id ids.ID) (Appointment, error)
	CancelAppointment(ctx context.Context, id ids.ID, reason, key string) (Appointment, error)
	GetAgreement(ctx context.Context, id ids.ID) (Agreement, error)
	AcceptAgreement(ctx context.Context, id ids.ID, digest, key string) (Agreement, error)
	Bind(ctx context.Context, agreement ids.ID, b Binding, key string) (Agreement, error)
	ProposeAmendment(ctx context.Context, agreement ids.ID, in AmendmentRequest, key string) (Amendment, error)
	GetAmendment(ctx context.Context, agreement, amendment ids.ID) (Amendment, error)
	AcceptAmendment(ctx context.Context, agreement, amendment ids.ID, digest, key string) (Amendment, error)
	RejectAmendment(ctx context.Context, agreement, amendment ids.ID, reason, key string) (Amendment, error)
	AmendmentEffective(ctx context.Context, agreement, amendment ids.ID, key string) (Amendment, error)
	Terminate(ctx context.Context, agreement ids.ID, reason, key string) (Agreement, error)
	// Submitted manager reports for the requesting owner (PM checks the party).
	ListReports(ctx context.Context, propertyID ids.ID) (json.RawMessage, error)
	GetReport(ctx context.Context, id ids.ID) (json.RawMessage, error)
	ReportDocument(ctx context.Context, id ids.ID) (json.RawMessage, error)
	CommentReport(ctx context.Context, id ids.ID, body map[string]any, key string) (json.RawMessage, error)
	// Fees calls the payer's manager-fee routes (/internal/v1/manager-fees
	// + sub); PM checks the source party.
	Fees(ctx context.Context, method, sub string, q url.Values, body any, key string) (json.RawMessage, error)
	// Trust records the owner's verified rating or complaint about the
	// manager of an assignment (/internal/v1/manager-ratings|-complaints).
	Trust(ctx context.Context, kind string, body any, key string) (json.RawMessage, error)
}

// Client implements API over HTTP.
type Client struct{ c *httpx.Client }

// New builds a client authenticated with service tokens.
func New(baseURL string, tokens httpx.TokenSource, timeout time.Duration) (*Client, error) {
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: baseURL, Audience: string(platform.PropertyManagerService), Tokens: tokens, Timeout: timeout, MaxAttempts: 2})
	if err != nil {
		return nil, err
	}
	return &Client{c: c}, nil
}

func call[T any](ctx context.Context, c *Client, method, path string, q url.Values, body any, key string) (T, json.RawMessage, error) {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	var out T
	if err := c.c.Do(ctx, httpx.Request{Method: method, Path: path, Query: q, Body: body, IdempotencyKey: key}, &env); err != nil {
		return out, nil, err
	}
	err := json.Unmarshal(env.Data, &out)
	return out, env.Data, err
}

// ListReports implements API.
func (c *Client) ListReports(ctx context.Context, propertyID ids.ID) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodGet, "/internal/v1/manager-reports", url.Values{"property_id": {propertyID.String()}}, nil, "")
	return raw, err
}

// GetReport implements API.
func (c *Client) GetReport(ctx context.Context, id ids.ID) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodGet, "/internal/v1/manager-reports/"+id.String(), nil, nil, "")
	return raw, err
}

// ReportDocument implements API.
func (c *Client) ReportDocument(ctx context.Context, id ids.ID) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodGet, "/internal/v1/manager-reports/"+id.String()+"/document", nil, nil, "")
	return raw, err
}

// CommentReport implements API.
func (c *Client) CommentReport(ctx context.Context, id ids.ID, body map[string]any, key string) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodPost, "/internal/v1/manager-reports/"+id.String()+"/comments", nil, body, key)
	return raw, err
}

// Fees implements API.
func (c *Client) Fees(ctx context.Context, method, sub string, q url.Values, body any, key string) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, method, "/internal/v1/manager-fees"+sub, q, body, key)
	return raw, err
}

// Trust implements API.
func (c *Client) Trust(ctx context.Context, kind string, body any, key string) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodPost, "/internal/v1/manager-"+kind, nil, body, key)
	return raw, err
}

// Directory implements API.
func (c *Client) Directory(ctx context.Context, q url.Values) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodGet, "/internal/v1/manager-directory", q, nil, "")
	return raw, err
}

// Profile implements API.
func (c *Client) Profile(ctx context.Context, id ids.ID) (json.RawMessage, error) {
	_, raw, err := call[json.RawMessage](ctx, c, http.MethodGet, "/internal/v1/manager-profiles/"+id.String(), nil, nil, "")
	return raw, err
}

// CreateQuote implements API.
func (c *Client) CreateQuote(ctx context.Context, in QuoteRequest, key string) (Quote, error) {
	q, raw, err := call[Quote](ctx, c, http.MethodPost, "/internal/v1/manager-quotes", nil, in, key)
	q.Raw = raw
	return q, err
}

// GetQuote implements API.
func (c *Client) GetQuote(ctx context.Context, id ids.ID) (Quote, error) {
	q, raw, err := call[Quote](ctx, c, http.MethodGet, "/internal/v1/manager-quotes/"+id.String(), nil, nil, "")
	q.Raw = raw
	return q, err
}

// CreateAppointment implements API.
func (c *Client) CreateAppointment(ctx context.Context, quoteID ids.ID, key string) (Appointment, error) {
	a, raw, err := call[Appointment](ctx, c, http.MethodPost, "/internal/v1/manager-appointments", nil, map[string]any{"quote_id": quoteID}, key)
	a.Raw = raw
	return a, err
}

// GetAppointment implements API.
func (c *Client) GetAppointment(ctx context.Context, id ids.ID) (Appointment, error) {
	a, raw, err := call[Appointment](ctx, c, http.MethodGet, "/internal/v1/manager-appointments/"+id.String(), nil, nil, "")
	a.Raw = raw
	return a, err
}

// CancelAppointment implements API.
func (c *Client) CancelAppointment(ctx context.Context, id ids.ID, reason, key string) (Appointment, error) {
	a, raw, err := call[Appointment](ctx, c, http.MethodPost, "/internal/v1/manager-appointments/"+id.String()+"/cancel", nil, map[string]any{"reason": reason}, key)
	a.Raw = raw
	return a, err
}

// GetAgreement implements API.
func (c *Client) GetAgreement(ctx context.Context, id ids.ID) (Agreement, error) {
	g, raw, err := call[Agreement](ctx, c, http.MethodGet, "/internal/v1/manager-agreements/"+id.String(), nil, nil, "")
	g.Raw = raw
	return g, err
}

// AcceptAgreement implements API.
func (c *Client) AcceptAgreement(ctx context.Context, id ids.ID, digest, key string) (Agreement, error) {
	g, raw, err := call[Agreement](ctx, c, http.MethodPost, "/internal/v1/manager-agreements/"+id.String()+"/accept", nil, map[string]any{"digest": digest}, key)
	g.Raw = raw
	return g, err
}

// Bind implements API.
func (c *Client) Bind(ctx context.Context, agreement ids.ID, b Binding, key string) (Agreement, error) {
	g, raw, err := call[Agreement](ctx, c, http.MethodPost, "/internal/v1/manager-agreements/"+agreement.String()+"/bindings", nil, b, key)
	g.Raw = raw
	return g, err
}

func amendmentPath(agreement, amendment ids.ID) string {
	return "/internal/v1/manager-agreements/" + agreement.String() + "/amendments/" + amendment.String()
}

// ProposeAmendment implements API.
func (c *Client) ProposeAmendment(ctx context.Context, agreement ids.ID, in AmendmentRequest, key string) (Amendment, error) {
	x, raw, err := call[Amendment](ctx, c, http.MethodPost, "/internal/v1/manager-agreements/"+agreement.String()+"/amendments", nil, in, key)
	x.Raw = raw
	return x, err
}

// GetAmendment implements API.
func (c *Client) GetAmendment(ctx context.Context, agreement, amendment ids.ID) (Amendment, error) {
	x, raw, err := call[Amendment](ctx, c, http.MethodGet, amendmentPath(agreement, amendment), nil, nil, "")
	x.Raw = raw
	return x, err
}

// AcceptAmendment implements API.
func (c *Client) AcceptAmendment(ctx context.Context, agreement, amendment ids.ID, digest, key string) (Amendment, error) {
	x, raw, err := call[Amendment](ctx, c, http.MethodPost, amendmentPath(agreement, amendment)+"/accept", nil, map[string]any{"digest": digest}, key)
	x.Raw = raw
	return x, err
}

// RejectAmendment implements API.
func (c *Client) RejectAmendment(ctx context.Context, agreement, amendment ids.ID, reason, key string) (Amendment, error) {
	x, raw, err := call[Amendment](ctx, c, http.MethodPost, amendmentPath(agreement, amendment)+"/reject", nil, map[string]any{"reason": reason}, key)
	x.Raw = raw
	return x, err
}

// AmendmentEffective implements API.
func (c *Client) AmendmentEffective(ctx context.Context, agreement, amendment ids.ID, key string) (Amendment, error) {
	x, raw, err := call[Amendment](ctx, c, http.MethodPost, amendmentPath(agreement, amendment)+"/effective", nil, nil, key)
	x.Raw = raw
	return x, err
}

// Terminate implements API.
func (c *Client) Terminate(ctx context.Context, agreement ids.ID, reason, key string) (Agreement, error) {
	g, raw, err := call[Agreement](ctx, c, http.MethodPost, "/internal/v1/manager-agreements/"+agreement.String()+"/terminate", nil, map[string]any{"reason": reason}, key)
	g.Raw = raw
	return g, err
}
