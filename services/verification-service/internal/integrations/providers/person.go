package providers

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/domain"
)

// PersonName is the setting that has staff decide.
const PersonName = "manual-review"

// Person sends every case straight to manual review and holds no external
// connection. It always serves the types that no automated check may decide.
// With AllTypes it serves every type, for as long as no provider is chosen.
type Person struct{ AllTypes bool }

// Name implements Provider.
func (Person) Name() string { return PersonName }

// Supports implements Provider.
func (p Person) Supports(t domain.Type) bool { return p.AllTypes || t == domain.TypeAccountRecovery }

// Basis implements Provider.
func (Person) Basis(domain.Type) domain.Basis { return domain.BasisDocumentReview }

// Submit implements Provider: the answer is always that a person decides.
func (Person) Submit(_ context.Context, req SubmitRequest) (SubmitResult, error) {
	return SubmitResult{ProviderReference: req.ClientReference, Outcome: OutcomeInconclusive, ReasonCode: "PERSON_DECIDES", EventID: req.ClientReference}, nil
}

// ReadStatus implements Provider.
func (Person) ReadStatus(_ context.Context, ref string) (StatusResult, error) {
	return StatusResult{Found: true, ProviderReference: ref, Outcome: OutcomeInconclusive, ReasonCode: "PERSON_DECIDES", EventID: ref}, nil
}

// VerifyCallback implements Provider: there are none.
func (Person) VerifyCallback(context.Context, http.Header, []byte) (CallbackEvent, error) {
	return CallbackEvent{}, ErrInvalidCallback
}

// FetchResult implements Provider.
func (p Person) FetchResult(ctx context.Context, ref string) (StatusResult, error) {
	return p.ReadStatus(ctx, ref)
}
