package usecases

// Amendments and termination of a priced manager agreement (property-manager
// spec §§6-7, J06). property-manager-service prices an amendment and holds
// the proposed agreement version; this service attests the scope, gets the
// owner's explicit acceptance (with co-owner consent), applies the accepted
// change to its canonical assignment and reports it, after which PM makes
// the version effective. Termination is this service's decision: the
// owner's assignments are revoked here at once (the manager's access ends
// immediately) and PM is told, retried until recorded.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ManagerAmendmentInput proposes a change to an agreement's property scope
// (units), add-on coverage, term or price book.
type ManagerAmendmentInput struct {
	PriceBookID *ids.ID  `json:"price_book_id,omitempty" doc:"Another published price book of the same manager and service; omitted = the agreed one"`
	UnitIDs     []ids.ID `json:"unit_ids,omitempty" v:"max=1000" doc:"Units to be managed from the effective date; omitted = all active units of the property"`
	Addons      []string `json:"addons,omitempty" v:"max=20"`
	TermMonths  int      `json:"term_months" v:"required,min=1,max=36" doc:"Total term in months, counted from the agreement start"`
	EffectiveOn string   `json:"effective_on" v:"required,max=10" doc:"YYYY-MM-DD, from today"`
	Reason      string   `json:"reason" v:"required,max=500"`
}

// AmendmentAcceptInput accepts the exact proposed version.
type AmendmentAcceptInput struct {
	Digest string `json:"digest" v:"required,max=64" doc:"SHA-256 digest of the proposed agreement version the owner reviewed"`
}

// TerminationInput carries the reason for ending an agreement.
type TerminationInput struct {
	Reason string `json:"reason" v:"required,max=500"`
}

// TerminatedAgreement is the result of the owner's termination.
type TerminatedAgreement struct {
	AgreementID ids.ID   `json:"agreement_id"`
	Revoked     []ids.ID `json:"revoked_assignment_ids"`
	// PMTermination is PENDING until property-manager-service records it
	// (retried by the worker); access already ended here.
	PMTermination string `json:"pm_termination"`
}

// ownerScopeDecisions authorizes manager.assign (and, when asked, co-owner
// consent for target) on every property of the agreement.
func (s *Service) ownerScopeDecisions(ctx context.Context, subj authz.Subject, a manager.Appointment, consentTarget ids.ID) error {
	for _, it := range a.Quote.Scope {
		d, err := s.authorize(ctx, subj, authz.Do(authz.CapManagerAssign), it.PropertyID)
		if err != nil {
			return err
		}
		if consentTarget.IsZero() {
			continue
		}
		if err = s.requireConsent(ctx, d, it.PropertyID, ConsentManagerAssignment, consentTarget, accountOf(subj)); err != nil {
			return err
		}
	}
	return nil
}

// ProposeManagerAmendmentPre attests the property's new scope and asks
// property-manager-service to price the amendment (QUOTED). Both parties
// then accept the exact proposed version.
func (s *Service) ProposeManagerAmendmentPre(ctx context.Context, subj authz.Subject, agreement ids.ID, in ManagerAmendmentInput, key string) (manager.Amendment, error) {
	if err := schema.Validate(in); err != nil {
		return manager.Amendment{}, err
	}
	_, a, err := s.ownerAgreement(ctx, subj, agreement)
	if err != nil {
		return manager.Amendment{}, err
	}
	if err = s.ownerScopeDecisions(ctx, subj, a, ids.Nil); err != nil {
		return manager.Amendment{}, err
	}
	scope := make([]manager.ScopeItem, 0, len(a.Quote.Scope))
	for _, it := range a.Quote.Scope {
		if _, err = s.requireMutable(ctx, it.PropertyID); err != nil {
			return manager.Amendment{}, err
		}
		item, err := s.attestScope(ctx, it.PropertyID, in.UnitIDs)
		if err != nil {
			return manager.Amendment{}, err
		}
		scope = append(scope, item)
	}
	x, err := s.Managers.ProposeAmendment(ctx, agreement, manager.AmendmentRequest{PriceBookID: in.PriceBookID, Scope: scope, Addons: in.Addons, TermMonths: in.TermMonths,
		EffectiveOn: in.EffectiveOn, Reason: in.Reason}, "owner-amend:"+key)
	return x, pmError(err)
}

// TrackManagerAmendment records the follow-up this service owes for an
// amendment (applied and reported once both parties accepted).
func (s *Service) TrackManagerAmendment(ctx context.Context, subj authz.Subject, x manager.Amendment) (PMView, error) {
	err := s.InTx(ctx, func(ctx context.Context) error {
		now := s.now()
		if _, err := mustTx(ctx).Exec(ctx, `INSERT INTO manager_agreement_tasks(id,pm_agreement_id,kind,pm_amendment_id,owner_account_id,next_attempt_at,created_at)
			VALUES($1,$2,'AMENDMENT',$3,$4,$5,$5) ON CONFLICT (pm_amendment_id) WHERE kind='AMENDMENT' DO UPDATE SET next_attempt_at=EXCLUDED.next_attempt_at
			WHERE manager_agreement_tasks.state='OPEN'`, ids.New(), x.AgreementID, x.ID, accountOf(subj), now); err != nil {
			return err
		}
		return s.record(ctx, "manager.agreement.amendment_tracked", "manager_agreement", x.AgreementID, map[string]any{"pm_amendment_id": x.ID, "state": x.State}, nil)
	})
	return view(x.Raw), err
}

func (s *Service) ownerAmendment(ctx context.Context, subj authz.Subject, agreement, amendment ids.ID) (manager.Amendment, manager.Appointment, error) {
	_, a, err := s.ownerAgreement(ctx, subj, agreement)
	if err != nil {
		return manager.Amendment{}, a, err
	}
	x, err := s.Managers.GetAmendment(ctx, agreement, amendment)
	return x, a, pmError(err)
}

// GetManagerAmendment reads an amendment of one of the owner's agreements.
func (s *Service) GetManagerAmendment(ctx context.Context, subj authz.Subject, agreement, amendment ids.ID) (PMView, error) {
	x, _, err := s.ownerAmendment(ctx, subj, agreement, amendment)
	return view(x.Raw), err
}

// AcceptManagerAmendmentPre is the owner's explicit approval of the exact
// proposed version (manager.assign and co-owner consent on the property).
func (s *Service) AcceptManagerAmendmentPre(ctx context.Context, subj authz.Subject, agreement, amendment ids.ID, in AmendmentAcceptInput, key string) (manager.Amendment, error) {
	if err := schema.Validate(in); err != nil {
		return manager.Amendment{}, err
	}
	_, a, err := s.ownerAmendment(ctx, subj, agreement, amendment)
	if err != nil {
		return manager.Amendment{}, err
	}
	if err = s.ownerScopeDecisions(ctx, subj, a, amendment); err != nil {
		return manager.Amendment{}, err
	}
	x, err := s.Managers.AcceptAmendment(ctx, agreement, amendment, in.Digest, "owner-amend-accept:"+key)
	return x, pmError(err)
}

// RejectManagerAmendment rejects a quoted amendment, or declines to apply
// an accepted one.
func (s *Service) RejectManagerAmendment(ctx context.Context, subj authz.Subject, agreement, amendment ids.ID, in TerminationInput, key string) (PMView, error) {
	if err := schema.Validate(in); err != nil {
		return nil, err
	}
	_, a, err := s.ownerAmendment(ctx, subj, agreement, amendment)
	if err != nil {
		return nil, err
	}
	if err = s.ownerScopeDecisions(ctx, subj, a, ids.Nil); err != nil {
		return nil, err
	}
	x, err := s.Managers.RejectAmendment(ctx, agreement, amendment, in.Reason, "owner-amend-reject:"+key)
	return view(x.Raw), pmError(err)
}

// TerminateManagerAgreementPre authorizes the owner on every property.
func (s *Service) TerminateManagerAgreementPre(ctx context.Context, subj authz.Subject, agreement ids.ID, in TerminationInput) (manager.Agreement, error) {
	if err := schema.Validate(in); err != nil {
		return manager.Agreement{}, err
	}
	g, a, err := s.ownerAgreement(ctx, subj, agreement)
	if err != nil {
		return g, err
	}
	return g, s.ownerScopeDecisions(ctx, subj, a, ids.Nil)
}

// TerminateManagerAgreementTx revokes the owner's live assignments made
// under the agreement (access ends now; revoked.v1 is published) and queues
// the termination for property-manager-service, which then opens handover.
func (s *Service) TerminateManagerAgreementTx(ctx context.Context, subj authz.Subject, g manager.Agreement, in TerminationInput) (TerminatedAgreement, error) {
	out := TerminatedAgreement{AgreementID: g.ID, Revoked: []ids.ID{}, PMTermination: "PENDING"}
	if g.State == "TERMINATED" || g.State == "EXPIRED" {
		out.PMTermination = "RECORDED"
	}
	err := s.InTx(ctx, func(ctx context.Context) error {
		tx, now := mustTx(ctx), s.now()
		rows, err := tx.Query(ctx, `SELECT a.id,a.status FROM manager_agreement_links l JOIN manager_assignments a ON a.id=l.assignment_id WHERE l.pm_agreement_id=$1 ORDER BY a.id FOR UPDATE OF a`, g.ID)
		if err != nil {
			return err
		}
		type asg struct {
			id     ids.ID
			status string
		}
		var list []asg
		for rows.Next() {
			var x asg
			if err = rows.Scan(&x.id, &x.status); err != nil {
				rows.Close()
				return err
			}
			list = append(list, x)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		note := truncate(in.Reason, 1000)
		for _, x := range list {
			if !slices.Contains(liveAssignment, x.status) {
				continue
			}
			if _, err = s.ChangeAssignmentStatus(ctx, subj, x.id, "revoke", ReasonCodeInput{ReasonCode: "AGREEMENT_TERMINATED", Note: &note}); err != nil {
				return err
			}
			out.Revoked = append(out.Revoked, x.id)
		}
		if out.PMTermination == "PENDING" {
			if _, err = tx.Exec(ctx, `INSERT INTO manager_agreement_tasks(id,pm_agreement_id,kind,reason,owner_account_id,next_attempt_at,created_at)
				VALUES($1,$2,'TERMINATION',$3,$4,$5,$5) ON CONFLICT (pm_agreement_id) WHERE kind='TERMINATION' DO NOTHING`, ids.New(), g.ID, truncate(in.Reason, 500), accountOf(subj), now); err != nil {
				return err
			}
		}
		return s.record(ctx, "manager.agreement.terminate", "manager_agreement", g.ID, map[string]any{"revoked": out.Revoked, "reason": in.Reason}, nil)
	})
	return out, err
}

// ---- worker ----

type amendedTerms struct {
	Term struct {
		EndsOn string `json:"ends_on"`
	} `json:"term"`
}

// applyAmendment brings the owner's assignments under the agreement in line
// with an accepted amendment: the assignment's end follows the amended term
// (within the mandate maximum). Unit and coverage changes need no change to
// a property-level assignment. Idempotent.
func (s *Service) applyAmendment(ctx context.Context, owner ids.ID, x manager.Amendment) error {
	var t amendedTerms
	_ = json.Unmarshal(x.Terms, &t)
	ends, err := time.Parse("2006-01-02", t.Term.EndsOn)
	if err != nil {
		return apperrors.Unavailable("The amended term is unreadable.")
	}
	return s.InTx(ctx, func(ctx context.Context) error {
		tx, now := mustTx(ctx), s.now()
		rows, err := tx.Query(ctx, `SELECT l.assignment_id FROM manager_agreement_links l WHERE l.pm_agreement_id=$1 ORDER BY l.assignment_id`, x.AgreementID)
		if err != nil {
			return err
		}
		var list []ids.ID
		for rows.Next() {
			var id ids.ID
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			list = append(list, id)
		}
		rows.Close()
		for _, id := range list {
			a, err := s.q.GetManagerAssignmentForUpdate(ctx, tx, id)
			if err != nil {
				return err
			}
			if !slices.Contains(liveAssignment, a.Status) {
				continue
			}
			want := ends.UTC()
			if want.Sub(a.StartsAt) > maxMandate {
				want = a.StartsAt.Add(maxMandate)
			}
			if want.Equal(a.EndsAt) || !want.After(now) {
				continue
			}
			na, err := s.q.UpdateAssignmentTerms(ctx, tx, db.UpdateAssignmentTermsParams{ID: id, Version: a.Version, EndsAt: want, ReportSchedule: a.ReportSchedule,
				CurrentPermissionVersion: a.CurrentPermissionVersion, UpdatedAt: now})
			if isNoRows(err) {
				return lifecycle.ErrVersionConflict()
			}
			if err != nil {
				return err
			}
			if err = s.propertyHistory(ctx, na.PropertyID, "MANAGER_AGREEMENT_AMENDED", "Manager agreement amended ("+x.ID.String()+"); term ends "+want.Format("2006-01-02"), AggAssignment, id); err != nil {
				return err
			}
			if err = s.record(ctx, "manager.assignment.amend_from_agreement", AggAssignment, id, map[string]any{"pm_amendment_id": x.ID, "ends_at": want, "owner": owner}, nil); err != nil {
				return err
			}
			if err = s.emitAssignment(ctx, "manager.assignment.updated.v1", id, a.Status, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// ProcessManagerAgreementTasks completes amendment and termination follow-ups
// at property-manager-service (worker; safe to retry, with backoff).
func (s *Service) ProcessManagerAgreementTasks(ctx context.Context, batch int32) error {
	if s.Managers == nil {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT id,pm_agreement_id,kind,pm_amendment_id,coalesce(reason,''),owner_account_id,attempts FROM manager_agreement_tasks
		WHERE state='OPEN' AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT $1`, batch)
	if err != nil {
		return err
	}
	type task struct {
		id, agreement, owner ids.ID
		kind, reason         string
		amendment            *ids.ID
		attempts             int
	}
	var list []task
	for rows.Next() {
		var t task
		if err = rows.Scan(&t.id, &t.agreement, &t.kind, &t.amendment, &t.reason, &t.owner, &t.attempts); err != nil {
			rows.Close()
			return err
		}
		list = append(list, t)
	}
	rows.Close()
	for _, t := range list {
		tctx := withOwnerActor(ctx, t.owner)
		outcome, waitErr := "", error(nil)
		switch t.kind {
		case "TERMINATION":
			_, terr := s.Managers.Terminate(tctx, t.agreement, t.reason, "owner-terminate:"+t.agreement.String())
			var ae *apperrors.Error
			switch {
			case terr == nil:
				outcome = "TERMINATED"
			case errors.As(pmError(terr), &ae) && ae.Status == 409:
				outcome = "ALREADY_ENDED" // ended by the revocation events or earlier
			default:
				waitErr = terr
			}
		case "AMENDMENT":
			x, gerr := s.Managers.GetAmendment(tctx, t.agreement, *t.amendment)
			if gerr != nil {
				waitErr = gerr
				break
			}
			switch x.State {
			case "EFFECTIVE", "REJECTED", "EXPIRED", "CANCELLED":
				outcome = x.State
			case "PENDING_SOURCE":
				if waitErr = s.applyAmendment(tctx, t.owner, x); waitErr != nil {
					break
				}
				done, eerr := s.Managers.AmendmentEffective(tctx, t.agreement, x.ID, "owner-amend-effective:"+x.ID.String())
				if eerr != nil {
					waitErr = eerr
					break
				}
				outcome = done.State
			default:
				waitErr = errors.New("waiting for both parties to accept (" + x.State + ")")
			}
		}
		if outcome != "" {
			if _, err = s.Pool.Exec(ctx, `UPDATE manager_agreement_tasks SET state='DONE',outcome=$2,done_at=now(),last_error=NULL WHERE id=$1`, t.id, outcome); err != nil {
				return err
			}
			continue
		}
		backoff := min(time.Duration(1<<min(t.attempts, 10))*30*time.Second, time.Hour)
		_, _ = s.Pool.Exec(ctx, `UPDATE manager_agreement_tasks SET attempts=attempts+1,last_error=$2,next_attempt_at=now()+make_interval(secs=>$3) WHERE id=$1`,
			t.id, truncate(waitErr.Error(), 300), backoff.Seconds())
	}
	return nil
}
