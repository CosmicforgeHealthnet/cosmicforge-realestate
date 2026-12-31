package integration

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A person with little data opens a small copy, and somebody else's paper
// opens with a mark. The original, its checksum and its rules stay.
func TestSmallAndMarkedCopies(t *testing.T) {
	h := newHarness(t)
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 1500, 1000)), nil); err != nil {
		t.Fatal(err)
	}
	owner := ids.New()
	picture := h.ready(owner, "IMAGE", "image/jpeg", "house.jpg", photo.Bytes(), "PRIVATE")
	paper := h.ready(owner, "DOCUMENT", "application/pdf", "deed.pdf", []byte("%PDF-1.7 deed"), "PRIVATE")

	type link struct {
		URL, Size string
		Marked    bool
	}
	open := func(id ids.ID, body map[string]any, want int) link {
		t.Helper()
		r := h.do(call{method: "POST", path: "/internal/v1/media/" + id.String() + "/download-url", as: platform.IndividualOwnerService, body: body})
		if r.status != want {
			t.Fatalf("%v: %d %s", body, r.status, r.body)
		}
		var out link
		if want == 200 {
			r.data(t, &out)
		}
		return out
	}
	width := func(l link) int {
		t.Helper()
		resp, err := http.Get(l.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%d %v", resp.StatusCode, err)
		}
		return img.Bounds().Dx()
	}
	copies := func() (n int) {
		t.Helper()
		if err := h.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM media_copies`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if l := open(picture, map[string]any{}, 200); l.Size != "ORIGINAL" || l.Marked || width(l) != 1500 {
		t.Fatalf("%+v", l)
	}
	for range 2 {
		if l := open(picture, map[string]any{"size": "THUMBNAIL"}, 200); l.Size != "THUMBNAIL" || width(l) != 320 {
			t.Fatalf("%+v", l)
		}
	}
	if copies() != 1 {
		t.Fatalf("%d copies for one size", copies())
	}
	marked := open(picture, map[string]any{"mark": "Shared copy 8F3A21C0"}, 200)
	if !marked.Marked || marked.Size != "LARGE" || width(marked) != 1500 {
		t.Fatalf("%+v", marked)
	}
	// A document that is no picture says plainly that it has no mark.
	if l := open(paper, map[string]any{"mark": "Shared copy", "size": "SMALL"}, 200); l.Marked || l.Size != "ORIGINAL" {
		t.Fatalf("%+v", l)
	}
	open(picture, map[string]any{"size": "HUGE"}, 400)
	open(picture, map[string]any{"mark": "line\nbreak"}, 400)

	// Somebody without access makes no copy.
	if r := h.do(call{method: "POST", path: "/internal/v1/media/" + picture.String() + "/download-url", as: platform.NotificationService, body: map[string]any{"size": "SMALL"}}); r.status < 400 || copies() != 2 {
		t.Fatalf("%d, %d copies", r.status, copies())
	}

	h.clock.advance(25 * time.Hour)
	if err := h.app.Service.DropMarkedCopies(context.Background()); err != nil || copies() != 1 {
		t.Fatalf("%v, %d copies", err, copies())
	}
	// Deleting the file deletes its copies, also when storage was away.
	if _, err := h.app.Pool.Exec(context.Background(), `UPDATE media_objects SET status='DELETE_PENDING',next_work_at=$2 WHERE media_id=$1`, picture, h.clock.now()); err != nil {
		t.Fatal(err)
	}
	h.store.setDown(true)
	if n, _ := h.app.Service.DeleteDue(context.Background(), "test", 5); n != 0 || copies() != 1 {
		t.Fatalf("deleted %d while storage was away", n)
	}
	h.store.setDown(false)
	h.clock.advance(2 * time.Minute)
	if n, err := h.app.Service.DeleteDue(context.Background(), "test", 5); err != nil || n != 1 || copies() != 0 {
		t.Fatalf("deleted %d, %v, %d copies left", n, err, copies())
	}
}
