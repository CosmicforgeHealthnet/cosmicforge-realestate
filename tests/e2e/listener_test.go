package e2e

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A successful /ready from a process that happened to bind the reserved
// address is insufficient. Verify the advertised service before sending an OTP.
func checkOwnerListener(base string) error {
	return checkListener(base, platform.IndividualOwnerService)
}

func checkListener(base string, expected platform.Service) error {
	client := http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(base + "/ready")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var ready struct{ Service, Status string }
	if err = json.NewDecoder(resp.Body).Decode(&ready); err != nil {
		return err
	}
	if resp.StatusCode != 200 || ready.Service != string(expected) || ready.Status != "ready" {
		return fmt.Errorf("expected ready %s API at %s, got service %q and status %q (HTTP %d)", expected, base, ready.Service, ready.Status, resp.StatusCode)
	}
	return nil
}

// Reproduce the failure shape of job 145020689669 without relying on the
// OS to choose the same ephemeral port twice.
func TestOwnerListenerCollision(t *testing.T) {
	occupied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			health.New(string(platform.MediaDocumentService), "test", time.Second).Ready(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	defer occupied.Close()
	if other, e := net.Listen("tcp", occupied.Listener.Addr().String()); e == nil {
		other.Close()
		t.Fatal("expected bind failure")
	}
	waitReady(t, occupied.URL)
	if checkOwnerListener(occupied.URL) == nil {
		t.Fatal("another API was mistaken for Owner")
	}
	resp, e := http.Post(occupied.URL+"/auth/register", "application/json", nil)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("wrong listener returned %d", resp.StatusCode)
	}
	good := httptest.NewServer(http.HandlerFunc(health.New(string(platform.IndividualOwnerService), "test", time.Second).Ready))
	defer good.Close()
	if e = checkOwnerListener(good.URL); e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for range 96 {
		addr := freeAddr(t)
		if addr == occupied.Listener.Addr().String() || seen[addr] {
			t.Fatalf("port reused %s", addr)
		}
		seen[addr] = true
	}
}
