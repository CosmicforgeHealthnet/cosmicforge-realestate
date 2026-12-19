package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type importIssue struct {
	Row     int    `json:"row"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (s *svc) previewImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID         `json:"workspace_id"`
		Rows      []productDraft `json:"rows"`
	}
	issues := []importIssue{}
	nodes := map[int]catalogue.Node{}
	issue := func(i int, err error) error {
		var failure *apperrors.Error
		if !errors.As(err, &failure) || failure.Status >= 500 {
			return err
		}
		issues = append(issues, importIssue{i + 1, failure.Code, failure.Message})
		return nil
	}
	pre := func(ctx context.Context) error {
		if len(in.Rows) < 1 || len(in.Rows) > 100 {
			return apperrors.InvalidRequest("Choose between 1 and 100 products.")
		}
		if _, err := s.ownedWorkspaceLegalType(ctx, in.Workspace); err != nil {
			return err
		}
		for i := range in.Rows {
			row := &in.Rows[i]
			if row.Workspace != ids.Nil && row.Workspace != in.Workspace {
				return apperrors.InvalidRequest("Every product must belong to this workspace.")
			}
			row.Workspace = in.Workspace
			node, err := row.validate()
			if err == nil {
				err = s.validateProductMedia(ctx, *row)
			}
			if err != nil {
				if err := issue(i, err); err != nil {
					return err
				}
				continue
			}
			nodes[i] = node
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "vendor.import.preview", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		// Simulate the same inserts, including SKU conflicts between rows. Always
		// roll back the savepoint before persisting the preview.
		simulation, err := tx.Begin(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		for i, row := range in.Rows {
			node, ok := nodes[i]
			if !ok {
				continue
			}
			nested, err := simulation.Begin(ctx)
			if err != nil {
				return domainkit.Change{}, err
			}
			row.Variants = append([]productVariant(nil), row.Variants...)
			_, err = s.persistProduct(ctx, nested, ids.New(), node, productInput{productDraft: row}, true)
			if err != nil {
				if rollbackErr := nested.Rollback(ctx); rollbackErr != nil {
					return domainkit.Change{}, rollbackErr
				}
				if err = issue(i, err); err != nil {
					return domainkit.Change{}, err
				}
			} else if err = nested.Commit(ctx); err != nil {
				return domainkit.Change{}, err
			}
		}
		if err = simulation.Rollback(ctx); err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		var expiry time.Time
		err = tx.QueryRow(ctx, `INSERT INTO vendor_product_imports(id,workspace_id,created_by,payload,issues) VALUES($1,$2,$3,$4,$5) RETURNING expires_at`, id, in.Workspace, domainkit.ActorID(ctx), in.Rows, issues).Scan(&expiry)
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "row_count": len(in.Rows), "issues": issues, "expires_at": expiry}}, err
	})
}

func (s *svc) commitImport(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var rows []productDraft
	var nodes []catalogue.Node
	pre := func(ctx context.Context) error {
		var valid, done bool
		err := s.rt.Pool.QueryRow(ctx, `SELECT payload,expires_at>now() AND issues='[]'::jsonb,committed_at IS NOT NULL FROM vendor_product_imports WHERE id=$1 AND created_by=$2`, id, domainkit.ActorID(ctx)).Scan(&rows, &valid, &done)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.NotFound("IMPORT_NOT_FOUND", "Product import not found.")
		}
		if err != nil || done {
			return err
		}
		if !valid {
			return apperrors.Conflict("PREVIEW_REQUIRED", "Correct the rows and run a new preview.")
		}
		for i := range rows {
			node, err := rows[i].validate()
			if err != nil {
				return err
			}
			if err = s.validateProductMedia(ctx, rows[i]); err != nil {
				return err
			}
			nodes = append(nodes, node)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "vendor.import.commit", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var products []ids.ID
		var current bool
		err := tx.QueryRow(ctx, `SELECT product_ids,expires_at>now() FROM vendor_product_imports WHERE id=$1 AND created_by=$2 FOR UPDATE`, id, domainkit.ActorID(ctx)).Scan(&products, &current)
		if err != nil {
			return domainkit.Change{}, err
		}
		if len(products) > 0 {
			return domainkit.Change{Body: map[string]any{"id": id, "product_ids": products}}, nil
		}
		if !current {
			return domainkit.Change{}, apperrors.Conflict("PREVIEW_REQUIRED", "Run a new preview.")
		}
		for i, row := range rows {
			productID := ids.New()
			if _, err := s.persistProduct(ctx, tx, productID, nodes[i], productInput{productDraft: row}, true); err != nil {
				return domainkit.Change{}, err
			}
			products = append(products, productID)
		}
		_, err = tx.Exec(ctx, `UPDATE vendor_product_imports SET committed_at=now(),product_ids=$2 WHERE id=$1`, id, products)
		return domainkit.Change{Body: map[string]any{"id": id, "product_ids": products}, Audit: &audit.Event{Action: "vendor.import.committed", TargetType: "product_import", TargetID: id, Changes: map[string]any{"product_ids": products}}}, err
	})
}
