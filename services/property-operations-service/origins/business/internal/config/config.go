// Package config owns Business origin settings. Process, HTTP, observability
// and database configuration belong to the Property Operations runtime.
package config

import (
	"errors"
	"time"

	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
)

type Config struct {
	Environment, SubjectPrefix        string
	NATSURL, NATSCredsFile, NATSToken string
	OutboxPollInterval                time.Duration
}

func Load(l *sharedcfg.Loader, worker bool) (*Config, error) {
	if l == nil {
		return nil, errors.New("scoped Business loader required")
	}
	c := &Config{Environment: l.Environment(), SubjectPrefix: l.String("NATS_SUBJECT_PREFIX", events.DefaultSubjectPrefix)}
	if worker {
		c.NATSURL = l.Secret("NATS_URL", true).Reveal()
		c.NATSCredsFile = l.String("NATS_CREDS_FILE", "")
		c.NATSToken = l.Secret("NATS_TOKEN", false).Reveal()
		c.OutboxPollInterval = l.Duration("OUTBOX_POLL_INTERVAL", 500*time.Millisecond)
	}
	if err := l.Err(); err != nil {
		return nil, err
	}
	if worker && (c.OutboxPollInterval < 50*time.Millisecond || c.OutboxPollInterval > time.Minute) {
		return nil, errors.New("OUTBOX_POLL_INTERVAL must be within [50ms, 1m]")
	}
	if !validSubjectPrefix(c.SubjectPrefix) {
		return nil, errors.New("NATS_SUBJECT_PREFIX is invalid")
	}
	return c, nil
}

func validSubjectPrefix(prefix string) bool {
	if len(prefix) < 1 || len(prefix) > 64 {
		return false
	}
	for i, r := range prefix {
		if i == 0 && (r < 'a' || r > 'z') {
			return false
		}
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
