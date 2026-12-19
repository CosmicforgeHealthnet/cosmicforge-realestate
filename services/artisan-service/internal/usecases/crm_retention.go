package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

// Caller owns the contact row lock. Retain the audit, consent decisions and
// independent source records, including original POS receipts.
func (s *svc) scrubContact(ctx context.Context, tx pgx.Tx, c crmRecord) (domainkit.Change, error) {
	tag, err := tx.Exec(ctx, `UPDATE provider_crm_contacts SET version=$2,state='ERASED',label=NULL,organization=NULL,group_name=NULL,
 email=NULL,phone=NULL,channel='NONE' WHERE id=$1 AND NOT EXISTS(SELECT FROM provider_crm_holds WHERE contact_id=$1)`, c.ID, c.Version)
	if err != nil {
		return domainkit.Change{}, err
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, apperrors.Conflict("PRESERVATION_REQUIRED", "A preservation hold prevents erasure.")
	}
	for _, statement := range []string{"DELETE FROM provider_crm_notes WHERE contact_id=$1", "DELETE FROM vendor_crm_receipts WHERE contact_id=$1", "DELETE FROM provider_crm_exports WHERE contact_id=$1"} {
		if _, err = tx.Exec(ctx, statement, c.ID); err != nil {
			return domainkit.Change{}, err
		}
	}
	if c.State == "ACTIVE" {
		if err = s.emit(ctx, tx, "artisan.consent.revoked.v1", "provider_contact", c.ID, map[string]any{"id": c.ID, "version": c.Version}); err != nil {
			return domainkit.Change{}, err
		}
	}
	c.State = "ERASED"
	return s.crmChanged(ctx, tx, c, "erased", 200)
}

func (s *svc) expireContacts(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT id,workspace_id,state,version+1 FROM provider_crm_contacts c WHERE c.state<>'ERASED' AND c.retain_until<=now()
 AND NOT EXISTS(SELECT FROM provider_crm_holds WHERE contact_id=c.id) ORDER BY retain_until,id LIMIT 100 FOR UPDATE SKIP LOCKED`)
		if e != nil {
			return e
		}
		contacts, e := pgx.CollectRows(rows, pgx.RowToStructByPos[crmRecord])
		if e != nil {
			return e
		}
		for _, c := range contacts {
			change, e := s.scrubContact(ctx, tx, c)
			if e != nil {
				return e
			}
			if e = s.rt.Commit(ctx, tx, change); e != nil {
				return e
			}
		}
		if e = s.expireOrderPreferences(ctx, tx); e != nil {
			return e
		}
		if e = s.expireSuppliers(ctx, tx); e != nil {
			return e
		}
		_, e = tx.Exec(ctx, "DELETE FROM provider_crm_exports WHERE id IN (SELECT id FROM provider_crm_exports WHERE valid_until<=now() ORDER BY valid_until LIMIT 500 FOR UPDATE SKIP LOCKED)")
		return e
	})
}
