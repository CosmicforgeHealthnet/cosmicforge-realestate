package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/approvals"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestBusinessDelegatedListingsAndViewings covers the Business side of PM-07
// (S10-LIST, S10-VIEW): a manager with content:write drafts and edits listing
// content (step-up, as staff need MFA), submits it for the organisation's
// review — publication stays with the organisation — confirms availability
// and pauses distribution; with leads:write it schedules a viewing for a
// prospect reference and confirms, reschedules, attends and completes it
// under the database-enforced viewing lifecycle. Another property's listing
// is not the manager's, and nothing works after revocation.
func TestBusinessDelegatedListingsAndViewings(t *testing.T) {
	c := newCommercialHTTP(t)
	mgr := ids.New()
	ends := time.Now().UTC().Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed letting",
		CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends,
		Attributes: map[string]any{"capabilities": []string{"content:write", "leads:write", "listings:read"}, "mandate_reference": "pm-letting-1"}, Reason: "Appoint the letting manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	capability := func(action string) string {
		if len(action) > 7 && action[:7] == "VIEWING" {
			return "leads:write"
		}
		return "content:write"
	}
	send := func(action string, payload map[string]any, stepUp bool) (int, businesshttp.ManagerCommandReceipt, []byte) {
		body := map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "action": action, "capability": capability(action),
			"payload": payload, "digest": commandDigest(action, a.ID, payload), "performed_by": ids.New()}
		if stepUp {
			body["step_up"] = true
		}
		st, raw := c.rootCall("/internal/v1/business-supply/delegated-commands", body, auth)
		var rc businesshttp.ManagerCommandReceipt
		if st == 201 {
			rc = commercialData[businesshttp.ManagerCommandReceipt](t, raw)
		}
		return st, rc, raw
	}
	commit := func(action string, payload map[string]any, stepUp bool, out any) {
		t.Helper()
		st, rc, raw := send(action, payload, stepUp)
		if st != 201 || rc.State != "COMMITTED" {
			t.Fatalf("%s: %d %s", action, st, raw)
		}
		if out != nil {
			_ = json.Unmarshal(rc.Result, out)
		}
	}
	refuse := func(action string, payload map[string]any, stepUp bool, status int) {
		t.Helper()
		if st, _, raw := send(action, payload, stepUp); st != status {
			t.Fatalf("%s should be %d: %d %s", action, status, st, raw)
		}
	}

	// Listing content, drafted by the manager with a public property photo.
	mediaID := ids.New()
	c.domain.Media = &inventoryMediaFake{metadata: media.Metadata{ID: mediaID, OwnerDomain: string(platform.DomainBusinessOperations), OwnerType: "PROPERTY", OwnerID: c.property.ID, Status: "READY", Classification: "PUBLIC", Class: "IMAGE", MimeType: "image/jpeg"}}
	linked := commercialData[struct {
		ID ids.ID `json:"media_link_id"`
	}](t, c.must(c.owner, "POST", "/inventory-nodes/"+c.property.ID.String()+"/media", map[string]any{"media_id": mediaID, "purpose": "PHOTO", "version": c.property.Version, "reason": "Reference a public approved property photo"}, 200))
	content := map[string]any{"title": "Two-bedroom apartment, Lekki", "description": "A complete property description written by the managing firm for the delegated letting journey.",
		"language": "en-NG", "amenities": []string{"WIFI"}, "house_rules": []string{"No smoking"}, "check_in_local": "15:00", "check_out_local": "11:00", "media_link_ids": []ids.ID{linked.ID}}
	draft := map[string]any{"property_id": c.property.ID.String(), "title": "Two-bedroom apartment, Lekki", "product_id": c.product.ID.String(), "property_version": c.property.Version, "content": content}
	refuse("LISTING_CREATE", draft, false, 403)
	var created struct {
		Listing businesshttp.CommercialListing `json:"listing"`
	}
	commit("LISTING_CREATE", draft, true, &created)
	if created.Listing.State != "DRAFT" || created.Listing.PropertyID != c.property.ID {
		t.Fatalf("draft %+v", created)
	}
	lid := created.Listing.ID.String()
	content["description"] = "An updated, complete property description from the managing firm, with the new kitchen and the gym."
	edit := map[string]any{"listing_id": lid, "product_id": c.product.ID.String(), "property_version": c.property.Version, "version": created.Listing.Version, "content": content}
	var edited struct {
		Listing businesshttp.CommercialListing `json:"listing"`
	}
	commit("LISTING_EDIT", edit, true, &edited)
	var confirmed map[string]any
	commit("LISTING_AVAILABILITY_CONFIRM", map[string]any{"listing_id": lid}, false, &confirmed)
	if confirmed["content_ready"] != true || confirmed["confirmed_at"] == nil {
		t.Fatalf("availability confirmation %v", confirmed)
	}
	var submitted map[string]any
	commit("LISTING_PUBLISH", map[string]any{"listing_id": lid, "version": edited.Listing.Version}, true, &submitted)
	if submitted["publication"] != "SUBMITTED_FOR_ORGANISATION_REVIEW" || pmCount(c, `SELECT count(*) FROM listings WHERE id=$1 AND state='REVIEW'`, created.Listing.ID) != 1 ||
		pmCount(c, `SELECT count(*) FROM listing_publication WHERE listing_id=$1`, created.Listing.ID) != 0 {
		t.Fatalf("a manager publishes only through the organisation's review %v", submitted)
	}
	commit("LISTING_PAUSE", map[string]any{"listing_id": lid, "version": edited.Listing.Version + 1}, true, nil)
	refuse("LISTING_PAUSE", map[string]any{"listing_id": ids.New().String(), "version": 1}, true, 404)

	// Viewings.
	at := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	var v businesshttp.OpsRecord
	commit("VIEWING_CREATE", map[string]any{"listing_id": lid, "starts_at": at.Format(time.RFC3339), "prospect_reference": "lead:" + ids.New().String()}, false, &v)
	if v.State != "REQUESTED" {
		t.Fatalf("viewing %+v", v)
	}
	vid := v.ID.String()
	refuse("VIEWING_CREATE", map[string]any{"listing_id": lid, "starts_at": at.Format(time.RFC3339), "prospect_reference": "x"}, false, 400)
	commit("VIEWING_CONFIRM", map[string]any{"viewing_id": vid}, false, nil)
	commit("VIEWING_RESCHEDULE", map[string]any{"viewing_id": vid, "starts_at": at.Add(24 * time.Hour).Format(time.RFC3339)}, false, &v)
	if v.State != "REQUESTED" || v.StartsAt == nil || !v.StartsAt.Equal(at.Add(24*time.Hour)) {
		t.Fatalf("a rescheduled viewing needs confirming again %+v", v)
	}
	commit("VIEWING_CONFIRM", map[string]any{"viewing_id": vid}, false, nil)
	commit("VIEWING_ATTEND", map[string]any{"viewing_id": vid}, false, nil)
	commit("VIEWING_COMPLETE", map[string]any{"viewing_id": vid}, false, &v)
	if v.State != "COMPLETED" {
		t.Fatalf("viewing %+v", v)
	}
	refuse("VIEWING_CANCEL", map[string]any{"viewing_id": vid, "reason": "Too late"}, false, 409)
	if _, err = c.db.Pool.Exec(t.Context(), `UPDATE viewings SET state='REQUESTED' WHERE id=$1`, v.ID); err == nil {
		t.Fatal("the viewing lifecycle is enforced by the database")
	}

	current := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+a.ID.String(), nil, 200)).Record
	c.must(c.owner, "POST", "/manager-assignments/"+a.ID.String()+"/revoke", businesshttp.OpsRecordTransition{Version: current.Version, Reason: "Mandate ended"}, 200)
	refuse("VIEWING_CREATE", map[string]any{"listing_id": lid, "starts_at": at.Format(time.RFC3339), "prospect_reference": "lead:after"}, false, 403)
}
