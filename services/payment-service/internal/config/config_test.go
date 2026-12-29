package config

import (
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"os"
	"strings"
	"testing"
)

func TestLiveOperationsCannotBeEnabled(t *testing.T) {
	for _, key := range []string{"PAYMENT_LIVE_CUSTODY_ENABLED", "PAYMENT_LIVE_TRANSFERS_ENABLED", "PAYMENT_LIVE_COLLECTIONS_ENABLED", "PAYMENT_LIVE_REFUNDS_ENABLED", "PAYMENT_RECURRING_EXECUTION_ENABLED", "PAYMENT_CUSTOMER_CASHOUT_ENABLED", "PAYMENT_LIVE_INTERNAL_TRANSFERS_ENABLED"} {
		if _, e := Load(sharedcfg.FromMap(map[string]string{key: "true"}), false); e == nil {
			t.Fatal(key)
		}
	}
}
func TestNoHardcodedCredentialFallback(t *testing.T) {
	if _, e := Load(sharedcfg.FromMap(map[string]string{"APP_ENV": "production", "DATABASE_URL": "postgres://fixture"}), false); e == nil {
		t.Fatal("missing service keys accepted")
	}
}

func TestCosmicForgePaySettings(t *testing.T) {
	load := func(url, provider string) error {
		m := map[string]string{"APP_ENV": "development", "DATABASE_URL": "postgres://fixture", "PAY_TOKEN": "t", "PAYMENT_PROVIDER_CONFIG": provider}
		if url != "" {
			m["COSMICFORGE_PAY_BASE_URL"] = url
		}
		_, e := Load(sharedcfg.FromMap(m), false)
		return e
	}
	refused := "provider mode/credentials/approval unsupported"
	entry := `[{"provider":"cosmicforge-pay","mode":"test","credentials_ref":"PAY_TOKEN"}]`
	// A callback secret that is named but not set stops the start.
	if e := load("https://pay.example", `[{"provider":"cosmicforge-pay","mode":"test","credentials_ref":"PAY_TOKEN","webhook_ref":"PAY_WEBHOOK"}]`); e == nil || !strings.Contains(e.Error(), "PAY_WEBHOOK") {
		t.Fatal(e)
	}
	if e := load("https://pay.example", entry); e != nil && e.Error() == refused {
		t.Fatal(e)
	}
	for url, provider := range map[string]string{
		"":                      entry,
		"https://pay.example":   `[{"provider":"cosmicforge-pay","mode":"live","credentials_ref":"PAY_TOKEN"}]`,
		"https://pay.example/":  `[{"provider":"cosmicforge-pay","mode":"test","credentials_ref":"PAY_TOKEN","webhook_previous_refs":["OLD_KEY"]}]`,
		"https://pay.example/a": `[{"provider":"other-pay","mode":"test","credentials_ref":"PAY_TOKEN"}]`,
	} {
		if e := load(url, provider); e == nil || e.Error() != refused {
			t.Fatalf("%s %s: %v", url, provider, e)
		}
	}
}

// The example that operators copy is one the service accepts, and it needs no
// Paystack setting.
func TestExampleProviderSettings(t *testing.T) {
	b, e := os.ReadFile("../../../../infrastructure/docker/service-env/payment-service.env.example")
	if e != nil {
		t.Fatal(e)
	}
	_, example, _ := strings.Cut(string(b), "# PAYMENT_PROVIDER_CONFIG=[{")
	example, _, _ = strings.Cut(example, "\n")
	c, e := Load(sharedcfg.FromMap(map[string]string{"APP_ENV": "staging", "DATABASE_URL": "postgres://fixture", "COSMICFORGE_PAY_BASE_URL": "https://pay.example", "COSMICFORGE_PAY_TOKEN": "t", "COSMICFORGE_PAY_WEBHOOK_SECRET": "w", "PAYMENT_PROVIDER_CONFIG": "[{" + example}), false)
	if c != nil || e == nil || strings.Contains(e.Error(), "PROVIDER") || strings.Contains(e.Error(), "provider") || !strings.Contains(e.Error(), "SERVICE_AUTH") {
		t.Fatalf("only the service keys may be missing: %v", e)
	}
}
