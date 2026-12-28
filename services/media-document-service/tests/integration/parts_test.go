package integration

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type partsView struct {
	Size     int64   `json:"part_size_bytes"`
	Count    int32   `json:"part_count"`
	Received []int32 `json:"received"`
	Next     []struct {
		Number  int32             `json:"number"`
		Size    int64             `json:"size_bytes"`
		URL     string            `json:"url"`
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
	} `json:"next"`
}

const dwgType = "image/vnd.dwg"

// A large drawing continues after a broken connection, is joined once and
// becomes usable only after the whole file has been scanned.
func TestResumableDrawing(t *testing.T) {
	h := newHarness(t)
	me := serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.New()}
	start := func(content []byte, declared string) (upload, map[string]any) {
		t.Helper()
		if declared == "" {
			declared = sum(content)
		}
		r := h.do(call{method: "POST", path: "/api/v1/media/uploads", as: platform.APIGateway, gateway: true, actor: &me, key: ids.New().String(),
			body: map[string]any{"media_class": "DESIGN_MODEL", "filename": "tower.dwg", "mime_type": dwgType, "size_bytes": len(content), "checksum_sha256": declared, "resumable": true}})
		if r.status != 201 {
			t.Fatalf("start %d %s", r.status, r.body)
		}
		var u upload
		var raw map[string]any
		r.data(t, &u)
		r.data(t, &raw)
		return u, raw
	}
	parts := func(id ids.ID, who *serviceauth.Delegation, status int) (v partsView) {
		t.Helper()
		r := h.do(call{method: "POST", path: "/api/v1/media/" + id.String() + "/upload-parts", as: platform.APIGateway, gateway: true, actor: who})
		if r.status != status {
			t.Fatalf("parts %d %s", r.status, r.body)
		}
		if status == 200 {
			r.data(t, &v)
		}
		return v
	}
	send := func(content []byte, v partsView, i int) int {
		t.Helper()
		p := v.Next[i]
		from := int64(p.Number-1) * v.Size
		req, _ := http.NewRequest(p.Method, p.URL, bytes.NewReader(content[from:from+p.Size]))
		for k, x := range p.Headers {
			req.Header.Set(k, x)
		}
		req.ContentLength = p.Size
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	finish := func(id ids.ID) result {
		return h.do(call{method: "POST", path: "/api/v1/media/" + id.String() + "/complete", as: platform.APIGateway, gateway: true, actor: &me, key: ids.New().String()})
	}

	drawing := append([]byte("AC1032\x00\x00"), bytes.Repeat([]byte("line work "), 1800000)...) // 17 MiB: three parts
	u, raw := start(drawing, "")
	if raw["upload"] != nil || raw["parts"].(map[string]any)["part_count"].(float64) != 3 {
		t.Fatalf("start %v", raw)
	}
	id := u.Media.MediaID
	if r := finish(id); r.status != 409 || r.code() != "UPLOAD_NOT_RECEIVED" {
		t.Fatalf("finished without parts: %d %s", r.status, r.body)
	}
	other := me
	other.ActorID = ids.New()
	parts(id, &other, 404)
	v := parts(id, &me, 200)
	if v.Count != 3 || len(v.Next) != 3 || v.Next[2].Size != int64(len(drawing))-2*v.Size {
		t.Fatalf("parts %+v", v)
	}
	for _, i := range []int{0, 2} {
		if s := send(drawing, v, i); s != 200 {
			t.Fatalf("part %d: %d", i+1, s)
		}
	}
	if r := finish(id); r.status != 409 || r.code() != "UPLOAD_NOT_RECEIVED" {
		t.Fatalf("finished with a hole: %d %s", r.status, r.body)
	}
	if v = parts(id, &me, 200); len(v.Received) != 2 || len(v.Next) != 1 || v.Next[0].Number != 2 {
		t.Fatalf("after the break %+v", v)
	}
	send(drawing, v, 0)
	for range 2 {
		if r := finish(id); r.status != 200 {
			t.Fatalf("finish %d %s", r.status, r.body)
		}
	}
	if s, _ := h.status(id); s != "UPLOADED" {
		t.Fatalf("usable before the scan: %s", s)
	}
	h.scan()
	if s, why := h.status(id); s != "READY" {
		t.Fatalf("drawing %s %s", s, why)
	}

	// Parts that do not make the declared file never become usable.
	bad, _ := start(drawing, sum([]byte("another file")))
	v = parts(bad.Media.MediaID, &me, 200)
	for i := range v.Next {
		send(drawing, v, i)
	}
	if r := finish(bad.Media.MediaID); r.status != 200 {
		t.Fatalf("finish %d %s", r.status, r.body)
	}
	h.scan()
	if s, why := h.status(bad.Media.MediaID); s != "REJECTED" || why != "CHECKSUM_MISMATCH" {
		t.Fatalf("wrong file %s %s", s, why)
	}

	// An abandoned upload closes and leaves nothing in storage.
	left, _ := start(drawing, "")
	send(drawing, parts(left.Media.MediaID, &me, 200), 0)
	h.clock.advance(25 * time.Hour)
	if r := finish(left.Media.MediaID); r.status != 409 || r.code() != "UPLOAD_SESSION_EXPIRED" {
		t.Fatalf("late finish %d %s", r.status, r.body)
	}
	if _, err := h.app.Service.ExpireUploadSessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	parts(left.Media.MediaID, &me, 409)
	var open int
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM upload_sessions WHERE status='EXPIRED' AND storage_upload_id IS NOT NULL`).Scan(&open); err != nil || open != 0 {
		t.Fatalf("%d unfinished uploads kept: %v", open, err)
	}

	// A whole-file upload keeps working as before and has no parts.
	whole, _ := h.initiate(ids.New(), "DOCUMENT", "application/pdf", "a.pdf", pdfBytes, "", "")
	r := h.do(call{method: "POST", path: "/internal/v1/media/" + whole.Media.MediaID.String() + "/upload-parts", as: platform.IndividualOwnerService})
	if whole.Upload.URL == "" || r.status != 409 || r.code() != "UPLOAD_NOT_RESUMABLE" {
		t.Fatalf("whole file %d %s", r.status, r.body)
	}
}

// Renamed and executable files do not pass as drawings.
func TestDrawingContentIsChecked(t *testing.T) {
	h := newHarness(t)
	ifc := []byte("ISO-10303-21;\nHEADER;\nFILE_SCHEMA(('IFC4X3'));\nENDSEC;\n")
	for _, x := range []struct {
		mime, name string
		content    []byte
		state      string
	}{
		{"application/x-step", "house.ifc", ifc, "READY"},
		{"image/vnd.dxf", "plan.dxf", []byte("0\nSECTION\n2\nHEADER\n0\nENDSEC\n0\nEOF\n"), "READY"},
		{dwgType, "plan.dwg", ifc, "REJECTED"},
		{dwgType, "plan.dwg", []byte("MZ\x90\x00 not a drawing"), "REJECTED"},
	} {
		u, r := h.initiate(ids.New(), "DESIGN_MODEL", x.mime, x.name, x.content, "", "")
		if r.status != 201 {
			t.Fatalf("%s: %d %s", x.name, r.status, r.body)
		}
		h.put(u, x.content)
		h.complete(u.Media.MediaID, ids.New().String())
		h.scan()
		if s, why := h.status(u.Media.MediaID); s != x.state {
			t.Fatalf("%s: %s %s", x.name, s, why)
		}
	}
	if _, r := h.initiate(ids.New(), "DESIGN_MODEL", "application/zip", "plan.zip", ifc, "", ""); r.status != 422 {
		t.Fatalf("archive %d", r.status)
	}
}
