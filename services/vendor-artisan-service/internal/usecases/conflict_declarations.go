package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func conflictChanged() error {
	return apperrors.Conflict("CONFLICT_DECLARATION_CHANGED", "Check the current offer and prior conflict disclosures.")
}
func conflictMissing() error {
	return apperrors.NotFound("CONFLICT_SUBJECT_NOT_FOUND", "No accessible pending decision.")
}

// Award and disclosure lock the same authoritative row first. Check again
// after the lock so a concurrent disclosure cannot be lost to an approval.
func requireIndependentAward(ctx context.Context, tx pgx.Tx, kind string, id ids.ID, project *ids.ID) error {
	var blocked bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_conflict_declarations d WHERE relationship<>'NONE' AND (
 (resource_kind=$1 AND resource_id=$2) OR (resource_kind='PROJECT_REQUEST' AND resource_id=$3)))`, kind, id, project).Scan(&blocked)
	if e != nil {
		return e
	}
	if blocked {
		return apperrors.Conflict("CONFLICT_OF_INTEREST", "An independent award is required. Review this disclosure with the commissioning authority.")
	}
	return nil
}

func (s *svc) declareConflict(professional bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		var in domainkit.ConflictDeclaration
		var request *ids.ID
		var party string
		domain := platform.DomainArtisan
		if professional {
			id, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			request = &id
			domain = platform.DomainProfessionalServices
		}
		pre := func(ctx context.Context) error {
			if in.Resource.ValidateV7() != nil || in.Version < 1 || !slices.Contains([]string{"NONE", "FAMILY", "FINANCIAL", "EMPLOYMENT", "OWNERSHIP", "OTHER"}, in.Relationship) {
				return apperrors.InvalidRequest("Choose a pending decision, current version and relationship.")
			}
			if professional {
				actor := contractorActor(ctx)
				if actor.IsZero() || in.Kind != "PROJECT_REQUEST" && in.Kind != "PROJECT_OFFER" || in.Kind == "PROJECT_REQUEST" && in.Resource != *request {
					return conflictMissing()
				}
				var contract, contractor, inspector ids.ID
				var digest string
				var line domainkit.ProjectLine
				e := s.rt.Pool.QueryRow(ctx, `SELECT contract_id,contractor,inspector,digest,item FROM project_supply_requests WHERE id=$1 AND (contractor=$2 OR inspector=$2)`, *request, actor).Scan(&contract, &contractor, &inspector, &digest, &line)
				if errors.Is(e, pgx.ErrNoRows) {
					return conflictMissing()
				}
				if e != nil {
					return e
				}
				current, e := s.approvedSchedule(ctx, contract, digest)
				if e != nil {
					return e
				}
				if current.Grant.Contractor != contractor || current.Grant.Inspector != inspector || !slices.Contains(current.Lines, line) {
					return staleProject()
				}
				party = "CONTRACTOR"
				if actor == inspector {
					party = "INSPECTOR"
				}
				return nil
			}
			switch in.Kind {
			case "SERVICE_REQUEST":
				if _, e := s.verifyJobOrigin(ctx, in.Resource, false); e != nil {
					return e
				}
			case "PURCHASE_BID":
			case "PROJECT_OFFER":
				var id ids.ID
				e := s.rt.Pool.QueryRow(ctx, "SELECT request_id FROM project_supply_offers WHERE id=$1 AND seller=$2", in.Resource, domainkit.ActorID(ctx)).Scan(&id)
				if errors.Is(e, pgx.ErrNoRows) {
					return conflictMissing()
				}
				if e != nil {
					return e
				}
				if _, e = s.projectScope(ctx, id, true); e != nil {
					return e
				}
				request = &id
			default:
				return conflictMissing()
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "conflict."+string(domain), &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			var version int64
			var e error
			switch in.Kind {
			case "PURCHASE_BID":
				e = tx.QueryRow(ctx, `SELECT b.version,CASE WHEN r.created_by=$2 THEN 'PURCHASER'
 WHEN b.seller_id IS NULL THEN 'PURCHASING_AGENT' ELSE 'SUPPLIER' END
 FROM vendor_supplier_bids b JOIN vendor_rfqs r ON r.id=b.rfq_id
 WHERE b.id=$1 AND b.state='SUBMITTED' AND (r.created_by=$2 OR b.submitted_by=$2)
 AND (EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.account_id=$2 AND m.membership='OWNER'
 AND m.workspace_id=CASE WHEN r.created_by=$2 THEN r.workspace_id ELSE b.seller_id END)
 OR (b.seller_id IS NULL AND b.submitted_by=$2 AND EXISTS(SELECT FROM provider_staff ps WHERE ps.account_id=$2 AND ps.workspace_id=r.workspace_id AND ps.warehouse_id=r.warehouse_id AND ps.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(ps.permissions))))
 FOR UPDATE OF b`, in.Resource, actor).Scan(&version, &party)
			case "SERVICE_REQUEST":
				e = tx.QueryRow(ctx, `SELECT j.version`+providerJobs+` AND j.id=$2 AND j.state IN ('OPEN','ASSESSED','QUOTED') FOR UPDATE OF j FOR SHARE OF m`, actor, in.Resource).Scan(&version)
				party = "ARTISAN"
			case "PROJECT_REQUEST", "PROJECT_OFFER":
				// The parent request is also the serialized spending authority.
				e = tx.QueryRow(ctx, `SELECT p.version FROM project_supply_requests p WHERE p.id=$1 AND p.deadline>clock_timestamp() AND p.allocated<p.qty
 AND ($2::boolean OR EXISTS(SELECT FROM project_supply_offers a WHERE a.request_id=p.id AND a.id=$3 AND a.seller=$4)) FOR UPDATE OF p`, *request, professional, in.Resource, actor).Scan(&version)
				if e == nil && in.Kind == "PROJECT_OFFER" {
					e = tx.QueryRow(ctx, `SELECT 1 FROM project_supply_offers a WHERE a.request_id=$1 AND a.id=$2 AND a.expires_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM project_supply_orders o WHERE o.offer_id=a.id)`, *request, in.Resource).Scan(&version)
					if !professional {
						party = "SUPPLIER"
					}
				}
			default:
				return domainkit.Change{}, conflictMissing()
			}
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, conflictMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if version != in.Version {
				return domainkit.Change{}, conflictChanged()
			}
			if in.Relationship == "NONE" {
				if e = requireIndependentAward(ctx, tx, in.Kind, in.Resource, request); e != nil {
					return domainkit.Change{}, e
				}
			}
			receipt := domainkit.ConflictReceipt{ConflictDeclaration: in, ID: ids.New(), Party: party, Blocked: in.Relationship != "NONE"}
			e = tx.QueryRow(ctx, `INSERT INTO provider_conflict_declarations(id,resource_kind,resource_id,resource_version,project_request,actor_domain,actor_id,party,relationship)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING RETURNING recorded_at`, receipt.ID, in.Kind, in.Resource, in.Version, request, string(domain), actor, party, in.Relationship).Scan(&receipt.Recorded)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, conflictChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			return domainkit.Change{Body: receipt, Status: http.StatusCreated, Audit: &audit.Event{Action: "conflict.declared", TargetType: "conflict_declaration", TargetID: receipt.ID}}, nil
		})
	}
}

func (s *svc) myConflictDeclarations(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var before *ids.ID
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		id, e := ids.ParseV7(cursor)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use the previous declaration cursor."))
			return
		}
		before = &id
	}
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('id',id,'resource_kind',resource_kind,'resource_id',resource_id,
 'version',resource_version,'relationship',relationship,'party',party,'blocks_award',relationship<>'NONE','recorded_at',recorded_at)
 FROM provider_conflict_declarations WHERE actor_domain='artisan' AND actor_id=$1 AND ($2::uuid IS NULL OR id<$2)
 ORDER BY id DESC LIMIT 51`, domainkit.ActorID(r.Context()), before)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	items, e := pgx.CollectRows(rows, pgx.RowTo[domainkit.ConflictReceipt])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out struct {
		Items []domainkit.ConflictReceipt `json:"items"`
		Next  *ids.ID                     `json:"next_before,omitempty"`
	}
	out.Items = items
	if len(items) > 50 {
		out.Next = &items[49].ID
		out.Items = items[:50]
	}
	domainkit.Data(w, http.StatusOK, out)
}
