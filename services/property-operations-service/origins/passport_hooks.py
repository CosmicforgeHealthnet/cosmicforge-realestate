"""Reviewed changes that connect the origins to the property passport.

Both port checks apply these exact replacements to the pinned source, so any
other change to an origin file still fails. Policy, standing and grants are
in internal/passport; the origins only ask for a decision (PS-25).
"""

HOOKS = {
    "business": {
        "internal/http/commercial_content.go": [
            (b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"\n',
             b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"\n'
             b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"\n'),
            (b'\treply(w, r, 200, map[string]any{"listing_id": l.ID, "version": l.Version, "listing_version_id": v.ID, "score": score, "issues": issues, "content_ready": len(issues) == 0, "live_commercial_eligibility_checked": false}, e)\n',
             b'\tif e != nil {\n'
             b'\t\treply(w, r, 0, nil, e)\n'
             b'\t\treturn\n'
             b'\t}\n'
             b'\tcategory, e := h.listingCategory(r.Context(), h.Auth.Service.Pool, l)\n'
             b'\tif e != nil {\n'
             b'\t\treply(w, r, 0, nil, e)\n'
             b'\t\treturn\n'
             b'\t}\n'
             b'\tproof, e := passport.Check(r.Context(), h.Auth.Service.Pool, businessPassport(l.PropertyID), category, l.State == "PUBLISHED", h.Auth.Service.Now())\n'
             b'\treply(w, r, 200, map[string]any{"proof_problems": append([]passport.Problem{}, proof.Problems...), "listing_id": l.ID, "version": l.Version, "listing_version_id": v.ID, "score": score, "issues": issues, "content_ready": len(issues) == 0, "live_commercial_eligibility_checked": false}, e)\n'),
            (b'\th.execute(w, r, "commercial:listing:publish:"+l.ID.String(), in, "publication:write", "PROPERTY", l.PropertyID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {\n',
             b'\tcategory, e := h.listingCategory(r.Context(), h.Auth.Service.Pool, l)\n'
             b'\tif e == nil {\n'
             b'\t\te = passport.Refresh(r.Context(), h.Auth.Service.Pool, h.Projects, businessPassport(l.PropertyID), category, h.Auth.Service.Now())\n'
             b'\t}\n'
             b'\tif e != nil {\n'
             b'\t\treply(w, r, 0, nil, e)\n'
             b'\t\treturn\n'
             b'\t}\n'
             b'\th.execute(w, r, "commercial:listing:publish:"+l.ID.String(), in, "publication:write", "PROPERTY", l.PropertyID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {\n'),
            (b'\t\t\treturn 0, nil, apperrors.Conflict("CONTENT_NOT_READY", "Current content-quality requirements must be satisfied.")\n',
             b'\t\t\treturn 0, nil, apperrors.Conflict("CONTENT_NOT_READY", "Current content-quality requirements must be satisfied.")\n'
             b'\t\t}\n'
             b'\t\tif e = h.requireProof(ctx, tx, current, category); e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'),
            (b'\t\tv, e := latestListingVersion(ctx, tx, t.Organisation, l.ID)\n'
             b'\t\tif e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'
             b'\t\t}\n'
             b'\t\trefs, e := commercialJSONRows(ctx, tx, `SELECT to_jsonb(p) FROM listing_publication p WHERE organisation_id=$1 AND listing_id=$2 ORDER BY connection_id`, t.Organisation, l.ID)\n'
             b'\t\tif e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'
             b'\t\t}\n'
             b'\t\tl.Version++\n'
             b'\t\tl.State = state\n'
             b'\t\tresults := []any{}\n'
             b'\t\tfor _, raw := range refs {\n'
             b'\t\t\tvar ref struct {\n'
             b'\t\t\t\tConnectionID ids.ID `json:"connection_id"`\n'
             b'\t\t\t}\n'
             b'\t\t\tif e = json.Unmarshal(raw, &ref); e != nil {\n'
             b'\t\t\t\treturn 0, nil, e\n'
             b'\t\t\t}\n'
             b'\t\t\tc, e := h.loadChannelConnection(ctx, tx, t.Organisation, ref.ConnectionID)\n'
             b'\t\t\tif e != nil {\n'
             b'\t\t\t\treturn 0, nil, e\n'
             b'\t\t\t}\n'
             b'\t\t\tresult, e := h.queueListingPublication(ctx, tx, t, l, v, c, state, map[string]any{"reason": in.Reason})\n'
             b'\t\t\tif e != nil {\n'
             b'\t\t\t\treturn 0, nil, e\n'
             b'\t\t\t}\n'
             b'\t\t\tresults = append(results, result)\n'
             b'\t\t}\n'
             b'\t\tif _, e = tx.Exec(ctx, `UPDATE listings SET state=$3,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, t.Organisation, l.ID, state); e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'
             b'\t\t}\n'
             b'\t\te = h.commercialCommit(ctx, tx, t, l.PropertyID, l.ID, "listing", "LISTING_STOP_REQUESTED", "", l.Version, map[string]any{"desired_state": state, "reason": in.Reason})\n'
             b'\t\treturn 202, map[string]any{"listing": l, "publications": results, "provider_state": "PENDING_ACKNOWLEDGEMENT"}, e\n'
             b'\t}\n',
             b'\t\treturn h.stopListingAs(ctx, tx, t, t, l, in.Reason, state)\n'
             b'\t}\n'
             b'}\n'
             b'\n'
             b'// stopListingAs queues the stop on every channel. sync names the account the\n'
             b'// channel job runs for; by names who decided, nobody for the system itself.\n'
             b'func (h *Handler) stopListingAs(ctx context.Context, tx pgx.Tx, sync, by tenant, l CommercialListing, reason, state string) (int, any, error) {\n'
             b'\tv, e := latestListingVersion(ctx, tx, sync.Organisation, l.ID)\n'
             b'\tif e != nil {\n'
             b'\t\treturn 0, nil, e\n'
             b'\t}\n'
             b'\trefs, e := commercialJSONRows(ctx, tx, `SELECT to_jsonb(p) FROM listing_publication p WHERE organisation_id=$1 AND listing_id=$2 ORDER BY connection_id`, sync.Organisation, l.ID)\n'
             b'\tif e != nil {\n'
             b'\t\treturn 0, nil, e\n'
             b'\t}\n'
             b'\tl.Version++\n'
             b'\tl.State = state\n'
             b'\tresults := []any{}\n'
             b'\tfor _, raw := range refs {\n'
             b'\t\tvar ref struct {\n'
             b'\t\t\tConnectionID ids.ID `json:"connection_id"`\n'
             b'\t\t}\n'
             b'\t\tif e = json.Unmarshal(raw, &ref); e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'
             b'\t\t}\n'
             b'\t\tc, e := h.loadChannelConnection(ctx, tx, sync.Organisation, ref.ConnectionID)\n'
             b'\t\tif e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'
             b'\t\t}\n'
             b'\t\tresult, e := h.queueListingPublication(ctx, tx, sync, l, v, c, state, map[string]any{"reason": reason})\n'
             b'\t\tif e != nil {\n'
             b'\t\t\treturn 0, nil, e\n'
             b'\t\t}\n'
             b'\t\tresults = append(results, result)\n'
             b'\t}\n'
             b'\tif _, e = tx.Exec(ctx, `UPDATE listings SET state=$3,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, sync.Organisation, l.ID, state); e != nil {\n'
             b'\t\treturn 0, nil, e\n'
             b'\t}\n'
             b'\te = h.commercialCommit(ctx, tx, by, l.PropertyID, l.ID, "listing", "LISTING_STOP_REQUESTED", "", l.Version, map[string]any{"desired_state": state, "reason": reason})\n'
             b'\treturn 202, map[string]any{"listing": l, "publications": results, "provider_state": "PENDING_ACKNOWLEDGEMENT"}, e\n'),
        ],
        "internal/http/organisation.go": [
            (b'\t\th.registerHierarchy(r)\n',
             b'\t\th.registerPassport(r)\n'
             b'\t\th.registerHierarchy(r)\n'),
        ],
        "internal/workers/runtime.go": [
            (b'\t\t\t// PM-11: advance the organisation\'s manager fee payments at\n',
             b'\t\t\t// Follow what customers started to pay on approved receivables.\n'
             b'\t\t\tcall, cancel = context.WithTimeout(ctx, 30*time.Second)\n'
             b'\t\t\terr = r.Inventory.ProcessCustomerCollections(call, 20)\n'
             b'\t\t\tcancel()\n'
             b'\t\t\tif err != nil && ctx.Err() == nil {\n'
             b'\t\t\t\tr.log.Error("customer payment batch failed", "error", err.Error())\n'
             b'\t\t\t}\n'
             b'\t\t\t// PM-11: advance the organisation\'s manager fee payments at\n'),
            (b'\t\t\t\t\t{"rms", r.Inventory.ProcessRMSMaintenance},\n',
             b'\t\t\t\t\t{"commercial-proof", r.Inventory.ProcessListingProof},\n'
             b'\t\t\t\t\t{"rms", r.Inventory.ProcessRMSMaintenance},\n'),
        ],
    },
    "owner": {
        "internal/authz/authz.go": [
            (b'\tMFAEnabled   bool\n}\n\n// Subject is',
             b'\tMFAEnabled   bool\n\t// Standing means that the owner is not there. The service carries out an\n\t// agreement that the owner accepted earlier, for example takes the rent\n\t// of a signed lease. It never passes a rule that asks for a second\n\t// factor or a recent sign-in, and no request can set it.\n\tStanding bool\n}\n\n// Subject is'),
            (b'\tif acc == nil || acc.AccountID.IsZero() || acc.SessionID.IsZero() {\n',
             b'\tif acc != nil && acc.Standing {\n\t\tif acc.AccountID.IsZero() || !acc.SessionID.IsZero() || r.RequireMFA || r.StepUp || !r.PropertyScoped && r.Action != ActAccountRead {\n\t\t\treturn deny(http.StatusForbidden, "OWNER_SESSION_REQUIRED", "The owner must do this in person.")\n\t\t}\n\t} else if acc == nil || acc.AccountID.IsZero() || acc.SessionID.IsZero() {\n'),
        ],
        # A payment that failed or expired is put aside and the bill can be paid again.
        "internal/integrations/payment/accepted_collection.go": [
            (b'shared/go/requestcontext"\n)',
             b'shared/go/requestcontext"\n\t"strconv"\n)'),
            (b'type AcceptedQuote struct {\n',
             b'type AcceptedQuote struct {\n\t// Ended counts the payments of the same business that failed before.\n\tEnded            int             `json:"-"`\n'),
            (b'\te := p.Client.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: "owner-accepted:" + quote.BusinessRef, Body',
             b'\tkey := "owner-accepted:" + quote.BusinessRef // one payment at a time for one business\n\tif quote.Ended > 0 {\n\t\tkey += ":" + strconv.Itoa(quote.Ended)\n\t}\n\te := p.Client.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: key, Body'),
        ],
        "internal/usecases/accepted_collection.go": [
            (b'\t} else {\n\t\tintent, e = client.CreateAcceptedCollection(',
             b'\t} else {\n\t\tif q.Ended, e = s.endedCollections(ctx, AggRentObligation, id); e != nil {\n\t\t\treturn out, e\n\t\t}\n\t\tintent, e = client.CreateAcceptedCollection('),
        ],
        "internal/usecases/core_financial_events.go": [
            (b'\tif e != nil {\n\t\treturn e\n\t}\n\tif resourceType != "" {',
             b'\tif e != nil && ref.IntentID != ids.Nil {\n\t\t// Late news of a payment that was put aside changes nothing here; money\n\t\t// that arrives after all is an exception that payment-service holds.\n\t\tvar ended bool\n\t\tif err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM ended_collections WHERE intent_id=$1)`, ref.IntentID).Scan(&ended); err != nil {\n\t\t\treturn err\n\t\t} else if ended {\n\t\t\treturn s.InTx(ctx, func(ctx context.Context) error { return s.completeCoreEvent(ctx, event) })\n\t\t}\n\t}\n\tif e != nil {\n\t\treturn e\n\t}\n\tif resourceType != "" {'),
        ],
        "internal/usecases/core_financial_workflows.go": [
            (b'\t} else {\n\t\tintent, e = c.CreateAcceptedCollection(',
             b'\t} else {\n\t\tif q.Ended, e = s.endedCollections(ctx, b.Type, b.ID); e != nil {\n\t\t\treturn out, e\n\t\t}\n\t\tintent, e = c.CreateAcceptedCollection('),
            (b'\tif e = s.validateCoreBeneficiaries(ctx, b, r.Quote, in.Lines); e != nil {\n\t\treturn payment.CoreAllocation{}, e\n',
             b'\tif len(in.Lines) == 0 {\n'
             b'\t\tif in.Lines, e = s.ownerLines(ctx, b, r.Quote.Components); e != nil {\n'
             b'\t\t\treturn payment.CoreAllocation{}, e\n'
             b'\t\t}\n'
             b'\t}\n'
             b'\tif e = s.validateCoreBeneficiaries(ctx, b, r.Quote, in.Lines); e != nil {\n\t\treturn payment.CoreAllocation{}, e\n'),
        ],
        "internal/usecases/core_rent_context.go": [
            (b'map[string]string{"SERVICE_CHARGE": "SERVICE", "UTILITY": "UTILITY", "TAX": "TAX", "PROCESSING": "PROCESSING"}[line.Category]\n', b'feeKind(line)\n'),
        ],
        "internal/repositories/db/listing.sql.go": [
            (b"ORDER BY pm.created_at LIMIT 1), 'DELETED')::text AS media_status\n",
             b"ORDER BY pm.created_at LIMIT 1), 'DELETED')::text AS media_status,\n       coalesce(shown.purpose, 'PHOTO')::text AS kind, coalesce(shown.caption, '')::text AS alternative_text\n"),
            (b'  FROM listing_media_links lm WHERE lm.listing_id = $1 ORDER BY lm.position, lm.media_id\n',
             b"  FROM listing_media_links lm LEFT JOIN LATERAL (SELECT pm.purpose, pm.caption FROM property_media_links pm JOIN listings l ON l.property_id = pm.property_id\n   WHERE l.id = lm.listing_id AND pm.media_id = lm.media_id AND pm.purpose IN ('PHOTO','FLOOR_PLAN','VIDEO','VIRTUAL_TOUR') ORDER BY pm.created_at LIMIT 1) shown ON true\n WHERE lm.listing_id = $1 ORDER BY lm.position, lm.media_id\n"),
            (b'type ListListingMediaRow struct {\n\tListingID   ids.ID\n\tMediaID     ids.ID\n\tPosition    int32\n\tIsCover     bool\n\tMediaStatus string\n}',
             b'type ListListingMediaRow struct {\n\tListingID       ids.ID\n\tMediaID         ids.ID\n\tPosition        int32\n\tIsCover         bool\n\tMediaStatus     string\n\tKind            string\n\tAlternativeText string\n}'),
            (b'\t\tvar i ListListingMediaRow\n\t\tif err := rows.Scan(\n\t\t\t&i.ListingID,\n\t\t\t&i.MediaID,\n\t\t\t&i.Position,\n\t\t\t&i.IsCover,\n\t\t\t&i.MediaStatus,\n',
             b'\t\tvar i ListListingMediaRow\n\t\tif err := rows.Scan(\n\t\t\t&i.ListingID,\n\t\t\t&i.MediaID,\n\t\t\t&i.Position,\n\t\t\t&i.IsCover,\n\t\t\t&i.MediaStatus,\n\t\t\t&i.Kind,\n\t\t\t&i.AlternativeText,\n'),
        ],
        "internal/http/routes_listing.go": [
            (b'\t\tCommand("POST", "/listings/{listing_id}/publish", "publishListing", tagListings, "Publish (or resume) a listing", http.StatusOK,\n'
             b'\t\t\tfunc(c *Call, _ *Empty) (usecases.ListingView, error) {\n',
             b'\t\tCommandPre("POST", "/listings/{listing_id}/publish", "publishListing", tagListings, "Publish (or resume) a listing", http.StatusOK,\n'
             b'\t\t\tfunc(c *Call, _ *Empty) (struct{}, error) {\n'
             b'\t\t\t\treturn struct{}{}, c.S.RefreshListingProof(c.Ctx, c.Subj, lid(c))\n'
             b'\t\t\t},\n'
             b'\t\t\tfunc(c *Call, _ *Empty, _ struct{}) (usecases.ListingView, error) {\n'),
        ],
        "internal/http/routes_property.go": [
            (b'\t\tsupplyRoutes(), projectRoutes(), projectPaymentRoutes(), maintenanceRoutes(), professionalRoutes(), providerInternalRoutes(), oversightRoutes(), oversightAdminRoutes(), partnerRoutes(), accessRoutes(),\n',
             b'\t\tsupplyRoutes(), projectRoutes(), projectPaymentRoutes(), passportRoutes(), maintenanceRoutes(), professionalRoutes(), providerInternalRoutes(), oversightRoutes(), oversightAdminRoutes(), partnerRoutes(), accessRoutes(),\n'),
        ],
        "internal/usecases/catalog.go": [
            (b'\t\t{Name: "manager-fee-collections", Run: s.RunManagerFeeCollections},\n',
             b'\t\t{Name: "customer-collections", Run: s.RunCustomerCollections},\n'
             b'\t\t{Name: "manager-fee-collections", Run: s.RunManagerFeeCollections},\n'),
            (b'\t\t{Name: "listing-freshness", Run: func(ctx context.Context) error {\n',
             b'\t\t{Name: "listing-proof", Run: func(ctx context.Context) error { return s.RunListingProof(ctx, cfg.Batch) }},\n'
             b'\t\t{Name: "listing-freshness", Run: func(ctx context.Context) error {\n'),
        ],
        "internal/usecases/leads.go": [
            (b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"\n',
             b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"\n'
             b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"\n'),
            (b'\tif st.Status != "ACTIVE" || !st.AuthorityVerified {\n'
             b'\t\treturn l, apperrors.NotFound("LISTING_NOT_AVAILABLE", "The listing is not available.")\n'
             b'\t}\n'
             b'\treturn l, nil\n',
             b'\tif st.Status != "ACTIVE" || !st.AuthorityVerified {\n'
             b'\t\treturn l, apperrors.NotFound("LISTING_NOT_AVAILABLE", "The listing is not available.")\n'
             b'\t}\n'
             b'\t// The proof may have ended since the listing was last looked at.\n'
             b'\tproof, err := passport.Check(ctx, s.dbq(ctx), ownerPassport(l.PropertyID), l.TransactionType, true, s.now())\n'
             b'\tif err == nil && len(proof.Problems) > 0 {\n'
             b'\t\terr = apperrors.NotFound("LISTING_NOT_AVAILABLE", "The listing is not available.")\n'
             b'\t}\n'
             b'\treturn l, err\n'),
        ],
        "internal/usecases/listing.go": [
            # What kind of file it is, and words for who cannot see it.
            (b'\tMediaStatus string `json:"media_status"`\n}\n\n// AvailabilityView',
             b'\tMediaStatus string `json:"media_status"`\n\tKind        string `json:"kind"`\n\tText        string `json:"alternative_text"`\n}\n\n// AvailabilityView'),
            (b'IsCover: m.IsCover, MediaStatus: m.MediaStatus})',
             b'IsCover: m.IsCover, MediaStatus: m.MediaStatus, Kind: m.Kind, Text: m.AlternativeText})'),
            (b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"\n',
             b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"\n'
             b'\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"\n'),
            (b'\t\treturn nil, err\n'
             b'\t}\n'
             b'\treturn out, nil\n',
             b'\t\treturn nil, err\n'
             b'\t}\n'
             b'\tproof, err := passport.Check(ctx, q, ownerPassport(l.PropertyID), l.TransactionType, l.Status == "PUBLISHED", s.now())\n'
             b'\tif err != nil {\n'
             b'\t\treturn nil, err\n'
             b'\t}\n'
             b'\tfor _, p := range proof.Problems {\n'
             b'\t\tadd(p.Code, p.Message)\n'
             b'\t}\n'
             b'\treturn out, nil\n'),
            (b'\t\t\treturn notPublishable(problems)\n'
             b'\t\t}\n',
             b'\t\t\treturn notPublishable(problems)\n'
             b'\t\t}\n'
             b'\t\tif err := s.recordProof(ctx, l, false); err != nil {\n'
             b'\t\t\treturn err\n'
             b'\t\t}\n'),
            # The read-back that a customer's request relies on.
            (b'\t\tout.Bookable = l.Status == "PUBLISHED" && st.AuthorityVerified && st.Status == "ACTIVE" &&\n'
             b'\t\t\tslices.Contains([]string{"AVAILABLE", "APPLICATION_UNDER_REVIEW"}, a.Status)\n'
             b'\t}\n'
             b'\treturn out, nil\n',
             b'\t\tout.Bookable = l.Status == "PUBLISHED" && st.AuthorityVerified && st.Status == "ACTIVE" &&\n'
             b'\t\t\tslices.Contains([]string{"AVAILABLE", "APPLICATION_UNDER_REVIEW"}, a.Status)\n'
             b'\t}\n'
             b'\tif out.Bookable {\n'
             b'\t\t// The proof may have ended since the listing was last looked at.\n'
             b'\t\tproof, err := passport.Check(ctx, q, ownerPassport(l.PropertyID), l.TransactionType, true, s.now())\n'
             b'\t\tif err != nil {\n'
             b'\t\t\treturn InternalListingView{}, err\n'
             b'\t\t}\n'
             b'\t\tout.Bookable = len(proof.Problems) == 0\n'
             b'\t}\n'
             b'\treturn out, nil\n'),
        ],
        "internal/usecases/manager_commands.go": [
            (b'\t\treturn CommandReceipt{}, apperrors.InvalidRequest("The command digest does not match its action, assignment and payload.")\n',
             b'\t\treturn CommandReceipt{}, apperrors.InvalidRequest("The command digest does not match its action, assignment and payload.")\n'
             b'\t}\n'
             b'\tif in.Action == "LISTING_PUBLISH" {\n'
             b'\t\tif err := s.refreshDelegatedProof(ctx, manager, in); err != nil {\n'
             b'\t\t\treturn CommandReceipt{}, err\n'
             b'\t\t}\n'),
        ],
    },
}


def apply(origin, name, data):
    for old, new in HOOKS[origin].get(name, []):
        if data.count(old) != 1:
            raise ValueError("review the property passport hook: " + name)
        data = data.replace(old, new)
    return data
