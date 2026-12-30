package http

import (
	"encoding/json"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
)

func passportRoutes() []Route {
	const base = "/properties/{property_id}/passport"
	const tag = "Property passport"
	return []Route{
		Get(base, "readPropertyPassport", tag, "Read the passport of a property you own", func(c *Call) (passport.View, error) {
			return c.S.PropertyPassport(c.Ctx, c.Subj, c.ID("property_id"))
		}),
		Get(base+"/offers", "listPassportOffers", tag, "List professional records offered for the passport", func(c *Call) (map[string]any, error) {
			items, err := c.S.PassportOffers(c.Ctx, c.Subj, c.ID("property_id"))
			return map[string]any{"items": items}, err
		}),
		CommandPre("POST", base+"/components/{component_id}/decide", "decidePassportComponent", tag, "Accept, reject or revoke a professional record", 200,
			func(c *Call, in *passport.Decision) (passport.Component, error) {
				return c.S.DecidePassport(c.Ctx, c.Subj, c.ID("property_id"), c.ID("component_id"), *in)
			},
			func(c *Call, in *passport.Decision, out passport.Component) (passport.Component, error) {
				return out, c.S.RecordPassportDecision(c.Ctx, c.ID("property_id"), *in, out)
			}).SteppedUp(),
		Get(base+"/components/{component_id}/report", "readPassportReport", tag, "Open the signed report behind a component", func(c *Call) (json.RawMessage, error) {
			return c.S.PassportReport(c.Ctx, c.Subj, c.ID("property_id"), c.ID("component_id"))
		}),
		Get(base+"/grants", "listPassportGrants", tag, "List who can see the passport", func(c *Call) (map[string]any, error) {
			items, err := c.S.PassportShares(c.Ctx, c.Subj, c.ID("property_id"))
			return map[string]any{"items": items}, err
		}),
		Command("POST", base+"/grants", "sharePassport", tag, "Let one person see the passport for a limited time", 201, func(c *Call, in *passport.ShareInput) (passport.Grant, error) {
			return c.S.SharePassport(c.Ctx, c.Subj, c.ID("property_id"), *in)
		}).SteppedUp(),
		Command("POST", base+"/grants/{grant_id}/revoke", "unsharePassport", tag, "End access to the passport", 200, func(c *Call, _ *Empty) (passport.Grant, error) {
			return c.S.UnsharePassport(c.Ctx, c.Subj, c.ID("property_id"), c.ID("grant_id"))
		}),
		Get(base+"/legal-reviews", "listLegalReviews", tag, "List the legal reviews of a property", func(c *Call) (map[string]any, error) {
			items, err := c.S.LegalReviews(c.Ctx, c.Subj, c.ID("property_id"))
			return map[string]any{"items": items}, err
		}),
		Command("POST", base+"/legal-reviews", "requestLegalReview", tag, "Ask for the legal review that a publication needs", 201, func(c *Call, in *passport.ReviewInput) (passport.Review, error) {
			return c.S.RequestLegalReview(c.Ctx, c.Subj, c.ID("property_id"), *in)
		}),
		Get(base+"/cases", "listPropertyCases", tag, "List the platform's cases about a property", func(c *Call) (map[string]any, error) {
			items, err := c.S.PropertyCases(c.Ctx, c.Subj, c.ID("property_id"))
			return map[string]any{"items": items}, err
		}),
		Command("POST", base+"/cases/{case_id}/answer", "answerPropertyCase", tag, "Answer or appeal a case about a property", 200, func(c *Call, in *passport.CaseAnswer) (passport.HolderCase, error) {
			return c.S.AnswerPropertyCase(c.Ctx, c.Subj, c.ID("property_id"), c.ID("case_id"), *in)
		}),
	}
}
