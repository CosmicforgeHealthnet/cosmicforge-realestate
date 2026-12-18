package integration

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type intakeCheck struct {
	private   domainkit.JobTriage
	dirty     atomic.Bool
	downloads atomic.Int32
}

func exerciseTriage(t *testing.T, k *domaintest.Kit, d *domainkit.BuyerDemand, job func(ids.ID, string, any) domaintest.Response) *intakeCheck {
	t.Helper()
	actor := d.Buyer
	image, video, foreign := ids.New(), ids.New(), ids.New()
	test := &intakeCheck{private: domainkit.JobTriage{Mode: "ON_SITE", Payer: "CUSTOMER", Confirmed: true, Safe: true, Model: "Wall enclosure", Serial: "WALL-4321", History: "Separation at second mortar joint", Files: []ids.ID{image, video}, Consent: true}}
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		raw := strings.TrimPrefix(c.Path, "/internal/v1/media/")
		if strings.HasSuffix(raw, "/download-url") {
			if raw != video.String()+"/download-url" || !c.Actor.IsZero() {
				t.Error("wrong attachment download")
			}
			test.downloads.Add(1)
			return 200, map[string]any{"media_id": video, "method": "GET", "url": "https://storage.example.test/request-video", "expires_at": time.Now().UTC().Add(time.Minute)}
		}
		id := ids.MustParse(raw)
		ref := domainkit.MediaRef{ID: id, OwnerDomain: "marketplace", OwnerType: domainkit.TriageOwner, OwnerID: actor, Class: "IMAGE", Classification: "DOMAIN_RESTRICTED", Status: "READY", ScanStatus: "CLEAN"}
		switch id {
		case video:
			ref.Class = "VIDEO"
		case image:
		case foreign:
			ref.OwnerID = ids.New()
		default:
			t.Error("unexpected request attachment")
		}
		if test.dirty.Load() {
			ref.ScanStatus = "PENDING"
		}
		return 200, ref
	}
	invalid := func(change func(*domainkit.JobTriage), status int) {
		t.Helper()
		bad := test.private
		change(&bad)
		d.Intake = &bad
		if r := job(actor, "", *d); r.Status != status {
			t.Fatalf("expected %d, got %d: %s", status, r.Status, r.Raw)
		}
	}
	invalid(func(v *domainkit.JobTriage) { v.Files = []ids.ID{foreign} }, 422)
	invalid(func(v *domainkit.JobTriage) { v.Payer = "TENANT" }, 400)
	invalid(func(v *domainkit.JobTriage) { v.Safe = false }, 400)
	invalid(func(v *domainkit.JobTriage) { v.Consent = false }, 400)
	test.dirty.Store(true)
	invalid(func(v *domainkit.JobTriage) {}, 422)
	test.dirty.Store(false)
	d.Intake = &test.private
	return test
}

func (v *intakeCheck) privateScope(t *testing.T, rs ...domaintest.Response) {
	t.Helper()
	for _, r := range rs {
		raw := string(r.Raw)
		if strings.Contains(raw, v.private.Serial) || strings.Contains(raw, v.private.Files[0].String()) || strings.Contains(raw, v.private.Files[1].String()) || !strings.Contains(raw, v.private.Model) || !strings.Contains(raw, `"file_count":2`) {
			t.Fatal("scope summary or private evidence boundary changed")
		}
	}
}

func (v *intakeCheck) checkAccess(t *testing.T, k *domaintest.Kit, actor ids.ID, booking string, status int) {
	t.Helper()
	path := "/artisan/jobs/" + booking + "/triage-evidence"
	get := func(version, index, want int) {
		t.Helper()
		r := k.Actor(actor, "POST", path, ids.New().String(), map[string]any{"version": version, "index": index})
		if r.Status != want || (want == 200) != strings.Contains(string(r.Raw), "/request-video") {
			t.Fatalf("expected %d got %d: %s", want, r.Status, r.Raw)
		}
	}
	count := v.downloads.Load()
	version := 2
	if status == 200 && count != 0 {
		version = 5
	}
	if status == 200 {
		get(1, 1, 404)
		get(2, 2, 404)
		v.dirty.Store(true)
		get(version, 1, 422)
		v.dirty.Store(false)
	}
	get(version, 1, status)
	if status == 200 && v.downloads.Load() != count+1 {
		t.Fatal("download count", v.downloads.Load())
	}
}
