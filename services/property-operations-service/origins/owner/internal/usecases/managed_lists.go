package usecases

import (
	"context"
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
)

// Property-scoped lists for a delegated manager. Each authorizes the same
// capability the single-record read needs, on the property, under the
// owner's live policy (a revoked or expired assignment, or another property,
// is refused); the rows are the owner's own records, never a copy.

// ManagerListListings lists a property's listings (listing.manage).
func (s *Service) ManagerListListings(ctx context.Context, subj authz.Subject, propertyID ids.ID, status, cursor string, limit int) (pagination.Response[ListingView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapListingManage), propertyID); err != nil {
		return pagination.Response[ListingView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ListingView]{}, err
	}
	rows, err := s.q.ListListingsByProperty(ctx, s.dbq(ctx), db.ListListingsByPropertyParams{PropertyID: propertyID, Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ListingView]{}, err
	}
	out := make([]ListingView, 0, len(rows))
	for _, r := range rows {
		v, err := s.listingView(ctx, r)
		if err != nil {
			return pagination.Response[ListingView]{}, err
		}
		out = append(out, v)
	}
	return pagination.Build(out, limit, func(v ListingView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ManagerListViewings lists a property's viewings (viewings.manage).
func (s *Service) ManagerListViewings(ctx context.Context, subj authz.Subject, propertyID, listingID ids.ID, status, cursor string, limit int) (pagination.Response[ViewingView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapViewingsManage), propertyID); err != nil {
		return pagination.Response[ViewingView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ViewingView]{}, err
	}
	rows, err := s.q.ListViewingsByProperty(ctx, s.dbq(ctx), db.ListViewingsByPropertyParams{PropertyID: propertyID, ListingID: idp(listingID), Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ViewingView]{}, err
	}
	out := make([]ViewingView, 0, len(rows))
	for _, r := range rows {
		v, err := s.viewingView(ctx, r)
		if err != nil {
			return pagination.Response[ViewingView]{}, err
		}
		out = append(out, v)
	}
	return pagination.Build(out, limit, func(v ViewingView) any { return timeCursor{At: v.StartsAt, ID: v.ID} })
}

// ManagerListApplications lists a property's applications (applications.review).
func (s *Service) ManagerListApplications(ctx context.Context, subj authz.Subject, propertyID, listingID ids.ID, status, cursor string, limit int) (pagination.Response[ApplicationView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapApplicationReview), propertyID); err != nil {
		return pagination.Response[ApplicationView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ApplicationView]{}, err
	}
	rows, err := s.q.ListApplicationsByProperty(ctx, s.dbq(ctx), db.ListApplicationsByPropertyParams{PropertyID: propertyID, ListingID: idp(listingID), Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ApplicationView]{}, err
	}
	out := make([]ApplicationView, 0, len(rows))
	for _, r := range rows {
		v, err := s.applicationView(ctx, r)
		if err != nil {
			return pagination.Response[ApplicationView]{}, err
		}
		out = append(out, v)
	}
	return pagination.Build(out, limit, func(v ApplicationView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ManagerListMaintenance lists a property's maintenance requests (maintenance.request).
func (s *Service) ManagerListMaintenance(ctx context.Context, subj authz.Subject, propertyID ids.ID, status, cursor string, limit int) (pagination.Response[MaintenanceView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapMaintenanceReq), propertyID); err != nil {
		return pagination.Response[MaintenanceView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[MaintenanceView]{}, err
	}
	rows, err := s.q.ListMaintenanceByProperty(ctx, s.dbq(ctx), db.ListMaintenanceByPropertyParams{PropertyID: propertyID, Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[MaintenanceView]{}, err
	}
	out := make([]MaintenanceView, 0, len(rows))
	index := map[ids.ID]int{}
	keys := make([]ids.ID, 0, len(rows))
	for _, r := range rows {
		index[r.ID] = len(out)
		keys = append(keys, r.ID)
		out = append(out, maintenanceBase(r))
	}
	// Match GetMaintenance's property permission. Include only the current
	// job and the ten most recent entries. Never return payment credentials,
	// offline payment attachments or the provider's external event keys.
	if len(keys) > 0 {
		records, err := s.dbq(ctx).Query(ctx, `SELECT r.id,r.version,
 (SELECT jsonb_build_object('id',j.id,'quote_id',j.quote_id,'provider_ref',j.provider_ref,'status',j.status,
 'amount_minor',j.amount_minor,'invoiced_minor',j.invoiced_minor,'currency',j.currency,
 'payment_collection',j.payment_collection,'paid_minor',j.paid_minor,'payment_status',j.last_payment_status,
 'provider_acknowledged_payment',j.provider_payment_ack,'rework_count',j.rework_count,'accepted_at',j.accepted_at,
 'events',(SELECT coalesce(jsonb_agg(v),'[]') FROM (SELECT event_type,source,note,evidence_media_ids,amount_minor,occurred_at
 FROM maintenance_job_events WHERE job_id=j.id ORDER BY occurred_at DESC,id DESC LIMIT 10) v))
 FROM maintenance_jobs j WHERE j.request_id=r.id AND j.status<>'CANCELLED'),
 (SELECT jsonb_build_object('starts_on',starts_on,'ends_on',ends_on,'status',status,'claim_request_id',claim_request_id)
 FROM maintenance_warranties WHERE request_id=r.id ORDER BY created_at DESC,id DESC LIMIT 1)
 FROM maintenance_requests r WHERE r.property_id=$1 AND r.id=ANY($2::uuid[])`, propertyID, keys)
		if err != nil {
			return pagination.Response[MaintenanceView]{}, err
		}
		defer records.Close()
		for records.Next() {
			var id ids.ID
			var version int64
			var job, warranty []byte
			if err = records.Scan(&id, &version, &job, &warranty); err != nil {
				return pagination.Response[MaintenanceView]{}, err
			}
			i, ok := index[id]
			if !ok || version != out[i].Version {
				return pagination.Response[MaintenanceView]{}, conflict("REPAIR_CHANGED", "Refresh maintenance to see the latest change.")
			}
			delete(index, id)
			if job != nil {
				if err = json.Unmarshal(job, &out[i].Job); err != nil {
					return pagination.Response[MaintenanceView]{}, err
				}
			}
			if warranty != nil {
				if err = json.Unmarshal(warranty, &out[i].Warranty); err != nil {
					return pagination.Response[MaintenanceView]{}, err
				}
			}
		}
		if err = records.Err(); err != nil {
			return pagination.Response[MaintenanceView]{}, err
		}
		if len(index) != 0 {
			return pagination.Response[MaintenanceView]{}, conflict("REPAIR_CHANGED", "Refresh maintenance to see the latest change.")
		}
	}
	return pagination.Build(out, limit, func(v MaintenanceView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

type ManagerNoticeOption struct {
	ID      ids.ID `json:"id"`
	Kind    string `json:"notice_type"`
	Title   string `json:"title"`
	Version int32  `json:"version"`
	Days    int32  `json:"min_notice_days"`
}
type ManagedNotice struct {
	TemplateID    *ids.ID `json:"template_id"`
	CanIssue      bool    `json:"can_issue"`
	ID            ids.ID  `json:"id"`
	Kind          string  `json:"notice_type"`
	Summary       string  `json:"summary"`
	State         string  `json:"status"`
	Version       int64   `json:"version"`
	IssuedBy      string  `json:"issued_by"`
	Channel       string  `json:"delivery_channel"`
	EffectiveDate *string `json:"effective_date"`
}
type ManagedDeparture struct {
	ID             ids.ID     `json:"id"`
	Status         string     `json:"status"`
	Version        int64      `json:"version"`
	Date           string     `json:"move_out_date"`
	KeysReturned   bool       `json:"keys_returned"`
	InspectionAt   *time.Time `json:"inspection_at"`
	ReturnToMarket *bool      `json:"return_to_market"`
}
type ManagedTenancyView struct {
	TenancyView
	Notices          []ManagedNotice       `json:"recent_notices"`
	TemplateRequired []string              `json:"template_required"`
	NoticeOptions    []ManagerNoticeOption `json:"notice_options"`
	MoveOut          *ManagedDeparture     `json:"move_out"`
}

// ManagerListTenancies lists a property's tenancies (tenancy.manage).
func (s *Service) ManagerListTenancies(ctx context.Context, subj authz.Subject, propertyID ids.ID, status, cursor string, limit int) (pagination.Response[ManagedTenancyView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapTenancyManage), propertyID); err != nil {
		return pagination.Response[ManagedTenancyView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ManagedTenancyView]{}, err
	}
	rows, err := s.q.ListTenanciesByProperty(ctx, s.dbq(ctx), db.ListTenanciesByPropertyParams{PropertyID: propertyID, Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ManagedTenancyView]{}, err
	}
	out := make([]ManagedTenancyView, 0, len(rows))
	if len(rows) > 0 {
		q := s.dbq(ctx)
		_, noticeErr := s.authorize(ctx, subj, authz.Do(authz.CapNoticesIssue), propertyID)
		var templates []ManagerNoticeOption
		if noticeErr == nil {
			addr, e := s.q.GetPropertyAddress(ctx, q, propertyID)
			if e != nil {
				return pagination.Response[ManagedTenancyView]{}, e
			}
			list, e := s.q.ListNoticeTemplates(ctx, q, db.ListNoticeTemplatesParams{Country: &addr.CountryCode})
			if e != nil {
				return pagination.Response[ManagedTenancyView]{}, e
			}
			for _, t := range list {
				if t.Status == "ACTIVE" {
					templates = append(templates, ManagerNoticeOption{ID: t.ID, Kind: t.NoticeType, Title: t.Title, Version: t.VersionNo, Days: t.MinNoticeDays})
				}
			}
		}
		indexes := map[ids.ID]int{}
		keys := make([]ids.ID, 0, len(rows))
		for _, r := range rows {
			v := ManagedTenancyView{TenancyView: tenancyBase(r)}
			if noticeErr == nil {
				v.NoticeOptions = templates
				v.TemplateRequired = s.Policy.Domain.NoticeTemplateRequired
			}
			indexes[r.ID] = len(out)
			keys = append(keys, r.ID)
			out = append(out, v)
		}
		// Fetch only the current page. Notice details require an additional grant.
		extra, e := q.Query(ctx, `SELECT t.id,
 (SELECT jsonb_build_object('id',id,'status',status,'version',version,'move_out_date',move_out_date,'keys_returned',keys_returned_at IS NOT NULL,'inspection_at',inspection_at,'return_to_market',return_to_market) FROM move_out_cases WHERE property_id=$1 AND tenancy_id=t.id),
 (SELECT coalesce(jsonb_agg(jsonb_build_object('phase',phase,'status',status,'locked_at',locked_at) ORDER BY phase),'[]') FROM move_in_checklists WHERE property_id=$1 AND tenancy_id=t.id),
 CASE WHEN $3::boolean THEN (SELECT jsonb_agg(v) FROM (SELECT id,notice_type,status,version,summary,effective_date,delivery_channel,issued_by,template_id,
 (status='DRAFT' AND issued_by='OWNER' AND delivery_channel='PLATFORM' AND document_media_id IS NULL AND requested_effective_date IS NULL) AS can_issue FROM notices WHERE property_id=$1 AND tenancy_id=t.id ORDER BY created_at DESC,id LIMIT 20) v) END
 FROM tenancies t WHERE t.property_id=$1 AND t.id=ANY($2::uuid[])`, propertyID, keys, noticeErr == nil)
		if e != nil {
			return pagination.Response[ManagedTenancyView]{}, e
		}
		defer extra.Close()
		for extra.Next() {
			var id ids.ID
			var move *ManagedDeparture
			var checks []ChecklistSummary
			var notices []ManagedNotice
			if e = extra.Scan(&id, &move, &checks, &notices); e != nil {
				return pagination.Response[ManagedTenancyView]{}, e
			}
			v := &out[indexes[id]]
			v.MoveOut = move
			v.Checklists = checks
			v.Notices = notices
		}
		if e = extra.Err(); e != nil {
			return pagination.Response[ManagedTenancyView]{}, e
		}
	}
	return pagination.Build(out, limit, func(v ManagedTenancyView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ObligationView is a rent or deposit obligation as a delegated manager sees
// it: amounts and the state read back from payment-service, never the
// payer's payment details.
type ObligationView struct {
	ID                ids.ID    `json:"id"`
	Kind              string    `json:"kind"`
	TenancyID         ids.ID    `json:"tenancy_id"`
	DueDate           *string   `json:"due_date"`
	AmountMinor       int64     `json:"amount_minor"`
	SettledMinor      int64     `json:"settled_minor" doc:"Paid (rent) or funded (deposit) minor units, as read back from payment-service"`
	RefundedMinor     int64     `json:"refunded_minor"`
	ReleasedMinor     *int64    `json:"released_minor,omitempty" doc:"Deposit amount released by the source, separate from a rent refund"`
	Currency          string    `json:"currency"`
	Status            string    `json:"status"`
	PaymentReadback   *string   `json:"payment_readback" doc:"The last payment status read back from payment-service, if any"`
	PlatformCollected bool      `json:"platform_collected"`
	CreatedAt         time.Time `json:"created_at"`
}

// ManagerListObligations lists a property's rent obligations and deposits
// for a manager holding rent.view on it (PM J08 readback).
func (s *Service) ManagerListObligations(ctx context.Context, subj authz.Subject, propertyID ids.ID, kind, status, cursor string, limit int) (pagination.Response[ObligationView], error) {
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapRentView), propertyID); err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	q := `SELECT id,kind,tenancy_id,due_date::text,amount_minor,paid_minor,refunded_minor,NULL::bigint,currency,status,last_payment_status,payment_intent_ref IS NOT NULL,created_at FROM rent_obligations`
	if kind == "deposit" {
		q = `SELECT id,'DEPOSIT',tenancy_id,NULL::text,amount_minor,funded_minor,0::bigint,released_minor,currency,status,last_payment_status,payment_intent_ref IS NOT NULL,created_at FROM deposit_obligations`
	}
	rows, err := s.dbq(ctx).Query(ctx, q+` WHERE property_id=$1 AND ($2::text IS NULL OR status=$2) AND ($3::timestamptz IS NULL OR (created_at,id)<($3,$4)) ORDER BY created_at DESC,id DESC LIMIT $5`,
		propertyID, strp(status), at, cid, limit+1)
	if err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	defer rows.Close()
	out := []ObligationView{}
	for rows.Next() {
		var v ObligationView
		if err = rows.Scan(&v.ID, &v.Kind, &v.TenancyID, &v.DueDate, &v.AmountMinor, &v.SettledMinor, &v.RefundedMinor, &v.ReleasedMinor, &v.Currency, &v.Status, &v.PaymentReadback, &v.PlatformCollected, &v.CreatedAt); err != nil {
			return pagination.Response[ObligationView]{}, err
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	return pagination.Build(out, limit, func(v ObligationView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ManagerControls exposes operational choices only. Never return credentials,
// customer identity, access codes, policy numbers or supporting files.
func (s *Service) ManagerControls(ctx context.Context, subj authz.Subject, property ids.ID, control string) ([]json.RawMessage, error) {
	var action authz.Action
	var query string
	switch control {
	case "REQUEST":
		action = "access.request"
		query = `SELECT jsonb_build_object('id',id,'kind','DEVICE','label',label,'state',device_type) FROM access_devices WHERE property_id=$1 AND status='ACTIVE'
 UNION ALL SELECT jsonb_build_object('id',id,'kind','viewing_request','label','Viewing','state',status,'starts_at',starts_at,'ends_at',ends_at) FROM viewing_requests WHERE property_id=$1 AND status='CONFIRMED' AND ends_at>now()
 UNION ALL SELECT jsonb_build_object('id',id,'kind','tenancy','label','Tenancy','state',status,'starts_on',start_date,'ends_on',end_date) FROM tenancies WHERE property_id=$1 AND status IN ('PENDING_MOVE_IN','ACTIVE','RENEWAL_PENDING','TERMINATION_PENDING','MOVE_OUT_PENDING')
 UNION ALL SELECT jsonb_build_object('id',id,'kind','shortlet_booking','label','Guest stay','state',status,'starts_on',check_in,'ends_on',check_out) FROM shortlet_bookings WHERE property_id=$1 AND status IN ('CONFIRMED','CHECKED_IN')
 UNION ALL SELECT jsonb_build_object('id',j.id,'kind','maintenance_job','label',m.title,'state',j.status) FROM maintenance_jobs j JOIN maintenance_requests m ON m.id=j.request_id WHERE m.property_id=$1 AND j.status IN ('ASSIGNED','IN_PROGRESS','REWORK_REQUESTED')`
	case "REVOKE":
		action = authz.ActManagerAccessRevoke
		query = `SELECT jsonb_build_object('id',g.id,'kind','GRANT','label',d.label,'purpose',g.purpose,'state',g.status,'starts_at',g.starts_at,'ends_at',g.ends_at,'version',g.version)
 FROM access_grants g JOIN access_devices d ON d.id=g.device_id AND d.property_id=g.property_id WHERE g.property_id=$1 AND g.relation_type!='manager_assignment'
 AND g.status IN ('REQUESTED','APPROVED','ISSUED','ACTIVE') ORDER BY g.starts_at DESC,g.id`
	case "POLICY":
		action = authz.Do(authz.CapPropertyEdit)
		query = `SELECT jsonb_build_object('id',id,'kind','POLICY','label',insurer_name,'purpose',product_type,'state',status,'currency',currency,'coverage_minor',coverage_minor,'starts_on',starts_on,'ends_on',ends_on,'version',version)
 FROM insurance_policies WHERE property_id=$1 AND source='OWNER_RECORDED' AND status!='CANCELLED' ORDER BY starts_on DESC,id`
	default:
		return nil, apperrors.InvalidRequest("Choose REQUEST, REVOKE or POLICY.")
	}
	if _, err := s.authorize(ctx, subj, action, property); err != nil {
		return nil, err
	}
	return s.managerRows(ctx, property, query)
}

// managedRecordKinds are the further property records a delegated manager
// may read: each under the capability its own read needs, with a projection
// that leaves out the counterparty's identity (buyer, LOI applicant) and
// owner-only payment details.
var managedRecordKinds = map[string]struct {
	cap authz.Capability
	sql string
}{
	"professional-appointments": {authz.CapProfessionals, `SELECT jsonb_build_object('id',a.id,'purpose',a.purpose,'scope',a.scope,'professional_label',a.professional_label,'status',a.status,
        'quote_amount_minor',a.quote_amount_minor,'quote_valid_until',a.quote_valid_until,'currency',a.currency,'due_by',a.due_by,'report_submitted_at',a.report_submitted_at,
        'version',a.version,'created_at',a.created_at,'room_open',coalesce(d.status='OPEN',false),'access_granted',g.id IS NOT NULL,
        'grant_expires_at',g.expires_at,'shared_categories',g.categories)
        , a.created_at,a.id FROM professional_appointments a LEFT JOIN sale_transactions s ON a.sale_id=s.id
        LEFT JOIN data_rooms d ON d.sale_id=s.id AND d.property_id=$1
        LEFT JOIN data_room_grants g ON g.id=a.data_room_grant_id AND g.data_room_id=d.id AND g.revoked_at IS NULL
          AND d.status='OPEN' AND g.expires_at>now() AND g.grantee_domain='professional-services'
          AND g.grantee_ref_id=a.professional_ref AND g.purpose='professional_appointment:'||a.id::text
        WHERE coalesce(a.property_id,s.property_id)=$1`},
	"service-charge-budgets": {authz.CapServiceCharges, `SELECT jsonb_build_object('record','SERVICE_CHARGE_BUDGET','id',id,'version',version,
        'period_start',period_start,'period_end',period_end,'categories',categories,'currency',currency,
        'total_expected_minor',total_expected_minor,'status',status) , period_start::timestamp AT TIME ZONE 'UTC',id FROM service_charge_budgets
        WHERE property_id=$1 AND status='APPROVED'`},
	"commercial": {authz.CapPropertyView, `SELECT jsonb_build_object('record','COMMERCIAL_TERMS','id',id,'unit_id',unit_id,'version_no',version_no,'permitted_uses',permitted_uses,'zoning_class',zoning_class,'terms',terms,'created_at',created_at)
		, created_at,id FROM commercial_terms WHERE property_id=$1 UNION ALL
		SELECT jsonb_build_object('record','LETTER_OF_INTENT','id',id,'unit_id',unit_id,'listing_id',listing_id,'status',status,'current_round',current_round,'respond_by',respond_by,'created_at',created_at)
		, created_at,id FROM commercial_lois WHERE property_id=$1`},
	"land": {authz.CapPropertyView, `SELECT jsonb_build_object('id',id,'parcel_id',parcel_id,'version_no',version_no,'permitted_uses',permitted_uses,'terms',terms,'created_at',created_at)
		, created_at,id FROM land_terms WHERE property_id=$1`},
	// A stay can be actioned by ID and version. Do not copy customer, identity,
	// access, pricing snapshots or payment references to the manager.
	"reservations": {authz.CapShortletBookings, `SELECT jsonb_build_object('id',id,'listing_id',listing_id,'status',status,'version',version,
        'check_in',check_in,'check_out',check_out,'guests',guests)
        , check_in::timestamp AT TIME ZONE 'UTC',id FROM shortlet_bookings WHERE property_id=$1`},
	"sale-offers": {authz.CapOffersManage, `SELECT jsonb_build_object('record','OFFER','id',o.id,'sale_id',s.id,'version',s.version,
        'offer_version',o.version,'status',o.status,'currency',o.currency,'amount_minor',o.amount_minor,
        'financing',o.financing,'condition_count',coalesce(cardinality(o.conditions),0),'expires_at',o.expires_at,'created_at',o.created_at)
        , o.expires_at,o.id FROM sale_offers o JOIN sale_transactions s ON o.sale_id=s.id WHERE s.property_id=$1 AND s.status='OFFERING'
        AND o.status='SUBMITTED' AND o.made_by='BUYER'`},
	"sales": {authz.CapPropertyView, `SELECT jsonb_build_object('record','SALE','id',id,'version',version,'unit_id' ,unit_id,'listing_id',listing_id,'sale_kind',sale_kind,'status',status,'currency',currency,
		'asking_price_minor',asking_price_minor,'target_closing_date',target_closing_date,'completed_at',completed_at,'created_at',created_at)
		, created_at,id FROM sale_transactions WHERE property_id=$1`},
}

// ManagedRecordKinds names the kinds ManagerListRecords serves.
func ManagedRecordKinds() []string {
	return []string{"professional-appointments", "commercial", "land", "sales", "reservations"}
}

// ManagerListRecords lists one further kind of a property's records for a
// delegated manager under the kind's capability (the owner's live policy
// decides; sale authority itself stays owner-only).
func (s *Service) ManagerListRecords(ctx context.Context, subj authz.Subject, propertyID ids.ID, kind, cursor string, limit int) (pagination.Response[json.RawMessage], error) {
	var page pagination.Response[json.RawMessage]
	k, ok := managedRecordKinds[kind]
	if !ok {
		return page, apperrors.NotFound("ROUTE_NOT_FOUND", "Unknown record kind.")
	}
	if _, err := s.authorize(ctx, subj, authz.Do(k.cap), propertyID); err != nil {
		return page, err
	}
	return s.managedRecordPage(ctx, propertyID, kind, cursor, limit)
}

func (s *Service) managedRecordPage(ctx context.Context, propertyID ids.ID, kind, cursor string, limit int) (pagination.Response[json.RawMessage], error) {
	var page pagination.Response[json.RawMessage]
	k := managedRecordKinds[kind]
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return page, err
	}
	if limit < 1 || limit > 100 || at != nil && (at.IsZero() || cid == nil || *cid == ids.Nil) {
		return page, apperrors.InvalidRequest("Choose a valid property record page.")
	}
	// Sort only on source keys. Offers are most urgent first. Calendar
	// dates are compared at UTC midnight without a client timezone shift.
	order := `WHERE $2::timestamptz IS NULL OR (sort_at,row_id)<($2,$3) ORDER BY sort_at DESC,row_id DESC`
	if kind == "sale-offers" {
		order = `WHERE $2::timestamptz IS NULL OR (sort_at,row_id)>($2,$3) ORDER BY sort_at,row_id`
	}
	rows, err := s.dbq(ctx).Query(ctx, `SELECT payload,sort_at,row_id FROM (`+k.sql+`) AS scoped(payload,sort_at,row_id) `+order+` LIMIT $4`, propertyID, at, cid, limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	page.Data = []json.RawMessage{}
	var last timeCursor
	for rows.Next() {
		if len(page.Data) == limit {
			next, err := pagination.Encode(last)
			if err != nil {
				return page, err
			}
			page.Page = pagination.Page{HasMore: true, NextCursor: &next}
			break
		}
		var raw []byte
		if err = rows.Scan(&raw, &last.At, &last.ID); err != nil {
			return page, err
		}
		page.Data = append(page.Data, raw)
	}
	return page, rows.Err()
}
func (s *Service) managerRows(ctx context.Context, propertyID ids.ID, query string) ([]json.RawMessage, error) {
	rows, err := s.Pool.Query(ctx, query, propertyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, rows.Err()
}
