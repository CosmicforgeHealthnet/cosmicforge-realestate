package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type productVariant struct {
	Characteristics map[string]json.RawMessage `json:"characteristics,omitempty"`
	Options         *domainkit.ProductOptions  `json:"options,omitempty"`
	ID              *ids.ID                    `json:"id,omitempty"`
	SKU             string                     `json:"sku"`
	Label           string                     `json:"label"`
	PriceMinor      int64                      `json:"price_minor"`
}

type productDraft struct {
	InspectionCertificate *ids.ID                    `json:"inspection_certificate_id,omitempty"`
	Supply                *domainkit.SupplyTerms     `json:"supply,omitempty"`
	ReturnDays            int                        `json:"return_window_days,omitempty"`
	AllowWarrantyHandover bool                       `json:"allow_warranty_handover,omitempty"`
	AllowWarrantyTransfer bool                       `json:"allow_warranty_transfer,omitempty"`
	WarrantyDays          int                        `json:"warranty_days,omitempty"`
	Issuer                string                     `json:"warranty_issuer,omitempty"`
	Workspace             ids.ID                     `json:"workspace_id"`
	Type                  ids.ID                     `json:"category_type_id"`
	SchemaVersion         int                        `json:"schema_version"`
	Title                 string                     `json:"title"`
	Description           string                     `json:"description"`
	Attributes            map[string]json.RawMessage `json:"attributes"`
	Modes                 []string                   `json:"listing_modes"`
	Variants              []productVariant           `json:"variants"`
	Currency              string                     `json:"currency"`
	MediaIDs              []ids.ID                   `json:"media_ids,omitempty"`
	Region                string                     `json:"region,omitempty"`
	Delivery              string                     `json:"delivery_terms,omitempty"`
	Returns               string                     `json:"return_terms,omitempty"`
	Warranty              string                     `json:"warranty_terms,omitempty"`
}

type productView struct {
	Recall  string `json:"recall_state,omitempty"`
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
	State   string `json:"state"`
	productDraft
}

var skuPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._/-]{0,63}$`)

func (d *productDraft) validate() (catalogue.Node, error) {
	seed, err := catalogue.Open()
	if err != nil {
		return catalogue.Node{}, err
	}
	node, err := taxonomyNode(seed, d.Type.String(), vendorRole)
	if err != nil {
		return node, err
	}
	if err := node.ValidateAttributes(vendorRole, d.SchemaVersion, d.Attributes); err != nil {
		return node, apperrors.Unprocessable("INVALID_PRODUCT_ATTRIBUTES", err.Error())
	}
	if err := inspectionEvidence(d.Attributes, d.InspectionCertificate, nil); err != nil {
		return node, err
	}
	d.Issuer = strings.TrimSpace(d.Issuer)
	if (d.AllowWarrantyHandover || d.AllowWarrantyTransfer) && d.WarrantyDays == 0 || d.ReturnDays < 0 || d.ReturnDays > 36500 || d.WarrantyDays < 0 || d.WarrantyDays > 36500 ||
		(d.WarrantyDays > 0) != (d.Issuer != "") || len(d.Issuer) > 160 || d.WarrantyDays > 0 && strings.TrimSpace(d.Warranty) == "" || d.ReturnDays > 0 && strings.TrimSpace(d.Returns) == "" {
		return node, apperrors.InvalidRequest("Specify whole days and matching terms. A dated warranty needs its issuer.")
	}
	d.Title, d.Description = strings.TrimSpace(d.Title), strings.TrimSpace(d.Description)
	if d.Region != "" && !regionRE.MatchString(d.Region) || len(d.Delivery) > 2000 || len(d.Returns) > 2000 || len(d.Warranty) > 2000 {
		return node, apperrors.InvalidRequest("Choose a region code and limit each policy to 2000 bytes.")
	}
	if len([]rune(d.Title)) < 2 || len([]rune(d.Title)) > 160 || len(d.Description) > 8000 || d.Currency != "NGN" {
		return node, apperrors.InvalidRequest("Supply a product title, description up to 8000 bytes and prices in NGN.")
	}
	var policy struct {
		Modes []string `json:"candidate_listing_modes"`
	}
	if err := json.Unmarshal(node.PublicationPolicy, &policy); err != nil {
		return node, err
	}
	if len(d.Modes) == 0 {
		return node, apperrors.InvalidRequest("Choose at least one listing mode.")
	}
	for i, mode := range d.Modes {
		if !slices.Contains(policy.Modes, mode) || slices.Contains(d.Modes[:i], mode) {
			return node, apperrors.InvalidRequest("Use distinct listing modes supported by this product type.")
		}
	}
	if len(d.Variants) == 0 || len(d.Variants) > 100 {
		return node, apperrors.InvalidRequest("Supply between one and 100 variants.")
	}
	skus, labels := map[string]bool{}, map[string]bool{}
	for i := range d.Variants {
		v := &d.Variants[i]
		v.SKU = strings.ToUpper(strings.TrimSpace(v.SKU))
		v.Label = strings.TrimSpace(v.Label)
		label := strings.ToLower(v.Label)
		if !skuPattern.MatchString(v.SKU) || skus[v.SKU] || label == "" || len(label) > 160 || labels[label] || v.PriceMinor <= 0 {
			return node, apperrors.InvalidRequest("Each variant needs a distinct SKU, distinct label and positive minor-unit price.")
		}
		skus[v.SKU], labels[label] = true, true
	}
	axes := make([]map[string]json.RawMessage, len(d.Variants))
	for i, v := range d.Variants {
		axes[i] = v.Characteristics
		if colour, ok := v.Characteristics["colour"]; ok && v.Options != nil && v.Options.Colour != "" {
			var value string
			if json.Unmarshal(colour, &value) != nil || !strings.EqualFold(value, v.Options.Colour) {
				return node, apperrors.Unprocessable("INVALID_VARIANT", "The variant colour must match its options.")
			}
		}
	}
	if err := node.ValidateVariants(axes); err != nil {
		return node, apperrors.Unprocessable("INVALID_VARIANT", err.Error())
	}
	return node, d.validateSupply()
}

func (s *svc) validateProductMedia(ctx context.Context, d productDraft) error {
	legal, err := s.ownedWorkspaceLegalType(ctx, d.Workspace)
	if err != nil {
		return err
	}
	owner, ownerType := domainkit.ActorID(ctx), "USER"
	if legal == "BUSINESS" {
		owner, ownerType = d.Workspace, "BUSINESS"
	}
	files := map[ids.ID]string{}
	for _, id := range d.MediaIDs {
		files[id] = "IMAGE"
	}
	if len(files) != len(d.MediaIDs) {
		return apperrors.InvalidRequest("Choose distinct product images.")
	}
	for _, field := range []string{"certification_refs", "safety_document_refs", "qualification_refs", "insurance_refs", "service_safety_refs"} {
		raw, ok := d.Attributes[field]
		if !ok {
			continue
		}
		var documents []ids.ID
		if err := json.Unmarshal(raw, &documents); err != nil {
			return apperrors.InvalidRequest("Choose valid document references.")
		}
		for _, id := range documents {
			if files[id] != "" {
				return apperrors.InvalidRequest("Use separate files for each product document.")
			}
			files[id] = map[string]string{"certification_refs": "CERTIFICATION", "safety_document_refs": "SAFETY", "qualification_refs": "SERVICE_QUALIFICATION", "insurance_refs": "SERVICE_INSURANCE", "service_safety_refs": "SERVICE_SAFETY"}[field]
		}
	}
	if len(files) > 20 {
		return apperrors.InvalidRequest("Choose at most 20 product files.")
	}
	for id, purpose := range files {
		if id.ValidateV7() != nil {
			return apperrors.InvalidRequest("Choose a valid Media ID.")
		}
		var valid bool
		err := s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_product_uploads WHERE media_id=$1 AND workspace_id=$2 AND purpose=$3)`, id, d.Workspace, purpose).Scan(&valid)
		if err != nil {
			return err
		}
		if !valid {
			return apperrors.Unprocessable("PRODUCT_MEDIA_MISMATCH", "Choose a file uploaded for this workspace and purpose.")
		}
		class := "DOCUMENT"
		if purpose == "IMAGE" {
			class = "IMAGE"
		}
		file, err := s.rt.MediaMetadata(ctx, id)
		if err != nil {
			return err
		}
		if file.ID != id || file.OwnerDomain != string(platform.DomainArtisan) || file.OwnerID != owner || file.OwnerType != ownerType || file.Class != class || file.Status != "READY" || file.Classification != "DOMAIN_RESTRICTED" {
			return apperrors.Unprocessable("PRODUCT_MEDIA_MISMATCH", "Choose scanned product files belonging to this workspace.")
		}
	}
	return nil
}

type productInput struct {
	productDraft
	ExpectedVersion int64 `json:"expected_version"`
}

func (s *svc) saveProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	create := r.Method == http.MethodPost
	id := ids.New()
	if !create {
		var err error
		id, err = pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	var node catalogue.Node
	pre := func(ctx context.Context) error {
		var err error
		node, err = in.validate()
		if err != nil {
			return err
		}
		return s.validateProductMedia(ctx, in.productDraft)
	}
	s.rt.CommandWithPre(w, r, "vendor.product.save", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return s.persistProduct(ctx, tx, id, node, in, create)
	})
}
func (s *svc) persistProduct(ctx context.Context, tx pgx.Tx, id ids.ID, node catalogue.Node, in productInput, create bool) (domainkit.Change, error) {
	actor := domainkit.ActorID(ctx)
	parts := strings.Split(node.Key, "/")
	if len(parts) != 5 {
		return domainkit.Change{}, apperrors.InvalidRequest("Choose a canonical Vendor product type.")
	}
	category := strings.Join(parts[:3], "/")
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provider_onboarding_flows f
			JOIN provider_role_applications a ON a.flow_id=f.id WHERE f.account_id=$1 AND f.workspace_id=$2
			AND a.role='VENDOR' AND a.state='EVIDENCE_REQUIRED' AND a.details->'categories' ? $3)`, actor, in.Workspace, category).Scan(&allowed)
	if err != nil {
		return domainkit.Change{}, err
	}
	if !allowed {
		return domainkit.Change{}, apperrors.PermissionDenied("Submit a Vendor application for this workspace and category first.")
	}
	status := http.StatusOK
	if create {
		if in.ExpectedVersion != 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("A new product has no prior version.")
		}
		status = http.StatusCreated
		_, err = tx.Exec(ctx, `INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version) VALUES($1,$2,$3,'DRAFT',1)`, id, in.Workspace, in.Type)
	} else {
		var previousUnit string
		err := tx.QueryRow(ctx, `SELECT v.payload->'attributes'->>'unit_of_sale'
				FROM vendor_products p JOIN vendor_product_versions v ON p.id=v.product_id AND p.version=v.version
				WHERE p.id=$1 AND p.workspace_id=$2 FOR UPDATE OF p`, id, in.Workspace).Scan(&previousUnit)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("PRODUCT_NOT_FOUND", "Product not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var unit string
		if err := json.Unmarshal(in.Attributes["unit_of_sale"], &unit); err != nil || unit != previousUnit {
			return domainkit.Change{}, apperrors.Conflict("SKU_UNIT_CHANGED", "Use a separate product for a different unit of sale.")
		}
		tag, updateErr := tx.Exec(ctx, `UPDATE vendor_products SET version=version+1,updated_at=now(),state='DRAFT'
				WHERE id=$1 AND workspace_id=$2 AND category_type_id=$3 AND version=$4 AND state IN ('DRAFT','PAUSED','REJECTED')`, id, in.Workspace, in.Type, in.ExpectedVersion)
		if updateErr != nil {
			return domainkit.Change{}, updateErr
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("PRODUCT_CHANGED", "Reload the draft before editing.")
		}
	}
	if err != nil {
		return domainkit.Change{}, err
	}
	// Retain previously issued SKU bindings so edits cannot reassign a historical SKU.
	for i := range in.Variants {
		v := &in.Variants[i]
		var variantID ids.ID
		values := v.Characteristics
		if values == nil {
			values = map[string]json.RawMessage{}
		}
		err := tx.QueryRow(ctx, `INSERT INTO vendor_product_skus AS existing(workspace_id,product_id,sku,variant_id,characteristics)
				VALUES($1,$2,$3,$4,$5) ON CONFLICT (workspace_id,sku) DO UPDATE SET sku=excluded.sku
				WHERE existing.product_id=excluded.product_id AND existing.characteristics=excluded.characteristics RETURNING variant_id`, in.Workspace, id, v.SKU, ids.New(), values).Scan(&variantID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && v.ID != nil && *v.ID != variantID {
			return domainkit.Change{}, apperrors.Conflict("SKU_CONFLICT", "The SKU is already assigned to another variant.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		v.ID = &variantID
	}
	view := productView{ID: id, Version: in.ExpectedVersion + 1, State: "DRAFT", productDraft: in.productDraft}
	_, err = tx.Exec(ctx, `INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
			VALUES($1,$2,$3,$4,$5,$6)`, id, view.Version, in.SchemaVersion, node.Attributes, in.productDraft, actor)
	if err == nil {
		err = s.productChanged(ctx, tx, view)
	}
	return domainkit.Change{Status: status, Body: view, Audit: &audit.Event{Action: "vendor.product.saved", TargetType: "product", TargetID: id, Changes: map[string]any{"version": view.Version}}}, err
}

const productQuery = `SELECT p.id,p.version,p.state,p.recall_state,v.payload FROM vendor_products p
	JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
	JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id WHERE m.account_id=$1 AND m.membership='OWNER'`

func scanProduct(row pgx.Row) (productView, error) {
	var p productView
	err := row.Scan(&p.ID, &p.Version, &p.State, &p.Recall, &p.productDraft)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PRODUCT_NOT_FOUND", "Product not found.")
	}
	return p, err
}

func (s *svc) getProduct(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	product, err := scanProduct(s.rt.Pool.QueryRow(ctx, productQuery+" AND p.id=$2", domainkit.ActorID(ctx), id))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, product)
}

func (s *svc) listProducts(w http.ResponseWriter, r *http.Request) {
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	ctx := r.Context()
	rows, err := s.rt.Pool.Query(ctx, productQuery+" AND p.workspace_id=$2 ORDER BY p.updated_at DESC,p.id LIMIT 100", domainkit.ActorID(ctx), workspace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (productView, error) { return scanProduct(row) })
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}
