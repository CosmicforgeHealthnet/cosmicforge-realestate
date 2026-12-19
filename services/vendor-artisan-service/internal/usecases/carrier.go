package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// CarrierPort is the internal adapter contract. It deliberately has no
// default network endpoint. An external Karryam protocol is unconfirmed.
type CarrierPort interface {
	Exchange(context.Context, CarrierRequest) (CarrierStatus, string, error)
}

type CarrierRequest struct {
	Terms                  TransportTerms
	Operation, Digest, Key string
	Quote, Job             *ids.ID
}
type CarrierContract struct {
	Workspace ids.ID `json:"workspace_id"`
	Service   ids.ID `json:"service_id"`
	Revision  int64  `json:"service_version"`
	Agreement ids.ID `json:"contract_ref"`
	Tax       int64  `json:"tax_minor"`
}
type CarrierStatus struct {
	Contract          *CarrierContract `json:"carrier_contract,omitempty"`
	ID                ids.ID
	Digest            string
	Version           int64
	State             string
	Quote, Job, Proof *ids.ID
	Fee               int64
	Expires           time.Time
}

// An ordinary build has no registered carrier. The isolated test build
// supplies a factory for the API and worker without replacing their clients.
var carrierFactory func(*domainkit.Runtime) (CarrierPort, []byte)

func (s *svc) carrierAvailable() bool {
	return s.carrier != nil && len(s.carrierKey) >= 32
}

// NewWithCarrier injects a controlled carrier adapter without enabling it
// in the default API or worker.
func NewWithCarrier(rt *domainkit.Runtime, verify *httpx.Client, port CarrierPort, key []byte) domainkit.App {
	return (&svc{rt: rt, verify: verify, carrier: port, carrierKey: append([]byte(nil), key...)}).app()
}

func (j *transportJob) applyCarrier(r CarrierStatus, now time.Time) bool {
	if r.ID != j.Terms.ID || r.Digest != j.Digest || r.Version <= j.Remote || r.Quote == nil || r.Quote.ValidateV7() != nil || r.Fee < 0 || r.Fee > 9000000000000000 {
		return false
	}
	if c := r.Contract; c != nil && (c.Workspace.ValidateV7() != nil || c.Service.ValidateV7() != nil || c.Agreement.ValidateV7() != nil || c.Revision < 1 || c.Tax < 0 || c.Tax >= r.Fee) {
		return false
	}
	if j.State != "QUOTING" && ((r.Contract == nil) != (j.Contract == nil) || r.Contract != nil && *r.Contract != *j.Contract) {
		return false
	}
	if j.State != "QUOTING" && (j.Quote == nil || *j.Quote != *r.Quote || j.Fee == nil || *j.Fee != r.Fee) {
		return false
	}
	if j.Ref != nil && (r.Job == nil || *j.Ref != *r.Job) {
		return false
	}
	switch {
	case j.State == "QUOTING" && r.State == "QUOTED" && r.Expires.After(now) && !r.Expires.After(j.Terms.End) && r.Job == nil:
		j.Contract = r.Contract
		j.Quote = r.Quote
		j.Expires = &r.Expires
		j.Fee = &r.Fee
	case j.State == "BOOKING" && r.State == "BOOKED" && r.Job != nil && r.Job.ValidateV7() == nil:
		j.Ref = r.Job
	case j.State == "CANCELLING" && r.State == "CANCELLED":
	case (j.State == "BOOKED" || j.State == "CANCELLING") && r.State == "DISPATCHED":
	case (j.State == "BOOKED" || j.State == "DISPATCHED" || j.State == "CANCELLING") && r.State == "DELIVERED" && r.Proof != nil && r.Proof.ValidateV7() == nil:
		j.Proof = r.Proof
	case j.State != "QUOTING" && r.State == "FAILED":
	default:
		return false
	}
	j.Remote = r.Version
	j.State = r.State
	return true
}

// Only unbooked quotes can expire locally. A pending booking may have
// succeeded remotely, so it remains on the signed readback path.
func (s *svc) expireTransportQuotes(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+transportColumns+` FROM vendor_transport_jobs
 WHERE state IN ('QUOTING','QUOTED') AND (quote_expiry<=$1 OR (terms->>'end')::timestamptz<=$1)
 ORDER BY updated_at,id LIMIT 50 FOR UPDATE SKIP LOCKED`, s.rt.Now())
		if err != nil {
			return err
		}
		jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (transportJob, error) { return loadTransport(row) })
		if err != nil {
			return err
		}
		for _, j := range jobs {
			j.State = "CANCELLED"
			j.Reason = "Unbooked delivery quote expired"
			if err := s.advanceTransport(ctx, tx, &j); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *svc) sweepTransport(ctx context.Context) error {
	if _, e := s.rt.Pool.Exec(ctx, `DELETE FROM vendor_delivery_instructions WHERE shipment_id IN
 (SELECT shipment_id FROM vendor_delivery_instructions WHERE expires_at<=now() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}
	if err := s.expireTransportQuotes(ctx); err != nil {
		return err
	}
	if !s.carrierAvailable() {
		return nil
	}
	for range 20 {
		j, e := loadTransport(s.rt.Pool.QueryRow(ctx, `UPDATE vendor_transport_jobs SET next_attempt=now()+interval '1 minute'
 WHERE id=(SELECT id FROM vendor_transport_jobs WHERE terms->>'mode'='KARRYAM' AND next_attempt<=now() AND state IN ('QUOTING','BOOKING','BOOKED','DISPATCHED','CANCELLING')
 ORDER BY next_attempt,id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING `+transportColumns))
		if apperrors.CodeOf(e) == "SHIPMENT_CHANGED" {
			return nil
		}
		if e != nil {
			return e
		}
		op := map[string]string{"QUOTING": "QUOTE", "BOOKING": "BOOK", "CANCELLING": "CANCEL"}[j.State]
		if op == "" {
			op = "STATUS"
		}
		input := CarrierRequest{Terms: j.Terms, Operation: op, Digest: j.Digest, Key: j.Terms.ID.String() + ":" + op, Quote: j.Quote, Job: j.Ref}
		bounded, cancel := context.WithTimeout(ctx, 6*time.Second)
		r, signature, e := s.carrier.Exchange(bounded, input)
		cancel()
		if e != nil {
			continue
		}
		raw, _ := json.Marshal(r)
		if !security.VerifyHMACSHA256Hex(s.carrierKey, raw, signature) || !j.applyCarrier(r, s.rt.Now()) {
			continue
		}
		e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			if e := s.advanceTransport(ctx, tx, &j); e != nil {
				return e
			}
			_, e := tx.Exec(ctx, "UPDATE vendor_transport_jobs SET next_attempt=now()+interval '1 minute' WHERE id=$1", j.Terms.ID)
			return e
		})
		if e != nil && apperrors.CodeOf(e) != "SHIPMENT_CHANGED" && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
	}
	return nil
}
