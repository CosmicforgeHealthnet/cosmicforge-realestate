package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type commercialSupplyConsumer struct {
	pollPages          map[string]distribution.PollResult
	payloads           map[string]json.RawMessage
	mu                 sync.Mutex
	commands           map[string]distribution.Acknowledgement
	latest             map[ids.ID]int64
	applied            int
	offline, ambiguous bool
	readbackOffline    bool
	server             *httptest.Server
}

func newCommercialSupplyConsumer(t *testing.T) (*commercialSupplyConsumer, *distribution.MarketplaceClient) {
	key := testkit.SigningKey(t, "disposable-business-supply-producer")
	registry := serviceauth.NewRegistry()
	if e := registry.Add(platform.BusinessOperationsService, key.KID, key.PublicKey()); e != nil {
		t.Fatal(e)
	}
	v, e := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.MarketplaceService, Registry: registry})
	if e != nil {
		t.Fatal(e)
	}
	signer, e := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.BusinessOperationsService, Key: key})
	if e != nil {
		t.Fatal(e)
	}
	consumer := &commercialSupplyConsumer{commands: map[string]distribution.Acknowledgement{}, pollPages: map[string]distribution.PollResult{}, payloads: map[string]json.RawMessage{}, latest: map[ids.ID]int64{}}
	protected := serviceauth.Authenticate(v, serviceauth.HeaderAuthorization)(serviceauth.RequireCaller(platform.BusinessOperationsService)(http.HandlerFunc(consumer.handle)))
	consumer.server = httptest.NewServer(protected)
	t.Cleanup(consumer.server.Close)
	client, e := distribution.NewMarketplace(consumer.server.URL, signer)
	if e != nil {
		t.Fatal(e)
	}
	return consumer, client
}

func (s *commercialSupplyConsumer) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	principal, _ := serviceauth.PrincipalFrom(r.Context())
	if principal.Delegation.OrganizationID.IsZero() {
		w.WriteHeader(403)
		return
	}
	if s.offline {
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":{"code":"PROVIDER_OFFLINE","message":"Disposable test outage"}}`))
		return
	}
	respond := func(value any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": value}) }
	if r.URL.Path == "/internal/v1/business-supply/connections/validate" {
		var c distribution.Connection
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			w.WriteHeader(400)
			return
		}
		pr, _ := serviceauth.PrincipalFrom(r.Context())
		if pr.Delegation.OrganizationID != c.OrganisationID || !strings.HasPrefix(c.CredentialReference, "vault:") {
			w.WriteHeader(403)
			return
		}
		respond(distribution.Authorization{ProviderAccountID: c.ProviderAccountID, PropertyID: c.PropertyID, Reference: "disposable-signed-provider-authorization", ExpiresAt: time.Now().Add(time.Hour), Capabilities: []string{"ARI", "CONTENT", "PROPERTY_MAPPING", "PRODUCT_MAPPING", "RATE_MAPPING", "READBACK", "PAUSE", "WITHDRAW", "WEBHOOK", "POLLING", "RESERVATION_INGEST", "RESERVATION_CHANGE"}})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/mapping-inspection") {
		var ref distribution.MappingReference
		if json.NewDecoder(r.Body).Decode(&ref) != nil {
			w.WriteHeader(400)
			return
		}
		respond(distribution.MappingProof{Kind: ref.Kind, ExternalID: ref.ExternalID, PropertyExternalID: "test-hotel-remote", ProviderAccountID: "disposable-provider-account", Reference: "disposable-provider-object-proof"})
		return
	}
	if r.URL.Path == "/internal/v1/business-supply/commands" && r.Method == "POST" {
		var c distribution.Command
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			w.WriteHeader(400)
			return
		}
		if ack, ok := s.commands[c.IdempotencyKey]; ok {
			ack.ObservedAt = time.Now().UTC()
			respond(ack)
			return
		}
		if s.latest[c.Connection.ID] > c.CanonicalVersion {
			w.WriteHeader(409)
			_, _ = w.Write([]byte(`{"error":{"code":"STALE_CANONICAL_VERSION","message":"A newer state was already accepted"}}`))
			return
		}
		if principal.Delegation.OrganizationID != c.Connection.OrganisationID {
			w.WriteHeader(403)
			return
		}
		var payload struct {
			State string `json:"desired_state"`
		}
		_ = json.Unmarshal(c.Payload, &payload)
		state := payload.State
		if state == "" {
			state = "SYNCHRONIZED"
		}
		ack := distribution.Acknowledgement{ProviderRequestID: "provider-" + ids.New().String(), ConnectionID: c.Connection.ID, CanonicalVersion: c.CanonicalVersion, PayloadHash: c.PayloadHash, State: state, Durable: true, ObservedAt: time.Now().UTC()}
		s.commands[c.IdempotencyKey] = ack
		s.payloads[c.IdempotencyKey] = append(json.RawMessage{}, c.Payload...)
		s.latest[c.Connection.ID] = c.CanonicalVersion
		s.applied++
		if s.ambiguous {
			s.ambiguous = false
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":{"code":"TEST_RESPONSE_LOST","message":"Commit completed before response failure"}}`))
			return
		}
		respond(ack)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/internal/v1/business-supply/commands/") {
		if s.readbackOffline {
			s.readbackOffline = false
			w.WriteHeader(503)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/internal/v1/business-supply/commands/")
		ack, ok := s.commands[key]
		if !ok {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"code":"COMMAND_NOT_APPLIED","message":"No command with this durable key"}}`))
			return
		}
		ack.ObservedAt = time.Now().UTC()
		respond(ack)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/events") {
		cursor := r.URL.Query().Get("cursor")
		if page, ok := s.pollPages[cursor]; ok {
			respond(page)
			return
		}
		respond(distribution.PollResult{Cursor: cursor, NextCursor: cursor, Events: []distribution.Receipt{}})
		return
	}
	w.WriteHeader(404)
}

func (c *commercialHarness) connectMarketplace(client distribution.Adapter) businesshttp.CommercialChannelConnection {
	c.t.Helper()
	c.domain.ChannelAdapters = map[string]distribution.Adapter{distribution.Marketplace: client}
	// Provider certification evidence exists only in this disposable test DB.
	if _, e := c.db.Pool.Exec(c.t.Context(), `UPDATE channel_providers SET status='CERTIFIED',certification_reference='disposable-contract-test-evidence',rate_limit_per_minute=600000 WHERE code='COSMICFORGE_MARKETPLACE'`); e != nil {
		c.t.Fatal(e)
	}
	if _, e := c.db.Pool.Exec(c.t.Context(), `UPDATE channel_capabilities SET status='CERTIFIED',evidence_reference='disposable-contract-test-evidence' WHERE provider_id=(SELECT id FROM channel_providers WHERE code='COSMICFORGE_MARKETPLACE') AND capability IN ('ARI','CONTENT','PROPERTY_MAPPING','PRODUCT_MAPPING','RATE_MAPPING','READBACK','PAUSE','WITHDRAW','WEBHOOK','POLLING','RESERVATION_INGEST','RESERVATION_CHANGE')`); e != nil {
		c.t.Fatal(e)
	}
	conn := commercialData[businesshttp.CommercialChannelConnection](c.t, c.must(c.owner, "POST", "/channels/connections", businesshttp.CommercialChannelCreate{PropertyID: c.property.ID, ProviderCode: distribution.Marketplace, ProviderAccountID: "disposable-provider-account", Reason: "Configure a disposable signed contract consumer"}, 201))
	authorize := businesshttp.CommercialChannelAuthorize{Version: conn.Version, CredentialReference: "vault:disposable/connection-credentials", Reason: "Independently approve validated provider authority"}
	authorize.ApprovalID = c.approval("COMMERCIAL_CHANNEL_CHANGE", "channels:approve", distribution.Marketplace, nil, "", map[string]any{"connection_id": conn.ID, "command": authorize})
	conn = commercialData[businesshttp.CommercialChannelConnection](c.t, c.must(c.owner, "POST", "/channels/"+conn.ID.String()+"/authorize", authorize, 200))
	entries := []distribution.MappingReference{{Kind: "PROPERTY", ExternalID: "test-hotel-remote", CanonicalID: c.property.ID, CanonicalVersion: c.property.Version}, {Kind: "PRODUCT", ExternalID: "test-apartment-remote", CanonicalID: c.product.ID, CanonicalVersion: c.product.Version}, {Kind: "RATE_PLAN", ExternalID: "test-rate-remote", CanonicalID: c.rate.ID, CanonicalVersion: c.rate.Version}}
	preview := commercialData[struct {
		ID     ids.ID `json:"preview_id"`
		Digest string `json:"digest"`
	}](c.t, c.must(c.owner, "POST", "/channels/"+conn.ID.String()+"/mappings/preview", businesshttp.CommercialMappingPreview{Version: conn.Version, Entries: entries, Reason: "Inspect canonical and provider object bindings"}, 201))
	confirm := businesshttp.CommercialMappingConfirm{PreviewID: preview.ID, Digest: preview.Digest, Version: conn.Version, Reason: "Confirm independently reviewed provider object mappings"}
	confirm.ApprovalID = c.approval("COMMERCIAL_CHANNEL_MAPPING_CHANGE", "channels:approve", distribution.Marketplace, nil, "", map[string]any{"connection_id": conn.ID, "command": confirm})
	c.must(c.owner, "POST", "/channels/"+conn.ID.String()+"/mappings", confirm, 200)
	return commercialData[businesshttp.CommercialChannelConnection](c.t, c.must(c.owner, "GET", "/channels/"+conn.ID.String(), nil, 200))
}

func (c *commercialHarness) publishListing(conn businesshttp.CommercialChannelConnection) (businesshttp.CommercialListing, ids.ID) {
	c.t.Helper()
	mediaID := ids.New()
	c.domain.Media = &inventoryMediaFake{metadata: media.Metadata{ID: mediaID, OwnerDomain: string(platform.DomainBusinessOperations), OwnerType: "PROPERTY", OwnerID: c.property.ID, Status: "READY", Classification: "PUBLIC", Class: "IMAGE", MimeType: "image/jpeg"}}
	linked := commercialData[struct {
		ID ids.ID `json:"media_link_id"`
	}](c.t, c.must(c.owner, "POST", "/inventory-nodes/"+c.property.ID.String()+"/media", map[string]any{"media_id": mediaID, "purpose": "PHOTO", "version": c.property.Version, "reason": "Reference a public approved property photo"}, 200))
	content := businesshttp.CommercialContent{Title: "Verified apartment nightly stay", Description: "A complete property description for the approved disposable commercial publication journey.", Language: "en-NG", Amenities: []string{"WIFI"}, HouseRules: []string{"No smoking"}, CheckInLocal: "15:00", CheckOutLocal: "11:00", MediaLinkIDs: []ids.ID{linked.ID}}
	draft := commercialData[struct {
		Listing businesshttp.CommercialListing        `json:"listing"`
		Version businesshttp.CommercialListingVersion `json:"current_version"`
	}](c.t, c.must(c.owner, "POST", "/listings", businesshttp.CommercialListingCommand{PropertyID: c.property.ID, ProductID: c.product.ID, PropertyVersion: c.property.Version, Content: content, Reason: "Create versioned canonical property content"}, 201))
	review := commercialData[businesshttp.CommercialListing](c.t, c.must(c.owner, "POST", "/listings/"+draft.Listing.ID.String()+"/submit", businesshttp.CommercialStateChange{Version: draft.Listing.Version, Reason: "Submit complete content for independent publication review"}, 200))
	command := businesshttp.CommercialPublishCommand{Version: review.Version, ListingVersionID: draft.Version.ID, PropertyVersion: c.property.Version, ProductVersion: c.product.Version, PoolVersion: c.pool.Version, RatePlanVersion: c.rate.Version, ConnectionID: conn.ID, DateFrom: c.dates.DateFrom, DateTo: c.dates.DateTo, Reason: "Publish verified canonical supply to the certified test consumer"}
	amount := int64(20000)
	command.ApprovalID = c.approval("VERIFIED_PROPERTY_PUBLICATION", "publication:approve", distribution.Marketplace, &amount, "NGN", map[string]any{"listing_id": review.ID, "command": command})
	queued := commercialData[struct {
		JobID ids.ID `json:"job_id"`
	}](c.t, c.must(c.owner, "POST", "/listings/"+review.ID.String()+"/publish", command, 202))
	return review, queued.JobID
}
