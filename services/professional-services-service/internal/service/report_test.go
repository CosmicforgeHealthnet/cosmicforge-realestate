package service

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// firmMandate is a verified firm with a lead, a colleague and an active
// inspection mandate of a client.
func (w *world) firmMandate(service, profession string) (lead, mate *person, u *customer, mandate string) {
	w.T.Helper()
	lead, mate = w.signUp("lead"), w.signUp("mate")
	lead.qualify(profession, "NG")
	mate.qualify(profession, "NG")
	_, space := lead.firm("Sound Practice Ltd")
	lead.join(mate, space, "PRACTITIONER")
	u = w.customer(platform.MarketplaceService)
	mandate = lead.engage(u, lead.offer(service, "NG"), service, "NG-LA", map[string]any{"property_ref": ids.New()})
	return lead, mate, u, mandate
}

// PS-J15: isolation, purpose, expiry, revocation and unusable files.
func TestPS05DataRoomIsolationAndEvidence(t *testing.T) {
	w := newWorld(t)
	lead, mate, u, m := w.firmMandate("BUILDING_INSPECTION", "INSPECTOR")
	room := "/mandates/" + m + "/evidence"
	req := lead.ok("POST", room+"/requests", map[string]any{"from": "CLIENT", "items": []any{map[string]any{"category": "OWNERSHIP", "label": "Proof of ownership", "confidentiality": "STANDARD", "required": true}}})
	doc := items(req)[0].(map[string]any)["id"].(string)
	stranger := w.customer(platform.MarketplaceService)
	mine := w.setMedia(ids.New(), map[string]any{"owner_domain": "marketplace", "owner_id": u.id})
	give := func(id ids.ID) map[string]any {
		return map[string]any{"media_id": id, "provenance": "Land registry copy"}
	}
	stranger.refused(404, "EVIDENCE_NOT_FOUND", "POST", "/evidence/"+doc+"/file", give(w.setMedia(ids.New(), map[string]any{"owner_domain": "marketplace", "owner_id": stranger.id})))
	u.refused(422, "EVIDENCE_NOT_FOUND", "POST", "/evidence/"+doc+"/file", give(w.setMedia(ids.New(), map[string]any{"owner_domain": "marketplace", "owner_id": stranger.id})))
	u.refused(422, "EVIDENCE_NOT_FOUND", "POST", "/evidence/"+doc+"/file", give(w.setMedia(ids.New(), map[string]any{"owner_domain": "marketplace", "owner_id": u.id, "status": "SCANNING", "scan_status": "PENDING"})))
	u.ok("POST", "/evidence/"+doc+"/file", give(mine))

	open := map[string]any{"purpose": "Check the owner's name"}
	mate.refused(404, "EVIDENCE_NOT_FOUND", "POST", "/evidence/"+doc+"/download", open) // same firm, not on the mandate
	mate.refused(404, "MANDATE_NOT_FOUND", "GET", room, nil)
	o := lead.ok("POST", "/evidence/"+doc+"/download", open)
	if !strings.Contains(o["watermark"].(string), "Pro lead") || o["url"] == "" {
		t.Fatalf("download %v", o)
	}
	if h := items(lead.ok("GET", "/evidence/"+doc+"/history", nil)); len(h) != 1 || h[0].(map[string]any)["purpose"] != open["purpose"] {
		t.Fatalf("history %v", h)
	}
	lead.ok("POST", "/evidence/"+doc+"/assess", map[string]any{"outcome": "ACCEPTED"})

	// A privileged file needs its own, limited permission.
	mate.clearFor(w, u, m)
	lead.ok("POST", "/mandates/"+m+"/members", map[string]any{"account_id": mate.id, "role": "MEMBER", "discipline": "BUILDING_INSPECTION"})
	secret := lead.file(m, "DISPUTE", map[string]any{"confidentiality": "PRIVILEGED"})
	mate.refused(404, "EVIDENCE_NOT_FOUND", "GET", "/evidence/"+secret, nil)
	g := lead.ok("POST", "/evidence/"+secret+"/grants", map[string]any{"account_id": mate.id, "permissions": []string{"VIEW", "DOWNLOAD"}, "purpose": "Second opinion", "expires_at": w.RT.Now().Add(time.Hour)})
	mate.ok("POST", "/evidence/"+secret+"/download", open)
	want(t, lead.do("DELETE", "/evidence/"+secret+"/grants/"+g["id"].(string), nil), 200, "")
	mate.refused(404, "EVIDENCE_NOT_FOUND", "POST", "/evidence/"+secret+"/download", open)
	other := lead.file(m, "DRAWING", map[string]any{"disciplines": []string{"LAND_SURVEY"}})
	mate.refused(404, "EVIDENCE_NOT_FOUND", "GET", "/evidence/"+other, nil) // another discipline's file

	// Notes stay with their author, even from the firm's representative.
	mate.ok("POST", "/mandates/"+m+"/notes", map[string]any{"body": "My own thinking.", "privileged": true})
	if n := items(lead.ok("GET", "/mandates/"+m+"/notes", nil)); len(n) != 0 {
		t.Fatalf("a private note leaked: %v", n)
	}
	q := u.ok("POST", "/mandates/"+m+"/questions", map[string]any{"question": "When will you come?"})
	lead.ok("POST", "/mandates/"+m+"/questions/"+q["id"].(string)+"/answer", map[string]any{"answer": "On Monday."})

	// Bytes that changed at the source are never served as the same document.
	w.setMedia(mine, map[string]any{"checksum_sha256": strings.Repeat("0", 64)})
	lead.refused(409, "EVIDENCE_CHANGED", "POST", "/evidence/"+doc+"/download", open)
	w.setMedia(mine, map[string]any{"missing": true}) // the source revoked access
	lead.refused(409, "EVIDENCE_UNAVAILABLE", "POST", "/evidence/"+doc+"/download", open)

	// A hold reaches Media for the files this service owns.
	lead.stepUp()
	h := lead.ok("POST", "/holds", map[string]any{"mandate_id": m, "reason": "Court order received", "reference": "SUIT-22"})
	w.sweep()
	if n := w.scan(`SELECT count(*)::text FROM media_holds WHERE hold_id=$1 AND done_at IS NOT NULL`, h["id"]); n != "2" {
		t.Fatalf("%s holds reached Media", n)
	}

	// The end of the mandate closes the client's papers.
	w.setMedia(mine, map[string]any{"missing": false, "checksum_sha256": o["sha256"]})
	lead.ok("POST", "/mandates/"+m+"/end", map[string]any{"outcome": "TERMINATED", "reason": "Client stopped the purchase"})
	lead.refused(409, "MANDATE_NOT_ACTIVE", "POST", "/evidence/"+doc+"/download", open)
}

// clearFor records p's conflict check on the request behind a mandate.
func (p *person) clearFor(w *world, _ *customer, mandate string) {
	w.T.Helper()
	p.clear(w.scan(`SELECT request_id::text FROM mandates WHERE id=$1`, mandate))
}

// PS-J23 and PS-J24: exact bytes, real signatures, corrections, exports.
func TestPS14SignedReportIntegrityAndLifecycle(t *testing.T) {
	w := newWorld(t)
	lead, mate, u, m := w.firmMandate("BUILDING_INSPECTION", "INSPECTOR")
	mate.clearFor(w, u, m)
	lead.ok("POST", "/mandates/"+m+"/members", map[string]any{"account_id": mate.id, "role": "MEMBER"})
	photo := ids.New()
	pic := lead.file(m, "PHOTO", map[string]any{"media_id": photo})
	both := []any{map[string]any{"account_id": lead.id, "discipline": "BUILDING_INSPECTION"}, map[string]any{"account_id": mate.id, "discipline": "BUILDING_INSPECTION"}}
	draft := map[string]any{"kind": "INSPECTION_REPORT", "title": "Inspection of the house", "language": "en", "body": reportBody(map[string]any{"attachments": []any{pic}}), "signers": both, "valid_until": w.RT.Now().AddDate(0, 3, 0).Format(time.DateOnly)}
	id := lead.ok("POST", "/mandates/"+m+"/reports", draft)["id"].(string)
	r := lead.ok("POST", "/reports/"+id+"/submit", nil)
	draft["version"] = r["version"]
	lead.refused(409, "REPORT_FROZEN", "PUT", "/reports/"+id, draft)
	ok := map[string]any{"outcome": "APPROVED", "notes": "Read in full.", "manifest_digest": r["manifest_digest"]}
	lead.refused(403, "SECOND_READER_REQUIRED", "POST", "/reports/"+id+"/review", ok)
	mate.ok("POST", "/reports/"+id+"/review", ok)
	in := map[string]any{"manifest_digest": r["manifest_digest"], "discipline": "BUILDING_INSPECTION"}
	lead.stepUp()
	lead.refused(403, "", "POST", "/reports/"+id+"/sign", in) // a password is not a second factor
	if s := lead.sign(r, "BUILDING_INSPECTION"); s["state"] != "FINAL" {
		t.Fatalf("one of two signatures made it %v", s["state"])
	}
	lead.refused(409, "DUPLICATE", "POST", "/reports/"+id+"/sign", in)
	lead.refused(409, "ALREADY_SIGNED", "POST", "/reports/"+id+"/reopen", nil)
	lead.refused(409, "REPORT_NOT_CURRENT", "POST", "/reports/"+id+"/deliver", nil)
	w.setMedia(photo, map[string]any{"checksum_sha256": strings.Repeat("1", 64)})
	mate.enrol()
	mate.stepUp()
	mate.refused(409, "EVIDENCE_CHANGED", "POST", "/reports/"+id+"/sign", in)
	w.mu.Lock()
	delete(w.media, photo.String())
	w.mu.Unlock()
	s := mate.sign(r, "BUILDING_INSPECTION")
	if s["state"] != "SIGNED" || s["integrity"].(map[string]any)["signatures_valid"] != true || s["integrity"].(map[string]any)["legal_equivalence"] != "NOT_CLAIMED" {
		t.Fatalf("signed report %v", s["integrity"])
	}

	// The database refuses to change a signed byte or a signature.
	for _, q := range []string{`UPDATE reports SET content=content||' ',version=version+1 WHERE id=$1`, `UPDATE reports SET title='x',version=version+1 WHERE id=$1`, `UPDATE report_signatures SET signature='x' WHERE report_id=$1`, `DELETE FROM reports WHERE id=$1`} {
		if _, err := w.RT.Pool.Exec(t.Context(), q, id); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
	u.refused(404, "REPORT_NOT_FOUND", "GET", "/reports/"+id, nil) // signed but not delivered
	lead.ok("POST", "/reports/"+id+"/deliver", nil)
	if d := u.ok("GET", "/reports/"+id, nil); len(d["reviews"].([]any)) != 0 || d["integrity"].(map[string]any)["content_intact"] != true {
		t.Fatalf("client view %v", d["reviews"])
	}
	w.customer(platform.MarketplaceService).refused(404, "REPORT_NOT_FOUND", "GET", "/reports/"+id, nil)
	u.refused(409, "REPORT_CHANGED", "POST", "/reports/"+id+"/acknowledge", map[string]any{"manifest_digest": strings.Repeat("a", 64)})
	u.ok("POST", "/reports/"+id+"/acknowledge", map[string]any{"manifest_digest": r["manifest_digest"]})
	u.ok("POST", "/reports/"+id+"/files/"+pic+"/download", map[string]any{"purpose": "See the photo"})
	u.refused(404, "", "POST", "/reports/"+id+"/files/"+ids.New().String()+"/download", map[string]any{"purpose": "See the photo"})

	// Anyone holding the reference and digest can check it; nobody can guess.
	verify := func(digest any) map[string]any {
		res := w.public("POST", "/reports/verify", map[string]any{"report_id": id, "manifest_digest": digest})
		want(t, res, 200, "")
		return res.Data()
	}
	if v := verify(r["manifest_digest"]); v["genuine"] != true || v["current"] != true || len(v["signers"].([]any)) != 2 {
		t.Fatalf("verdict %v", v)
	}
	if v := verify(strings.Repeat("b", 64)); v["genuine"] != false || v["state"] != "" {
		t.Fatalf("verdict on a wrong digest %v", v)
	}

	// An exported original verifies with nothing but its own content.
	lead.stepUp()
	x := lead.ok("POST", "/reports/"+id+"/exports", map[string]any{"kind": "ORIGINAL", "reason": "Court bundle"})
	var doc struct {
		Content, Manifest string
		Digest            string            `json:"manifest_sha256"`
		Keys              map[string]string `json:"public_keys"`
		Signatures        []struct {
			Statement, Signature string
			KeyID                string `json:"key_id"`
		}
	}
	if err := json.Unmarshal([]byte(x["document"].(string)), &doc); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(doc.Manifest))
	body := sha256.Sum256([]byte(doc.Content))
	if hex.EncodeToString(sum[:]) != doc.Digest || !strings.Contains(doc.Manifest, hex.EncodeToString(body[:])) || len(doc.Signatures) != 2 {
		t.Fatal("exported digests do not match the exported bytes")
	}
	for _, g := range doc.Signatures {
		k, _ := base64.StdEncoding.DecodeString(doc.Keys[g.KeyID])
		sig, _ := base64.StdEncoding.DecodeString(g.Signature)
		if !ed25519.Verify(k, []byte(g.Statement), sig) || !strings.Contains(g.Statement, doc.Digest) || ed25519.Verify(k, []byte(g.Statement+" "), sig) {
			t.Fatal("an exported signature does not verify")
		}
	}
	x = lead.ok("POST", "/reports/"+id+"/exports", map[string]any{"kind": "REDACTED", "redactions": []string{"body.findings.0.detail"}, "reason": "Insurer copy"})
	if c := x["document"].(string); strings.Contains(c, "tiles are missing") || !strings.Contains(c, "REDACTED DERIVATIVE") || strings.Contains(c, "signature\":") {
		t.Fatalf("redacted copy: %s", c)
	}
	lead.refused(422, "UNKNOWN_PATH", "POST", "/reports/"+id+"/exports", map[string]any{"kind": "REDACTED", "redactions": []string{"body.nothing"}, "reason": "Insurer copy"})
	x = lead.ok("POST", "/reports/"+id+"/exports", map[string]any{"kind": "ACCESSIBLE", "reason": "Screen reader"})
	if c := x["document"].(string); !strings.Contains(c, "Proceed after the listed repairs.") || !strings.Contains(c, "This summary is an aid") {
		t.Fatalf("accessible copy: %s", c)
	}

	// A correction keeps the old bytes and ends reliance on them.
	u.ok("POST", "/reports/"+id+"/query", map[string]any{"notes": "Which tiles exactly?"})
	n := lead.ok("POST", "/reports/"+id+"/corrections", map[string]any{"reason": "Named the tiles"})
	nid := n["id"].(string)
	lead.refused(409, "DUPLICATE", "POST", "/reports/"+id+"/corrections", map[string]any{"reason": "A second one"})
	draft["version"], draft["signers"] = n["version"], both[:1]
	lead.ok("PUT", "/reports/"+nid, draft)
	f := lead.ok("POST", "/reports/"+nid+"/submit", nil)
	mate.ok("POST", "/reports/"+nid+"/review", map[string]any{"outcome": "APPROVED", "notes": "Better.", "manifest_digest": f["manifest_digest"]})
	if v := verify(r["manifest_digest"]); v["current"] != true {
		t.Fatal("the old report lapsed before its replacement was signed")
	}
	lead.sign(f, "BUILDING_INSPECTION")
	if v := verify(r["manifest_digest"]); v["genuine"] != true || v["current"] != false || v["state"] != "SUPERSEDED" {
		t.Fatalf("superseded report %v", v)
	}

	// Validity ends by itself; signing needs a current licence.
	w.now += 100 * 24 * time.Hour
	w.sweep()
	if k := w.scan(`SELECT expiry_notified::text FROM reports WHERE id=$1`, nid); k != "true" {
		t.Fatal("no expiry announcement")
	}
}

// PS-J43 and PS-J23: decisions lock, they never rewrite.
func TestPS19QuarantineDecisions(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("solo")
	p.qualify("INSPECTOR", "NG")
	u := w.customer(platform.IndividualOwnerService)
	m := p.engage(u, p.offer("BUILDING_INSPECTION", "NG"), "BUILDING_INSPECTION", "NG-LA", nil)
	forged := p.file(m, "TITLE", nil)
	r := p.issue(m, "INSPECTION_REPORT", "BUILDING_INSPECTION", map[string]any{"body": reportBody(map[string]any{"attachments": []any{forged}})})
	id := r["id"].(string)
	d := map[string]any{"subject_type": "EVIDENCE", "subject_id": forged, "action": "QUARANTINE", "reason": "The registry denies this paper.", "decision_reference": "case-q-1", "decision_version": 1}
	want(t, w.Service(platform.MarketplaceService, ids.Nil, "POST", "/professionals/integrity-decisions", "q-0000001", d), 403, "")
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/integrity-decisions", "q-0000002", d), 201, "")
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/integrity-decisions", "q-0000003", d), 409, "DUPLICATE")
	p.refused(403, "EVIDENCE_QUARANTINED", "POST", "/evidence/"+forged+"/download", map[string]any{"purpose": "Look again"})
	v := u.ok("GET", "/reports/"+id, nil)
	if v["state"] != "QUARANTINED" || v["integrity"].(map[string]any)["current"] != false || v["integrity"].(map[string]any)["signatures_valid"] != true {
		t.Fatalf("report on a forged paper: %v", v["integrity"])
	}
	u.refused(403, "REPORT_QUARANTINED", "POST", "/reports/"+id+"/files/"+forged+"/download", map[string]any{"purpose": "Look again"})
	d["subject_type"], d["subject_id"], d["action"], d["decision_reference"] = "REPORT", id, "RESTORE", "appeal-q-1"
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/integrity-decisions", "q-0000004", d), 201, "")
	if v = u.ok("GET", "/reports/"+id, nil); v["state"] != "SIGNED" || v["manifest_digest"] != r["manifest_digest"] {
		t.Fatalf("restored report %v", v["state"])
	}
	// Admin has no signing route: a decision never adds a signature.
	if n := w.scan(`SELECT count(*)::text FROM report_signatures WHERE report_id=$1`, id); n != "1" {
		t.Fatalf("%s signatures", n)
	}
}

// PS-J08 (evidence part): an off-platform client uploads through the link.
func TestPS05OffPlatformUpload(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("lawyer")
	p.qualify("LAWYER", "NG")
	k := p.ok("POST", "/clients", map[string]any{"kind": "INDIVIDUAL", "name": "Baba Ade", "consent_basis": "CLIENT_REQUEST", "consent_at": w.RT.Now()})["id"].(string)
	r := p.ok("POST", "/requests", work("CONVEYANCING", "NG-LA", "BUYER", map[string]any{"client_id": k}))["id"].(string)
	p.clear(r)
	q := p.quote(r, 1000000, nil)
	link := p.ok("POST", "/clients/"+k+"/access", map[string]any{"days": 14})["access_token"]
	post := func(path string, input any) map[string]any {
		t.Helper()
		res := w.public("POST", "/client-access"+path, map[string]any{"access_token": link, "input": input})
		if res.Status >= 300 {
			t.Fatalf("%s: %d %s", path, res.Status, res.Raw)
		}
		return res.Data()
	}
	m := post("/quotes/"+q["id"].(string)+"/accept", acceptance(q))
	p.stepUp()
	p.ok("POST", "/mandates/"+m["id"].(string)+"/accept", map[string]any{"terms_digest": m["terms_digest"]})
	doc := items(p.ok("POST", "/mandates/"+m["id"].(string)+"/evidence/requests", map[string]any{"from": "CLIENT", "items": []any{map[string]any{"category": "AGREEMENT", "label": "Sale offer", "confidentiality": "STANDARD"}}}))[0].(map[string]any)["id"].(string)
	up := post("/evidence/"+doc+"/upload", map[string]any{"filename": "offer.pdf", "mime_type": "application/pdf", "size_bytes": 2048, "checksum_sha256": strings.Repeat("c", 64)})
	res := w.public("POST", "/client-access/evidence/uploads/complete", map[string]any{"access_token": link, "input": map[string]any{"media_id": up["media_id"]}})
	want(t, res, 204, "")
	if v := post("/evidence/"+doc+"/file", map[string]any{"media_id": up["media_id"], "provenance": "My own copy"}); v["state"] != "PROVIDED" || v["sha256"] != strings.Repeat("c", 64) {
		t.Fatalf("evidence %v", v)
	}
}

// PS-J44 (upload part), PS-J15. A signed-in client sends a file here; nobody
// else can use or finish it.
func TestPS05ClientUploads(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("architect")
	p.qualify("ARCHITECT", "NG")
	u, other := w.customer(platform.IndividualOwnerService), w.customer(platform.IndividualOwnerService)
	m := p.engage(u, p.offer("ARCHITECTURAL_DESIGN", "NG"), "ARCHITECTURAL_DESIGN", "NG-LA", nil)
	doc := items(p.ok("POST", "/mandates/"+m+"/evidence/requests", map[string]any{"from": "CLIENT", "items": []any{map[string]any{"category": "DRAWING", "label": "Old plans", "confidentiality": "STANDARD"}}}))[0].(map[string]any)["id"].(string)
	in := map[string]any{"filename": "plans.dwg", "mime_type": "image/vnd.dwg", "size_bytes": 20 << 20, "checksum_sha256": strings.Repeat("d", 64), "resumable": true}
	up := u.ok("POST", "/files", in)
	id := up["media_id"].(string)
	sent := w.media[id]["request"].(map[string]any)
	if sent["media_class"] != "DESIGN_MODEL" || sent["resumable"] != true || sent["access_classification"] != "PRIVATE" || up["parts"].(map[string]any)["part_count"].(float64) != 3 {
		t.Fatalf("upload %v as %v", up, sent)
	}
	other.refused(404, "FILE_NOT_FOUND", "GET", "/files/"+id+"/parts", nil)
	other.refused(404, "FILE_NOT_FOUND", "POST", "/files/"+id+"/complete", nil)
	if v := u.ok("GET", "/files/"+id+"/parts", nil); len(v["next"].([]any)) != 1 || len(v["received"].([]any)) != 2 {
		t.Fatalf("parts %v", v)
	}
	u.ok("POST", "/files/"+id+"/complete", nil)
	if s := u.ok("GET", "/files/"+id, nil)["status"]; s != "READY" {
		t.Fatalf("status %v", s)
	}
	give := map[string]any{"media_id": id, "provenance": "From the builder"}
	if v := u.ok("POST", "/evidence/"+doc+"/file", give); v["state"] != "PROVIDED" {
		t.Fatalf("evidence %v", v)
	}
	// The same file is of no use to someone else.
	m2 := p.engage(other, p.offer("ARCHITECTURAL_DESIGN", "NG"), "ARCHITECTURAL_DESIGN", "NG-LA", nil)
	doc2 := items(p.ok("POST", "/mandates/"+m2+"/evidence/requests", map[string]any{"from": "CLIENT", "items": []any{map[string]any{"category": "DRAWING", "label": "Old plans", "confidentiality": "STANDARD"}}}))[0].(map[string]any)["id"].(string)
	other.refused(422, "", "POST", "/evidence/"+doc2+"/file", give)
}
