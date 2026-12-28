package centraladmin

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/buildinfo"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// commands.json is generated from the endpoints' documentation by
// scripts/contracts/administration.py.
//
//go:embed commands.json
var commandFile []byte

// The payload schema of metric observations is fixed by the protocol, byte for
// byte.
//
//go:embed metric_observation.json
var observationSchema json.RawMessage

var schemas = func() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if err := json.Unmarshal(commandFile, &out); err != nil {
		panic(err)
	}
	return out
}()

const (
	version = "1.0.0"
	// Family is the only kind of event: how many records a list holds.
	familySuffix = ".observation"
	manifestLife = 24 * time.Hour
)

// Config is the enrolment of this product with Centralized Admin. A nil
// *Config means not connected, which is the normal state.
type Config struct {
	InstanceID   string
	Environment  string
	Market       string
	Build        string
	Revision     int64
	SigningKeyID string
	SigningKey   ed25519.PrivateKey
	ServiceKeys  map[string]Key
	Delegations  map[string]Key
	// Commands may be run for central staff. None unless listed.
	Commands []string
	// Collector is the staff account in whose name totals are counted.
	Collector ids.ID
}

var environments = map[string]string{"production": "production", "staging": "staging", "test": "test"}

// Load reads the enrolment. When it is enabled everything must be complete.
func Load(l *sharedcfg.Loader, environment string) (*Config, error) {
	if !l.Bool("CENTRALIZED_ADMIN_ENABLED", false) {
		return nil, nil
	}
	c := &Config{InstanceID: l.String("CENTRALIZED_ADMIN_INSTANCE_ID", ""), Environment: environments[environment], Market: l.String("CENTRALIZED_ADMIN_MARKET", "NG"),
		Build: buildinfo.Get().Commit, Revision: l.Int64("CENTRALIZED_ADMIN_MANIFEST_REVISION", 1), SigningKeyID: l.String("CENTRALIZED_ADMIN_SIGNING_KEY_ID", ""), Commands: l.List("CENTRALIZED_ADMIN_COMMANDS", nil)}
	if c.Environment == "" {
		c.Environment = "development"
	}
	var err error
	if c.SigningKey, err = security.ParseEd25519PrivateKey(l.Secret("CENTRALIZED_ADMIN_SIGNING_KEY", true).Reveal()); err != nil {
		return nil, errors.New("CENTRALIZED_ADMIN_SIGNING_KEY is not an Ed25519 key")
	}
	if c.ServiceKeys, err = ParseKeys(l.Secret("CENTRALIZED_ADMIN_SERVICE_KEYS", true).Reveal(), false); err != nil {
		return nil, errors.New("CENTRALIZED_ADMIN_SERVICE_KEYS: " + err.Error())
	}
	if c.Delegations, err = ParseKeys(l.Secret("CENTRALIZED_ADMIN_DELEGATION_KEYS", true).Reveal(), true); err != nil {
		return nil, errors.New("CENTRALIZED_ADMIN_DELEGATION_KEYS: " + err.Error())
	}
	if c.Collector, err = ids.ParseV7(l.String("CENTRALIZED_ADMIN_COLLECTOR_ACCOUNT", "")); err != nil {
		return nil, errors.New("CENTRALIZED_ADMIN_COLLECTOR_ACCOUNT must be a staff account")
	}
	return c, c.Check()
}

// Check refuses an enrolment that Centralized Admin could not verify.
func (c *Config) Check() error {
	if !instance.MatchString(c.InstanceID) || !keyID.MatchString(c.SigningKeyID) || c.Revision < 1 || c.Market == "" || len(c.SigningKey) == 0 || len(c.ServiceKeys) == 0 || len(c.Delegations) == 0 {
		return errors.New("the Centralized Admin enrolment is incomplete")
	}
	if !build.MatchString(c.Build) {
		return errors.New("the Centralized Admin manifest needs the commit of this build")
	}
	for _, k := range c.ServiceKeys {
		for _, d := range c.Delegations {
			if string(k.Secret) == string(d.Secret) {
				return errors.New("the service key and the delegation key must differ")
			}
		}
	}
	for _, id := range c.Commands {
		if o, ok := catalogue.Find(id); !ok || o.Kind != catalogue.Act || schemas[id] == nil {
			return errors.New("CENTRALIZED_ADMIN_COMMANDS: " + id + " cannot be offered")
		}
	}
	return nil
}

// Command returns an activated command. Everything else is refused with the
// reason that the manifest gives.
func (c *Config) Command(id string) (catalogue.Capability, *Error) {
	o, ok := catalogue.Find(id)
	if !ok || o.Kind != catalogue.Act {
		return o, Refuse("NOT_FOUND", "UNKNOWN_CAPABILITY")
	}
	if !slices.Contains(c.Commands, id) {
		return o, Refuse("DISABLED", "COMMAND_NOT_ACTIVATED")
	}
	return o, nil
}

// HasVersion reports whether a command takes the version it expects.
func HasVersion(id string) bool {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	return json.Unmarshal(schemas[id], &s) == nil && s.Properties["version"] != nil
}

// DatasetID names the totals of one module.
func DatasetID(module string) string { return "administration." + module }

// MetricID names the total of one list.
func MetricID(v catalogue.View) string { return string(v.Service) + "." + v.Name }

// Modules are the modules with lists, in order.
func Modules() []string {
	var out []string
	for _, v := range catalogue.Views {
		if !slices.Contains(out, v.Module) {
			out = append(out, v.Module)
		}
	}
	slices.Sort(out)
	return out
}

type object = map[string]any

func blocked(code, detail string) []any { return []any{object{"code": code, "detail": detail}} }

// Capabilities is what the manifest offers: totals, and commands that stay
// blocked until an operator lists them.
func (c *Config) Capabilities() []any {
	all := []string{}
	for _, m := range Modules() {
		all = append(all, DatasetID(m))
	}
	out := []any{object{"id": "administration.totals.read", "version": version, "kind": "READ", "state": "READ_ONLY", "risk": "R0", "description": "How many records every administration list holds. No personal data.", "datasets": all[:min(len(all), 32)], "blockers": []any{}, "requires_recent_mfa": false, "requires_independent_approval": false, "request_schema": nil}}
	for _, o := range catalogue.All {
		if o.Kind != catalogue.Act {
			continue
		}
		risk := "R3"
		if o.TwoPeople {
			risk = "R4"
		}
		entry := object{"id": o.ID, "version": version, "kind": "COMMAND", "state": "BLOCKED_POLICY", "risk": risk, "description": o.Title, "datasets": []any{}, "requires_recent_mfa": true, "requires_independent_approval": o.TwoPeople,
			"blockers": blocked("COMMAND_NOT_ACTIVATED", "Real Estate has not activated this command for central staff."), "request_schema": nil}
		switch {
		case schemas[o.ID] == nil:
			entry["blockers"] = blocked("LOCAL_ONLY", "Its request does not fit a central command; it is done in Real Estate administration.")
		case slices.Contains(c.Commands, o.ID):
			entry["state"], entry["blockers"], entry["request_schema"] = "AVAILABLE", []any{}, schemas[o.ID]
		}
		out = append(out, entry)
	}
	return out
}

// Datasets are the totals of each module.
func Datasets() ([]any, error) {
	var out []any
	for _, module := range Modules() {
		metrics := []any{}
		for _, v := range catalogue.Views {
			if v.Module == module {
				metrics = append(metrics, object{"metric_id": MetricID(v), "version": version, "definition": "Number of records in the list " + strings.ReplaceAll(v.Name, "-", " ") + " of " + string(v.Service) + " when it was counted", "aggregation": "GAUGE", "grain": "HOUR", "unit": "count", "currency": nil})
			}
		}
		field := func(name, kind, meaning string) object {
			return object{"name": name, "type": kind, "classification": "INTERNAL", "meaning": meaning, "unit": nil}
		}
		id := DatasetID(module)
		d := object{"dataset_id": id, "version": version, "schema_id": id, "title": "Real Estate totals: " + module, "privacy_class": "INTERNAL", "scope_dimensions": []any{"market"}, "authorized_departments": []any{"operations"},
			"semantic_grain": "HOUR", "units": []any{"count"}, "currency": nil, "freshness_target_seconds": 7200,
			"lineage":        object{"source_system": "cosmicforge-realestate", "source_owner": "admin-service", "derivation": "Counted hourly by the service that keeps the records"},
			"allowed_fields": []any{field("metric_id", "string", "Which list was counted"), field("value", "number", "How many records it holds"), field("observed_at", "date-time", "When it was counted")},
			"metrics":        metrics, "retention_days": 400, "readiness": "CERTIFIED_BY_PRODUCT", "blockers": []any{}}
		part := object{}
		for _, k := range []string{"schema_id", "version", "privacy_class", "scope_dimensions", "semantic_grain", "units", "currency", "allowed_fields", "metrics"} {
			part[k] = d[k]
		}
		digest, err := Digest(part)
		if err != nil {
			return nil, err
		}
		d["schema_digest"] = digest
		out = append(out, d)
	}
	return out, nil
}

// Manifest is the signed description of this product.
func (c *Config) Manifest(now time.Time) (any, error) {
	datasets, err := Datasets()
	if err != nil {
		return nil, err
	}
	families := []any{}
	for _, m := range Modules() {
		families = append(families, object{"family": DatasetID(m) + familySuffix, "schema_id": "cosmicforge.metric-observation", "schema_version": version, "dataset_id": DatasetID(m), "classification": "INTERNAL", "projection": "METRIC_OBSERVATION", "payload_schema": observationSchema, "status": "ACTIVE", "sunset_at": nil, "version_policy": "MAJOR_FOR_BREAKING"})
	}
	issued := now.Truncate(time.Hour)
	return Sign(object{"schema": "cosmicforge.product-admin.manifest/v1", "product_id": ProductID, "service_instance_id": c.InstanceID, "environment": c.Environment, "display_name": "CosmicForge Real Estate",
		"protocol": object{"major": 1, "minor": 0}, "build_sha": c.Build, "manifest_revision": c.Revision, "issued_at": Time(issued), "expires_at": Time(issued.Add(manifestLife)),
		"workload_identity": "cf://" + c.Environment + "/product-admin/" + ProductID, "capabilities": c.Capabilities(), "datasets": datasets, "event_families": families}, c.SigningKey, c.SigningKeyID)
}

// Observation is one counted total. A nil value was not observed.
func Observation(v catalogue.View, hour, at time.Time, value *int64) object {
	p := object{"metric_id": MetricID(v), "definition_version": version, "window_start": Time(hour), "window_end": Time(hour.Add(time.Hour)), "value": nil, "value_state": "UNAVAILABLE", "unit": "count", "currency": nil, "coverage": "NONE", "observed_at": nil}
	if value != nil {
		p["value"], p["value_state"], p["coverage"], p["observed_at"] = *value, "OBSERVED", "COMPLETE", Time(at)
	}
	return p
}

// Event wraps an observation for the event stream.
func (c *Config) Event(v catalogue.View, id ids.ID, sequence int64, hour, at time.Time, payload object) (object, error) {
	digest, err := Digest(payload)
	return object{"envelope": "cosmicforge.product-admin.event/v1", "schema_id": "cosmicforge.metric-observation", "schema_version": version, "family": DatasetID(v.Module) + familySuffix, "event_id": id, "source_id": c.InstanceID, "product_id": ProductID,
		"dataset_id": DatasetID(v.Module), "partition_key": c.Market, "sequence": sequence, "entity": object{"type": "administration.total", "id": MetricID(v), "version": hour.Unix() / 3600}, "scope": object{"market": c.Market},
		"classification": "INTERNAL", "occurred_at": Time(at), "emitted_at": Time(at), "payload": payload, "payload_digest": digest}, err
}
