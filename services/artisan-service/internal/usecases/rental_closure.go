package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A closed role can no longer trade. Keep the custody result without
// copying the serial, customer, address, condition notes or photographs.
func retainRentalCustody(ctx context.Context, tx pgx.Tx, request, workspace ids.ID) error {
	_, err := tx.Exec(ctx, `INSERT INTO vendor_rental_closure_receipts(request_id,rental_id,version,equipment_state,due_at,returned_at)
 SELECT $1,r.id,r.version,e.state,r.ends_at,r.returned_at
 FROM vendor_rentals r JOIN vendor_equipment e ON e.id=r.equipment_id
 WHERE e.workspace_id=$2 AND r.continuation_of IS NULL AND r.state='CLOSED' AND r.returned_at IS NOT NULL
 ORDER BY e.id,r.id FOR SHARE OF e,r`, request, workspace)
	return err
}

// Only the owner can read these records. An assisted-service grant, worker
// account or proposed successor does not carry access to custody history.
func (s *svc) rentalCustody(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	const source = `SELECT id,state,workspace_id FROM provider_privacy_requests WHERE id=$3 AND owner_id=$1
 AND action IN ('CLOSE','WITHDRAW') AND role IN ('','VENDOR') AND state<>'REJECTED'`
	s.privatePage(w, r, `WITH permitted AS (`+source+`),
 status AS (
 SELECT r.id,r.state,e.state AS equipment_state,r.ends_at AS due_at,r.returned_at,false AS archived
 FROM permitted p JOIN vendor_equipment e ON e.workspace_id=p.workspace_id
 JOIN vendor_rentals r ON r.equipment_id=e.id
 WHERE p.state<>'COMPLETED' AND r.continuation_of IS NULL
 AND (r.handed_at IS NOT NULL OR r.agreement ? 'dispatched_at')
 UNION ALL
 SELECT c.rental_id,r.state,c.equipment_state,c.due_at,c.returned_at,true
 FROM permitted p JOIN vendor_rental_closure_receipts c ON c.request_id=p.id
 JOIN vendor_rentals r ON r.id=c.rental_id WHERE p.state='COMPLETED')
 SELECT id,jsonb_build_object('rental_id',id,'state',state,'equipment_state',equipment_state,'due_at',due_at,
 'return_outstanding',returned_at IS NULL,'returned_at',returned_at,'archived',archived)
 FROM status WHERE ($2::uuid IS NULL OR id<$2) ORDER BY id DESC LIMIT 51`, id)
}
