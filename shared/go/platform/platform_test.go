package platform

import "testing"

func TestTwelveComponentsSevenDomains(t *testing.T) {
	if len(Services()) != 12 {
		t.Fatalf("expected 12 deployable components, got %d", len(Services()))
	}
	if len(Domains()) != 7 {
		t.Fatalf("expected 7 user domains, got %d", len(Domains()))
	}
	for _, d := range Domains() {
		s, ok := ServiceForDomain(d)
		if !ok || !KnownService(string(s)) {
			t.Fatalf("domain %s has no service", d)
		}
		back, ok := DomainForService(s)
		if !ok || back != d {
			t.Fatalf("round trip failed for %s", d)
		}
	}
	for _, shared := range []Service{VerificationService, PaymentService, NotificationService, MediaDocumentService, APIGateway} {
		if _, ok := DomainForService(shared); ok {
			t.Fatalf("%s must not be a user-domain authority", shared)
		}
	}
	if KnownService("identity-service") {
		t.Fatal("there is no central identity service")
	}
	if ai := string(CentralAIService); !KnownAudience(ai) || KnownService(ai) || KnownAudience("identity-service") {
		t.Fatal("the central AI is only an audience")
	}
	if KnownDomain("identity") || !KnownDomain("artisan") {
		t.Fatal("domain lookup wrong")
	}
}

func TestProviderComponentIdentity(t *testing.T) {
	seen := map[string]bool{}
	for _, service := range Services() {
		name, ok := service.ComponentName()
		if !ok || name == "" || seen[name] {
			t.Fatalf("missing or repeated image for %s", service)
		}
		seen[name] = true
		if service != ArtisanService && name != string(service) {
			t.Fatalf("unexpected component %s for %s", name, service)
		}
	}
	s, ok := ServiceForDomain(DomainArtisan)
	if !ok || s != "artisan-service" || !seen["vendor-artisan-service"] || seen["artisan-service"] || len(seen) != 12 {
		t.Fatal("expected one Provider image and the existing Artisan issuer")
	}
	alias := Service("vendor-artisan-service")
	if KnownService(string(alias)) || KnownDomain("vendor-artisan") {
		t.Fatal("a component name must not authorize tokens")
	}
	if _, ok := DomainForService(alias); ok {
		t.Fatal("unexpected second account authority")
	}
	if name, ok := alias.ComponentName(); ok || name != "" {
		t.Fatal("unknown caller resolved to a deployable")
	}
}
