package e2e

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestVendorArtisanPublicRouteCompatibility(t *testing.T) {
	p := startCrossPlatform(t)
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

	credentials := map[string]string{"email": "provider@example.test", "password": "correct horse battery"}
	registration := map[string]string{"email": credentials["email"], "password": credentials["password"], "display_name": "Test Provider"}
	key := ids.New().String()
	created := call(http.MethodPost, legacy+"/auth/register", "", registration, key, http.StatusCreated)
	replay := call(http.MethodPost, canonical+"/auth/register", "", registration, key, http.StatusCreated)
	if !bytes.Equal(created.body, replay.body) {
		t.Fatal("registration was not replayed through the canonical route")
	}
	registration["display_name"] = "Different Provider"
	call(http.MethodPost, canonical+"/auth/register", "", registration, key, http.StatusConflict)

	login := call(http.MethodPost, canonical+"/auth/login", "", credentials, "", http.StatusOK)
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
		p.apiEnv[platform.MarketplaceService]["VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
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
		env["ARTISAN_LEGACY_SELF_REGISTRATION"] = "false"
		env["NOTIFICATION_SERVICE_URL"] = p.internal[platform.NotificationService]
		env["MEDIA_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
		env["ADMIN_SERVICE_URL"] = p.internal[platform.AdminService]
	}
	p.startAPI(platform.ArtisanService)
	p.restartWorker(platform.ArtisanService)
	call(http.MethodPost, legacy+"/auth/register", "", map[string]string{
		"email": "password-only@example.test", "password": "correct horse battery", "display_name": "Test Provider",
	}, ids.New().String(), http.StatusForbidden)
	const email = "dual-role-provider@example.test"
	var challenge struct {
		ID string `json:"challenge_id"`
	}
	call(http.MethodPost, canonical+"/auth/otp/request", "", map[string]string{"email": email, "purpose": "ACCESS"}, "", http.StatusAccepted).data(t, &challenge)
	code := p.capturedCode(email)
	verified := call(http.MethodPost, canonical+"/auth/otp/verify", "", map[string]string{"challenge_id": challenge.ID, "code": code}, "", http.StatusOK)
	verified.data(t, &session)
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
		if role == "IMAGE" {
			var b bytes.Buffer
			if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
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
		if role == "CERTIFICATION" || role == "IMAGE" {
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
		"expected_version": 1, "details": map[string]any{"categories": []string{vendorCategory}, "merchant_models": []string{"RETAIL"}},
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
	p.run(string(platform.ArtisanService)+"-migrate", map[string]string{"DATABASE_URL": p.dbs[platform.ArtisanService]}, "catalogue", "--apply")
	policy := map[string]any{
		"category_type_id": "0b274e69-abc0-55ce-bb9f-bb9fee0863bf", "role": "VENDOR", "schema_version": 1, "version": 1,
		"effective_at": time.Now().UTC().Add(-time.Minute), "listing_modes": []string{"READY_STOCK"},
		"conditions": []string{"NEW"}, "required_proofs": []string{"LEGAL", "CATEGORY"},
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
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", adminPath+"/decide", map[string]string{"rationale": "Confirmed the category scope"}, mfa.code(t), ids.New().String()), 200)
	call(http.MethodPost, reviewPath, session.AccessToken, nil, ids.New().String(), http.StatusOK)
	reviews := call(http.MethodGet, workspace+"/roles", session.AccessToken, nil, "", http.StatusOK)
	if !bytes.Contains(reviews.body, []byte(`"review_state":"APPROVED"`)) || !bytes.Contains(reviews.body, []byte(`"review_state":"EVIDENCE_REQUIRED"`)) {
		t.Fatalf("expected independent eligibility decisions: %s", reviews.body)
	}
	call(http.MethodGet, canonical+"/work-requests", session.AccessToken, nil, "", http.StatusForbidden)
	var legacySession struct {
		AccessToken string `json:"access_token"`
	}
	call(http.MethodPost, legacy+"/auth/login", "", credentials, "", http.StatusOK).data(t, &legacySession)
	capsPath := canonical + "/capabilities?workspace_id=" + draft.WorkspaceID
	type grant struct {
		ID      string `json:"role_id"`
		Role    string `json:"role"`
		State   string `json:"role_state"`
		Version int64  `json:"version"`
	}
	checkRoles := func(want string) grant {
		t.Helper()
		var caps struct{ Items []grant }
		call(http.MethodGet, capsPath, session.AccessToken, nil, "", 200).data(t, &caps)
		if len(caps.Items) != 2 || caps.Items[0].Role != "ARTISAN" || caps.Items[0].State != want || caps.Items[1].State != "EVIDENCE_REQUIRED" {
			t.Fatalf("workspace grants %+v", caps)
		}
		return caps.Items[0]
	}
	active := checkRoles("ACTIVE")
	rolePath := canonical + "/roles/" + active.ID
	pause := map[string]any{"version": active.Version}
	call("POST", rolePath+"/pause", legacySession.AccessToken, pause, ids.New().String(), 404)
	call("POST", rolePath+"/pause", session.AccessToken, pause, ids.New().String(), 200)
	call("POST", rolePath+"/withdraw", session.AccessToken, pause, ids.New().String(), 409)
	paused := checkRoles("PAUSED")
	call("POST", rolePath+"/renew", session.AccessToken, map[string]any{"version": paused.Version, "category_case_id": verification.ID}, ids.New().String(), 200)
	active = checkRoles("ACTIVE")
	call("POST", rolePath+"/withdraw", session.AccessToken, map[string]any{"version": active.Version}, ids.New().String(), 200)
	call("POST", reviewPath, session.AccessToken, nil, ids.New().String(), 200)
	checkRoles("WITHDRAWING")
	call(http.MethodGet, casePath, legacySession.AccessToken, nil, "", http.StatusNotFound)
	call(http.MethodGet, categoryPath, legacySession.AccessToken, nil, "", http.StatusNotFound)
	call(http.MethodPost, reviewPath, legacySession.AccessToken, nil, ids.New().String(), http.StatusNotFound)
	call(http.MethodPost, canonical+"/auth/step-up/request", legacySession.AccessToken, nil, "", http.StatusAccepted).data(t, &challenge)
	stepUp := map[string]string{"challenge_id": challenge.ID, "code": p.capturedCode(credentials["email"])}
	call(http.MethodPost, canonical+"/auth/otp/verify", "", stepUp, "", http.StatusBadRequest)
	call(http.MethodPost, canonical+"/auth/step-up/verify", session.AccessToken, stepUp, "", http.StatusBadRequest)
	call(http.MethodPost, canonical+"/auth/step-up/verify", legacySession.AccessToken, stepUp, "", http.StatusOK)
	call(http.MethodPost, canonical+"/auth/step-up/verify", legacySession.AccessToken, stepUp, "", http.StatusBadRequest)

	decide := func(kind, outcome string) {
		t.Helper()
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind="+kind+"&state=OPEN", nil, "", ""), 200).data(t, &cases)
		if len(cases.Items) != 1 {
			t.Fatalf("expected a single %s review: %+v", kind, cases)
		}
		path := "/cases/" + cases.Items[0].ID
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/claim", map[string]any{}, "", ids.New().String()), 200)
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/propose", map[string]string{"outcome": outcome, "rationale": "Reviewed the supplied documents"}, "", ids.New().String()), 200)
		mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", path+"/decide", map[string]string{"rationale": "Confirmed the exact review scope"}, mfa.code(t), ids.New().String()), 200)
	}
	photo := uploadProof("cement.png", "IMAGE", "")
	productInput := map[string]any{"workspace_id": draft.WorkspaceID, "category_type_id": policy["category_type_id"], "schema_version": 1,
		"title": "Portland cement", "description": "Sealed 50 kg bags", "currency": "NGN", "listing_modes": []string{"READY_STOCK"}, "media_ids": []ids.ID{photo},
		"attributes": map[string]any{"brand": "Test Cement", "unit_of_sale": "BAG", "condition": "NEW", "grade": "42.5", "bag_weight_kg": 50, "certification_refs": []ids.ID{productDocument}},
		"variants":   []map[string]any{{"sku": "CEMENT-50", "label": "50 kg bag", "price_minor": 850000}},
		"region":     "NG-LA", "delivery_terms": "Pickup only", "return_terms": "Return unopened bags within 14 days", "warranty_terms": "Manufacturer terms apply"}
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
	transition("submit", 200, "UNDER_REVIEW")
	transition("publish", 409, "")
	decide("MODERATION", "KEEP")
	transition("publish", 200, "PUBLISHED")
	const directory = "/api/v1/marketplace/catalogue/products"
	found := call("GET", directory+"?q=cement&region=NG-LA&condition=NEW", "", nil, "", 200)
	if !bytes.Contains(found.body, []byte(product.ID)) || bytes.Contains(found.body, []byte(draft.WorkspaceID)) || bytes.Contains(found.body, []byte("CEMENT-50")) {
		t.Fatalf("public catalogue: %s", found.body)
	}
	detail := call("GET", directory+"/"+product.ID, "", nil, "", 200)
	if !bytes.Contains(detail.body, []byte("Portland cement")) || !bytes.Contains(detail.body, []byte(`"in_stock":false`)) {
		t.Fatalf("public product: %s", detail.body)
	}
	var listing struct{ Variants []struct{ ID string } }
	detail.data(t, &listing)
	if len(listing.Variants) != 1 {
		t.Fatalf("expected one variant: %s", detail.body)
	}
	customer, _ := p.domainUser(platform.DomainMarketplace, "products@customer.cross")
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
			var checkout struct{ ID string }
			call("POST", goods, customer, map[string]any{"cart_line_ids": []string{line.ID}}, ids.New().String(), 201).data(t, &checkout)
			current := goods + "/" + checkout.ID
			call("GET", current, otherCustomer, nil, "", 404)
			var depot struct{ ID string }
			call("POST", canonical+"/vendor/warehouses", session.AccessToken, map[string]any{"workspace_id": draft.WorkspaceID, "name": "Warehouse A", "region": "NG-LA", "address": "Local test site"}, ids.New().String(), 201).data(t, &depot)
			call("POST", canonical+"/vendor/inventory/receive", session.AccessToken, map[string]any{"warehouse_id": depot.ID, "sku_id": listing.Variants[0].ID, "batch": "TEST-1", "qty": "3", "unit": "BAG", "owner_ref": "VENDOR"}, ids.New().String(), 201)
			key := ids.New().String()
			for range 2 {
				quote := call("POST", current+"/quote", customer, map[string]int{"version": 1}, key, 200)
				if !bytes.Contains(quote.body, []byte(`"subtotal_minor":1700000`)) {
					t.Fatalf("subtotal %s", quote.body)
				}
			}
			call("GET", current, customer, nil, "", 200)
			call("POST", current+"/cancel", customer, map[string]int{"version": 2}, ids.New().String(), 200)
		}
		call("DELETE", path+"/"+line.ID, otherCustomer, nil, ids.New().String(), 404)
		call("DELETE", path+"/"+line.ID, customer, nil, ids.New().String(), 200)
	}
	transition("pause", 200, "PAUSED")
	call("GET", directory+"/"+product.ID, "", nil, "", 404)
	transition("archive", 200, "ARCHIVED")
	transition("publish", 409, "")
}
