package usecases

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A quote is tied to a specific customer's held series. The issuer may
// choose the statement cycle, but cannot change a rate, date or crew.
func (s *svc) quoteContract(w http.ResponseWriter, r *http.Request) {
	var in domainkit.ContractProposal
	s.rt.Command(w, r, "service_contract.quote", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Booking.ValidateV7() != nil || in.Version != 1 || len(in.Digest) != 64 || (in.Cycle != "PER_VISIT" && in.Cycle != "WEEKLY" && in.Cycle != "MONTHLY") {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a held series and a valid statement cycle.")
		}
		actor := domainkit.ActorID(ctx)
		var b domainkit.Booking
		e := tx.QueryRow(ctx, `SELECT `+bookingColumns+` FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id AND t.worker_id=$2 AND t.series_id=t.id AND t.occurrence=1
 JOIN artisan_services s ON s.id=t.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.account_id=t.worker_id AND m.membership='OWNER'
 WHERE b.id=$1 AND b.contract_id=b.id `+marketplaceBooking+` FOR UPDATE OF b FOR SHARE OF m`, in.Booking, actor).Scan(&b.ID, &b.Version, &b.Terms, &b.Digest, &b.State, &b.Expires, &b.Accepted)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingBooking()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if b.State != "HELD" || b.Version != in.Version || b.Digest != in.Digest || !b.Expires.After(time.Now()) {
			return domainkit.Change{}, slotChanged()
		}
		if _, e = getBookingScope(ctx, tx, b.Terms.Service.ID, b.Terms.Service.Version, true); e != nil {
			return domainkit.Change{}, e
		}
		q := domainkit.ContractQuote{Terms: domainkit.ContractTerms{ContractProposal: in, Visit: b.Terms, Expires: b.Expires.UTC(), Renewal: "EXPLICIT_APPROVAL", Termination: "FUTURE_VISITS_ONLY"}}
		q.Digest = q.Terms.Fingerprint()
		if !q.Matches(b.ID) {
			return domainkit.Change{}, slotChanged()
		}
		tag, e := tx.Exec(ctx, `INSERT INTO artisan_contract_quotes(contract_id,issuer_id,expires_at,terms,digest)
 SELECT $1,$2,$3,$4,$5 WHERE $3::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING`, b.ID, actor, q.Terms.Expires, q.Terms, q.Digest)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, slotChanged()
		}
		return domainkit.Change{Status: http.StatusCreated, Body: q, Audit: &audit.Event{Action: "service_contract.quote", TargetType: "service_booking", TargetID: b.ID}}, nil
	})
}

func (s *svc) readContractQuote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor := domainkit.ActorID(r.Context())
	id, e := pathID(r)
	if e != nil || !signedBuyer(r.Context(), actor) {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	var out domainkit.ContractQuote
	e = s.rt.Pool.QueryRow(r.Context(), `SELECT q.terms,q.digest FROM artisan_contract_quotes q JOIN artisan_service_bookings b ON b.id=q.contract_id
 WHERE q.contract_id=$1 AND b.buyer_ref=$2 AND q.terms->>'booking_digest'=b.digest
 AND b.state='HELD' AND b.expires_at=q.expires_at AND q.expires_at>clock_timestamp()`+marketplaceBooking, id, actor).Scan(&out.Terms, &out.Digest)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingBooking()
	}
	if e == nil && !out.Matches(id) {
		e = slotChanged()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}

// Check after the booking UPDATE. Quote issuance locks the same root row.
// Even an acceptance through the legacy booking URL must honor the quote.
func approveContractQuote(ctx context.Context, tx pgx.Tx, b domainkit.Booking, in domainkit.BuyerBooking) error {
	var q domainkit.ContractQuote
	e := tx.QueryRow(ctx, "SELECT terms,digest FROM artisan_contract_quotes WHERE contract_id=$1", b.ID).Scan(&q.Terms, &q.Digest)
	if errors.Is(e, pgx.ErrNoRows) {
		if in.ContractQuote != "" {
			return slotChanged()
		}
		return nil
	}
	if e != nil {
		return e
	}
	if !q.Matches(b.ID) || q.Digest != in.ContractQuote || q.Terms.Digest != b.Digest || q.Terms.Version != in.Version || b.Accepted == nil || !b.Accepted.Before(q.Terms.Expires) {
		return slotChanged()
	}
	_, e = tx.Exec(ctx, `INSERT INTO artisan_contract_approvals(contract_id,digest,accepted_by,accepted_at) VALUES($1,$2,$3,$4)`, b.ID, q.Digest, in.Buyer, b.Accepted)
	return e
}

func contractStatements(c *domainkit.ServiceContract) error {
	q := c.Approval
	if q == nil {
		return nil
	}
	if !q.Matches(c.ID) || q.Terms.Digest != c.Digest || q.Terms.Visit.Slot.Zone != c.Zone {
		return slotChanged()
	}
	zone, e := time.LoadLocation(c.Zone)
	if e != nil {
		return e
	}
	periods := map[string]int{}
	for _, v := range c.Visits {
		t := v.Start.In(zone)
		period := v.ID.String()
		switch q.Terms.Cycle {
		case "MONTHLY":
			period = t.Format("2006-01")
		case "WEEKLY":
			year, week := t.ISOWeek()
			period = fmt.Sprintf("%04d-W%02d", year, week)
		}
		i, ok := periods[period]
		if !ok {
			i = len(c.Statements)
			periods[period] = i
			c.Statements = append(c.Statements, domainkit.ContractStatement{Period: period, Currency: q.Terms.Visit.Service.Currency, Invoices: []ids.ID{}})
		}
		line := &c.Statements[i]
		line.Visits = append(line.Visits, v.ID)
		if invoice := v.Invoice; invoice != nil {
			if invoice.Currency != line.Currency || invoice.Amount < 0 || invoice.Amount > 9007199254740991-line.Invoiced {
				return slotChanged()
			}
			line.Invoices = append(line.Invoices, invoice.ID)
			line.Invoiced += invoice.Amount
		}
	}
	return nil
}
