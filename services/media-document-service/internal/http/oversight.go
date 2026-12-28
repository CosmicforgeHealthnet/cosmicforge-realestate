package http

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"

// The lists this service offers to platform administration. Each names its
// exact columns: evidence, tokens, secrets and free text stay here.
var views = []oversight.View{
	{Name: "documents", Title: "Files and documents", From: "media_objects m LEFT JOIN documents d USING(media_id)", Key: "m.media_id",
		Columns: []string{"m.media_id AS id", "m.owner_domain", "m.owner_type", "m.owner_id", "m.media_class", "d.document_type", "m.filename", "m.mime_type", "m.size_bytes", "m.access_classification", "m.scan_status", "m.status", "m.rejection_reason", "m.retention_until", "m.created_by_service", "m.created_at"},
		Filters: map[string]string{"status": "m.status", "scan_status": "m.scan_status", "owner_domain": "m.owner_domain", "owner_id": "m.owner_id", "media_class": "m.media_class", "document_type": "d.document_type"},
		State:   "m.status", Time: "m.created_at", Personal: true},
	{Name: "document-access", Title: "Who may open a file", From: "access_policies", Key: "policy_id",
		Columns: []string{"policy_id AS id", "media_id", "grantee_type", "grantee_service", "grantee_domain", "grantee_actor_id", "permission", "granted_by_service", "created_at", "revoked_at", "case_id", "expires_at"},
		Filters: map[string]string{"media_id": "media_id", "grantee_actor_id": "grantee_actor_id", "grantee_service": "grantee_service"},
		State:   "permission", Time: "created_at"},
	{Name: "document-downloads", Title: "Downloads that were allowed", From: "download_grants", Key: "grant_id",
		Columns: []string{"grant_id AS id", "media_id", "grantee_service", "grantee_domain", "grantee_actor_id", "purpose", "created_at"},
		Filters: map[string]string{"media_id": "media_id", "grantee_actor_id": "grantee_actor_id"},
		State:   "purpose", Time: "created_at"},
	{Name: "deletion-requests", Title: "Requests to delete a file", From: "deletion_requests", Key: "request_id",
		Columns: []string{"request_id AS id", "media_id", "status", "reason", "requested_by_service", "requested_by_actor_id", "created_at", "completed_at"},
		Filters: map[string]string{"status": "status", "media_id": "media_id"},
		State:   "status", Time: "created_at"},
	oversight.Trail(),
	oversight.Deliveries(),
}
