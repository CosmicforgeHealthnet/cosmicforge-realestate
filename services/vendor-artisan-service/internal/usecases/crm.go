package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func crmMissing() error {
	return apperrors.NotFound("RELATIONSHIP_NOT_FOUND", "No accessible relationship or record.")
}
func crmConflict() error {
	return apperrors.Conflict("RELATIONSHIP_CHANGED", "Refresh the relationship and check for duplicate contact details or previous consent.")
}
func crmInvalid() error {
	return apperrors.InvalidRequest("Check the purpose, permission evidence, contact details and retention date.")
}
func crmError(err error) error {
	var pe *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &pe) && pe.Code == "23505" {
		return crmConflict()
	}
	return err
}
func crmOwner(ctx context.Context, tx pgx.Tx, workspace ids.ID, role string, privacy bool) error {
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM provider_workspace_memberships m JOIN domain_accounts a ON a.id=m.account_id
 WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL FOR SHARE OF m,a`, workspace, domainkit.ActorID(ctx)).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return crmMissing()
	}
	if e != nil {
		return e
	}
	if !privacy {
		if e = staffRole(ctx, tx, workspace, role); e != nil {
			return e
		}
	}
	return requireStaffStepUp(ctx, tx)
}

type crmDetails struct {
	Label        string `json:"label"`
	Organization string `json:"organization"`
	Group        string `json:"group"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Channel      string `json:"channel"`
}

var crmPhone = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

func (d *crmDetails) valid() bool {
	d.Label = strings.TrimSpace(d.Label)
	d.Email = strings.ToLower(strings.TrimSpace(d.Email))
	d.Phone = strings.TrimSpace(d.Phone)
	if len(d.Label) < 2 || len(d.Label) > 120 || len(d.Organization) > 160 || len(d.Group) > 80 || strings.IndexFunc(d.Label+d.Organization+d.Group, unicode.IsControl) >= 0 {
		return false
	}
	if d.Email != "" {
		a, e := mail.ParseAddress(d.Email)
		if e != nil || a.Address != d.Email || len(d.Email) > 254 {
			return false
		}
	}
	if d.Phone != "" && !crmPhone.MatchString(d.Phone) {
		return false
	}
	return (d.Email != "" || d.Phone != "") && (d.Channel == "NONE" || d.Channel == "EMAIL" && d.Email != "" || d.Channel == "PHONE" && d.Phone != "")
}

type crmRecord struct {
	ID        ids.ID `json:"id"`
	Workspace ids.ID `json:"-"`
	State     string `json:"state"`
	Version   int64  `json:"version"`
}

func (s *svc) crmChanged(ctx context.Context, tx pgx.Tx, c crmRecord, action string, status int) (domainkit.Change, error) {
	err := s.emit(ctx, tx, "artisan.relationship.changed.v1", "provider_contact", c.ID, map[string]any{"id": c.ID, "version": c.Version, "state": c.State})
	return domainkit.Change{Status: status, Body: c, Audit: &audit.Event{Action: "crm." + action, TargetType: "provider_contact", TargetID: c.ID}}, err
}
func recordConsent(ctx context.Context, tx pgx.Tx, c crmRecord, decision string, evidence ids.ID) error {
	if evidence.ValidateV7() != nil {
		return crmInvalid()
	}
	tag, e := tx.Exec(ctx, "INSERT INTO provider_crm_consent(contact_id,version,decision,evidence_ref,recorded_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", c.ID, c.Version, decision, evidence, domainkit.ActorID(ctx))
	if e == nil && tag.RowsAffected() != 1 {
		return crmConflict()
	}
	return crmError(e)
}

// Serialize changes to contact keys before checking for collisions. A duplicate
// must never produce a database unique violation containing an email or phone.
func crmIdentity(ctx context.Context, tx pgx.Tx, c crmRecord, role string, d crmDetails) error {
	if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", "crm:"+c.Workspace.String()+role); e != nil {
		return e
	}
	var exists bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_crm_contacts WHERE workspace_id=$1 AND role=$2 AND id<>$3
 AND (email=nullif($4,'') OR phone=nullif($5,'')))`, c.Workspace, role, c.ID, d.Email, d.Phone).Scan(&exists); e != nil {
		return e
	}
	if exists {
		return crmConflict()
	}
	return nil
}

func (s *svc) newContact(role string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Workspace ids.ID     `json:"workspace_id"`
			Evidence  ids.ID     `json:"evidence_ref"`
			Purpose   string     `json:"purpose"`
			Until     time.Time  `json:"retain_until"`
			Details   crmDetails `json:"details"`
		}
		s.rt.Command(w, r, "crm.create."+role, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !in.Details.valid() || !in.Until.After(s.rt.Now()) || in.Until.After(s.rt.Now().AddDate(1, 0, 0)) ||
				role == vendorRole && in.Purpose != "PURCHASE_SUPPORT" || role == Role && in.Purpose != "SERVICE_SUPPORT" {
				return domainkit.Change{}, crmInvalid()
			}
			if e := crmOwner(ctx, tx, in.Workspace, role, false); e != nil {
				return domainkit.Change{}, e
			}
			c := crmRecord{ID: ids.New(), Workspace: in.Workspace, State: "ACTIVE", Version: 1}
			d := in.Details
			if e := crmIdentity(ctx, tx, c, role, d); e != nil {
				return domainkit.Change{}, e
			}
			tag, e := tx.Exec(ctx, `INSERT INTO provider_crm_contacts(id,workspace_id,role,purpose,label,organization,group_name,email,phone,channel,retain_until)
 SELECT $1,$2,$3,$4,$5,nullif($6,''),nullif($7,''),nullif($8,''),nullif($9,''),$10,$11 WHERE $11::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING`,
				c.ID, c.Workspace, role, in.Purpose, d.Label, d.Organization, d.Group, d.Email, d.Phone, d.Channel, in.Until)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, crmConflict()
			}
			if e = recordConsent(ctx, tx, c, "GRANTED", in.Evidence); e != nil {
				return domainkit.Change{}, e
			}
			return s.crmChanged(ctx, tx, c, "created", 201)
		})
	}
}

type crmVersion struct {
	Version int64 `json:"version"`
}

func (s *svc) contactAction(role, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var v crmVersion
		var evidence ids.ID
		var details crmDetails
		var note, decision string
		var receipt ids.ID
		var body any
		// Separate command bodies ensure a note cannot also change consent or identity.
		switch action {
		case "correct":
			body = &struct {
				*crmVersion
				Evidence *ids.ID     `json:"evidence_ref"`
				Details  *crmDetails `json:"details"`
			}{&v, &evidence, &details}
		case "consent":
			body = &struct {
				*crmVersion
				Evidence *ids.ID `json:"evidence_ref"`
				Decision *string `json:"decision"`
			}{&v, &evidence, &decision}
		case "note":
			body = &struct {
				*crmVersion
				Detail *string `json:"detail"`
			}{&v, &note}
		case "receipt":
			body = &struct {
				*crmVersion
				Evidence *ids.ID `json:"evidence_ref"`
				Receipt  *ids.ID `json:"receipt_id"`
			}{&v, &evidence, &receipt}
		case "export", "erase":
			body = &v
		}
		s.rt.Command(w, r, "crm."+action+"."+role, body, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			c := crmRecord{ID: id}
			var unexpired bool
			e := tx.QueryRow(ctx, `SELECT c.workspace_id,c.version,c.state,c.retain_until>clock_timestamp() FROM provider_crm_contacts c
 JOIN provider_workspaces w ON w.id=c.workspace_id WHERE c.id=$1 AND c.role=$2 AND w.created_by=$3 AND c.state<>'ERASED' FOR UPDATE OF c`,
				id, role, domainkit.ActorID(ctx)).Scan(&c.Workspace, &c.Version, &c.State, &unexpired)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, crmMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			privacy := action == "erase" || action == "consent" && decision == "REVOKED"
			if e = crmOwner(ctx, tx, c.Workspace, role, privacy); e != nil {
				return domainkit.Change{}, e
			}
			if c.Version != v.Version || (!unexpired && !privacy) || c.State != "ACTIVE" && action != "erase" && action != "consent" {
				return domainkit.Change{}, crmConflict()
			}
			if action == "export" {
				principal, _ := serviceauth.PrincipalFrom(ctx)
				token := ids.New()
				var until time.Time
				e = tx.QueryRow(ctx, `INSERT INTO provider_crm_exports(id,contact_id,version,requested_by,session_id,valid_until)
 SELECT $1,id,version,$3,$4,least(retain_until,clock_timestamp()+interval '10 minutes') FROM provider_crm_contacts
 WHERE id=$2 AND state='ACTIVE' AND retain_until>clock_timestamp() RETURNING valid_until`, token, id, domainkit.ActorID(ctx), principal.Delegation.ActorSessionID).Scan(&until)
				return domainkit.Change{Status: 201, Body: map[string]any{"export_id": token, "valid_until": until}, Audit: &audit.Event{Action: "crm.export_requested", TargetType: "provider_contact", TargetID: id}}, crmError(e)
			}
			c.Version++
			switch action {
			case "correct":
				if !details.valid() {
					return domainkit.Change{}, crmInvalid()
				}
				if e = crmIdentity(ctx, tx, c, role, details); e != nil {
					return domainkit.Change{}, e
				}
				_, e = tx.Exec(ctx, `UPDATE provider_crm_contacts SET label=$2,organization=nullif($3,''),group_name=nullif($4,''),email=nullif($5,''),phone=nullif($6,''),channel=$7 WHERE id=$1`,
					id, details.Label, details.Organization, details.Group, details.Email, details.Phone, details.Channel)
				if e == nil {
					e = recordConsent(ctx, tx, c, "GRANTED", evidence)
				}
			case "consent":
				switch {
				case c.State == "ACTIVE" && decision == "REVOKED":
					c.State = "RESTRICTED"
				case c.State == "RESTRICTED" && decision == "GRANTED":
					c.State = "ACTIVE"
				default:
					return domainkit.Change{}, crmConflict()
				}
				e = recordConsent(ctx, tx, c, decision, evidence)
				if e == nil && decision == "REVOKED" {
					e = s.emit(ctx, tx, "artisan.consent.revoked.v1", "provider_contact", id, map[string]any{"id": id, "version": c.Version})
				}
			case "note":
				if !jobText(note) || len(note) > 1000 {
					return domainkit.Change{}, crmInvalid()
				}
				var ref ids.ID
				e = tx.QueryRow(ctx, `INSERT INTO provider_crm_notes(id,contact_id,detail)
 SELECT $1,$2,$3 WHERE (SELECT count(*) FROM provider_crm_notes WHERE contact_id=$2)<100 RETURNING id`, ids.New(), id, note).Scan(&ref)
			case "receipt":
				if evidence.ValidateV7() != nil || role != vendorRole {
					return domainkit.Change{}, crmInvalid()
				}
				var ref ids.ID
				e = tx.QueryRow(ctx, `INSERT INTO vendor_crm_receipts(receipt_id,contact_id,evidence_ref)
 SELECT p.id,$1,$2 FROM vendor_pos_receipts p JOIN vendor_pos_registers reg ON reg.id=p.register_id
 JOIN vendor_warehouses wh ON wh.id=reg.warehouse_id WHERE wh.workspace_id=$3 AND p.id=$4 AND p.number IS NOT NULL
 AND NOT EXISTS(SELECT FROM vendor_pos_adjustments WHERE receipt_id=p.id) AND (SELECT count(*) FROM vendor_crm_receipts WHERE contact_id=$1)<100
 ON CONFLICT DO NOTHING RETURNING receipt_id`, id, evidence, c.Workspace, receipt).Scan(&ref)
			case "erase":
				return s.scrubContact(ctx, tx, c)
			}
			if e != nil {
				return domainkit.Change{}, crmError(e)
			}
			tag, e := tx.Exec(ctx, `UPDATE provider_crm_contacts SET version=$2,state=$3,channel=CASE WHEN $3='ACTIVE' THEN channel ELSE 'NONE' END
 WHERE id=$1 AND ($3='RESTRICTED' OR retain_until>clock_timestamp())`, id, c.Version, c.State)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, crmConflict()
			}
			return s.crmChanged(ctx, tx, c, action, 200)
		})
	}
}
