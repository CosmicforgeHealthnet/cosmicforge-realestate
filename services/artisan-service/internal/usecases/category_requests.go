package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"unicode"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func validLabels(labels []string) bool {
	if len(labels) > 30 {
		return false
	}
	seen := map[string]bool{}
	for _, label := range labels {
		key := strings.ToLower(label)
		if len(label) < 2 || len(label) > 100 || strings.TrimSpace(label) != label || strings.IndexFunc(label, unicode.IsControl) >= 0 || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func (s *svc) suggestCategory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Parent ids.ID `json:"parent_id"`
		Label  string `json:"label"`
		Reason string `json:"reason"`
	}
	s.rt.Command(w, r, "taxonomy.suggest", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Parent.Version() != 5 || !validLabels([]string{in.Label}) || !jobText(in.Reason) || len(in.Reason) > 1000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a parent, proposed category name and explanation.")
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO provider_category_requests(id,parent_id,account_id,label,reason)
 SELECT $1,n.id,a.id,$4,$5 FROM provider_taxonomy_nodes n JOIN domain_accounts a ON a.id=$3 AND a.email_verified_at IS NOT NULL AND a.status='ACTIVE'
 WHERE n.id=$2 AND n.level IN ('CATEGORY','SUBCATEGORY') AND NOT EXISTS(SELECT FROM provider_taxonomy_nodes c WHERE c.parent_id=n.id AND lower(c.label)=lower($4)) ON CONFLICT DO NOTHING`, id, in.Parent, domainkit.ActorID(ctx), in.Label, in.Reason)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("CATEGORY_REQUEST_INVALID", "Check the parent category, existing types and open requests.")
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "state": "OPEN"}, Audit: &audit.Event{Action: "category.suggested", TargetType: "category_request", TargetID: id}}, nil
	})
}

func (s *svc) categoryQueue(admin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var before *ids.ID
		if cursor := r.URL.Query().Get("before"); cursor != "" {
			v, e := ids.ParseV7(cursor)
			if e != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Use a request ID as the cursor."))
				return
			}
			before = &v
		}
		rows, e := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('id',q.id,'label',q.label,'parent_id',q.parent_id,'role',n.role,'reason',q.reason,'created_at',q.created_at,
 'state',CASE WHEN p.id IS NULL THEN 'OPEN' WHEN p.effective_at>now() THEN 'SCHEDULED' ELSE 'MAPPED' END,'type_id',p.type_id,'revision',p.revision)
 FROM provider_category_requests q JOIN provider_taxonomy_nodes n ON n.id=q.parent_id LEFT JOIN provider_publication_policies p ON q.resolution_id=p.id
 WHERE (CASE WHEN $1 THEN q.resolution_id IS NULL ELSE q.account_id=$2 END) AND ($3::uuid IS NULL OR q.id<$3) ORDER BY q.id DESC LIMIT 50`, admin, domainkit.ActorID(r.Context()), before)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, map[string]any{"items": list})
	}
}

func (s *svc) catalogueLabels(key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := r.URL.Query().Get("role")
		if role != "" && role != Role && role != vendorRole {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose Vendor or Artisan."))
			return
		}
		rows, e := s.rt.Pool.Query(r.Context(), `WITH live AS (
 SELECT DISTINCT ON(type_id) type_id,policy FROM provider_publication_policies WHERE effective_at<=now() ORDER BY type_id,revision DESC
 ) SELECT jsonb_build_object('role',n.role,'label',label.value,'type_ids',jsonb_agg(type_id ORDER BY type_id))
 FROM live JOIN provider_taxonomy_nodes n ON n.id=type_id CROSS JOIN LATERAL jsonb_array_elements_text(policy->$1::text) label
 WHERE policy->>'retired'='false' AND ($2='' OR n.role=$2) GROUP BY n.role,label.value ORDER BY n.role,label.value`, key, role)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, 200, map[string]any{"items": list})
	}
}

func (s *svc) activatePolicies(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT policy_id FROM provider_policy_activations WHERE delivered_at IS NULL AND due_at<=now() ORDER BY due_at,policy_id LIMIT 100 FOR UPDATE SKIP LOCKED),
 done AS (UPDATE provider_policy_activations SET delivered_at=clock_timestamp() WHERE policy_id IN(SELECT policy_id FROM due) RETURNING policy_id)
 SELECT p.id,p.type_id,p.revision,(p.policy->>'retired')::boolean FROM provider_publication_policies p JOIN done ON done.policy_id=p.id ORDER BY p.type_id,p.revision`)
		if e != nil {
			return e
		}
		type activation struct {
			ID, Type ids.ID
			Revision int64
			Retired  bool
		}
		items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[activation])
		if e != nil {
			return e
		}
		for _, item := range items {
			if e = s.emit(ctx, tx, "artisan.taxonomy.effective.v1", "publication_policy", item.ID, map[string]any{"id": item.ID, "type_id": item.Type, "revision": item.Revision, "retired": item.Retired}); e != nil {
				return e
			}
		}
		return s.reconcileListingPolicies(ctx, tx)
	})
}
