package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestWorkerProofRevokesOnlyMatchingShift(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	booking := seedRentalOperator(t, k, ids.New(), time.Now().UTC().Add(time.Hour), map[string]map[string]any{})
	var member, worker, shift, proof ids.ID
	if err = k.RT.Pool.QueryRow(ctx, `SELECT m.id,m.account_id,h.id,q.trade_case FROM artisan_crew_assignments a
 JOIN artisan_worker_shifts h ON h.id=a.shift_id JOIN artisan_worker_checks q ON q.id=h.qualification_id
 JOIN provider_staff m ON m.id=q.membership_id WHERE a.booking_id=$1`, booking).Scan(&member, &worker, &shift, &proof); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	grant := ids.New()
	exec(`INSERT INTO artisan_field_grants(id,booking_id,slot_id,actor_id,assignment_id,version,device_id,expires_at)
 SELECT $1,booking_id,slot_id,$2,id,1,$3,now()+interval '1 hour' FROM artisan_crew_assignments WHERE booking_id=$4`, grant, worker, ids.New(), booking)
	other, photo := ids.New(), ids.New()
	exec(`WITH q AS (INSERT INTO artisan_worker_checks(id,membership_id,category_key,worker_name,identity_media,trade_media,identity_case,trade_case)
 VALUES($1,$2,'artisan/other','Equipment Operator',$3,$4,$5,$6) RETURNING id)
 INSERT INTO artisan_worker_shifts(id,qualification_id,region,starts_at,ends_at,eligible_until)
 SELECT $7,id,'NG-LA',now()+interval '2 days',now()+interval '3 days',now()+interval '4 days' FROM q`,
		ids.New(), member, ids.New(), photo, ids.New(), ids.New(), other)
	check := func(withdrawn, second bool) {
		t.Helper()
		var disabled, revoked, also, retained bool
		err := k.RT.Pool.QueryRow(ctx, `SELECT sh.withdrawn_at IS NOT NULL,g.revoked_at IS NOT NULL,x.withdrawn_at IS NOT NULL,
  a.released_at IS NULL AND b.state='CONFIRMED' FROM artisan_worker_shifts sh CROSS JOIN artisan_worker_shifts x
  JOIN artisan_field_grants g ON g.id=$3 JOIN artisan_crew_assignments a ON a.id=g.assignment_id
  JOIN artisan_service_bookings b ON b.id=a.booking_id WHERE sh.id=$1 AND x.id=$2`, shift, other, grant).Scan(&disabled, &revoked, &also, &retained)
		if err != nil || disabled != withdrawn || revoked != withdrawn || also != second || !retained {
			t.Fatalf("withdrawn %v revoked %v other %v retained %v: %v", disabled, revoked, also, retained, err)
		}
	}
	apply := func(sub, ref ids.ID, kind, status string) {
		t.Helper()
		source, topic, consumer, handler := platform.VerificationService, "verification", usecases.VerificationConsumer, usecases.VerificationHandler()
		body := map[string]any{"requested_by_service": platform.ArtisanService, "verification_id": ref, "status": status, "verification_type": kind,
			"subject": map[string]any{"subject_type": "USER", "subject_domain": "artisan", "subject_id": sub}}
		if kind == "media" {
			source, topic, consumer, handler = platform.MediaDocumentService, "media", usecases.MediaConsumer, usecases.MediaHandler()
			body = map[string]any{"media_id": ref, "status": status, "owner": map[string]any{"owner_domain": "artisan", "owner_type": "USER", "owner_id": sub}}
		}
		event, e := events.New(ctx, source, topic+"."+strings.ToLower(status)+".v1", topic, ref, body)
		if e != nil {
			t.Fatal(e)
		}
		for range 2 {
			if e = k.RT.ApplyOnce(ctx, consumer, event, handler); e != nil {
				t.Fatal(e)
			}
		}
	}
	apply(ids.New(), proof, "PROFESSIONAL_CREDENTIAL", "EXPIRED")
	apply(worker, proof, "IDENTITY", "REJECTED")
	apply(ids.New(), photo, "media", "DELETED")
	check(false, false)
	apply(worker, proof, "PROFESSIONAL_CREDENTIAL", "EXPIRED")
	apply(worker, proof, "PROFESSIONAL_CREDENTIAL", "VERIFIED")
	check(true, false)
	apply(worker, photo, "media", "DELETED")
	apply(worker, photo, "media", "READY")
	check(true, true)
}
