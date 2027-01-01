package e2e

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestVendorArtisanPublicRouteCompatibility(t *testing.T) {
	p := startCrossPlatformWithOwner(t, true)
	// Only the disposable test rail accepts these charges and original-instrument refunds.
	p.paystack.mu.Lock()
	p.paystack.refunds = make(map[string]testOriginalRefund)
	p.paystack.vendorPayout = &vendorTransferDouble{}
	p.paystack.mu.Unlock()
	p.stopAPI(platform.PaymentService)
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"capabilities":["COLLECTION"]`, `"capabilities":["COLLECTION","TRANSFER"],"payout_approved":true,"payout_fee_approved":true,"payout_approval_ref":"disposable-register-fixture","payout_fee_minor":0`, 1)
		env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"mode":"test"`, `"mode":"test","refund_approved":true,"refund_approval_ref":"test-only-original-charge"`, 1)
		env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"MANAGER_FEE"`, `"MANAGER_FEE","VENDOR_GOODS","VENDOR_WHOLESALE","ARTISAN_SERVICE","VENDOR_MANUFACTURING","COMMERCE_POS"`, 1)
	}
	p.startAPI(platform.PaymentService)
	p.restartWorker(platform.PaymentService)
	legacy := "/api/v1/artisan"
	canonical := platform.VendorArtisanAPIPrefix
	call := func(method, path, token string, body any, key string, want int) response {
		t.Helper()
		r := send(t, method, p.gateway+path, token, "", body, key)
		if r.status != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, r.status, want, r.body)
		}
		return r
	}

	// The canonical route carries on the registration the older route began.
	const legacyEmail = "provider@example.test"
	registration := map[string]string{"email": legacyEmail, "phone": testPhone(legacyEmail), "display_name": "Test Provider"}
	var started, repeated struct {
		ID string `json:"challenge_id"`
	}
	call(http.MethodPost, legacy+"/auth/register", "", registration, "", http.StatusAccepted).data(t, &started)
	call(http.MethodPost, canonical+"/auth/register", "", registration, "", http.StatusAccepted).data(t, &repeated)
	if started != repeated {
		t.Fatal("a repeated registration replaced the code on its way")
	}
	for _, prefix := range []string{legacy, canonical} {
		for _, path := range []string{"/auth/register", "/auth/login"} {
			call(http.MethodPost, prefix+path, "", map[string]string{"email": legacyEmail, "password": "correct horse battery"}, "", http.StatusBadRequest)
		}
	}
	login := call(http.MethodPost, canonical+"/auth/otp/verify", "", map[string]string{"challenge_id": started.ID, "code": p.capturedCode(legacyEmail)}, "", http.StatusOK)
	var session struct {
		AccessToken string `json:"access_token"`
	}
	login.data(t, &session)
	if session.AccessToken == "" {
		t.Fatal("missing access token")
	}
	oldAccount := call(http.MethodGet, legacy+"/me", session.AccessToken, nil, "", http.StatusOK)
	newAccount := call(http.MethodGet, canonical+"/me", session.AccessToken, nil, "", http.StatusOK)
	var oldIdentity, newIdentity struct {
		ID string `json:"id"`
	}
	oldAccount.data(t, &oldIdentity)
	newAccount.data(t, &newIdentity)
	if oldIdentity.ID == "" || oldIdentity != newIdentity {
		t.Fatalf("account identity changed between routes: %v / %v", oldIdentity, newIdentity)
	}
	call(http.MethodGet, canonical+"/me", "", nil, "", http.StatusUnauthorized)
	call(http.MethodGet, "/internal/v1/artisans/search", session.AccessToken, nil, "", http.StatusNotFound)

	var sessions struct {
		Items []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"items"`
	}
	call(http.MethodGet, canonical+"/auth/sessions", session.AccessToken, nil, "", http.StatusOK).data(t, &sessions)
	if len(sessions.Items) != 1 || !sessions.Items[0].Current || sessions.Items[0].ID == "" {
		t.Fatalf("current session not identified: %+v", sessions.Items)
	}
	call(http.MethodDelete, canonical+"/auth/sessions/"+sessions.Items[0].ID, session.AccessToken, nil, "", http.StatusNoContent)
	call(http.MethodGet, legacy+"/me", session.AccessToken, nil, "", http.StatusUnauthorized)
	call(http.MethodGet, canonical+"/me", session.AccessToken, nil, "", http.StatusUnauthorized)

	{
		p.apiEnv[platform.MarketplaceService]["MEDIA_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
		p.env[platform.MarketplaceService]["MEDIA_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
		p.apiEnv[platform.MarketplaceService]["VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
		p.env[platform.MarketplaceService]["VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
		p.restartWorker(platform.MarketplaceService)
		p.startAPI(platform.MarketplaceService)
		db, err := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close(t.Context())
		profile := ids.New()
		// Seed a previously verified legacy profile. Verification lifecycle
		// itself is covered by the Artisan directory integration tests.
		if _, err := db.Exec(t.Context(), `INSERT INTO artisan_profiles (id,account_id,display_name,trades,regions,listed,state,verification_id,verified_at)
			VALUES ($1,$2,'Ayo Property Repairs',ARRAY['PLUMBING'],ARRAY['NG-LA'],true,'VERIFIED',$3,now())`, profile, oldIdentity.ID, ids.New()); err != nil {
			t.Fatal(err)
		}
		r := call(http.MethodGet, "/api/v1/marketplace/artisans?trade=PLUMBING&region=NG-LA", "", nil, "", http.StatusOK)
		var data struct {
			Items []struct {
				ProfileID ids.ID `json:"profile_id"`
			} `json:"items"`
		}
		r.data(t, &data)
		if len(data.Items) != 1 || data.Items[0].ProfileID != profile || bytes.Contains(r.body, []byte(oldIdentity.ID)) {
			t.Fatalf("unexpected public directory result: %s", r.body)
		}
	}

	otpKey := base64.RawURLEncoding.EncodeToString(security.RandomBytes(32))
	for _, env := range []map[string]string{p.apiEnv[platform.ArtisanService], p.env[platform.ArtisanService]} {
		env["VENDOR_ARTISAN_OTP_KEY"] = otpKey
		env["PROFESSIONAL_SERVICES_SERVICE_URL"] = p.internal[platform.ProfessionalServicesService]
		env["ARTISAN_LEGACY_SELF_REGISTRATION"] = "false"
		env["NOTIFICATION_SERVICE_URL"] = p.internal[platform.NotificationService]
		env["MEDIA_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
		env["ADMIN_SERVICE_URL"] = p.internal[platform.AdminService]
		env["PAYMENT_SERVICE_URL"] = p.internal[platform.PaymentService]
	}
	p.startAPI(platform.ArtisanService)
	p.restartWorker(platform.ArtisanService)
	const email = "dual-role-provider@example.test"
	session.AccessToken, _ = p.codeSignUp(canonical, email)
	code := p.capturedCode(email)
	var challenge struct {
		ID string `json:"challenge_id"`
	}
	var draft struct {
		ID          string `json:"id"`
		WorkspaceID string `json:"workspace_id"`
	}
	call(http.MethodPost, canonical+"/onboarding", session.AccessToken, map[string]any{"legal_type": "BUSINESS", "roles": []string{"VENDOR", "ARTISAN"}}, ids.New().String(), http.StatusCreated).data(t, &draft)
	call(http.MethodGet, canonical+"/work-requests", session.AccessToken, nil, "", http.StatusForbidden)
	workspace := canonical + "/workspaces/" + draft.WorkspaceID
	call(http.MethodPatch, workspace, session.AccessToken, map[string]any{
		"expected_version": 1, "legal_name": "Test Repairs Limited", "registration_country": "NG", "registration_registry": "CAC", "registration_number": "RC-TEST-1234",
	}, ids.New().String(), http.StatusOK)
	uploadProof := func(filename, role, category string) ids.ID {
		t.Helper()
		document := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(filename+" fixture\n"), 50)...)
		mime := "application/pdf"
		if role == "IMAGE" || role == "SERVICE_BEFORE" || role == "SERVICE_AFTER" || role == "SERVICE_CHANGE" {
			var b bytes.Buffer
			img := image.NewRGBA(image.Rect(0, 0, 64, 64))
			img.Pix[0] = byte(len(filename))
			img.Pix[3] = 255
			if err := png.Encode(&b, img); err != nil {
				t.Fatal(err)
			}
			document = b.Bytes()
			mime = "image/png"
		}
		var signed struct {
			Media struct {
				ID ids.ID `json:"media_id"`
			} `json:"media"`
			Upload struct {
				Method  string            `json:"method"`
				URL     string            `json:"url"`
				Headers map[string]string `json:"headers"`
			} `json:"upload"`
		}
		input := map[string]any{
			"filename": filename, "mime_type": mime, "size_bytes": len(document),
			"checksum_sha256": security.SHA256Hex(document),
		}
		uploads := workspace + "/verification-uploads"
		if strings.HasPrefix(role, "SERVICE_") {
			uploads = workspace + "/service-uploads"
			if category != "" {
				input["booking_id"] = category
			}
			input["purpose"] = role
		} else if role == "CERTIFICATION" || role == "IMAGE" {
			uploads = workspace + "/product-uploads"
			input["purpose"] = role
		} else if category != "" {
			input["purpose"], input["role"], input["category_key"] = "CATEGORY_ELIGIBILITY", role, category
		}
		call(http.MethodPost, uploads, session.AccessToken, input, ids.New().String(), http.StatusCreated).data(t, &signed)
		put, err := http.NewRequestWithContext(t.Context(), signed.Upload.Method, signed.Upload.URL, bytes.NewReader(document))
		if err != nil {
			t.Fatal(err)
		}
		for header, value := range signed.Upload.Headers {
			put.Header.Set(header, value)
		}
		uploaded, err := http.DefaultClient.Do(put)
		if err != nil {
			t.Fatal(err)
		}
		uploaded.Body.Close()
		if uploaded.StatusCode < 200 || uploaded.StatusCode >= 300 {
			t.Fatalf("verification document upload returned %d", uploaded.StatusCode)
		}
		mediaPath := uploads + "/" + signed.Media.ID.String()
		call(http.MethodPost, mediaPath+"/complete", session.AccessToken, nil, ids.New().String(), http.StatusOK)
		eventually(t, 20*time.Second, "verification document passed Media scanning", func() bool {
			r := call(http.MethodGet, mediaPath, session.AccessToken, nil, "", http.StatusOK)
			return bytes.Contains(r.body, []byte(`"status":"READY"`))
		})
		return signed.Media.ID
	}
	legalDocument := uploadProof("registration.pdf", "", "")
	var verification struct {
		ID string `json:"id"`
	}
	call(http.MethodPost, workspace+"/verification-cases", session.AccessToken,
		map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": []ids.ID{legalDocument}}, ids.New().String(), http.StatusCreated).data(t, &verification)
	casePath := canonical + "/verification-cases/" + verification.ID
	call(http.MethodPost, casePath+"/submit", session.AccessToken, nil, ids.New().String(), http.StatusAccepted)
	eventually(t, 30*time.Second, "verification decision read back from Verification Service sandbox", func() bool {
		r := call(http.MethodGet, casePath, session.AccessToken, nil, "", http.StatusOK)
		return bytes.Contains(r.body, []byte(`"status":"VERIFIED"`))
	})
	registry := call(http.MethodPost, casePath+"/refresh", session.AccessToken, nil, ids.New().String(), http.StatusOK)
	if !bytes.Contains(registry.body, []byte(`"registry_status":"REGISTERED"`)) {
		t.Fatalf("business registry claim was not bound to the verified case: %s", registry.body)
	}
	flowPath := canonical + "/onboarding/" + draft.ID
	const artisanCategory = "artisan/building-construction-trades/masonry-bricklaying"
	const vendorCategory = "vendor/building-materials-construction-supplies/cement-concrete-aggregates"
	call(http.MethodPut, flowPath+"/role-details/ARTISAN", session.AccessToken, map[string]any{
		"expected_version": 1, "details": map[string]any{"categories": []string{artisanCategory}, "regions": []string{"NG-LA"}},
	}, ids.New().String(), http.StatusOK)
	call(http.MethodPut, flowPath+"/role-details/VENDOR", session.AccessToken, map[string]any{
		"expected_version": 1, "details": map[string]any{"categories": []string{vendorCategory, projectFurnitureCategory}, "merchant_models": []string{"RETAIL", "MANUFACTURER", "WHOLESALE"}},
	}, ids.New().String(), http.StatusOK)
	categoryInput := map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": "ARTISAN", "category_key": artisanCategory, "media_ids": []ids.ID{legalDocument}}
	call(http.MethodPost, workspace+"/verification-cases", session.AccessToken, categoryInput, ids.New().String(), http.StatusUnprocessableEntity)
	call(http.MethodPost, flowPath+"/submit", session.AccessToken, nil, ids.New().String(), http.StatusAccepted)
	categoryInput["category_key"] = vendorCategory
	call(http.MethodPost, workspace+"/verification-cases", session.AccessToken, categoryInput, ids.New().String(), http.StatusBadRequest)
	categoryInput["category_key"] = artisanCategory
	mismatch := call(http.MethodPost, workspace+"/verification-cases", session.AccessToken, categoryInput, ids.New().String(), http.StatusUnprocessableEntity)
	if !bytes.Contains(mismatch.body, []byte(`"CATEGORY_DOCUMENT_MISMATCH"`)) {
		t.Fatalf("the existing legal document must not satisfy category evidence scope: %s", mismatch.body)
	}
	categoryDocument := uploadProof("trade-certificate.pdf", "ARTISAN", artisanCategory)
	productDocument := uploadProof("product-certificate.pdf", "CERTIFICATION", "")
	call("GET", workspace+"/verification-uploads/"+productDocument.String(), session.AccessToken, nil, "", 404)
	call("GET", workspace+"/product-uploads/"+categoryDocument.String(), session.AccessToken, nil, "", 404)
	categoryInput["media_ids"] = []ids.ID{categoryDocument}
	call(http.MethodPost, workspace+"/verification-cases", session.AccessToken, categoryInput, ids.New().String(), http.StatusCreated).data(t, &verification)
	categoryPath := canonical + "/verification-cases/" + verification.ID
	reviewPath := categoryPath + "/eligibility-review"
	call(http.MethodPost, reviewPath, session.AccessToken, nil, ids.New().String(), http.StatusUnprocessableEntity)
	call(http.MethodPost, categoryPath+"/submit", session.AccessToken, nil, ids.New().String(), http.StatusAccepted)
	eventually(t, 30*time.Second, "category decision read back from Verification Service sandbox", func() bool {
		r := call(http.MethodGet, categoryPath, session.AccessToken, nil, "", http.StatusOK)
		return bytes.Contains(r.body, []byte(`"status":"VERIFIED"`)) &&
			bytes.Contains(r.body, []byte(`"category_key":"`+artisanCategory+`"`))
	})
	vendorCases := call(http.MethodGet, workspace+"/verification-cases?role=VENDOR", session.AccessToken, nil, "", http.StatusOK)
	if !bytes.Contains(vendorCases.body, []byte(`"items":[]`)) {
		t.Fatalf("Artisan category evidence appeared under Vendor: %s", vendorCases.body)
	}
	pending := call(http.MethodPost, reviewPath, session.AccessToken, nil, ids.New().String(), http.StatusOK)
	if !bytes.Contains(pending.body, []byte(`"review_state":"UNDER_REVIEW"`)) {
		t.Fatalf("unexpected eligibility review: %s", pending.body)
	}
	reviewer, _ := p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
	supervisor, _ := p.domainUser(platform.DomainAdmin, "supervisor@admin.cross")
	mfa := p.adminMFA(supervisor)
	for pass := 1; pass <= 2; pass++ {
		p.run(string(platform.ArtisanService)+"-migrate", map[string]string{"DATABASE_URL": p.dbs[platform.ArtisanService]}, "catalogue", "--apply")
		db, err := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
		if err != nil {
			t.Fatal(err)
		}
		var counts [6]int
		err = db.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE level='DEPARTMENT'),count(*) FILTER(WHERE level='CATEGORY'),count(*) FILTER(WHERE level='CROSS_LINK'),(SELECT count(*) FROM provider_taxonomy_schema_drafts),(SELECT count(*) FROM provider_taxonomy_seed_units) FROM provider_taxonomy_nodes`).Scan(&counts[0], &counts[1], &counts[2], &counts[3], &counts[4], &counts[5])
		_ = db.Close(t.Context())
		if err != nil || counts != [6]int{1455, 17, 122, 23, 1089, 20} {
			t.Fatalf("catalogue pass %d counts %v: %v", pass, counts, err)
		}
	}
	var browse struct{ Items []struct{ Role string } }
	call("GET", "/api/v1/marketplace/catalogue/categories", "", nil, "", 200).data(t, &browse)
	counts := map[string]int{}
	for _, node := range browse.Items {
		counts[node.Role]++
	}
	if len(browse.Items) != 17 || counts["VENDOR"] != 9 || counts["ARTISAN"] != 8 {
		t.Fatal("marketplace role navigation", counts)
	}
	for role, want := range map[string]int{"VENDOR": 9, "ARTISAN": 8} {
		var departments struct{ Items []struct{ Role string } }
		call("GET", canonical+"/categories?role="+role, session.AccessToken, nil, "", 200).data(t, &departments)
		if len(departments.Items) != want {
			t.Fatalf("wrong %s department count %d", role, len(departments.Items))
		}
		for _, dept := range departments.Items {
			if dept.Role != role {
				t.Fatal("department role mismatch")
			}
		}
	}

	policy := map[string]any{
		"category_type_id": "0b274e69-abc0-55ce-bb9f-bb9fee0863bf", "role": "VENDOR", "schema_version": 1, "version": 1,
		"effective_at": time.Now().UTC().Add(-time.Minute), "listing_modes": []string{"READY_STOCK", "MADE_TO_ORDER", "RFQ"},
		"conditions": []string{"NEW"}, "required_proofs": []string{"LEGAL", "CATEGORY"},
		"aliases": []string{"Grey binder"}, "collections": []string{"Foundation"},
	}
	var rule struct{ ID, Digest, State string }
	const policyPath = "/vendor-artisan/categories/"
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", policyPath+"drafts", policy, "", ids.New().String()), 201).data(t, &rule)
	rulePath := policyPath + rule.ID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", rulePath+"/submit", map[string]string{"digest": rule.Digest}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", rulePath+"/publish", nil, "", ids.New().String()), 409)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", rulePath+"/approve", map[string]string{"digest": rule.Digest, "rationale": "Reviewed the cement listing policy"}, mfa.code(t), ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", rulePath+"/publish", nil, "", ids.New().String()), 200).data(t, &rule)
	if rule.State != "PUBLISHED" {
		t.Fatalf("publication state %s", rule.State)
	}
	var cases struct {
		Items []struct {
			ID        string `json:"id"`
			Reference string `json:"source_reference"`
		} `json:"items"`
	}
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind=PROVIDER_ELIGIBILITY&state=OPEN", nil, "", ""), 200).data(t, &cases)
	if len(cases.Items) != 1 || cases.Items[0].Reference != "provider-category:"+verification.ID {
		t.Fatalf("unexpected Admin case scope: %+v", cases)
	}
	adminPath := "/cases/" + cases.Items[0].ID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", adminPath+"/claim", map[string]any{}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", adminPath+"/propose", map[string]string{"outcome": "APPROVED", "rationale": "Reviewed the trade evidence"}, "", ids.New().String()), 200)
	call(http.MethodGet, canonical+"/work-requests", session.AccessToken, nil, "", http.StatusForbidden)
	call(http.MethodGet, canonical+"/owner-work-requests", session.AccessToken, nil, "", http.StatusForbidden)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", adminPath+"/decide", map[string]string{"rationale": "Confirmed the category scope"}, mfa.code(t), ids.New().String()), 200)
	call(http.MethodPost, reviewPath, session.AccessToken, nil, ids.New().String(), http.StatusOK)
	reviews := call(http.MethodGet, workspace+"/roles", session.AccessToken, nil, "", http.StatusOK)
	if !bytes.Contains(reviews.body, []byte(`"review_state":"APPROVED"`)) || !bytes.Contains(reviews.body, []byte(`"review_state":"EVIDENCE_REQUIRED"`)) {
		t.Fatalf("expected independent eligibility decisions: %s", reviews.body)
	}
	// The approval opens repairs for owners and companies, and nothing older.
	if jobs := call(http.MethodGet, canonical+"/work-requests", session.AccessToken, nil, "", http.StatusOK); !bytes.Contains(jobs.body, []byte(`"items":[]`)) {
		t.Fatalf("an approved artisan starts with other work: %s", jobs.body)
	}
	var legacySession struct {
		AccessToken string `json:"access_token"`
	}
	legacySession.AccessToken, _ = p.codeSignIn(legacy, legacyEmail)
	capsPath := canonical + "/capabilities?workspace_id=" + draft.WorkspaceID
	type grant struct {
		ID            string `json:"role_id"`
		Role          string `json:"role"`
		State         string `json:"role_state"`
		Category      string `json:"category_key"`
		CategoryState string `json:"category_state"`
		Version       int64  `json:"version"`
	}
	checkRoles := func(want string) grant {
		t.Helper()
		var caps struct{ Items []grant }
		call(http.MethodGet, capsPath, session.AccessToken, nil, "", 200).data(t, &caps)
		if len(caps.Items) != 3 || caps.Items[0].Role != "ARTISAN" || caps.Items[0].Category != artisanCategory || caps.Items[0].State != want || caps.Items[1].ID == "" || caps.Items[1].ID != caps.Items[2].ID {
			t.Fatalf("workspace grants %+v", caps)
		}
		for i, key := range []string{vendorCategory, projectFurnitureCategory} {
			vendor := caps.Items[i+1]
			if vendor.Role != "VENDOR" || vendor.Category != key || vendor.State != "EVIDENCE_REQUIRED" || vendor.CategoryState != "EVIDENCE_REQUIRED" {
				t.Fatalf("unexpected vendor authority for %s: %+v", key, vendor)
			}
		}
		if caps.Items[0].ID == caps.Items[1].ID {
			t.Fatalf("workspace grants %+v", caps)
		}
		return caps.Items[0]
	}
	decide := func(kind, outcome string) {
		t.Helper()
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind="+kind+"&state=OPEN", nil, "", ""), 200).data(t, &cases)
		if len(cases.Items) != 1 {
			t.Fatalf("expected a single %s review: %+v", kind, cases)
		}
		path := "/cases/" + cases.Items[0].ID
		if kind == "FINANCIAL_REMEDY" {
			review := mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", path, nil, "", ""), 200)
			for _, field := range []string{"TEST-1", "WITHIN", "RESTOCK", "findings"} {
				if !bytes.Contains(review.body, []byte(field)) {
					t.Fatalf("missing reviewed return field %s", field)
				}
			}
		}
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/claim", map[string]any{}, "", ids.New().String()), 200)
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/propose", map[string]string{"outcome": outcome, "rationale": "Reviewed the supplied documents"}, "", ids.New().String()), 200)
		mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", path+"/decide", map[string]string{"rationale": "Confirmed the exact review scope"}, mfa.code(t), ids.New().String()), 200)
	}
	const tradeLeaf = "4dd8c099-e728-50cd-b421-e90043e61ae7"
	servicesPath := canonical + "/artisan/services"
	trade := map[string]any{"workspace_id": draft.WorkspaceID, "service_type_id": tradeLeaf, "schema_version": 1,
		"scope": "Lay blocks on approved plans", "exclusions": "Design and certification", "materials": "Labour only", "booking_conditions": "Clear site access", "warranty_terms": "Workmanship for 30 days", "price_model": "FIXED", "rate_minor": 150000, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "mode": "BOOKING",
		"attributes": map[string]any{"property_type": []string{"RESIDENTIAL"}, "pricing_model": "FIXED", "duration_minutes": 120, "crew_size": 1, "materials_included": false, "emergency_available": false, "recurring_available": true, "warranty_days": 30}}
	serviceProof := uploadProof("masonry-training.pdf", "SERVICE_QUALIFICATION", "")
	call("POST", servicesPath, legacySession.AccessToken, trade, ids.New().String(), 403)
	trade["attributes"].(map[string]any)["qualification_refs"] = []ids.ID{serviceProof}
	var work struct{ ID, State string }
	call("POST", servicesPath, session.AccessToken, trade, ids.New().String(), 201).data(t, &work)
	servicePath := servicesPath + "/" + work.ID
	call("GET", servicePath+"/schema", session.AccessToken, nil, "", 200)
	call("GET", servicePath, legacySession.AccessToken, nil, "", 404)
	revision := map[string]int{"version": 1}
	call("POST", servicePath+"/submit", session.AccessToken, revision, ids.New().String(), 403)
	tradePolicy := map[string]any{"aliases": []string{"Wall fitting"}, "collections": []string{"Finishing"}, "category_type_id": tradeLeaf, "role": "ARTISAN", "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute), "listing_modes": []string{"BOOKING", "RECURRING", "QUOTE"}, "conditions": []string{}, "required_proofs": []string{"LEGAL", "CATEGORY", "CERTIFICATION"}}
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", policyPath+"drafts", tradePolicy, "", ids.New().String()), 201).data(t, &rule)
	tradeRule := policyPath + rule.ID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", tradeRule+"/submit", map[string]string{"digest": rule.Digest}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", tradeRule+"/approve", map[string]string{"digest": rule.Digest, "rationale": "Reviewed the block laying policy"}, mfa.code(t), ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", tradeRule+"/publish", nil, "", ids.New().String()), 200)
	call("POST", servicePath+"/submit", session.AccessToken, revision, ids.New().String(), 200)
	call("POST", servicePath+"/publish", session.AccessToken, revision, ids.New().String(), 409)
	decide("MODERATION", "KEEP")
	call("POST", servicePath+"/publish", session.AccessToken, revision, ids.New().String(), 200)
	checkHiddenService := exerciseProviderDirectory(t, p, session.AccessToken, reviewer, draft.WorkspaceID, "ARTISAN", work.ID, tradeLeaf, "Wall fitting", "Finishing", decide)
	const serviceDirectory = "/api/v1/marketplace/catalogue/services"
	visible := call("GET", serviceDirectory+"?region=NG-LA&q=block&mode=BOOKING", "", nil, "", 200)
	if bytes.Contains(visible.body, []byte(serviceProof.String())) || !bytes.Contains(visible.body, []byte(work.ID)) || bytes.Contains(visible.body, []byte(draft.WorkspaceID)) {
		t.Fatal(string(visible.body))
	}
	call("GET", serviceDirectory+"/"+work.ID, "", nil, "", 200)
	client, serviceBuyerID := p.domainUser(platform.DomainMarketplace, "servicebuyer@customer.cross")
	otherClient, _ := p.domainUser(platform.DomainMarketplace, "secondservicebuyer@customer.cross")
	slotRequest := map[string]any{"version": 1, "starts_at": time.Now().UTC().Add(4 * time.Hour), "time_zone": "Africa/Lagos", "region": "NG-LA"}
	var appointment struct{ ID string }
	call("POST", servicePath+"/slots", session.AccessToken, slotRequest, ids.New().String(), 201).data(t, &appointment)
	call("POST", servicePath+"/slots", session.AccessToken, slotRequest, ids.New().String(), 409)
	times := serviceDirectory + "/" + work.ID + "/slots"
	if !bytes.Contains(call("GET", times, "", nil, "", 200).body, []byte(appointment.ID)) {
		t.Fatal("missing appointment")
	}
	const appointments = "/api/v1/marketplace/service-bookings"
	holdService := map[string]any{"service_id": work.ID, "service_version": 1, "slot_id": appointment.ID, "property_type": "SITE"}
	call("POST", appointments+"/hold", client, holdService, ids.New().String(), 409)
	holdService["property_type"] = "RESIDENTIAL"
	var booking struct{ ID, Digest, State string }
	bookingKey := ids.New().String()
	for range 2 {
		call("POST", appointments+"/hold", client, holdService, bookingKey, 200).data(t, &booking)
	}
	call("POST", appointments+"/hold", otherClient, holdService, ids.New().String(), 409)
	closePath := canonical + "/artisan/slots/" + appointment.ID + "/close"
	call("POST", closePath, session.AccessToken, nil, ids.New().String(), 409)
	acceptService := map[string]any{"version": 1, "digest": "wrong"}
	appointmentPath := appointments + "/" + booking.ID
	call("POST", appointmentPath+"/accept", client, acceptService, ids.New().String(), 409)
	acceptService["digest"] = booking.Digest
	call("POST", appointmentPath+"/accept", otherClient, acceptService, ids.New().String(), 404)
	call("POST", appointmentPath+"/accept", client, acceptService, ids.New().String(), 200).data(t, &booking)
	if booking.State != "CONFIRMED" {
		t.Fatal(booking)
	}
	call("POST", appointmentPath+"/accept", client, acceptService, ids.New().String(), 409)
	if bytes.Contains(call("GET", appointments, otherClient, nil, "", 200).body, []byte(booking.ID)) {
		t.Fatal("private booking disclosed")
	}
	if !bytes.Contains(call("GET", canonical+"/artisan/bookings?workspace_id="+draft.WorkspaceID, session.AccessToken, nil, "", 200).body, []byte(booking.ID)) {
		t.Fatal("provider booking missing")
	}
	acceptService["version"] = 2
	call("POST", appointmentPath+"/cancel", client, acceptService, ids.New().String(), 200)
	if !bytes.Contains(call("GET", times, "", nil, "", 200).body, []byte(appointment.ID)) {
		t.Fatal("cancelled capacity missing")
	}
	call("POST", closePath, session.AccessToken, nil, ids.New().String(), 200)
	slotRequest["repeat"] = map[string]any{"count": 3, "frequency": "WEEKLY", "checklist": "Inspect mortar and water damage", "sla": "Next business day"}
	call("POST", servicePath+"/slots", session.AccessToken, slotRequest, ids.New().String(), 201).data(t, &appointment)
	holdService["slot_id"] = appointment.ID
	availableSeries := call("GET", times, "", nil, "", 200)
	if !bytes.Contains(availableSeries.body, []byte(`"total_minor":450000`)) {
		t.Fatal("missing recurring price")
	}
	call("POST", appointments+"/hold", client, holdService, ids.New().String(), 200).data(t, &booking)
	appointmentPath = appointments + "/" + booking.ID
	consent := map[string]any{"version": 1, "digest": booking.Digest}
	call("POST", appointmentPath+"/accept", client, consent, ids.New().String(), 200)
	series := call("GET", appointments, client, nil, "", 200)
	if bytes.Count(series.body, []byte(`"contract_id":"`+booking.ID+`"`)) != 3 {
		t.Fatal("expected three separate visits")
	}
	consent["version"] = 2
	call("POST", appointmentPath+"/cancel", client, consent, ids.New().String(), 200)
	call("POST", canonical+"/artisan/slots/"+appointment.ID+"/close", session.AccessToken, nil, ids.New().String(), 200)
	call("POST", servicePath+"/pause", session.AccessToken, revision, ids.New().String(), 200)
	checkHiddenService()
	trade["expected_version"] = 1
	trade["price_model"] = "QUOTE_ONLY"
	trade["mode"] = "QUOTE"
	trade["attributes"].(map[string]any)["pricing_model"] = "QUOTE_ONLY"
	call("PATCH", servicePath, session.AccessToken, trade, ids.New().String(), 400)
	trade["rate_minor"] = 0
	call("PATCH", servicePath, session.AccessToken, trade, ids.New().String(), 200)
	call("PATCH", servicePath, session.AccessToken, trade, ids.New().String(), 409)
	call("GET", serviceDirectory+"/"+work.ID, "", nil, "", 404)
	revision["version"] = 2
	call("POST", servicePath+"/submit", session.AccessToken, revision, ids.New().String(), 200)
	decide("MODERATION", "KEEP")
	call("POST", servicePath+"/publish", session.AccessToken, revision, ids.New().String(), 200)
	checkHiddenService() // A new listing revision needs a fresh storefront decision.
	quoteService := call("GET", serviceDirectory+"/"+work.ID, "", nil, "", 200)
	if !bytes.Contains(quoteService.body, []byte("QUOTE_ONLY")) || bytes.Contains(quoteService.body, []byte("150000")) {
		t.Fatal(string(quoteService.body))
	}
	const jobs = "/api/v1/marketplace/service-requests"
	jobRequest := map[string]any{"service_id": work.ID, "service_version": 2, "description": "Repair a block wall", "property_type": "RESIDENTIAL", "region": "NG-LA", "access_requirements": "Ground floor", "deadline": time.Now().UTC().Add(10 * time.Hour)}
	var job struct {
		ID, State string
		Quotes    []struct{ Digest string }
	}
	call("POST", jobs, client, jobRequest, ids.New().String(), 200).data(t, &job)
	const preferences = "/api/v1/notifications/preferences"
	call("GET", preferences, session.AccessToken, nil, "", 200)
	call("PUT", preferences, session.AccessToken, map[string]any{"preferences": []any{map[string]any{"category": "ACTIVITY", "channel": "PUSH", "enabled": false}}}, ids.New().String(), 200)
	alertDB, alertErr := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
	if alertErr != nil {
		t.Fatal(alertErr)
	}
	eventually(t, 105*time.Second, "Notification capture accepted the private job alert", func() bool {
		var sent bool
		return alertDB.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM artisan_request_alerts WHERE request_id=$1 AND outcome='ACCEPTED' AND delivery_state='SENT')", job.ID).Scan(&sent) == nil && sent
	})
	alertDB.Close(t.Context())
	alertRead := call("GET", canonical+"/notifications/status", session.AccessToken, nil, "", 200)
	if !bytes.Contains(alertRead.body, []byte(job.ID)) || bytes.Contains(alertRead.body, []byte("Ground floor")) {
		t.Fatal("missing or overshared alert status")
	}
	providerJob := canonical + "/artisan/job-requests/" + job.ID
	call("POST", providerJob+"/assess", session.AccessToken, map[string]any{"version": 1, "detail": "Needs new mortar"}, ids.New().String(), 200)
	estimate := map[string]any{"scope": "Repair rear wall", "warranty_terms": "30 days", "warranty_days": 30, "exclusions": "Painting", "starts_at": time.Now().UTC().Add(5 * time.Hour), "time_zone": "Africa/Lagos", "duration_minutes": 120, "valid_until": time.Now().UTC().Add(30 * time.Minute), "lines": []any{map[string]any{"kind": "LABOUR", "description": "Masonry work", "quantity": 2, "unit": "hour", "unit_minor": 75000}}}
	call("POST", providerJob+"/quotes", session.AccessToken, map[string]any{"version": 2, "estimate": estimate}, ids.New().String(), 200).data(t, &job)
	if len(job.Quotes) != 1 {
		t.Fatal(job)
	}
	if bytes.Contains(call("GET", jobs, otherClient, nil, "", 200).body, []byte(job.ID)) {
		t.Fatal("private estimate disclosed")
	}
	jobAcceptance := map[string]any{"version": 3, "digest": job.Quotes[0].Digest}
	call("POST", jobs+"/"+job.ID+"/accept", otherClient, jobAcceptance, ids.New().String(), 404)
	var acceptedJob struct {
		Booking string `json:"booking_id"`
	}
	call("POST", jobs+"/"+job.ID+"/accept", client, jobAcceptance, ids.New().String(), 200).data(t, &acceptedJob)
	if !bytes.Contains(call("GET", appointments, client, nil, "", 200).body, []byte(job.Quotes[0].Digest)) {
		t.Fatal("accepted estimate missing from calendar")
	}
	visitDB, e := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
	if e != nil {
		t.Fatal(e)
	}
	if _, e = visitDB.Exec(t.Context(), "UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", acceptedJob.Booking); e != nil {
		t.Fatal(e)
	}
	visitDB.Close(t.Context())
	buyerVisit := appointments + "/" + acceptedJob.Booking + "/visit/"
	workerVisit := canonical + "/artisan/bookings/" + acceptedJob.Booking + "/visit/"
	observedArrival := map[string]any{"version": 1, "observed_at": time.Now().UTC().Add(-time.Second)}
	call("POST", workerVisit+"report-arrival", session.AccessToken, observedArrival, ids.New().String(), 200)
	call("POST", workerVisit+"report-arrival", session.AccessToken, observedArrival, ids.New().String(), 409)
	arrival := map[string]any{"version": 1, "code": "ab1234567890cd12"}
	call("POST", buyerVisit+"authorize", client, arrival, ids.New().String(), 200)
	arrival["version"] = 2
	call("POST", workerVisit+"check-in", session.AccessToken, arrival, ids.New().String(), 200)
	beforeImage := uploadProof("before.png", "SERVICE_BEFORE", acceptedJob.Booking)
	call("POST", workerVisit+"start", session.AccessToken, map[string]any{"version": 3, "media_ids": []ids.ID{beforeImage}, "detail": "Checked site safety and wall condition"}, ids.New().String(), 200)
	call("POST", workerVisit+"pause", session.AccessToken, map[string]any{"version": 4, "detail": "Needs extra reinforcement"}, ids.New().String(), 200)
	changePhoto := uploadProof("reinforcement.png", "SERVICE_CHANGE", acceptedJob.Booking)
	call("POST", workerVisit+"propose-change", session.AccessToken, map[string]any{"version": 5, "addition_minor": 3000, "detail": "Add reinforcement", "media_ids": []ids.ID{changePhoto}}, ids.New().String(), 200)
	var pendingVariation struct {
		Items []struct {
			ID    string
			Visit struct {
				Changes []struct {
					Digest  string
					Revised int64 `json:"revised_minor"`
				}
			}
		}
	}
	call("GET", appointments, client, nil, "", 200).data(t, &pendingVariation)
	var changeDigest string
	for _, b := range pendingVariation.Items {
		if b.ID == acceptedJob.Booking && len(b.Visit.Changes) == 1 && b.Visit.Changes[0].Revised == 153000 {
			changeDigest = b.Visit.Changes[0].Digest
		}
	}
	if changeDigest == "" {
		t.Fatal("missing revised total")
	}
	call("POST", workerVisit+"resume", session.AccessToken, map[string]any{"version": 6, "detail": "Premature resume"}, ids.New().String(), 409)
	call("POST", buyerVisit+"approve-change", client, map[string]any{"version": 6, "detail": "Agreed additional cost", "digest": changeDigest}, ids.New().String(), 200)
	call("POST", workerVisit+"resume", session.AccessToken, map[string]any{"version": 7, "detail": "Reinforcement approved"}, ids.New().String(), 200)
	afterImage := uploadProof("after.png", "SERVICE_AFTER", acceptedJob.Booking)
	call("POST", workerVisit+"submit", session.AccessToken, map[string]any{"version": 8, "media_ids": []ids.ID{beforeImage}, "detail": "Wrong evidence"}, ids.New().String(), 409)
	call("POST", workerVisit+"submit", session.AccessToken, map[string]any{"version": 8, "media_ids": []ids.ID{afterImage}, "detail": "Repointed wall, checked joints and cleared debris"}, ids.New().String(), 200)
	var visitList struct {
		Items []struct {
			ID    string
			Visit struct {
				Digest string `json:"report_digest"`
			}
		}
	}
	visits := call("GET", appointments, client, nil, "", 200)
	visits.data(t, &visitList)
	if bytes.Contains(visits.body, []byte(beforeImage.String())) || bytes.Contains(visits.body, []byte("ab1234567890cd12")) {
		t.Fatal("visit proof leaked")
	}
	photoPath := appointments + "/" + acceptedJob.Booking + "/evidence"
	proofRequest := map[string]int{"version": 9, "index": 0}
	call("POST", photoPath, otherClient, proofRequest, ids.New().String(), 404)
	photoGrant := call("POST", photoPath, client, proofRequest, ids.New().String(), 200)
	if !bytes.Contains(photoGrant.body, []byte("expires_at")) {
		t.Fatal("missing temporary evidence read grant")
	}
	var reportDigest string
	for _, b := range visitList.Items {
		if b.ID == acceptedJob.Booking {
			reportDigest = b.Visit.Digest
		}
	}
	if reportDigest == "" {
		t.Fatal("missing visit report")
	}
	call("POST", buyerVisit+"accept", client, map[string]any{"version": 9, "digest": "stale", "detail": "Wrong version"}, ids.New().String(), 409)
	call("POST", buyerVisit+"accept", client, map[string]any{"version": 9, "digest": reportDigest, "detail": "Inspected completed work"}, ids.New().String(), 200)
	var completed struct {
		Items []struct {
			ID       string
			Warranty *struct{ ID string }
		}
	}
	call("GET", appointments, client, nil, "", 200).data(t, &completed)
	var coverage string
	for _, b := range completed.Items {
		if b.ID == acceptedJob.Booking && b.Warranty != nil {
			coverage = b.Warranty.ID
		}
	}
	if coverage == "" {
		t.Fatal("missing workmanship coverage")
	}
	claimsPath := appointments + "/" + acceptedJob.Booking + "/claims"
	var fault struct{ ID string }
	call("POST", claimsPath, client, map[string]any{"warranty_id": coverage, "action": "submit", "detail": "Mortar joint has cracked"}, ids.New().String(), 200).data(t, &fault)
	diagnose := map[string]any{"version": 1, "detail": "Small shrinkage crack"}
	call("POST", canonical+"/vendor/claims/"+fault.ID+"/inspect", session.AccessToken, diagnose, ids.New().String(), 404)
	call("POST", canonical+"/artisan/claims/"+fault.ID+"/diagnose", session.AccessToken, diagnose, ids.New().String(), 200)
	call("POST", canonical+"/artisan/claims/"+fault.ID+"/resolve", session.AccessToken, map[string]any{"version": 2, "detail": "Repoint affected area", "remedy": "REWORK"}, ids.New().String(), 200)
	call("POST", claimsPath, client, map[string]any{"warranty_id": coverage, "claim_id": fault.ID, "action": "accept", "detail": "Rework agreed", "version": 3}, ids.New().String(), 200)
	const staffEmail = "field-worker@example.test"
	invite := map[string]any{"email": staffEmail, "permissions": []string{"ARTISAN_FIELD"}}
	call("POST", workspace+"/invitations", session.AccessToken, invite, ids.New().String(), 403)
	call("POST", canonical+"/auth/step-up/request", session.AccessToken, nil, "", 202).data(t, &challenge)
	var fresh string
	eventually(t, 20*time.Second, "new owner step-up", func() bool {
		fresh = p.capturedCode(email)
		return fresh != code
	})
	call("POST", canonical+"/auth/step-up/verify", session.AccessToken, map[string]string{"challenge_id": challenge.ID, "code": fresh}, "", 200)
	var registrationProof struct {
		Verification string `json:"verification_id"`
	}
	registry.data(t, &registrationProof)
	checkCustomer := func(role, record, account string) {
		t.Helper()
		root := canonical + "/" + role + "/customers?workspace_id=" + draft.WorkspaceID
		list := call("GET", root+"&source=PLATFORM", session.AccessToken, nil, "", 200)
		if !bytes.Contains(list.body, []byte(record)) || bytes.Contains(list.body, []byte(account)) || bytes.Contains(list.body, []byte("@customer.cross")) {
			t.Fatal("missing transaction or disclosed platform customer identity", role)
		}
		if bytes.Contains(call("GET", root+"&source=WALK_IN", session.AccessToken, nil, "", 200).body, []byte(record)) {
			t.Fatal("platform transaction linked to walk-in contact")
		}
		call("GET", root+"&source=PLATFORM", legacySession.AccessToken, nil, "", 404)
	}
	checkCustomer("artisan", acceptedJob.Booking, serviceBuyerID.String())
	exerciseBookingPayment(t, p, draft.WorkspaceID, session.AccessToken, client, otherClient, acceptedJob.Booking, legacySession.AccessToken, registrationProof.Verification)
	var member struct{ ID string }
	call("POST", workspace+"/invitations", session.AccessToken, invite, ids.New().String(), 201).data(t, &member)
	invitationMail := regexp.MustCompile("staff invitation")
	eventually(t, 30*time.Second, "staff invitation email", func() bool { return p.capturedMatch(staffEmail, invitationMail) })
	var employee struct{ AccessToken string }
	employee.AccessToken, _ = p.codeSignUp(canonical, staffEmail)
	if !bytes.Contains(call("GET", legacy+"/memberships", employee.AccessToken, nil, "", 200).body, []byte(member.ID)) {
		t.Fatal("employee cannot see their invitation")
	}
	acceptInvite := canonical + "/invitations/" + member.ID + "/accept"
	call("POST", acceptInvite, session.AccessToken, map[string]int{"version": 1}, ids.New().String(), 404)
	call("POST", acceptInvite, employee.AccessToken, map[string]int{"version": 1}, ids.New().String(), 200)
	memberPath := canonical + "/memberships/" + member.ID
	call("GET", memberPath+"?view=ARTISAN", employee.AccessToken, nil, "", 200)
	call("GET", memberPath+"?view=ALL", employee.AccessToken, nil, "", 403)
	call("GET", workspace+"/memberships", employee.AccessToken, nil, "", 404)
	identityProof := p.upload(employee.AccessToken, "VERIFICATION_DOCUMENT", "worker.pdf", "application/pdf", pdf("worker identity"), map[string]any{"document_type": "NATIONAL_ID", "access_classification": "DOMAIN_RESTRICTED"})
	tradeProof := p.upload(employee.AccessToken, "VERIFICATION_DOCUMENT", "licence.pdf", "application/pdf", pdf("worker licence"), map[string]any{"document_type": "PROFESSIONAL_LICENSE", "access_classification": "DOMAIN_RESTRICTED"})
	var qualification, shift struct{ ID string }
	workerCheck := map[string]any{"worker_name": "Morgan Edwards", "category_key": artisanCategory, "identity_media_id": identityProof, "credential_media_id": tradeProof}
	call("POST", memberPath+"/qualifications", employee.AccessToken, workerCheck, ids.New().String(), 202).data(t, &qualification)
	now := time.Now().UTC()
	shiftOffer := map[string]any{"qualification_id": qualification.ID, "region": "NG-LA", "starts_at": now.Add(10 * time.Hour), "ends_at": now.Add(16 * time.Hour)}
	eventually(t, 30*time.Second, "worker identity and licence", func() bool {
		r := send(t, "POST", p.gateway+memberPath+"/shifts", employee.AccessToken, "", shiftOffer, ids.New().String())
		if r.status == 409 {
			return false
		}
		if r.status != 201 {
			t.Fatalf("worker shift: %s", r.body)
		}
		r.data(t, &shift)
		return shift.ID != ""
	})
	jobRequest["deadline"] = now.Add(20 * time.Hour)
	jobRequest["description"] = "Prepare the wall and install a custom moulded section"
	estimate["scope"] = "Fit a separately purchased custom cement section"
	call("POST", jobs, client, jobRequest, ids.New().String(), 200).data(t, &job)
	providerJob = canonical + "/artisan/job-requests/" + job.ID
	call("POST", providerJob+"/assess", session.AccessToken, map[string]any{"version": 1, "detail": "Masonry crew required"}, ids.New().String(), 200)
	estimate["starts_at"] = now.Add(12 * time.Hour)
	call("POST", providerJob+"/quotes", session.AccessToken, map[string]any{"version": 2, "estimate": estimate}, ids.New().String(), 200).data(t, &job)
	jobAcceptance["digest"] = job.Quotes[0].Digest
	call("POST", jobs+"/"+job.ID+"/accept", client, jobAcceptance, ids.New().String(), 200).data(t, &acceptedJob)
	crew := map[string]any{"version": 1, "shift_ids": []string{shift.ID}, "reason": "Assign qualified worker"}
	call("POST", canonical+"/artisan/bookings/"+acceptedJob.Booking+"/assign-crew", session.AccessToken, crew, ids.New().String(), 200)
	if !bytes.Contains(call("GET", memberPath+"/shifts", employee.AccessToken, nil, "", 200).body, []byte(acceptedJob.Booking)) {
		t.Fatal("assigned booking missing from worker calendar")
	}
	crewView := call("GET", appointments, client, nil, "", 200)
	if !bytes.Contains(crewView.body, []byte("Morgan Edwards")) || bytes.Contains(crewView.body, []byte(identityProof.String())) {
		t.Fatal("buyer crew disclosure mismatch")
	}
	supply, finishProject := beginSupplyProject(t, p, session.AccessToken, work.ID, tradeLeaf, uploadProof)
	active := checkRoles("ACTIVE")
	rolePath := canonical + "/roles/" + active.ID
	pause := map[string]any{"version": active.Version}
	call("POST", rolePath+"/pause", legacySession.AccessToken, pause, ids.New().String(), 404)
	call("POST", rolePath+"/pause", session.AccessToken, pause, ids.New().String(), 200)
	call("POST", rolePath+"/withdraw", session.AccessToken, pause, ids.New().String(), 409)
	paused := checkRoles("PAUSED")
	call("GET", memberPath+"?view=ARTISAN", employee.AccessToken, nil, "", 409)
	call("POST", memberPath+"/revoke", session.AccessToken, map[string]any{"version": 2, "reason": "Assignment ended"}, ids.New().String(), 200)
	call("GET", memberPath+"?view=ARTISAN", employee.AccessToken, nil, "", 404)
	if bytes.Contains(call("GET", appointments, client, nil, "", 200).body, []byte("Morgan Edwards")) {
		t.Fatal("former worker remains assigned")
	}
	call("GET", serviceDirectory+"/"+work.ID, "", nil, "", 404)
	call("POST", rolePath+"/renew", session.AccessToken, map[string]any{"version": paused.Version, "category_case_id": verification.ID}, ids.New().String(), 200)
	active = checkRoles("ACTIVE")
	withdrawal := call("POST", rolePath+"/withdraw", session.AccessToken, map[string]any{"version": active.Version}, ids.New().String(), 202)
	if !bytes.Contains(withdrawal.body, []byte(`"state":"PENDING_ADMIN"`)) {
		t.Fatalf("missing withdrawal review: %s", withdrawal.body)
	}
	call("POST", reviewPath, session.AccessToken, nil, ids.New().String(), 200)
	remaining := call("GET", appointments, client, nil, "", 200)
	if !bytes.Contains(remaining.body, []byte(acceptedJob.Booking)) || bytes.Contains(remaining.body, []byte("Morgan Edwards")) {
		t.Fatal("withdrawal damaged an existing appointment or restored the former employee")
	}
	// The role keeps its original ID while both permission views reflect the open review.
	if refreshed := checkRoles("WITHDRAWING"); refreshed.ID != active.ID || refreshed.CategoryState != "WITHDRAWING" {
		t.Fatalf("withdrawal review lost the original grant or left its category open: %+v", refreshed)
	}
	call("GET", serviceDirectory+"/"+work.ID, "", nil, "", 404)
	call(http.MethodGet, casePath, legacySession.AccessToken, nil, "", http.StatusNotFound)
	call(http.MethodGet, categoryPath, legacySession.AccessToken, nil, "", http.StatusNotFound)
	call(http.MethodPost, reviewPath, legacySession.AccessToken, nil, ids.New().String(), http.StatusNotFound)
	before := p.capturedCode(legacyEmail)
	call(http.MethodPost, canonical+"/auth/step-up/request", legacySession.AccessToken, nil, "", http.StatusAccepted).data(t, &challenge)
	stepUp := map[string]string{"challenge_id": challenge.ID, "code": p.freshCode(legacyEmail, before)}
	call(http.MethodPost, canonical+"/auth/otp/verify", "", stepUp, "", http.StatusBadRequest)
	call(http.MethodPost, canonical+"/auth/step-up/verify", session.AccessToken, stepUp, "", http.StatusBadRequest)
	call(http.MethodPost, canonical+"/auth/step-up/verify", legacySession.AccessToken, stepUp, "", http.StatusOK)
	call(http.MethodPost, canonical+"/auth/step-up/verify", legacySession.AccessToken, stepUp, "", http.StatusBadRequest)

	photo := uploadProof("cement.png", "IMAGE", "")
	productInput := map[string]any{"workspace_id": draft.WorkspaceID, "category_type_id": policy["category_type_id"], "schema_version": 1,
		"title": "Portland cement", "description": "Sealed 50 kg bags", "currency": "NGN", "listing_modes": []string{"READY_STOCK", "MADE_TO_ORDER", "RFQ"}, "supply": map[string]any{"lead_days": 2, "backorder": "DENY"}, "media_ids": []ids.ID{photo},
		"attributes": map[string]any{"brand": "Test Cement", "unit_of_sale": "BAG", "condition": "NEW", "grade": "42.5", "bag_weight_kg": 50, "certification_refs": []ids.ID{productDocument}},
		"variants":   []map[string]any{{"sku": "CEMENT-50", "label": "50 kg bag", "price_minor": 850000}},
		"region":     "NG-LA", "delivery_terms": "Pickup only", "return_terms": "Return unopened bags within 14 days", "warranty_terms": "Manufacturer terms apply", "warranty_days": 30, "warranty_issuer": "Test manufacturer", "return_window_days": 14}
	var product struct{ ID, State string }
	call("POST", canonical+"/vendor/products", session.AccessToken, productInput, ids.New().String(), 201).data(t, &product)
	productPath := canonical + "/vendor/products/" + product.ID + "/"
	transition := func(action string, status int, want string) {
		t.Helper()
		r := call("POST", productPath+action, session.AccessToken, map[string]int{"version": 1}, ids.New().String(), status)
		if status == 200 {
			r.data(t, &product)
			if product.State != want {
				t.Fatalf("%s state %s", action, product.State)
			}
		}
	}
	transition("submit", 403, "")
	vendorFile := uploadProof("vendor-proof.pdf", "VENDOR", vendorCategory)
	categoryInput["media_ids"], categoryInput["role"], categoryInput["category_key"] = []ids.ID{vendorFile}, "VENDOR", vendorCategory
	call("POST", workspace+"/verification-cases", session.AccessToken, categoryInput, ids.New().String(), 201).data(t, &verification)
	vendorCase := canonical + "/verification-cases/" + verification.ID
	call("POST", vendorCase+"/submit", session.AccessToken, nil, ids.New().String(), 202)
	eventually(t, 30*time.Second, "Vendor verification", func() bool {
		return bytes.Contains(call("GET", vendorCase, session.AccessToken, nil, "", 200).body, []byte(`"status":"VERIFIED"`))
	})
	call("POST", vendorCase+"/eligibility-review", session.AccessToken, nil, ids.New().String(), 200)
	decide("PROVIDER_ELIGIBILITY", "APPROVED")
	call("POST", vendorCase+"/eligibility-review", session.AccessToken, nil, ids.New().String(), 200)
	exerciseCatalogueForms(t, p, session.AccessToken, productInput)
	exerciseCementImport(t, p, session.AccessToken, productInput)
	transition("submit", 200, "UNDER_REVIEW")
	transition("publish", 409, "")
	decide("MODERATION", "KEEP")
	transition("publish", 200, "PUBLISHED")
	checkHiddenVendor := exerciseProviderDirectory(t, p, session.AccessToken, reviewer, draft.WorkspaceID, "VENDOR", product.ID, policy["category_type_id"].(string), "Grey binder", "Foundation", decide)
	const directory = "/api/v1/marketplace/catalogue/products"
	found := call("GET", directory+"?q=cement&region=NG-LA&condition=NEW", "", nil, "", 200)
	if !bytes.Contains(found.body, []byte(product.ID)) || bytes.Contains(found.body, []byte(draft.WorkspaceID)) || bytes.Contains(found.body, []byte("CEMENT-50")) {
		t.Fatalf("public catalogue: %s", found.body)
	}
	byLeaf := directory + "?category_type_id=" + policy["category_type_id"].(string) + "&attribute_filter="
	for _, sample := range []struct {
		query string
		match bool
	}{{`{"unit_of_sale":"BAG"}`, true}, {`{"unit_of_sale":"KG"}`, false}} {
		filtered := call("GET", byLeaf+url.QueryEscape(sample.query), "", nil, "", 200)
		if bytes.Contains(filtered.body, []byte(product.ID)) != sample.match {
			t.Fatalf("unexpected marketplace result for %s", sample.query)
		}
	}
	call("GET", byLeaf+url.QueryEscape(`{"batch_ref":"PRIVATE"}`), "", nil, "", 400)
	detail := call("GET", directory+"/"+product.ID, "", nil, "", 200)
	productPhotoPath := directory + "/" + product.ID + "/image?version=1&position="
	call("GET", productPhotoPath+"0", "", nil, "", 400)
	call("GET", productPhotoPath+"2", "", nil, "", 404)
	var imageLink struct{ URL string }
	call("GET", productPhotoPath+"1", "", nil, "", 200).data(t, &imageLink)
	if imageLink.URL == "" || bytes.Contains(detail.body, []byte(photo.String())) || bytes.Contains(detail.body, []byte(productDocument.String())) {
		t.Fatal("missing photo or exposed asset identity")
	}
	if !bytes.Contains(detail.body, []byte("Portland cement")) || !bytes.Contains(detail.body, []byte(`"in_stock":false`)) {
		t.Fatalf("public product: %s", detail.body)
	}
	var listing struct{ Variants []struct{ ID string } }
	detail.data(t, &listing)
	if len(listing.Variants) != 1 {
		t.Fatalf("expected one variant: %s", detail.body)
	}
	var verifyWarrantyAfterRetirement func()
	customer, customerID := p.domainUser(platform.DomainMarketplace, "products@customer.cross")
	otherCustomer, _ := p.domainUser(platform.DomainMarketplace, "other-products@customer.cross")
	for _, kind := range []string{"saved-items", "comparisons", "commerce-carts"} {
		path := "/api/v1/marketplace/" + kind
		input := map[string]any{"product_id": product.ID, "product_version": 1, "variant_id": listing.Variants[0].ID, "quantity": "1"}
		if kind == "commerce-carts" {
			input["quantity"] = "1.5"
			call("POST", path, customer, input, ids.New().String(), 400)
			input["quantity"] = "2"
		}
		var line struct{ ID string }
		call("POST", path, customer, input, ids.New().String(), 201).data(t, &line)
		call("POST", path, customer, input, ids.New().String(), 409)
		if !bytes.Contains(call("GET", path, customer, nil, "", 200).body, []byte(line.ID)) || bytes.Contains(call("GET", path, otherCustomer, nil, "", 200).body, []byte(line.ID)) {
			t.Fatal("customer list isolation")
		}
		input["version"] = 1
		call("PATCH", path+"/"+line.ID, customer, input, ids.New().String(), 200)
		if kind == "commerce-carts" {
			const goods = "/api/v1/marketplace/commerce-checkouts"
			var checkout struct {
				ID    string
				Quote struct{ Digest string }
				Hold  string `json:"hold_ref"`
				State string
			}
			call("POST", goods, customer, map[string]any{"cart_line_ids": []string{line.ID}}, ids.New().String(), 201).data(t, &checkout)
			current := goods + "/" + checkout.ID
			call("GET", current, otherCustomer, nil, "", 404)
			var depot struct{ ID string }
			call("POST", canonical+"/vendor/warehouses", session.AccessToken, map[string]any{"workspace_id": draft.WorkspaceID, "name": "Warehouse A", "region": "NG-LA", "address": "Local test site"}, ids.New().String(), 201).data(t, &depot)
			invite["permissions"], invite["warehouse_id"] = []string{"VENDOR_CASHIER", "VENDOR_WAREHOUSE"}, depot.ID
			call("POST", workspace+"/invitations", session.AccessToken, invite, ids.New().String(), 201).data(t, &member)
			call("POST", canonical+"/invitations/"+member.ID+"/accept", employee.AccessToken, map[string]int{"version": 1}, ids.New().String(), 200)
			cashier := canonical + "/memberships/" + member.ID
			call("GET", cashier+"?view=VENDOR", employee.AccessToken, nil, "", 200)
			call("GET", cashier+"?view=ARTISAN", employee.AccessToken, nil, "", 403)
			managedOrder := exerciseManagerPurchase(t, p, supply, session.AccessToken, depot.ID, product.ID, listing.Variants[0].ID)
			cabinet, cabinetSKU := publishProjectCabinet(t, p, draft.WorkspaceID, session.AccessToken, reviewer, supervisor, mfa, uploadProof, decide)
			exerciseFactoryPayment(t, p, session.AccessToken, client, otherClient, cabinet, cabinetSKU, acceptedJob.Booking, productInput)
			secondBatch := secondCementListing(t, p, session.AccessToken, productInput, uploadProof, decide)
			fundProject := finishProject(depot.ID, product.ID, listing.Variants[0].ID, cabinet, cabinetSKU, secondBatch)
			exerciseWarehouseControl(t, p, session.AccessToken, employee.AccessToken, draft.WorkspaceID, depot.ID, listing.Variants[0].ID)
			exerciseElectronicRegister(t, p, session.AccessToken, employee.AccessToken, customer, otherCustomer, customerID, draft.WorkspaceID, depot.ID, product.ID, listing.Variants[0].ID, reviewer, supervisor, mfa)
			var retail struct {
				ID string `json:"lot_id"`
			}
			call("POST", canonical+"/vendor/inventory/receive", session.AccessToken, map[string]any{"warehouse_id": depot.ID, "sku_id": listing.Variants[0].ID, "batch": "TEST-1", "qty": "3", "unit": "BAG", "owner_ref": "VENDOR"}, ids.New().String(), 201).data(t, &retail)
			exerciseCustomerRFQ(t, p, session.AccessToken, customer, otherCustomer, draft.WorkspaceID, product.ID, listing.Variants[0].ID)
			exerciseCementCoupon(t, p, session.AccessToken, otherCustomer, product.ID, listing.Variants[0].ID)
			key := ids.New().String()
			for range 2 {
				quote := call("POST", current+"/quote", customer, map[string]int{"version": 1}, key, 200)
				if !bytes.Contains(quote.body, []byte(`"subtotal_minor":1700000`)) {
					t.Fatalf("subtotal %s", quote.body)
				}
			}
			call("GET", current, customer, nil, "", 200).data(t, &checkout)
			hold := map[string]any{"version": 2, "quote_digest": checkout.Quote.Digest}
			call("POST", current+"/hold", otherCustomer, hold, ids.New().String(), 404)
			call("POST", current+"/hold", customer, map[string]any{"version": 2, "quote_digest": "wrong"}, ids.New().String(), 409)
			holdKey := ids.New().String()
			for range 2 {
				call("POST", current+"/hold", customer, hold, holdKey, 200).data(t, &checkout)
				if checkout.State != "HELD" || checkout.Hold == "" {
					t.Fatalf("missing reservation %+v", checkout)
				}
			}
			call("GET", current, customer, nil, "", 200).data(t, &checkout)
			if checkout.State != "HELD" {
				t.Fatalf("readback %+v", checkout)
			}
			inventory := canonical + "/vendor/inventory?workspace_id=" + draft.WorkspaceID
			checkReserved := func(qty string) {
				t.Helper()
				var stock struct {
					Items []struct {
						ID       string `json:"lot_id"`
						Reserved string `json:"checkout_reserved"`
					}
				}
				call("GET", inventory, session.AccessToken, nil, "", 200).data(t, &stock)
				for _, lot := range stock.Items {
					if lot.ID == retail.ID {
						if lot.Reserved != qty {
							t.Fatalf("retail lot %s reserved %s, expected %s", lot.ID, lot.Reserved, qty)
						}
						return
					}
				}
				t.Fatalf("missing retail batch %s", retail.ID)
			}
			checkReserved("2.000000")
			windows := canonical + "/vendor/pickup-windows"
			var window struct{ ID string }
			call("POST", windows, session.AccessToken, map[string]any{"warehouse_id": depot.ID, "public_point": "Public counter", "starts_at": time.Now().Add(time.Hour), "ends_at": time.Now().Add(2 * time.Hour), "capacity": 1}, ids.New().String(), 201).data(t, &window)
			pickup := current + "/pickup"
			call("GET", pickup, otherCustomer, nil, "", 404)
			options := call("GET", pickup, customer, nil, "", 200)
			if !bytes.Contains(options.body, []byte("Public counter")) || bytes.Contains(options.body, []byte("Local test site")) {
				t.Fatalf("pickup options %s", options.body)
			}
			choice := map[string]any{"version": 3, "quote_digest": checkout.Quote.Digest, "window_ids": []string{window.ID}}
			pickupKey := ids.New().String()
			for range 2 {
				call("POST", pickup, customer, choice, pickupKey, 200)
			}
			selected := call("GET", pickup, customer, nil, "", 200)
			if !bytes.Contains(selected.body, []byte(`"selected":"`+window.ID+`"`)) {
				t.Fatalf("pickup readback %s", selected.body)
			}
			// This local policy exercises actual Admin approval and Payment resolution.
			financeAdmins := p.policyAdmins()
			policy := hotelPolicyDraft("goods-test-v1", time.Now().UTC().Add(-time.Hour))
			policy["policy_key"] = "VENDOR_GOODS"
			policy["contract_type"] = "READY_STOCK"
			policy["product"] = "GOODS"
			policy["release_conditions"] = []string{"ACCEPTANCE"}
			policy["evidence_services"] = []string{string(platform.MarketplaceService), string(platform.BusinessOperationsService), string(platform.IndividualOwnerService)}
			ruleFor := func(bearer string, bps int) []any {
				return []any{map[string]any{"component": "GOODS", "bearer": bearer, "base": "COMPONENT_GROSS", "contract_ref": "test-only", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}}
			}
			policy["component_fees"] = ruleFor("BENEFICIARY", 200)
			policy["component_taxes"] = ruleFor("PAYER", 100)
			policyID, version := financeAdmins.draftAndSubmit(p, policy)
			financeAdmins.approve(p, financeAdmins.approver, financeAdmins.approverMFA, policyID, version)
			mustStatus(t, financeAdmins.call(p, financeAdmins.author, "POST", "/financial-policies/"+policyID.String()+"/activate", map[string]any{}, ""), 200)
			exerciseManagerInvoice(t, p, supply, session.AccessToken, managedOrder, policyID)
			if fundProject != nil {
				fundProject(policyID)
			}
			var terms struct {
				Digest     string
				Amount     int64  `json:"amount_minor"`
				Acceptance string `json:"acceptance_id"`
			}
			call("GET", current+"/terms", customer, nil, "", 200).data(t, &terms)
			if terms.Amount != 1717000 {
				t.Fatal("incorrect goods, fee or tax", terms)
			}
			call("POST", current+"/accept", customer, map[string]any{"version": 3, "digest": terms.Digest, "collect_in_person": true}, ids.New().String(), 200).data(t, &terms)
			orderPath := current + "/orders"
			call("GET", orderPath, customer, nil, "", 404)
			var group struct {
				Orders []struct {
					ID, State string
					Version   int
					Lines     []struct{ ID string }
					Shipments []struct {
						ID       string
						Warranty struct{ ID string }
					}
				}
			}
			call("POST", orderPath, customer, map[string]any{"acceptance_id": terms.Acceptance, "digest": terms.Digest}, ids.New().String(), 200).data(t, &group)
			if len(group.Orders) != 1 || group.Orders[0].State != "AWAITING_SELLER" {
				t.Fatal("missing seller order", group)
			}
			sellerPath := canonical + "/vendor/orders/" + group.Orders[0].ID
			call("GET", sellerPath, session.AccessToken, nil, "", 200)
			call("POST", sellerPath+"/confirm", session.AccessToken, map[string]int{"version": 1}, ids.New().String(), 200)
			call("GET", orderPath, customer, nil, "", 200).data(t, &group)
			if group.Orders[0].State != "AWAITING_PAYMENT" {
				t.Fatal("seller confirmation", group)
			}
			earningsKey := ids.New().String()
			call("POST", sellerPath+"/earnings", employee.AccessToken, map[string]int{"version": 2}, ids.New().String(), 404)
			call("POST", cashier+"/revoke", session.AccessToken, map[string]any{"version": 2, "reason": "Shift ended"}, ids.New().String(), 200)
			call("GET", cashier+"?view=VENDOR", employee.AccessToken, nil, "", 404)
			for range 2 {
				call("POST", sellerPath+"/earnings", session.AccessToken, map[string]int{"version": 2}, earningsKey, 200)
			}
			ready := call("GET", orderPath, customer, nil, "", 200)
			if !bytes.Contains(ready.body, []byte(`"earnings_ready":true`)) || bytes.Contains(ready.body, []byte("wallet_ref")) {
				t.Fatal(string(ready.body))
			}
			prepare := current + "/prepare-payment"
			paymentInput := map[string]any{"acceptance_id": terms.Acceptance, "digest": terms.Digest, "amount_minor": terms.Amount}
			call("POST", prepare, otherCustomer, paymentInput, ids.New().String(), 404)
			for range 2 {
				locked := call("POST", prepare, customer, paymentInput, ids.New().String(), 200)
				if !bytes.Contains(locked.body, []byte(terms.Acceptance)) {
					t.Fatal(string(locked.body))
				}
			}
			closePath := windows + "/" + window.ID + "/close"
			call("POST", closePath, session.AccessToken, map[string]any{}, ids.New().String(), 409)
			checkListed := func(token string, expected bool) {
				result := call("GET", goods, token, nil, "", 200)
				if bytes.Contains(result.body, []byte(checkout.ID)) != expected {
					t.Fatalf("buyer checkout list: %s", result.body)
				}
			}
			checkListed(customer, true)
			checkListed(otherCustomer, false)
			call("POST", current+"/cancel", otherCustomer, map[string]int{"version": 3}, ids.New().String(), 404)
			call("POST", current+"/cancel", customer, map[string]int{"version": 3}, ids.New().String(), 200).data(t, &checkout)
			if checkout.State != "CANCELLED" {
				t.Fatalf("cancel %+v", checkout)
			}
			checkReserved("0")
			call("POST", prepare, customer, paymentInput, ids.New().String(), 409)
			call("GET", orderPath, customer, nil, "", 200).data(t, &group)
			if group.Orders[0].State != "CANCELLED" {
				t.Fatal("seller cancellation", group)
			}
			call("POST", closePath, session.AccessToken, map[string]any{}, ids.New().String(), 200)
			call("GET", pickup, customer, nil, "", 409)
			checkListed(customer, false)
			// A second checkout follows the paid path after the cancellation returned stock.
			call("POST", goods, customer, map[string]any{"cart_line_ids": []string{line.ID}}, ids.New().String(), 201).data(t, &checkout)
			current = goods + "/" + checkout.ID
			call("POST", current+"/quote", customer, map[string]int{"version": 1}, ids.New().String(), 200).data(t, &checkout)
			call("POST", current+"/hold", customer, map[string]any{"version": 2, "quote_digest": checkout.Quote.Digest}, ids.New().String(), 200)
			call("POST", windows, session.AccessToken, map[string]any{"warehouse_id": depot.ID, "public_point": "Paid test gate", "starts_at": time.Now().Add(time.Hour), "ends_at": time.Now().Add(2 * time.Hour), "capacity": 1}, ids.New().String(), 201).data(t, &window)
			call("POST", current+"/pickup", customer, map[string]any{"version": 3, "quote_digest": checkout.Quote.Digest, "window_ids": []string{window.ID}}, ids.New().String(), 200)
			call("GET", current+"/terms", customer, nil, "", 200).data(t, &terms)
			call("POST", current+"/accept", customer, map[string]any{"version": 3, "digest": terms.Digest, "collect_in_person": true}, ids.New().String(), 200).data(t, &terms)
			call("POST", current+"/orders", customer, map[string]any{"acceptance_id": terms.Acceptance, "digest": terms.Digest}, ids.New().String(), 200).data(t, &group)
			sellerPath = canonical + "/vendor/orders/" + group.Orders[0].ID
			call("POST", sellerPath+"/confirm", session.AccessToken, map[string]int{"version": 1}, ids.New().String(), 200)
			call("POST", sellerPath+"/earnings", session.AccessToken, map[string]int{"version": 2}, ids.New().String(), 200)
			paymentInput = map[string]any{"acceptance_id": terms.Acceptance, "digest": terms.Digest, "amount_minor": terms.Amount}
			call("POST", current+"/pay", customer, paymentInput, ids.New().String(), 400)
			paymentInput["authorize_payment"] = true
			var collection struct {
				URL    string `json:"checkout_url"`
				Intent string `json:"intent_id"`
				State  string
			}
			call("POST", current+"/pay", customer, paymentInput, ids.New().String(), 200).data(t, &collection)
			if !strings.HasPrefix(collection.URL, "https://checkout.paystack.test/") || collection.Intent == "" {
				t.Fatal("hosted checkout", collection)
			}
			original := collection.Intent
			call("POST", current+"/pay", customer, paymentInput, ids.New().String(), 200).data(t, &collection)
			if original != collection.Intent {
				t.Fatal("second payment intent")
			}
			call("GET", current+"/payment", otherCustomer, nil, "", 404)
			call("POST", current+"/cancel", customer, map[string]int{"version": 4}, ids.New().String(), 409)
			ref := strings.TrimPrefix(collection.URL, "https://checkout.paystack.test/")
			if !p.paystack.pay(ref, "success") {
				t.Fatal("test rail missing charge")
			}
			if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
				t.Fatal(string(r.body))
			}
			eventually(t, 90*time.Second, "goods payment allocated", func() bool {
				call("GET", current+"/payment", customer, nil, "", 200).data(t, &collection)
				return collection.State == "PAID"
			})
			eventually(t, 90*time.Second, "seller verifies goods payment", func() bool {
				call("GET", current+"/orders", customer, nil, "", 200).data(t, &group)
				return group.Orders[0].State == "PAID"
			})
			checkReserved("2.000000")
			checkCustomer("vendor", group.Orders[0].ID, customerID.String())
			sellerDB, e := pgx.Connect(t.Context(), p.dbs[platform.ArtisanService])
			if e != nil {
				t.Fatal(e)
			}
			defer sellerDB.Close(t.Context())
			// Advance only the disposable collection window after the payment readback.
			if _, e = sellerDB.Exec(t.Context(), "UPDATE vendor_pickup_windows SET starts_at=now()-interval '1 minute' WHERE id=$1", window.ID); e != nil {
				t.Fatal(e)
			}
			var firstShipment string
			for i, code := range []string{"7654321076543210", "abcdefabcdef1234"} {
				v := group.Orders[0].Version
				pick := map[string]any{"version": v, "line_id": group.Orders[0].Lines[0].ID, "window_id": window.ID, "quantity": "3"}
				call("POST", sellerPath+"/shipments", session.AccessToken, pick, ids.New().String(), 409)
				pick["quantity"] = "1"
				var shipment struct {
					ID string `json:"shipment_id"`
				}
				call("POST", sellerPath+"/shipments", session.AccessToken, pick, ids.New().String(), 200).data(t, &shipment)
				shipmentURL := canonical + "/vendor/shipments/" + shipment.ID
				call("POST", shipmentURL+"/pack", session.AccessToken, map[string]int{"version": v + 1}, ids.New().String(), 200)
				call("POST", shipmentURL+"/record-proof", session.AccessToken, map[string]any{"version": v + 2, "code": code}, ids.New().String(), 200)
				inspect := map[string]string{"shipment_id": shipment.ID, "code": "0000000000000000", "outcome": "ACCEPTED"}
				call("POST", current+"/inspection", customer, inspect, ids.New().String(), 409)
				inspect["code"] = code
				call("POST", current+"/inspection", otherCustomer, inspect, ids.New().String(), 404)
				idem := ids.New().String()
				for range 2 {
					call("POST", current+"/inspection", customer, inspect, idem, 200)
				}
				call("GET", current+"/orders", customer, nil, "", 200).data(t, &group)
				if group.Orders[0].State != []string{"PARTIAL", "COLLECTED"}[i] {
					t.Fatal(group)
				}
				checkReserved([]string{"1.000000", "0"}[i])
				var inv struct {
					Items []struct {
						ID     string `json:"lot_id"`
						OnHand string `json:"on_hand"`
					}
				}
				call("GET", inventory, session.AccessToken, nil, "", 200).data(t, &inv)
				retailQuantity := func() string {
					for _, lot := range inv.Items {
						if lot.ID == retail.ID {
							return lot.OnHand
						}
					}
					t.Fatal("missing retail batch", retail.ID)
					return ""
				}
				if retailQuantity() != []string{"2.000000", "1.000000"}[i] {
					t.Fatal(inv)
				}
				ledger := call("GET", canonical+"/vendor/inventory/"+retail.ID+"/reconciliation", session.AccessToken, nil, "", 200)
				if !bytes.Contains(ledger.body, []byte(`"balanced":true`)) {
					t.Fatal(string(ledger.body))
				}
				if i == 0 {
					firstShipment = shipment.ID
					release := map[string]any{"shipment_id": firstShipment, "amount_minor": 833000, "authorize_release": true}
					call("POST", current+"/release", otherCustomer, release, ids.New().String(), 404)
					call("POST", current+"/release", customer, release, ids.New().String(), 409)
				}
				if i == 1 {
					claim := map[string]any{"shipment_id": shipment.ID, "quantity": "1", "batch": "TEST-1", "reason": "CHANGE_OF_MIND"}
					call("POST", current+"/returns", otherCustomer, claim, ids.New().String(), 404)
					var rma struct{ ID string }
					key := ids.New().String()
					for range 2 {
						call("POST", current+"/returns", customer, claim, key, 200).data(t, &rma)
					}
					call("POST", current+"/returns", customer, claim, ids.New().String(), 409)
					item := canonical + "/vendor/returns/" + rma.ID
					call("POST", item+"/authorize", session.AccessToken, map[string]int{"version": 1}, ids.New().String(), 200)
					call("POST", item+"/receive", session.AccessToken, map[string]any{"version": 2, "quantity": "1", "batch": "TEST-1"}, ids.New().String(), 200)
					inspect := map[string]any{"version": 3, "findings": "Manufacturer seal intact", "disposition": "RESTOCK"}
					call("POST", item+"/inspect", session.AccessToken, inspect, ids.New().String(), 200)
					call("POST", item+"/inspect", session.AccessToken, inspect, ids.New().String(), 409)
					call("GET", inventory, session.AccessToken, nil, "", 200).data(t, &inv)
					if retailQuantity() != "2.000000" {
						t.Fatal(inv)
					}
					record := call("GET", current+"/orders", customer, nil, "", 200)
					if !bytes.Contains(record.body, []byte(rma.ID)) || !bytes.Contains(record.body, []byte("INSPECTED")) || bytes.Contains(record.body, []byte("REFUNDED")) {
						t.Fatal(string(record.body))
					}
					var details struct {
						Amount int64 `json:"amount_minor"`
					}
					call("GET", item, session.AccessToken, nil, "", 200).data(t, &details)
					if details.Amount <= 0 {
						t.Fatal("missing return amount")
					}
					refund := map[string]any{"version": 4, "amount_minor": details.Amount + 1}
					call("POST", item+"/request-refund", session.AccessToken, refund, ids.New().String(), 409)
					refund["amount_minor"] = details.Amount
					refundKey := ids.New().String()
					for range 2 {
						call("POST", item+"/request-refund", session.AccessToken, refund, refundKey, 200)
					}
					eventually(t, 90*time.Second, "Payment acknowledges return review without refund", func() bool {
						record := call("GET", current+"/orders", customer, nil, "", 200)
						return bytes.Contains(record.body, []byte(`"review_received":true`)) && bytes.Contains(record.body, []byte("PENDING_PAYMENT")) && !bytes.Contains(record.body, []byte("REFUNDED"))
					})
					decide("FINANCIAL_REMEDY", "APPROVED")
					exerciseGoodsRefund(t, p, policyID, rma.ID, checkout.ID, collection.Intent, ref, details.Amount)
					call("GET", current+"/receipt", otherCustomer, nil, "", 404)
					receipt := call("GET", current+"/receipt", customer, nil, "", 200)
					if !bytes.Contains(receipt.body, []byte(`"refunded_minor":858500`)) || !bytes.Contains(receipt.body, []byte(`"funding_confirmed":true`)) || bytes.Contains(receipt.body, []byte("wallet_id")) {
						t.Fatal(string(receipt.body))
					}
					if _, e = sellerDB.Exec(t.Context(), "UPDATE vendor_refund_requests SET reconcile_at=now() WHERE return_id=$1", rma.ID); e != nil {
						t.Fatal(e)
					}
					release := map[string]any{"shipment_id": shipment.ID, "amount_minor": 833000, "authorize_release": true}
					call("POST", current+"/release", customer, release, ids.New().String(), 409)
					release["shipment_id"] = firstShipment
					release["amount_minor"] = 833001
					call("POST", current+"/release", customer, release, ids.New().String(), 409)
					release["amount_minor"] = 833000
					for range 2 {
						call("POST", current+"/release", customer, release, ids.New().String(), 200)
					}
					var warranty string
					for _, ship := range group.Orders[0].Shipments {
						if ship.ID == firstShipment {
							warranty = ship.Warranty.ID
						}
					}
					if warranty == "" {
						t.Fatal("missing certificate")
					}
					ticket := map[string]any{"action": "submit", "batch": "TEST-1", "warranty_id": warranty, "detail": "Torn seam"}
					call("POST", current+"/claims", otherCustomer, ticket, ids.New().String(), 404)
					var filed struct{ ID string }
					call("POST", current+"/claims", customer, ticket, ids.New().String(), 200).data(t, &filed)
					call("POST", canonical+"/artisan/claims/"+filed.ID+"/diagnose", session.AccessToken, map[string]any{"version": 1, "detail": "Misrouted manufacturer claim"}, ids.New().String(), 404)
					casePath := canonical + "/vendor/claims/" + filed.ID
					call("POST", casePath+"/inspect", session.AccessToken, map[string]any{"version": 1, "detail": "Tear confirmed"}, ids.New().String(), 200)
					call("POST", casePath+"/resolve", session.AccessToken, map[string]any{"version": 2, "detail": "Reseal on site", "remedy": "REPAIR"}, ids.New().String(), 200)
					call("POST", current+"/claims", customer, map[string]any{"warranty_id": warranty, "claim_id": filed.ID, "version": 3, "action": "accept", "detail": "Repair agreed"}, ids.New().String(), 200)
					eventually(t, 60*time.Second, "buyer sees confirmed wallet refund", func() bool {
						record := call("GET", current+"/orders", customer, nil, "", 200)
						return bytes.Contains(record.body, []byte("Repair agreed")) && bytes.Contains(record.body, []byte(`"released":true`)) && bytes.Contains(record.body, []byte(`"state":"REFUNDED"`)) && bytes.Contains(record.body, []byte(`"refunded_minor":858500`))
					})
					// A second batch exchanged at the original counter completes the physical return of both bags.
					claim["shipment_id"] = firstShipment
					claim["reason"] = "DEFECTIVE"
					call("POST", current+"/returns", customer, claim, ids.New().String(), 200).data(t, &rma)
					item = canonical + "/vendor/returns/" + rma.ID
					call("POST", item+"/authorize", session.AccessToken, map[string]int{"version": 1}, ids.New().String(), 200)
					call("POST", item+"/receive", session.AccessToken, map[string]any{"version": 2, "quantity": "1", "batch": "TEST-1"}, ids.New().String(), 200)
					call("POST", item+"/inspect", session.AccessToken, map[string]any{"version": 3, "findings": "Split seam", "disposition": "QUARANTINE"}, ids.New().String(), 200)
					call("POST", canonical+"/vendor/inventory/receive", session.AccessToken, map[string]any{"warehouse_id": depot.ID, "sku_id": listing.Variants[0].ID, "batch": "FRESH", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR"}, ids.New().String(), 201)
					// Retain the manufacturer's remaining coverage on the new batch.
					// The customer confirms collection and cannot select the certificate.
					exchange := map[string]any{"version": 4, "batch": "FRESH", "code": "1122334455667788", "warranty_id": warranty}
					call("POST", item+"/replace", session.AccessToken, exchange, ids.New().String(), 200)
					delete(exchange, "warranty_id")
					exchange["version"] = 5
					exchange["return_id"] = rma.ID
					call("POST", current+"/replacements", otherCustomer, exchange, ids.New().String(), 404)
					swapKey := ids.New().String()
					for range 2 {
						call("POST", current+"/replacements", customer, exchange, swapKey, 200)
					}
					call("POST", current+"/replacements", customer, exchange, ids.New().String(), 409)
					record = call("GET", current+"/orders", customer, nil, "", 200)
					if !bytes.Contains(record.body, []byte("REPLACED")) || !bytes.Contains(record.body, []byte("FRESH")) || bytes.Contains(record.body, []byte("1122334455667788")) {
						t.Fatal(string(record.body))
					}
					goods := supplier{session.AccessToken, email, depot.ID, product.ID, listing.Variants[0].ID, policyID, ""}
					exerciseOwnerMaterials(t, p, goods, reviewer, supervisor, mfa)
					// The seller withdrew as an artisan above, so repairs need another company.
					call("GET", canonical+"/owner-work-requests", session.AccessToken, nil, "", 403)
					masons := &providerJourney{crossEnv: p, reviewer: reviewer, supervisor: supervisor, checker: mfa}
					goods.mason = masons.approvedMason()
					p.buildFromAbroad(t, &goods)
					exerciseWholesalePrices(t, p, session.AccessToken, employee.AccessToken, product.ID, listing.Variants[0].ID, depot.ID, group.Orders[0].ID)
					exerciseHotelWholesale(t, p, supply, session.AccessToken, draft.WorkspaceID, productInput["category_type_id"].(string), product.ID, listing.Variants[0].ID, depot.ID, financeAdmins, policy)
					exerciseSofaStock(t, p, session.AccessToken, reviewer, supervisor, mfa, uploadProof, decide, productInput, depot.ID)
					report := map[string]any{"version": 1, "reason": "Factory seal may fail during transport"}
					call("POST", productPath+"recall", session.AccessToken, report, ids.New().String(), 200)
					call("POST", productPath+"recall", session.AccessToken, report, ids.New().String(), 409)
					call("GET", directory+"/"+product.ID, "", nil, "", 404)
					call("POST", canonical+"/vendor/inventory/receive", session.AccessToken, map[string]any{"warehouse_id": depot.ID, "sku_id": listing.Variants[0].ID, "batch": "TEST-2", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR"}, ids.New().String(), 422)
					rejectHold := func() {
						t.Helper()
						call("POST", canonical+"/vendor/inventory/reserve", session.AccessToken, map[string]any{"lot_id": retail.ID, "unit": "BAG", "qty": "1", "expires_at": time.Now().UTC().Add(time.Minute)}, ids.New().String(), 422)
					}
					rejectHold()
					eventually(t, 60*time.Second, "safety report reaches Admin", func() bool {
						mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind=MODERATION&state=OPEN", nil, "", ""), 200).data(t, &cases)
						return len(cases.Items) == 1
					})
					decide("MODERATION", "REMOVE")
					verifyWarrantyAfterRetirement = func() {
						t.Helper()
						var preserved struct {
							Orders []struct {
								ID        string
								Shipments []struct {
									ID       string
									Warranty *domainkit.ProductWarranty
								}
							}
						}
						call("GET", current+"/orders", otherCustomer, nil, "", 404)
						record := call("GET", current+"/orders", customer, nil, "", 200)
						record.data(t, &preserved)
						if !bytes.Contains(record.body, []byte(`"recall_state":"RECALLED"`)) {
							t.Fatal("recall absent after retirement")
						}
						for _, o := range preserved.Orders {
							for _, s := range o.Shipments {
								w := s.Warranty
								if s.ID != firstShipment || w == nil || w.ID.String() != warranty {
									continue
								}
								if w.Issuer != "Test manufacturer" || w.Terms != "Manufacturer terms apply" || w.End.Sub(w.Start) != 30*24*time.Hour || w.State != "ACTIVE" {
									t.Fatal("manufacturer coverage changed after archival")
								}
								if len(w.Items) != 1 || w.Items[0].Batch != "FRESH" || w.Items[0].Quantity != "1" {
									t.Fatal("replacement did not inherit coverage for one fresh bag")
								}
								for _, c := range w.Claims {
									if c.ID.String() == filed.ID && c.State == "ACCEPTED" && c.Batch == "TEST-1" && len(c.History) >= 4 && c.History[len(c.History)-1].Detail == "Repair agreed" {
										return
									}
								}
							}
						}
						t.Fatal("buyer lost accepted product claim after retirement")
					}
					eventually(t, 60*time.Second, "the buyer's list of recalls shows it", func() bool {
						return bytes.Contains(call("GET", "/api/v1/marketplace/product-recalls", customer, nil, "", 200).body, []byte(`"items":[{`))
					})
					eventually(t, 60*time.Second, "buyer sees recall and retains claim", func() bool {
						record := call("GET", current+"/orders", customer, nil, "", 200)
						return bytes.Contains(record.body, []byte(`"recall_state":"RECALLED"`)) && bytes.Contains(record.body, []byte("Repair agreed"))
					})
					rejectHold()
				}
			}
		}
		call("DELETE", path+"/"+line.ID, otherCustomer, nil, ids.New().String(), 404)
		call("DELETE", path+"/"+line.ID, customer, nil, ids.New().String(), 200)
	}
	transition("pause", 200, "PAUSED")
	call("GET", productPhotoPath+"1", "", nil, "", 404)
	checkHiddenVendor()
	call("GET", directory+"/"+product.ID, "", nil, "", 404)
	transition("archive", 200, "ARCHIVED")
	transition("publish", 409, "")
	t.Log("J10 retirement is an approved forward revision")
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", rulePath+"/retire", nil, "", ids.New().String()), 409)
	retirement := map[string]any{"category_type_id": policy["category_type_id"], "schema_version": 1, "version": 2, "role": "VENDOR", "retired": true, "effective_at": time.Now().UTC().Add(-time.Second)}
	var closeRule struct{ ID, Digest, State string }
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", policyPath+"drafts", retirement, "", ids.New().String()), 201).data(t, &closeRule)
	retirePath := policyPath + closeRule.ID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", retirePath+"/submit", map[string]string{"digest": closeRule.Digest}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", retirePath+"/retire", nil, "", ids.New().String()), 409)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", retirePath+"/approve", map[string]string{"digest": closeRule.Digest, "rationale": "Retire the recalled cement category"}, mfa.code(t), ids.New().String()), 200)
	for range 2 {
		mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", retirePath+"/retire", nil, "", ids.New().String()), 200).data(t, &closeRule)
		if closeRule.State != "PUBLISHED" {
			t.Fatal("retirement acknowledgement missing")
		}
	}
	var aliases struct{ Items []any }
	call("GET", canonical+"/categories?role=VENDOR&q=Grey+binder", session.AccessToken, nil, "", 200).data(t, &aliases)
	if len(aliases.Items) != 0 {
		t.Fatal("retired category alias still visible")
	}
	if verifyWarrantyAfterRetirement == nil {
		t.Fatal("product warranty route was skipped")
	}
	verifyWarrantyAfterRetirement()
}

// The test uses signed service identities and a disposable remedy policy.
// The returned unit represents exactly half of its goods, fee and tax.
func exerciseGoodsRefund(t *testing.T, p *crossEnv, policy ids.ID, rma, checkout, intent, reference string, amount int64) {
	t.Helper()
	exerciseItemRefund(t, p, policy, rma, checkout, intent, reference, amount, 3, "WALLET_CREDIT")
}

func exerciseItemRefund(t *testing.T, p *crossEnv, policy ids.ID, rma, checkout, intent, reference string, amount int64, expectedLines int, strategy string) {
	t.Helper()
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	admin := func(method, path string, body any) map[string]any {
		t.Helper()
		return p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, method, "/internal/v1/"+path, body, ids.New().String()), 200)
	}
	var review map[string]any
	eventually(t, 45*time.Second, "Admin decision recorded in Payment", func() bool {
		review = admin("GET", "goods-return-reviews/"+rma, nil)
		return review["decision"] == "APPROVED"
	})
	authority := "goods-return:" + rma + ":" + review["digest"].(string)
	allocation := p.checked(p.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/allocations/"+review["allocation_id"].(string), nil, ""), 200)
	if allocation["intent_id"] != intent || len(allocation["lines"].([]any)) != expectedLines {
		t.Fatal("goods allocation", allocation)
	}
	variant := review["variant_id"].(string)
	admin("POST", "transaction-funding", map[string]any{"intent_id": intent, "settlement_ref": p.paystack.settle(reference), "cash_evidence_ref": "test-bank-goods", "approvers": []string{"finance-a", "finance-b"}})
	admin("POST", "remedy-policies", map[string]any{"policy_id": policy, "approval_ref": "test-review", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600, "escalation_seconds": 3600, "reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"WALLET_CREDIT", "ORIGINAL_INSTRUMENT"}, "evidence_services": []string{string(platform.ArtisanService)}})
	ev := ids.New()
	p.checked(p.signedCall(platform.ArtisanService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/remedy-evidence", map[string]any{"evidence_id": ev, "business_ref": "commerce:" + checkout, "reference": rma, "version": "1", "actor_ref": "inspector", "hash_ref": review["digest"], "observed_at": time.Now().Add(-time.Minute), "expires_at": time.Now().Add(time.Hour)}, ids.New().String()), 200)
	exerciseRefundShares(t, admin, review, allocation, ev, authority, rma, variant, "tax-"+variant, amount, 2, strategy)
}

func exerciseRefundShares(t *testing.T, admin func(string, string, any) map[string]any, review, allocation map[string]any, ev ids.ID, authority, rma, component, tax string, amount, divisor int64, strategy string) {
	t.Helper()
	var confirmed int64
	for _, raw := range allocation["lines"].([]any) {
		line := raw.(map[string]any)
		if line["component_ref"] != component && line["component_ref"] != tax {
			// A second seller or the installer keeps their own allocation.
			continue
		}
		share := int64(line["amount_minor"].(float64)) / divisor
		caseID := ids.New()
		admin("POST", "financial-cases", map[string]any{"case_id": caseID, "line_id": line["line_id"], "kind": "REFUND_REVIEW", "contested_minor": share, "claimant_ref": "payer", "respondent_ref": review["order_id"], "authority_ref": authority, "reason_ref": "returned-goods", "evidence_ids": []ids.ID{ev}})
		admin("POST", "financial-case-facts", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{ev}})
		admin("POST", "financial-case-decisions", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer", "evidence_ids": []ids.ID{ev}, "outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
		attempt := admin("POST", "refunds", map[string]any{"case_id": caseID, "line_id": line["line_id"], "amount_minor": share, "destination_strategy": strategy, "authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{ev}})
		refund := "refunds/" + attempt["refund_id"].(string)
		admin("POST", refund+"/submit", nil)
		if strategy == "ORIGINAL_INSTRUMENT" {
			result := admin("POST", refund+"/resolve", nil)
			if result["state"] != "CONFIRMED_REFUNDED" {
				t.Fatal("original instrument refund not verified", result["state"])
			}
		}
		confirmed += share
		status := admin("GET", "goods-return-reviews/"+rma, nil)
		if int64(status["refunded_minor"].(float64)) != confirmed || (status["state"] == "REFUNDED") != (confirmed == amount) {
			t.Fatal(status)
		}
	}
	if confirmed != amount {
		t.Fatal("incomplete return", confirmed)
	}
}
