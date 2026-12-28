package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

// Owners and companies work with professionals under their own origin. Each
// origin signs as itself, so the client of the work and the payer stay the
// identities that Professional Services and Payment already know.
const professionalWork = "/professional-services"

type professionalOrigin interface {
	Professionals(prefix string) http.Handler
}

func mountProfessionals(r chi.Router, o professionalOrigin, prefix string) {
	h := o.Professionals(prefix)
	r.HandleFunc(prefix+"/*", func(w http.ResponseWriter, r *http.Request) { serveOrigin(h, w, r) })
}

type professionalPayer interface {
	FinishProfessionalPayments(ctx context.Context) error
}

// finishProfessionalPayments adds the payments to the regular sweep.
func finishProfessionalPayments(rt *domainkit.Runtime, a *domainkit.App, payers ...professionalPayer) {
	before := a.Sweep
	if a.SweepEvery == 0 {
		a.SweepEvery = 30 * time.Second
	}
	a.Sweep = func(ctx context.Context) error {
		var failed []error
		if before != nil {
			failed = append(failed, before(ctx))
		}
		for _, p := range payers {
			failed = append(failed, p.FinishProfessionalPayments(ctx))
		}
		return errors.Join(failed...)
	}
}
