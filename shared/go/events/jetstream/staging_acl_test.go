package jetstream

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestStagingBrokerPermissions(t *testing.T) {
	file := filepath.Join("..", "..", "..", "..", "infrastructure", "docker", "staging", "broker.conf")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	credentials := map[string]string{}
	for _, pair := range regexp.MustCompile(`user: "([^"]+)"\s+password: \$(NATS_[A-Z_]+)`).FindAllStringSubmatch(string(raw), -1) {
		val := "test-" + ids.New().String()
		t.Setenv(pair[2], val)
		credentials[pair[1]] = val
	}
	if len(credentials) != 12 {
		t.Fatal("expected 10 worker credentials plus both retained origins")
	}
	opts, err := server.ProcessConfigFile(file)
	if err != nil {
		t.Fatal(err)
	}
	opts.Host = "127.0.0.1"
	opts.Port = server.RANDOM_PORT
	opts.JetStream = true
	opts.StoreDir = t.TempDir()
	opts.NoSigs = true
	srv, err := server.NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Start()
	defer func() { srv.Shutdown(); srv.WaitForShutdown() }()
	if !srv.ReadyForConnections(10 * time.Second) {
		t.Fatal("broker not ready")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var provider *Conn
	for _, spec := range []struct{ name, area, subject, durable string }{
		{"artisan", "artisan", "artisan", ""},
		{"property-operations", "property_operations", "property_operations", ""},
		{"payment", "finance", "finance", "artisan-service-payment-collected"},
		{"admin", "admin", "admin.financial_policy", "artisan-service-financial-policy"},
		{"verification", "verification", "verification", "artisan-service-verification"},
		{"media-document", "media", "media", "artisan-service-media"},
		{"business-operations", "business_operations", "business", "artisan-service-business-work"},
		{"individual-owner", "owner", "maintenance.request", "artisan-service-owner-work"},
	} {
		user := spec.name + "-service"
		c, err := Connect(Config{URL: strings.Replace(srv.ClientURL(), "://", "://"+user+":"+credentials[user]+"@", 1), Name: user + "-worker"})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		stream := StreamName("realestate", spec.area)
		subject := "realestate." + spec.subject
		if err := c.Ready(ctx); err != nil {
			t.Fatal(user, err)
		}
		for i := 0; i < 2; i++ {
			if err := c.EnsureStream(ctx, StreamConfig{Name: stream, Subjects: []string{subject + ".>"}}); err != nil {
				t.Fatal(user, err)
			}
		}
		filters := []string{subject + ".test.v1", subject + ".other.v1"}
		if spec.name == "payment" {
			filters = []string{subject + ".payment.collected.v1"}
		}
		if spec.name == "admin" {
			filters = []string{subject + ".updated.v1"}
		}
		if _, err := c.Publish(ctx, filters[0], event(t)); err != nil {
			t.Fatal(user, err)
		}
		if spec.name == "property-operations" {
			denied := make(chan error, 4)
			c.nc.SetErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, e error) { denied <- e })
			for _, subj := range []string{"realestate.owner.test.v1", "realestate.business.test.v1", "$JS.API.STREAM.DELETE.REALESTATE_PROPERTY_OPERATIONS", "$JS.API.CONSUMER.MSG.NEXT.REALESTATE_OWNER.individual-owner-service--payment"} {
				if err := c.nc.Publish(subj, nil); err != nil {
					t.Fatal(err)
				}
				select {
				case e := <-denied:
					if !strings.Contains(e.Error(), subj) {
						t.Fatal(e)
					}
				case <-ctx.Done():
					t.Fatal("expected Property Operations denial", subj)
				}
			}
			continue
		}
		if spec.durable == "" {
			command := ids.New()
			receipt, err := events.New(ctx, platform.ArtisanService, "artisan.command.committed.v1", "command", command, map[string]any{"command_id": command, "method": "POST", "status_code": 201})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = c.Publish(ctx, events.Subject("realestate", receipt.EventType), receipt); err != nil {
				t.Fatal("Provider command receipt rejected by staging broker", err)
			}
			provider = c
			continue
		}
		received := make(chan bool, 1)
		consumer, err := provider.Consume(ctx, ConsumerConfig{Stream: stream, Durable: spec.durable, FilterSubjects: filters}, func(ctx context.Context, d events.Delivery) error {
			select {
			case received <- true:
			default:
			}
			return nil
		})
		if err != nil {
			t.Fatal(spec.durable, err)
		}
		defer consumer.Stop()
		select {
		case <-received:
		case <-ctx.Done():
			t.Fatal(spec.durable, ctx.Err())
		}
	}
	// Exercise authorized Marketplace pulls and the exact Provider refresh filters.
	marketplace, err := Connect(Config{URL: strings.Replace(srv.ClientURL(), "://", "://marketplace-service:"+credentials["marketplace-service"]+"@", 1), Name: "marketplace-service-worker"})
	if err != nil {
		t.Fatal(err)
	}
	defer marketplace.Close()
	for durable, subjects := range map[string][]string{
		"marketplace-appointment-alerts":               {"realestate.artisan.crew.changed.v1", "realestate.artisan.product_recall.changed.v1"},
		"marketplace-commerce-holds":                   {"realestate.artisan.commerce_hold.updated.v1"},
		"marketplace-refresh-product-changed":          {"realestate.artisan.product.changed.v1"},
		"marketplace-refresh-inventory-changed":        {"realestate.artisan.inventory.changed.v1"},
		"marketplace-refresh-reservation-expired":      {"realestate.artisan.reservation.expired.v1"},
		"marketplace-refresh-service-published":        {"realestate.artisan.service.published.v1"},
		"marketplace-refresh-service-withdrawn":        {"realestate.artisan.service.withdrawn.v1"},
		"marketplace-refresh-slot-changed":             {"realestate.artisan.slot.changed.v1"},
		"marketplace-refresh-package-published":        {"realestate.artisan.package.published.v1"},
		"marketplace-refresh-job-request-changed":      {"realestate.artisan.job_request.changed.v1"},
		"marketplace-refresh-invitation-changed":       {"realestate.artisan.invitation.changed.v1"},
		"marketplace-refresh-service-quote-locked":     {"realestate.artisan.service_quote.locked.v1"},
		"marketplace-refresh-variation-changed":        {"realestate.artisan.variation.changed.v1"},
		"marketplace-refresh-booking-changed":          {"realestate.artisan.booking.changed.v1"},
		"marketplace-refresh-rental-state-changed":     {"realestate.artisan.rental.state_changed.v1"},
		"marketplace-refresh-seller-order-updated":     {"realestate.artisan.seller_order.updated.v1"},
		"marketplace-refresh-product-warranty-changed": {"realestate.artisan.product_warranty.changed.v1"},
		"marketplace-refresh-product-claim-changed":    {"realestate.artisan.product_claim.changed.v1"},
		"marketplace-refresh-service-warranty-changed": {"realestate.artisan.service_warranty.changed.v1"},
		"marketplace-refresh-return-changed":           {"realestate.artisan.return.changed.v1"},
	} {
		received := make(chan bool, 1)
		consumer, err := marketplace.Consume(ctx, ConsumerConfig{Stream: StreamName("realestate", "artisan"), Durable: durable, FilterSubjects: subjects}, func(context.Context, events.Delivery) error {
			select {
			case received <- true:
			default:
			}
			return nil
		})
		if err != nil {
			t.Fatal(durable, err)
		}
		defer consumer.Stop()
		if _, err = provider.Publish(ctx, subjects[0], event(t)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-received:
		case <-ctx.Done():
			t.Fatal(durable, ctx.Err())
		}
	}
	denied := make(chan error, 4)
	marketplace.nc.SetErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, e error) { denied <- e })
	for _, subj := range []string{"$JS.API.CONSUMER.CREATE.REALESTATE_ARTISAN.marketplace-refresh-product-changed", "$JS.API.CONSUMER.CREATE.REALESTATE_ARTISAN.marketplace-refresh-product-changed.realestate.artisan.role.state_changed.v1", "$JS.API.CONSUMER.MSG.NEXT.REALESTATE_ARTISAN.unrelated"} {
		if err := marketplace.nc.Publish(subj, nil); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-denied:
			if !strings.Contains(e.Error(), subj) {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal("expected Marketplace denial", subj)
		}
	}
	provider.nc.SetErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, e error) { denied <- e })
	for _, subj := range []string{"realestate.admin.financial_policy.updated.v1", "$JS.API.CONSUMER.CREATE.REALESTATE_ADMIN.artisan-service-financial-policy", "$JS.API.CONSUMER.CREATE.REALESTATE_ADMIN.artisan-service-financial-policy.realestate.admin.unrelated.v1", "realestate.verification.verified.v1", "realestate.media.ready.v1", "realestate.finance.changed.v1",
		"realestate.finance.payment.collected.v1",
		"$JS.API.CONSUMER.CREATE.REALESTATE_FINANCE.artisan-service-payment-collected",
		"$JS.API.CONSUMER.CREATE.REALESTATE_FINANCE.artisan-service-payment-collected.realestate.finance.payout_initiated.v1",
		"$JS.API.CONSUMER.MSG.NEXT.REALESTATE_FINANCE.individual-owner-service--payment", "$JS.API.STREAM.DELETE.REALESTATE_OWNER", "$JS.API.CONSUMER.MSG.NEXT.REALESTATE_OWNER.someone-else"} {
		if err := provider.nc.Publish(subj, nil); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-denied:
			if !strings.Contains(e.Error(), subj) {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal("expected denial", subj)
		}
	}
}

// A consumer that the broker refuses only shows as updates that come late.
// So every durable name in the services must be allowed on the broker.
func TestEveryConsumerIsAllowedOnStaging(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	conf, err := os.ReadFile(filepath.Join(root, "infrastructure", "docker", "staging", "broker.conf"))
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`(?m)^(?:const )?\s*\w*(?:Consumer|Durable)\s*=\s*"([a-z0-9-]+)"`)
	found := 0
	err = filepath.WalkDir(filepath.Join(root, "services"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range named.FindAllStringSubmatch(string(src), -1) {
			found++
			for _, need := range []string{`\$JS\.API\.CONSUMER\.CREATE\.`, `\$JS\.API\.CONSUMER\.INFO\.`, `\$JS\.API\.CONSUMER\.MSG\.NEXT\.`, `\$JS\.ACK\.`} {
				if !regexp.MustCompile(`"` + need + `[A-Z_]+\.` + regexp.QuoteMeta(m[1]) + `[".]`).Match(conf) {
					t.Errorf("%s: the broker does not allow %s for %s", path, need, m[1])
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 15 {
		t.Fatalf("only %d consumers found", found)
	}
}
