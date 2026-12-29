package http

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"

// The lists this service offers to platform administration. Each names its
// exact columns: evidence, tokens, secrets and free text stay here.
var views = []oversight.View{
	{Name: "verifications", Title: "Verification cases", From: "verification_cases", Key: "verification_id",
		Columns: []string{"verification_id AS id", "verification_type", "subject_type", "subject_domain", "subject_id", "organization_id", "status", "processing_substatus", "provider", "requested_by_service", "reason_code", "submitted_at", "decided_at", "expires_at", "created_at", "updated_at"},
		Filters: map[string]string{"status": "status", "verification_type": "verification_type", "subject_domain": "subject_domain", "subject_id": "subject_id", "organization_id": "organization_id", "requested_by_service": "requested_by_service"},
		State:   "status", Time: "created_at", Personal: true},
	{Name: "verification-decisions", Title: "Verification decisions", From: "verification_decisions", Key: "decision_id",
		Columns: []string{"decision_id AS id", "verification_id", "decision", "decision_source", "decision_basis", "consulted_source", "consulted_on", "reason_code", "provider", "decided_by_service", "decided_by_actor_id", "expires_at", "created_at"},
		Filters: map[string]string{"verification_id": "verification_id", "decision": "decision", "decision_source": "decision_source", "decision_basis": "decision_basis", "decided_by_actor_id": "decided_by_actor_id"},
		State:   "decision", Time: "created_at"},
	{Name: "verification-evidence", Title: "Evidence held for verification", From: "verification_evidence_refs", Key: "evidence_id",
		Columns: []string{"evidence_id AS id", "verification_id", "media_id", "evidence_type", "attached_by_service", "created_at"},
		Filters: map[string]string{"verification_id": "verification_id", "evidence_type": "evidence_type"},
		State:   "evidence_type", Time: "created_at"},
	{Name: "verification-attempts", Title: "Calls to verification providers", From: "verification_attempts", Key: "attempt_id",
		Columns: []string{"attempt_id AS id", "verification_id", "provider", "state", "tries", "last_error_code", "created_at", "completed_at"},
		Filters: map[string]string{"state": "state", "provider": "provider", "verification_id": "verification_id"},
		State:   "state", Time: "created_at"},
	oversight.Trail(),
	oversight.Deliveries(),
}
