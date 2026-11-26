package domaintest

import (
	"context"
	"log/slog"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Envelope builds an event envelope as producer publishes it.
func Envelope(t *testing.T, producer platform.Service, eventType, aggregate string, id ids.ID, payload any) events.Envelope {
	t.Helper()
	e, err := events.New(context.Background(), producer, eventType, aggregate, id, payload)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Deliver applies e through h exactly once for durable, as the worker's
// consumer does (processed_events in the same transaction).
func (k *Kit) Deliver(durable string, h domainkit.Handler, e events.Envelope) error {
	return k.RT.ApplyOnce(k.T.Context(), durable, e, h)
}

// Broker is an embedded JetStream broker connected for the kit's service.
type Broker struct {
	Server *testkit.NATSServer
	Conn   *jetstream.Conn
}

// Broker starts an embedded JetStream server and connects to it.
func (k *Kit) Broker() *Broker {
	k.T.Helper()
	srv := testkit.StartNATS(k.T)
	conn, err := jetstream.Connect(jetstream.Config{URL: srv.URL, Name: string(k.RT.Cfg.Service) + "-test", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		k.T.Fatal(err)
	}
	k.T.Cleanup(conn.Close)
	k.RT.Cfg.NATSURL = srv.URL
	return &Broker{Server: srv, Conn: conn}
}

// Publish publishes e on its canonical subject.
func (b *Broker) Publish(t *testing.T, prefix string, e events.Envelope) {
	t.Helper()
	if _, err := b.Conn.Publish(t.Context(), events.Subject(prefix, e.EventType), e); err != nil {
		t.Fatal(err)
	}
}
