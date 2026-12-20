package http

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projectpayments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func projectPaymentRoutes() []Route {
	const base = "/project-authorizations/{id}/payments"
	const tag = "Project payments"
	return []Route{
		Get(base+"/payables", "projectPayables", tag, "Read the exact approved project payables", func(c *Call) (map[string]any, error) {
			items, err := c.S.ProjectPayables(c.Ctx, c.Subj, c.ID("id"))
			return map[string]any{"items": items}, err
		}),
		Command("POST", base+"/preview", "previewProjectCharge", tag, "Preview the exact separate charge authorization", 200,
			func(c *Call, in *projectpayments.Proposal) (usecases.ProjectChargePreview, error) {
				return c.S.PreviewProjectCharge(c.Ctx, c.Subj, c.ID("id"), *in)
			}).SteppedUp(),
		CommandPre("POST", base+"/authorize", "authorizeProjectCharge", tag, "Authorize this project charge with fresh Owner authentication", 201,
			func(c *Call, in *projectpayments.Authorization) (usecases.ProjectChargePreview, error) {
				return c.S.PreviewProjectCharge(c.Ctx, c.Subj, c.ID("id"), in.Proposal)
			},
			func(c *Call, in *projectpayments.Authorization, preview usecases.ProjectChargePreview) (domainkit.ProjectCharge, error) {
				return c.S.AuthorizeProjectCharge(c.Ctx, c.Subj, c.ID("id"), *in, preview)
			}).SteppedUp(),
		Get(base+"/{charge}", "readProjectCharge", tag, "Read the authorized charge and current Payment receipt", func(c *Call) (any, error) {
			return c.S.ProjectChargeStatus(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"))
		}),
		CommandPre("POST", base+"/{charge}/checkout", "checkoutProjectCharge", tag, "Open or resume the exact charge in Payment", 201,
			func(c *Call, _ *struct{}) (projectpayments.Checkout, error) {
				return c.S.CheckoutProjectCharge(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"))
			},
			func(_ *Call, _ *struct{}, out projectpayments.Checkout) (projectpayments.Checkout, error) {
				return out, nil
			}).SteppedUp(),
		CommandPre("POST", base+"/{charge}/allocate", "allocateProjectCharge", tag, "Reconcile verified project funds to the approved Payment allocation", 200,
			func(c *Call, _ *struct{}) (projectpayments.Receipt, error) {
				return c.S.AllocateProjectCharge(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"))
			},
			func(_ *Call, _ *struct{}, out projectpayments.Receipt) (projectpayments.Receipt, error) {
				return out, nil
			}).SteppedUp(),
		CommandPre("POST", base+"/{charge}/external", "recordExternalProjectCharge", tag, "Reconcile a verified external payment without collecting a second charge", 200,
			func(c *Call, in *projectpayments.ExternalReference) (any, error) {
				return c.S.RecordExternalProjectCharge(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"), *in)
			},
			func(_ *Call, _ *projectpayments.ExternalReference, out any) (any, error) {
				return out, nil
			}).SteppedUp(),
		CommandPre("POST", base+"/{charge}/release", "releaseProjectCharge", tag, "Release the accepted project earnings in Payment", 200,
			func(c *Call, _ *struct{}) (projectpayments.Receipt, error) {
				return c.S.ReleaseProjectCharge(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"))
			},
			func(_ *Call, _ *struct{}, out projectpayments.Receipt) (projectpayments.Receipt, error) {
				return out, nil
			}).SteppedUp(),
		Get(base+"/{charge}/refunds/{refund}", "readProjectChargeRefund", tag, "Read an approved original-instrument refund for this charge", func(c *Call) (projectpayments.RefundStatus, error) {
			return c.S.ProjectChargeRefund(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"), c.ID("refund"))
		}),
		Get("/project-authorizations/{id}/charges/{charge}", "readAuthorizedProjectCharge", "_Project payments", "Payment and Provider read the exact active authorization", func(c *Call) (projectpayments.AuthorizedCharge, error) {
			sponsor, _ := ids.ParseV7(c.Query("sponsor_id"))
			return c.S.InternalProjectCharge(c.Ctx, c.Subj, c.ID("id"), c.ID("charge"), sponsor, c.Query("digest"))
		}).Internal().Q(Param{Name: "sponsor_id", Required: true}, Param{Name: "digest", Required: true}),
	}
}
