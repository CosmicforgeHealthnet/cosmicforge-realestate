package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

const providerNotifications = providerPrefix + "/notifications"

func (j *plumbingJourney) activityEmail(enabled bool) {
	j.t.Helper()
	settings := map[string]any{"preferences": []map[string]any{
		{"category": "ACTIVITY", "channel": "PUSH", "enabled": false},
		{"category": "ACTIVITY", "channel": "EMAIL", "enabled": enabled},
	}}
	j.request(j.owner, "PUT", providerNotifications+"/preferences", settings, 200)
}

func (j *plumbingJourney) alertState(id string) string {
	t := j.t
	t.Helper()
	r := mustStatus(t, j.asUser(j.owner, "GET", providerNotifications+"/status", nil, ""), 200)
	if bytes.Contains(r.body, []byte("Ground floor")) || bytes.Contains(r.body, []byte("leaking pipe")) || bytes.Contains(r.body, []byte(j.email)) {
		t.Fatal("private incident detail in notification status")
	}
	var response struct {
		Items []struct {
			Request string `json:"request_id"`
			Urgent  bool   `json:"urgent"`
			State   string `json:"state"`
		}
	}
	r.data(t, &response)
	var state string
	for _, v := range response.Items {
		if v.Request == id {
			if !v.Urgent || state != "" {
				t.Fatal("missing priority or duplicate notification")
			}
			state = v.State
		}
	}
	return state
}

func (j *plumbingJourney) suppressedAlert(id string) {
	t := j.t
	t.Helper()
	eventually(t, 45*time.Second, "urgent request suppressed by channel preferences", func() bool {
		if j.alertState(id) == "SUPPRESSED" {
			return true
		}
		time.Sleep(250 * time.Millisecond)
		return false
	})
	if j.capturedMatch(j.email, regexp.MustCompile("(?i)urgent service request|review an urgent request")) {
		t.Fatal("suppressed notification was delivered")
	}
}

// The failed attempt stays queued in Provider. Restore the disposable
// Notification process and let the normal retry and status poll run.
func (j *plumbingJourney) requestDuringOutage(request domainkit.JobDemand) map[string]any {
	t := j.t
	t.Helper()
	t.Log("J40 urgent alert retries after Notification outage")
	j.activityEmail(true)
	j.stopAPI(platform.NotificationService)
	j.request(j.owner, "GET", providerNotifications+"/preferences", nil, 503)
	key := ids.New().String()
	open := func() map[string]any {
		t.Helper()
		return j.checked(j.asUser(j.buyer, "POST", buyerPrefix+"/service-requests", request, key), 200)
	}
	opened := open()
	id := opened["id"].(string)
	db, e := pgx.Connect(t.Context(), j.dbs[platform.ArtisanService])
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close(t.Context())
	eventually(t, 45*time.Second, "service notification attempted during outage", func() bool {
		var pending bool
		e := db.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM artisan_request_alerts WHERE request_id=$1 AND attempts>0 AND next_attempt<now()+interval '55 seconds' AND outcome IS NULL AND notification_id IS NULL)", id).Scan(&pending)
		if e != nil {
			t.Fatal(e)
		}
		if !pending {
			time.Sleep(250 * time.Millisecond)
		}
		return pending
	})
	if j.alertState(id) != "PENDING" {
		t.Fatal("unconfirmed delivery was reported as successful")
	}
	j.startAPI(platform.NotificationService)
	if replay := open(); replay["id"] != id {
		t.Fatal("replayed alert changed request")
	}
	subject := regexp.MustCompile("(?i)urgent service request|review an urgent request")
	eventually(t, 160*time.Second, "delivered and captured urgent email", func() bool {
		if j.capturedMatch(j.email, subject) && j.alertState(id) == "SENT" {
			return true
		}
		time.Sleep(500 * time.Millisecond)
		return false
	})
	if j.capturedMatch(j.email, regexp.MustCompile("Repair leaking pipe|Ground floor")) {
		t.Fatal("private issue or location in email")
	}
	var notification, recipient ids.ID
	e = db.QueryRow(t.Context(), `SELECT notification_id,recipient_id FROM artisan_request_alerts WHERE request_id=$1 AND attempts>=2 AND delivery_state='SENT'`, id).Scan(&notification, &recipient)
	if e != nil {
		t.Fatal("missing confirmed retry", e)
	}
	mail, e := pgx.Connect(t.Context(), j.dbs[platform.NotificationService])
	if e != nil {
		t.Fatal(e)
	}
	defer mail.Close(t.Context())
	var once bool
	e = mail.QueryRow(t.Context(), `SELECT count(*)=1 AND bool_and(n.notification_id=$1 AND n.recipient_id=$2 AND n.template_key='artisan.urgent_request'
 AND d.channel='EMAIL' AND d.status='SENT' AND a.outcome='ACCEPTED') FROM notification_requests n
 LEFT JOIN notification_deliveries d USING(notification_id) LEFT JOIN delivery_attempts a USING(delivery_id)
 WHERE n.caller_reference=$3 AND n.recipient_domain='artisan'`, notification, recipient, "job:"+id+":"+recipient.String()).Scan(&once)
	if e != nil || !once {
		t.Fatal("expected one urgent delivery on replay", e)
	}
	return opened
}

// Only the customer's opaque principal is configured. The local adapter
// fails every call so neither a join link nor a conversation can exist.
func (j *plumbingJourney) meetingOutage(booking string) <-chan string {
	t := j.t
	t.Helper()
	attempt := make(chan string, 1)
	acting := ids.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var doc struct {
			Class   string `json:"contextClass"`
			Context struct {
				Namespace string `json:"namespace"`
				Reference string `json:"reference"`
			} `json:"context"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if r.Method != "POST" || r.URL.Path != "/v1/conversations" || r.Header.Get("Authorization") != "Bearer test-meet" || r.Header.Get("CF-Acting-Principal") != acting.String() || decoder.Decode(&doc) != nil || doc.Class != "TRANSACTION" || doc.Context.Namespace != "cosmicforge-realestate-provider" || bytes.Contains([]byte(doc.Context.Reference), []byte(booking)) {
			t.Error("unexpected conversation request")
		}
		select {
		case attempt <- doc.Context.Reference:
		default:
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	principals, err := json.Marshal(map[string]ids.ID{"marketplace:" + j.buyerID.String(): ids.New()})
	if err != nil {
		t.Fatal(err)
	}
	env := j.env[platform.ArtisanService]
	env["PROVIDER_CFMEET_API_BASE_URL"] = server.URL
	env["PROVIDER_CFMEET_API_CREDENTIAL"] = "test-meet"
	env["PROVIDER_CFMEET_ACTING_PRINCIPAL_ID"] = acting.String()
	env["PROVIDER_CFMEET_PRINCIPALS"] = string(principals)
	j.restartWorker(platform.ArtisanService)
	return attempt
}

func (j *plumbingJourney) memberGrants(booking string, first, lead plumbingEmployee) (func(), func()) {
	t := j.t
	t.Helper()
	t.Log("J40 job authorization and CF Meet outage")
	const provider = providerPrefix + "/communications/contexts"
	const buyer = buyerPrefix + "/communications/contexts"
	req := map[string]any{"resource_id": booking, "resource_type": "JOB"}
	j.request(j.other, "POST", buyer, req, 404)
	j.request(lead.token, "POST", provider, req, 404)
	staff := j.request(first.token, "POST", provider, req, 202)
	id := staff["id"].(string)
	check := func(actor, path string, grant any) {
		t.Helper()
		d := j.request(actor, "GET", path+"/"+id, nil, 200)
		if d["grant_id"] != grant || d["resource_id"] != booking || d["resource_type"] != "JOB" || d["expires_at"] == nil || d["state"] != "PENDING_AUTHORITY" || d["conversation_ref"] != nil || d["join_url"] != nil {
			t.Fatal("membership authority invented or changed")
		}
	}
	check(first.token, provider, staff["grant_id"])
	attempt := j.meetingOutage(booking)
	client := j.request(j.buyer, "POST", buyer, req, 202)
	j.lists(buyer, id, j.buyer, j.other)
	owner := j.request(j.owner, "POST", provider, req, 202)
	if client["id"] != id || owner["id"] != id || client["grant_id"] == owner["grant_id"] || client["grant_id"] == staff["grant_id"] {
		t.Fatal("job context not scoped per participant")
	}
	select {
	case ref := <-attempt:
		if ref != "communication-context:"+id {
			t.Fatal("wrong opaque reference")
		}
	case <-time.After(45 * time.Second):
		t.Fatal("no attempt to reach the isolated CF Meet adapter")
	}
	check(j.buyer, buyer, client["grant_id"])
	check(j.owner, provider, owner["grant_id"])
	j.request(j.other, "GET", buyer+"/"+id, nil, 404)
	// Saying no to calls works while CF Meet is away; saying yes does not.
	quiet := map[string]any{"grant_id": client["grant_id"], "peer_grant_id": owner["grant_id"], "consent_version": 0, "voice": false, "video": false, "direct_exchange": false}
	j.request(j.other, "POST", buyer+"/"+id+"/consent", quiet, 404)
	if v := j.request(j.buyer, "POST", buyer+"/"+id+"/consent", quiet, 200); v == nil {
		t.Fatal("the refusal of calls was not kept")
	}
	j.request(j.buyer, "POST", buyer+"/"+id+"/consent", quiet, 409)
	revoke := buyer + "/" + id + "/participants/revoke"
	j.request(j.buyer, "POST", revoke, map[string]any{"grant_id": staff["grant_id"]}, 404)
	if v := j.request(j.buyer, "POST", revoke, map[string]any{"grant_id": client["grant_id"]}, 202); v["state"] != "REVOKING" {
		t.Fatal("participant revocation ignored")
	}
	j.request(j.buyer, "GET", buyer+"/"+id, nil, 404)
	return func() {
			t.Helper()
			j.request(first.token, "GET", provider+"/"+id, nil, 404)
			j.request(first.token, "POST", provider, req, 404)
			replacement := j.request(lead.token, "POST", provider, req, 202)
			if replacement["id"] != id || replacement["grant_id"] == staff["grant_id"] {
				t.Fatal("replacement inherited old authority")
			}
			check(lead.token, provider, replacement["grant_id"])
			check(j.owner, provider, owner["grant_id"])
		}, func() {
			t.Helper()
			j.request(lead.token, "GET", provider+"/"+id, nil, 404)
			j.request(j.owner, "GET", provider+"/"+id, nil, 404)
		}
}

func (j *plumbingJourney) reviewEvidence(booking string, version int) {
	t := j.t
	t.Helper()
	path := buyerPrefix + "/service-bookings/" + booking + "/evidence"
	receipt := map[string]int{"version": version, "index": 0}
	j.request(j.other, "POST", path, receipt, 404)
	j.request(j.buyer, "POST", path, map[string]int{"version": version, "index": 1}, 404)
	var grant domainkit.VisitLink
	mustStatus(t, j.asUser(j.buyer, "POST", path, receipt, ids.New().String()), 200).data(t, &grant)
	j.verifyVisitImage(grant)
}
func (j *plumbingJourney) verifyVisitImage(grant domainkit.VisitLink) {
	t := j.t
	t.Helper()
	target, e := url.Parse(grant.URL)
	if e != nil || !grant.Valid(time.Now()) || !net.ParseIP(target.Hostname()).IsLoopback() || target.Query().Get("X-Amz-Signature") == "" {
		t.Fatal("expected an expiring local evidence signature")
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Get(grant.URL)
	if e != nil {
		t.Fatal("local evidence read failed")
	}
	defer response.Body.Close()
	var header [8]byte
	if _, e = io.ReadFull(response.Body, header[:]); e != nil || response.StatusCode != 200 || string(header[:]) != "\x89PNG\r\n\x1a\n" {
		t.Fatal("signed link did not return the visit photograph")
	}
}

// Reporting a service issue does not grant blanket access to notes,
// photographs or communications through the Admin case queue.
func (j *plumbingJourney) supportCase(booking string) {
	t := j.t
	t.Helper()
	t.Log("J40 assigned case evidence and signed resolution")
	const complaints = buyerPrefix + "/complaints"
	const detail = "Inspect the replacement fitting after the repair"
	raw := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0x56}, 1024)...)
	photo := j.upload(j.buyer, "IMAGE", "fitting.jpg", "image/jpeg", raw, nil)
	report := map[string]any{"source_kind": "BOOKING", "source_id": booking, "reason": "QUALITY", "detail": detail, "evidence_media_ids": []ids.ID{photo}}
	ref := j.request(j.buyer, "POST", complaints, report, 202)["id"].(string)
	id := j.openCase("HIGH_RISK", "feedback:"+ref)
	path := "/cases/" + id
	read := func(actor, route string, status int, show bool) {
		t.Helper()
		r := mustStatus(t, adminRequest(t, j.gateway, actor, "GET", route, nil, "", ""), status)
		if bytes.Contains(r.body, []byte(photo.String())) != show || bytes.Contains(r.body, []byte(detail)) != show {
			t.Fatal("wrong case evidence scope")
		}
	}
	read(j.reviewer, "/cases?kind=HIGH_RISK", 200, false)
	read(j.reviewer, path, 403, false)
	j.admin(false, path+"/claim", map[string]any{}, 200)
	read(j.supervisor, path, 403, false)
	read(j.reviewer, path, 200, true)
	j.admin(false, path+"/propose", map[string]string{"outcome": "CLEARED", "rationale": "Reviewed the replacement fitting and work report"}, 200)
	read(j.supervisor, path, 200, true)
	j.admin(true, path+"/decide", map[string]string{"rationale": "Evidence is consistent with the accepted repair"}, 200)
	read(j.supervisor, "/cases?kind=HIGH_RISK", 200, false)
	eventually(t, 140*time.Second, "customer complaint resolution", func() bool {
		rows, _ := j.request(j.buyer, "GET", complaints, nil, 200)["items"].([]any)
		for _, raw := range rows {
			row := raw.(map[string]any)
			if row["id"] == ref && row["admin_case_id"] == id && row["state"] == "CLEARED" {
				return true
			}
		}
		time.Sleep(500 * time.Millisecond)
		return false
	})
}
