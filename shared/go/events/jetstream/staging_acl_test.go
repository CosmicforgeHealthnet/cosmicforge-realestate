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
	if len(credentials) != 11 {
		t.Fatal("expected separate credentials per worker")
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
		if spec.name == "admin" {
			filters = []string{subject + ".updated.v1"}
		}
		if _, err := c.Publish(ctx, filters[0], event(t)); err != nil {
			t.Fatal(user, err)
		}
		if spec.durable == "" {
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
	denied := make(chan error, 4)
	provider.nc.SetErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, e error) { denied <- e })
	for _, subj := range []string{"realestate.admin.financial_policy.updated.v1", "$JS.API.CONSUMER.CREATE.REALESTATE_ADMIN.artisan-service-financial-policy", "$JS.API.CONSUMER.CREATE.REALESTATE_ADMIN.artisan-service-financial-policy.realestate.admin.unrelated.v1", "realestate.verification.verified.v1", "realestate.media.ready.v1", "realestate.finance.changed.v1", "$JS.API.STREAM.DELETE.REALESTATE_OWNER", "$JS.API.CONSUMER.MSG.NEXT.REALESTATE_OWNER.someone-else"} {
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
