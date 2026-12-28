package authority

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (p OriginProof) valid() bool {
	return (p.Origin == Owner && p.WorkspaceID.IsZero() || p.Origin == Business) &&
		p.AccountID.ValidateV7() == nil && p.SessionID.ValidateV7() == nil && p.TokenID.ValidateV7() == nil
}

func optionalID(id ids.ID) any {
	if id.IsZero() {
		return nil
	}
	return id
}

func freshOrigin(ctx context.Context, tx pgx.Tx, proof OriginProof) (time.Time, time.Time, error) {
	var now time.Time
	var expiry *time.Time
	err := tx.QueryRow(ctx, `
  SELECT statement_timestamp(),property_operations.source_session_expiry($1,$2,$3,$4,true)`,
		proof.Origin, proof.AccountID, proof.SessionID, optionalID(proof.WorkspaceID)).Scan(&now, &expiry)
	if err != nil {
		return now, time.Time{}, err
	}
	if expiry == nil || !now.Before(*expiry) || !now.Before(proof.ExpiresAt) {
		return now, time.Time{}, ErrUnavailable
	}
	return now, *expiry, nil
}

func consumeProof(ctx context.Context, tx pgx.Tx, proof OriginProof, session ids.ID) error {
	tag, err := tx.Exec(ctx, `
  INSERT INTO property_operations.origin_exchange_receipts(origin,access_token_id,session_id)
  VALUES($1,$2,$3) ON CONFLICT(origin,access_token_id) DO NOTHING`, proof.Origin, proof.TokenID, session)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrUnavailable
	}
	return err
}

func aliasForUpdate(ctx context.Context, tx pgx.Tx, proof OriginProof) (string, *ids.ID, error) {
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.account_origins(origin,source_account_id,state)
  VALUES($1,$2,'UNLINKED') ON CONFLICT(origin,source_account_id) DO NOTHING`, proof.Origin, proof.AccountID)
	if err != nil {
		return "", nil, err
	}
	var state string
	var account *ids.ID
	err = tx.QueryRow(ctx, `SELECT state,account_id FROM property_operations.account_origins
  WHERE origin=$1 AND source_account_id=$2 FOR UPDATE`, proof.Origin, proof.AccountID).Scan(&state, &account)
	return state, account, err
}

func findOrEnroll(ctx context.Context, tx pgx.Tx, proof OriginProof, company *OriginProof, enroll bool) (ids.ID, error) {
	state, existing, err := aliasForUpdate(ctx, tx, proof)
	if err != nil {
		return ids.Nil, err
	}
	if state == "LINKED" {
		var active bool
		err = tx.QueryRow(ctx, `SELECT state='ACTIVE' FROM property_operations.accounts WHERE id=$1 FOR SHARE`, *existing).Scan(&active)
		if err == nil && !active {
			err = ErrUnavailable
		}
		return *existing, err
	}
	if state != "UNLINKED" || !enroll {
		return ids.Nil, ErrUnavailable
	}
	account := ids.New()
	decision := "SELF_ENROLLED"
	var attached *ids.ID
	if company != nil {
		if _, _, err = freshOrigin(ctx, tx, *company); err != nil {
			return ids.Nil, err
		}
		var state string
		if state, attached, err = aliasForUpdate(ctx, tx, *company); err != nil {
			return ids.Nil, err
		}
		if state == "QUARANTINED" {
			return ids.Nil, ErrUnavailable
		}
	}
	if attached == nil {
		if _, err = tx.Exec(ctx, "INSERT INTO property_operations.accounts(id,state) VALUES($1,'ACTIVE')", account); err != nil {
			return ids.Nil, err
		}
	} else {
		account, decision = *attached, "BOTH_IDENTITIES_VERIFIED"
		var active bool
		if err = tx.QueryRow(ctx, `SELECT state='ACTIVE' FROM property_operations.accounts WHERE id=$1 FOR SHARE`, account).Scan(&active); err != nil {
			return ids.Nil, err
		}
		if !active {
			return ids.Nil, ErrUnavailable
		}
	}
	if err = recordLink(ctx, tx, account, proof, decision); err != nil {
		return ids.Nil, err
	}
	if company != nil && attached == nil {
		err = recordLink(ctx, tx, account, *company, "BOTH_IDENTITIES_VERIFIED")
	}
	return account, err
}

func recordLink(ctx context.Context, tx pgx.Tx, account ids.ID, proof OriginProof, decision string) error {
	evidence := ids.New()
	if _, err := tx.Exec(ctx, `INSERT INTO property_operations.origin_link_decisions
  (id,account_id,origin,source_account_id,source_session_id,decision) VALUES($1,$2,$3,$4,$5,$6)`,
		evidence, account, proof.Origin, proof.AccountID, proof.SessionID, decision); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE property_operations.account_origins SET account_id=$3,evidence_ref=$4,state='LINKED'
  WHERE origin=$1 AND source_account_id=$2 AND state='UNLINKED'`, proof.Origin, proof.AccountID, account, evidence)
	if database.IsUniqueViolation(err, "po_one_link_per_origin") {
		return ErrUnavailable
	}
	return err
}

// Link records verified control of both origin identities. A source alias
// already assigned to another account, or quarantined for review, stays intact.
func (s *Store) Link(ctx context.Context, session Session, proof OriginProof) error {
	_, err := s.LinkReplacing(ctx, session, proof)
	return err
}

// LinkReplacing also returns the managed sessions that the new one replaced,
// which nothing uses any more.
func (s *Store) LinkReplacing(ctx context.Context, session Session, proof OriginProof) (replaced []ManagedSession, err error) {
	if !proof.valid() || session.AccountID.ValidateV7() != nil || session.SessionID.ValidateV7() != nil {
		return nil, ErrUnavailable
	}
	err = database.WithTx(ctx, s.pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, _, err := freshOrigin(ctx, tx, proof); err != nil {
			return err
		}
		state, account, err := aliasForUpdate(ctx, tx, proof)
		if err != nil {
			return err
		}
		if state == "QUARANTINED" || account != nil && *account != session.AccountID {
			return ErrUnavailable
		}
		var primary Origin
		err = tx.QueryRow(ctx, `
  SELECT s.source_origin FROM property_operations.sessions s
  WHERE s.id=$2 AND s.account_id=$1 AND s.source_origin<>$3
  AND property_operations.source_session_expiry(
      s.source_origin,s.source_account_id,s.source_session_id,s.source_workspace_id,true)>statement_timestamp()
  AND EXISTS (`+liveSession+`) FOR UPDATE OF s`, session.AccountID, session.SessionID, proof.Origin).Scan(&primary)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnavailable
		}
		if err != nil {
			return err
		}
		if err = consumeProof(ctx, tx, proof, session.SessionID); err != nil {
			return err
		}
		if state == "UNLINKED" {
			if err = recordLink(ctx, tx, session.AccountID, proof, "BOTH_IDENTITIES_VERIFIED"); err != nil {
				return err
			}
		}
		// The proven session replaces one the server had opened for this scope,
		// and lets the server replace those that were revoked since.
		rows, err := tx.Query(ctx, `DELETE FROM property_operations.origin_session_bindings
		 WHERE session_id=$1 AND origin=$2 AND managed AND (source_workspace_id IS NOT DISTINCT FROM $3::uuid
		  OR property_operations.source_session_expiry(origin,source_account_id,source_session_id,source_workspace_id,false) IS NULL)
		 RETURNING origin,source_account_id,source_session_id,source_workspace_id`,
			session.SessionID, proof.Origin, optionalID(proof.WorkspaceID))
		if err != nil {
			return err
		}
		if replaced, err = managedSessions(rows); err != nil {
			return err
		}
		if proof.Managed {
			_, err = tx.Exec(ctx, `INSERT INTO property_operations.origin_session_bindings
			 (session_id,origin,source_account_id,source_session_id,source_workspace_id,managed) VALUES($1,$2,$3,$4,$5,true)`,
				session.SessionID, proof.Origin, proof.AccountID, proof.SessionID, optionalID(proof.WorkspaceID))
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO property_operations.origin_session_bindings
		 (session_id,origin,source_account_id,source_session_id,source_workspace_id) VALUES($1,$2,$3,$4,$5)
		 ON CONFLICT(session_id,origin) WHERE NOT managed DO UPDATE SET source_account_id=EXCLUDED.source_account_id,
		 source_session_id=EXCLUDED.source_session_id,source_workspace_id=EXCLUDED.source_workspace_id`,
			session.SessionID, proof.Origin, proof.AccountID, proof.SessionID, optionalID(proof.WorkspaceID))
		return err
	})
	if err != nil {
		replaced = nil
	}
	return replaced, err
}
