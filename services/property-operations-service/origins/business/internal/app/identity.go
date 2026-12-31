package app

import (
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/cfmeet"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/messaging"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/payment"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/webhooks"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net/http"
	"time"
)

// EnableIdentity is mandatory for the public API process. Workers/migrations do
// not load account signing keys or expose these public routes.
func (a *App) EnableIdentity(loader *config.Loader) error {
	service, identity, err := businessauth.LoadRuntime(loader, a.Pool, a.Outbox)
	if err != nil {
		return err
	}
	handler, err := businessauth.NewHandler(service, identity.Verifier)
	if err != nil {
		return err
	}
	verificationURL := loader.Required("VERIFICATION_SERVICE_URL")
	notificationURL := loader.Required("NOTIFICATION_SERVICE_URL")
	if err := loader.Err(); err != nil {
		return err
	}
	verify, err := verification.New(verificationURL, identity.Signer, 5*time.Second)
	if err != nil {
		return err
	}
	notify, err := notification.New(notificationURL, identity.Signer, 5*time.Second)
	if err != nil {
		return err
	}
	domain := businesshttp.Register(handler, verify, notify)
	// Operating-capacity eligibility is asserted by the Verification Service
	// (OPERATING_CAPACITY cases), read back on every refresh.
	domain.CapacityAuthority = verify
	if endpoint := loader.String("ADMIN_SERVICE_URL", ""); endpoint != "" {
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Tokens: identity.Signer, Audience: string(platform.AdminService), Timeout: 8 * time.Second})
		if e != nil {
			return e
		}
		domain.CompanyReviews = client
	}
	if endpoint := loader.String("PAYMENT_SERVICE_URL", ""); endpoint != "" {
		client, e := payment.New(endpoint, identity.Signer, 8*time.Second)
		if e != nil {
			return e
		}
		domain.Payment = client
		domain.SupplyPayments, e = httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Tokens: identity.Signer, Audience: string(platform.PaymentService), Timeout: 8 * time.Second})
		if e != nil {
			return e
		}
	}
	domain.ChannelAdapters = map[string]distribution.Adapter{"BOOKING_COM": distribution.DisabledAdapter{Provider: "BOOKING_COM"}, "AIRBNB": distribution.DisabledAdapter{Provider: "AIRBNB"}}
	if endpoint := loader.String("MARKETPLACE_SERVICE_URL", ""); endpoint != "" {
		adapter, e := distribution.NewMarketplace(endpoint, identity.Signer)
		if e != nil {
			return e
		}
		domain.ChannelAdapters[distribution.Marketplace] = adapter
	}
	if mediaURL := loader.String("MEDIA_SERVICE_URL", ""); mediaURL != "" {
		client, err := media.New(mediaURL, identity.Signer, 5*time.Second)
		if err != nil {
			return err
		}
		domain.Media = client
	}
	if endpoint := loader.String("PROFESSIONAL_SERVICES_SERVICE_URL", ""); endpoint != "" {
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Tokens: identity.Signer, Audience: string(platform.ProfessionalServicesService), Timeout: 8 * time.Second})
		if e != nil {
			return e
		}
		domain.Projects = client
	}
	if endpoint := loader.String("VENDOR_ARTISAN_SERVICE_URL", loader.String("ARTISAN_SERVICE_URL", "")); endpoint != "" {
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Tokens: identity.Signer, Audience: string(platform.ArtisanService), Timeout: 8 * time.Second})
		if e != nil {
			return e
		}
		domain.Suppliers = client
	}
	if endpoint := loader.String("PROPERTY_MANAGER_SERVICE_URL", ""); endpoint != "" {
		client, e := manager.New(endpoint, identity.Signer, 8*time.Second)
		if e != nil {
			return e
		}
		domain.Managers = client
	}
	domain.InvitationAcceptURL = loader.String("BUSINESS_INVITATION_ACCEPT_URL", "")
	// CF Meet speaks its published Messaging contract once a Platform Access
	// credential is configured; otherwise contexts stay PENDING_AUTHORITY.
	// External messaging/review partners fail closed until adapters exist.
	meet, err := cfmeet.Load(loader)
	if err != nil {
		return err
	}
	domain.CFMeet = meet
	// Annex D.36: partner webhook endpoint ownership is verified through the
	// SSRF-safe client; signing secrets resolve from the configured secret
	// source and fail closed when it is absent.
	if domain.Webhooks, err = webhooks.LoadSender(loader); err != nil {
		return err
	}
	domain.Messaging = map[string]messaging.Adapter{"MARKETPLACE": messaging.Disabled{Name: "MARKETPLACE"}, "BOOKING_COM": messaging.Disabled{Name: "BOOKING_COM"}, "AIRBNB": messaging.Disabled{Name: "AIRBNB"}, "DIRECT_WEB": messaging.Disabled{Name: "DIRECT_WEB"}}
	domain.ReviewAdapters = map[string]messaging.ReviewAdapter{"MARKETPLACE_VERIFIED_STAY": messaging.DisabledReviews{}, "BOOKING_COM": messaging.DisabledReviews{}, "AIRBNB": messaging.DisabledReviews{}}
	a.Professionals = func(prefix string) http.Handler { return domain.ProfessionalRouter(identity.Verifier, prefix) }
	a.Accounts, a.Invitations, a.May, a.Bills = service, domain.AcceptInvitation, domain.May, domain
	a.Router = NewRouter(a.Health, handler.Router, domain.InternalDistributionRouter(identity.Verifier), domain.DistributionWebhookRouter(identity.Verifier))
	return nil
}
