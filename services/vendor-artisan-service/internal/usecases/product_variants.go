package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

// A draft can outlive a schema revision. Return the schema that actually
// validated this product even if the category has since changed.
func (s *svc) productSchema(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var version int64
	var schema int
	var attributes json.RawMessage
	var category string
	ctx := r.Context()
	err = s.rt.Pool.QueryRow(ctx, `SELECT p.version,p.category_type_id::text,v.schema_version,v.schema_snapshot
 FROM vendor_products p JOIN vendor_product_versions v ON p.id=v.product_id AND v.version=p.version
 JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id
 WHERE p.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`, id, domainkit.ActorID(ctx)).Scan(&version, &category, &schema, &attributes)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PRODUCT_NOT_FOUND", "Product not found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	axes, err := catalogue.VariantFields(vendorRole, "PRODUCT_TYPE", attributes)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"variant_fields": axes, "product_id": id, "product_version": version, "category_type_id": category, "schema_version": schema, "attributes": attributes})
}

func (s *svc) appendVariants(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Expected int64            `json:"expected_version"`
		Variants []productVariant `json:"variants"`
	}
	var update productInput
	var node catalogue.Node
	pre := func(ctx context.Context) error {
		if len(in.Variants) == 0 || len(in.Variants) > 100 {
			return apperrors.InvalidRequest("Choose at least one new SKU and at most 100.")
		}
		for _, v := range in.Variants {
			if v.ID != nil {
				return apperrors.InvalidRequest("New variant identifiers are assigned by the service.")
			}
		}
		current, err := scanProduct(s.rt.Pool.QueryRow(ctx, productQuery+" AND p.id=$2", domainkit.ActorID(ctx), id))
		if err != nil {
			return err
		}
		if current.Version != in.Expected {
			return apperrors.Conflict("PRODUCT_CHANGED", "Reload the draft before adding variants.")
		}
		update = productInput{productDraft: current.productDraft, ExpectedVersion: in.Expected}
		update.Variants = append(update.Variants, in.Variants...)
		node, err = update.validate()
		if err != nil {
			return err
		}
		return s.validateProductMedia(ctx, update.productDraft)
	}
	s.rt.CommandWithPre(w, r, "vendor.product.append_variants", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return s.persistProduct(ctx, tx, id, node, update, false)
	})
}
