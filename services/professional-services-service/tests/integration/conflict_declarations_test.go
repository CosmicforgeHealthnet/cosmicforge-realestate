package integration

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func checkProfessionalConflict(t *testing.T, k *domaintest.Kit, request, inspector ids.ID) {
	t.Helper()
	prev := k.Provider.Reply
	defer func() { k.Provider.Reply = prev }()
	path := "/project-supply/" + request.String() + "/declarations"
	input := domainkit.ConflictDeclaration{Kind: "PROJECT_REQUEST", Resource: request, Version: 1, Relationship: "FAMILY"}
	var count atomic.Int32
	k.Provider.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.ProfessionalServicesService || c.Actor != inspector || c.Path != "/internal/v1/vendor-artisan"+path || c.Method != "POST" || c.Key == "" || c.Body["relationship"] != "FAMILY" || c.Body["resource_id"] != request.String() {
			t.Error("wrong disclosure delegation", c)
		}
		v := domainkit.ConflictReceipt{ConflictDeclaration: input, ID: ids.New(), Party: "INSPECTOR", Blocked: true, Recorded: time.Now().UTC()}
		if count.Add(1) == 1 {
			v.Resource = ids.New()
		}
		return 201, v
	}
	if r := k.Actor(inspector, "POST", path, ids.New().String(), input); r.Status != 409 {
		t.Fatal("crossed declaration accepted", r.Status)
	}
	key := ids.New().String()
	for range 2 {
		if r := k.Actor(inspector, "POST", path, key, input); r.Status != 201 || r.Data()["party"] != "INSPECTOR" || r.Data()["blocks_award"] != true {
			t.Fatal("disclosure receipt", string(r.Raw))
		}
	}
	if count.Load() != 2 {
		t.Fatal("duplicate external declaration")
	}
}
