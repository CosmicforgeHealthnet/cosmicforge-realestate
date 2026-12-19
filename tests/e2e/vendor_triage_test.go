package e2e

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const pipeSerial = "WM-P5-B7"

func (j *plumbingJourney) permanentRepairTriage(demand domainkit.JobDemand) any {
	t := j.t
	t.Helper()
	path := buyerPrefix + "/service-requests/triage-uploads"
	name := "joint.png"
	input := map[string]any{"filename": name}
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	copy(img.Pix, []byte(name))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	document, mime := buf.Bytes(), "image/png"
	input["mime_type"], input["checksum_sha256"], input["size_bytes"] = mime, security.SHA256Hex(document), len(document)
	signed := j.request(j.buyer, "POST", path, input, 201)
	upload := signed["upload"].(map[string]any)
	id := signed["media"].(map[string]any)["media_id"].(string)
	req, err := http.NewRequestWithContext(t.Context(), upload["method"].(string), upload["url"].(string), bytes.NewReader(document))
	if err != nil {
		t.Fatal(err)
	}
	if headers, ok := upload["headers"].(map[string]any); ok {
		for k, v := range headers {
			req.Header.Set(k, v.(string))
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("fixture upload failed: %d", resp.StatusCode)
	}
	path += "/" + id
	j.request(j.other, "GET", path, nil, 404)
	j.request(j.buyer, "POST", path+"/complete", nil, 200)
	eventually(t, 30*time.Second, "buyer triage image clean", func() bool {
		return j.request(j.buyer, "GET", path, nil, 200)["status"] == "READY"
	})

	return struct {
		domainkit.JobDemand
		Triage domainkit.JobTriage `json:"triage"`
	}{demand, domainkit.JobTriage{Mode: "ON_SITE", Payer: "CUSTOMER", Confirmed: true, Safe: true, Model: "Joint assembly", Serial: pipeSerial, History: "Cold water joint leaking", Files: []ids.ID{ids.MustParse(id)}, Consent: true}}
}

func (j *plumbingJourney) privateRepairEvidence(field, revoked, lead string) {
	t := j.t
	t.Helper()
	path := field + "/triage-evidence"
	input := map[string]int{"version": 7, "index": 0}
	for _, actor := range []string{revoked, j.owner} {
		j.request(actor, "GET", field+"/access-instructions", nil, 404)
		j.request(actor, "POST", path, input, 404)
	}
	data := j.request(lead, "GET", field+"/access-instructions", nil, 200)
	if data["asset_serial"] != pipeSerial || data["access_requirements"] != "Ground floor" || data["media_ids"] != nil {
		t.Fatal("wrong assigned lead access")
	}
	j.request(lead, "POST", path, map[string]int{"version": 6, "index": 0}, 404)
	var grant domainkit.VisitLink
	mustStatus(t, j.asUser(lead, "POST", path, input, ids.New().String()), 200).data(t, &grant)
	j.verifyVisitImage(grant)
}
