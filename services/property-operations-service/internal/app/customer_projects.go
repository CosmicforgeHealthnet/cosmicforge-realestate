package app

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projectpayments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projects"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// recordBuilt writes finished buildings where the place is held.
func recordBuilt(personal *owner.Origin, company *business.API) projects.Recorder {
	return func(ctx context.Context, tx pgx.Tx, origin string, property ids.ID, b projects.Built) (made map[ids.ID]ids.ID, err error) {
		if origin == "OWNER" {
			err = inSchema(ctx, tx, owner.Schema, func() error { made, err = personal.RecordBuilt(ctx, tx, property, b); return err })
			return made, err
		}
		err = inSchema(ctx, tx, business.Schema, func() error { made, err = company.RecordBuilt(ctx, tx, property, b); return err })
		return made, err
	}
}

// customerProjects serves the building projects of Marketplace customers.
type customerProjects struct {
	rt            *domainkit.Runtime
	professionals *httpx.Client
	provider      *httpx.Client
	record        projects.Recorder
}

// provider is Vendor and Artisan, which holds orders, visits and photographs.
func provider(rt *domainkit.Runtime) (*httpx.Client, error) {
	url := rt.Cfg.Loader.String("VENDOR_ARTISAN_SERVICE_URL", "")
	if url == "" {
		return nil, rt.Cfg.Loader.Err()
	}
	return httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 4 << 20})
}

func newCustomerProjects(rt *domainkit.Runtime, record projects.Recorder) (h customerProjects, err error) {
	h = customerProjects{rt: rt, record: record}
	if h.professionals, err = professionals(rt); err == nil {
		h.provider, err = provider(rt)
	}
	return h, err
}

func (h customerProjects) mount(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(h.rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), httpx.MaxBody(domainkit.MaxBody))
		h.customer(r.With(serviceauth.RequireCaller(platform.MarketplaceService)))
		h.site(r.With(serviceauth.RequireCaller(platform.ProfessionalServicesService)))
		h.source(r)
	})
}

func item(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A UUID is required.")
	}
	return id, nil
}

// asked is one question or step of a customer about one of their projects.
type asked struct{ who, id, item ids.ID }

func customerAsks(r *http.Request, names ...string) (a asked, err error) {
	if a.who, err = person(r, platform.DomainMarketplace); err != nil {
		return a, err
	}
	for i, name := range names {
		var id ids.ID
		if id, err = item(r, name); err != nil {
			return a, err
		}
		if i == 0 {
			a.id = id
		} else {
			a.item = id
		}
	}
	return a, nil
}

func show(fn func(ctx context.Context, r *http.Request, a asked) (any, error), names ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, names...)
		var out any
		if err == nil {
			out, err = fn(r.Context(), r, a)
		}
		respond(w, r, out, err)
	}
}

// projectStep changes a project and answers with the whole project.
func projectStep[T any](h customerProjects, name string, fn func(context.Context, pgx.Tx, asked, T, time.Time) error, names ...string) http.HandlerFunc {
	return projectStepWith(h, name, func(context.Context, asked, T) (struct{}, error) { return struct{}{}, nil },
		func(ctx context.Context, tx pgx.Tx, a asked, in T, _ struct{}, now time.Time) error {
			return fn(ctx, tx, a, in, now)
		}, names...)
}

// projectStepWith first asks another service, before any transaction opens.
func projectStepWith[T, P any](h customerProjects, name string, ask func(context.Context, asked, T) (P, error), fn func(context.Context, pgx.Tx, asked, T, P, time.Time) error, names ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, append([]string{"id"}, names...)...)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in T
		var proof P
		h.rt.CommandWithPre(w, r, "desk.project."+name+":"+a.id.String()+":"+a.item.String(), &in, func(ctx context.Context) (err error) {
			proof, err = ask(ctx, a, in)
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if err := fn(ctx, tx, a, in, proof, h.rt.Now()); err != nil {
				return domainkit.Change{}, err
			}
			out, err := projects.Read(ctx, tx, a.id, a.who, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "project." + name, TargetType: "customer_project", TargetID: a.id, Changes: map[string]any{"item_id": a.item}}}, err
		})
	}
}

// plain adapts a step that concerns the project as a whole.
func plain[T any](fn func(context.Context, pgx.Tx, ids.ID, ids.ID, T, time.Time) error) func(context.Context, pgx.Tx, asked, T, time.Time) error {
	return func(ctx context.Context, tx pgx.Tx, a asked, in T, now time.Time) error {
		return fn(ctx, tx, a.id, a.who, in, now)
	}
}

// onItem adapts a step that concerns one part of the project.
func onItem[T any](fn func(context.Context, pgx.Tx, ids.ID, ids.ID, ids.ID, T, time.Time) error) func(context.Context, pgx.Tx, asked, T, time.Time) error {
	return func(ctx context.Context, tx pgx.Tx, a asked, in T, now time.Time) error {
		return fn(ctx, tx, a.id, a.item, a.who, in, now)
	}
}

func (h customerProjects) customer(r chi.Router) {
	const base = desk + "/projects"
	const one, works = base + "/{id}", base + "/{id}/works/{item_id}"
	db := h.rt.Pool
	r.Get(base, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		list, err := projects.List(ctx, db, a.who, h.rt.Now())
		return map[string]any{"items": list}, err
	}))
	r.Post(base, func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.Input
		h.rt.Command(w, r, "desk.project.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			id, err := projects.Create(ctx, tx, a.who, in, h.rt.Now())
			if err != nil {
				return domainkit.Change{}, err
			}
			out, err := projects.Read(ctx, tx, id, a.who, h.rt.Now())
			return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "project.create", TargetType: "customer_project", TargetID: id}}, err
		})
	})
	r.Get(one, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		return projects.Read(ctx, db, a.id, a.who, h.rt.Now())
	}, "id"))
	r.Get(one+"/files/{item_id}", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		media, err := projects.FileOf(ctx, db, a.id, a.item, a.who, h.rt.Now())
		return map[string]any{"media_id": media}, err
	}, "id", "item_id"))
	r.Post(one+"/plan", projectStep(h, "plan", plain(projects.Plan)))
	r.Post(one+"/start", projectStep(h, "start", plain(projects.Start)))
	r.Post(one+"/consent", projectStep(h, "consent", plain(projects.Consent)))
	r.Post(one+"/cancel", projectStep(h, "cancel", plain(projects.Cancel)))
	r.Post(one+"/people", projectStep(h, "invite", plain(projects.Invite)))
	r.Post(one+"/people/answer", projectStep(h, "answer_invitation", plain(projects.AnswerInvitation)))
	r.Post(one+"/people/{item_id}/end", projectStep(h, "end_person", func(ctx context.Context, tx pgx.Tx, a asked, _ struct{}, now time.Time) error {
		return projects.EndPerson(ctx, tx, a.id, a.item, a.who, now)
	}, "item_id"))
	r.Post(one+"/changes", projectStep(h, "change", plain(projects.ChangePlan)))
	r.Post(one+"/changes/{item_id}/answer", projectStep(h, "answer_change", onItem(projects.AnswerChange), "item_id"))
	r.Post(one+"/units", projectStep(h, "units", plain(projects.SetUnits)))
	r.Post(one+"/milestones", projectStep(h, "milestones", plain(projects.SetMilestones)))
	r.Post(one+"/milestones/{item_id}/decision", projectStep(h, "decide_milestone", onItem(projects.DecideStage), "item_id"))
	r.Post(one+"/files", projectStep(h, "add_file", plain(projects.AddFile)))
	r.Post(one+"/aftercare", projectStep(h, "plan_aftercare", plain(projects.AddCare)))
	r.Post(one+"/aftercare/{item_id}/done", projectStep(h, "aftercare_done", onItem(projects.DoCare), "item_id"))
	r.Post(one+"/complete", projectStep(h, "complete", func(ctx context.Context, tx pgx.Tx, a asked, in projects.BuiltInput, now time.Time) error {
		if err := projects.Complete(ctx, tx, a.id, a.who, in, now); err != nil {
			return err
		}
		// The project ends even when the property record cannot take the
		// buildings yet. The customer may ask again; an alert watches it.
		purchase, err := projects.Purchase(ctx, tx, a.id)
		if err == nil && purchase != nil {
			h.enter(ctx, tx, *purchase)
		}
		return err
	}))
	r.Post(one+"/units/record", projectStep(h, "record_units", func(ctx context.Context, tx pgx.Tx, a asked, _ struct{}, now time.Time) error {
		p, err := projects.Read(ctx, tx, a.id, a.who, now)
		if err != nil {
			return err
		}
		if p.Role != "CUSTOMER" || p.State != "COMPLETED" || p.Acquisition == nil {
			return apperrors.Conflict("PROJECT_NOT_FINISHED", "Only the customer of a finished project on a purchased place may do this.")
		}
		return projects.Enter(ctx, tx, *p.Acquisition, h.record, now)
	}))
	r.Post(one+"/works", projectStep(h, "propose_works", plain(projects.Propose)))
	r.Post(works+"/approve", projectStep(h, "approve_works", onItem(projects.Approve), "item_id"))
	r.Post(works+"/revoke", projectStep(h, "revoke_works", onItem(projects.Revoke), "item_id"))
	r.Get(works+"/schedule", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		if _, _, err := projects.Mine(ctx, db, a.id, a.item, a.who, h.rt.Now()); err != nil {
			return nil, err
		}
		return h.schedule(ctx, a)
	}, "id", "item_id"))
	r.Post(works+"/schedule", projectStepWith(h, "approve_quantities", func(ctx context.Context, a asked, _ projects.GrantInput) (domainkit.ProjectSchedule, error) {
		return h.schedule(ctx, a)
	}, func(ctx context.Context, tx pgx.Tx, a asked, in projects.GrantInput, s domainkit.ProjectSchedule, now time.Time) error {
		return projects.AcceptSchedule(ctx, tx, a.id, a.item, a.who, in, s, now)
	}, "item_id"))
	r.Get(works+"/handover", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) { return h.handover(ctx, a) }, "id", "item_id"))
	r.Post(works+"/handover", projectStepWith(h, "accept_handover", func(ctx context.Context, a asked, _ projects.GrantInput) (domainkit.ProjectReceipt, error) {
		return h.handover(ctx, a)
	}, func(ctx context.Context, tx pgx.Tx, a asked, in projects.GrantInput, receipt domainkit.ProjectReceipt, now time.Time) error {
		return projects.AcceptHandover(ctx, tx, a.id, a.item, a.who, in, receipt, now)
	}, "item_id"))
	r.Post(works+"/photo", func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.ProjectPhoto
		a, err := customerAsks(r, "id", "item_id")
		if err == nil {
			err = httpx.DecodeJSON(w, r, &in, 2048)
		}
		var link domainkit.VisitLink
		if err == nil {
			var receipt domainkit.ProjectReceipt
			if receipt, err = h.handover(r.Context(), a); err == nil {
				receipt.Acceptance = nil
				link, err = in.Read(requestcontext.WithActor(r.Context(), requestcontext.Actor{}), h.provider, &receipt, h.rt.Now)
			}
		}
		respond(w, r, link, err)
	})
	r.Get(works+"/defects", h.defects)
	r.Post(works+"/defects", h.defects)
	h.charges(r, works)
	h.permissions(r)
	h.occupancy(r)
}

// enter never undoes the step around it.
func (h customerProjects) enter(ctx context.Context, tx pgx.Tx, purchase ids.ID) {
	if err := projects.TryEnter(ctx, tx, purchase, h.record, h.rt.Now()); err != nil {
		h.rt.Log.ErrorContext(ctx, "finished buildings were not entered", "acquisition_id", purchase, "error", err)
	}
}

// schedule asks Professional Services for the reviewed bill of quantities.
func (h customerProjects) schedule(ctx context.Context, a asked) (domainkit.ProjectSchedule, error) {
	var out struct{ Data domainkit.ProjectSchedule }
	_, w, err := projects.Mine(ctx, h.rt.Pool, a.id, a.item, a.who, h.rt.Now())
	if err != nil {
		return out.Data, err
	}
	if h.professionals == nil {
		return out.Data, apperrors.Unavailable("Professional Services is unavailable.")
	}
	path := "/internal/v1/professionals/project-contracts/" + url.PathEscape(w.Contract.String()) + "/schedule"
	if err = h.professionals.Do(requestcontext.WithActor(ctx, requestcontext.Actor{}), httpx.Request{Method: http.MethodGet, Path: path}, &out); err != nil {
		return out.Data, httpx.ToAppError(err)
	}
	if out.Data.Grant.ID != w.ID || out.Data.Grant.Digest != w.Grant.Digest || !out.Data.Valid(h.rt.Now()) {
		return domainkit.ProjectSchedule{}, domainkit.SupplyConflict()
	}
	return out.Data, nil
}

// handover is the accepted one, or what the inspector approved by now.
func (h customerProjects) handover(ctx context.Context, a asked) (domainkit.ProjectReceipt, error) {
	_, w, err := projects.Mine(ctx, h.rt.Pool, a.id, a.item, a.who, h.rt.Now())
	if err != nil {
		return domainkit.ProjectReceipt{}, err
	}
	if w.Receipt != nil {
		return *w.Receipt, nil
	}
	if w.Schedule == nil {
		return domainkit.ProjectReceipt{}, apperrors.Conflict("QUANTITIES_NOT_APPROVED", "Approve the bill of quantities first.")
	}
	return domainkit.ReadProjectHandover(ctx, h.professionals, w.Schedule, h.rt.Now)
}

// defects are kept by Professional Services under the customer's authority,
// also when a representative who may report them speaks.
func (h customerProjects) defects(w http.ResponseWriter, r *http.Request) {
	a, err := customerAsks(r, "id", "item_id")
	var in *domainkit.ProjectDefectInput
	key := ""
	if err == nil && r.Method == http.MethodPost {
		in = &domainkit.ProjectDefectInput{}
		err = httpx.DecodeJSON(w, r, in, domainkit.MaxBody)
		key = "customer-defect-" + in.Reference.String() // a repeated report is one report
	}
	var out domainkit.ProjectDefects
	if err == nil {
		scope, customer, e := projects.DefectScope(r.Context(), h.rt.Pool, a.id, a.item, a.who, h.rt.Now())
		if err = e; err == nil {
			ctx := requestcontext.WithActor(r.Context(), requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: customer})
			out, err = scope.Defects(ctx, h.professionals, in, key, r.URL.Query().Get("before"))
		}
	}
	respond(w, r, out, err)
}

func (h customerProjects) payables(ctx context.Context, a asked, write bool) (domainkit.ProjectPayableRequest, []domainkit.ProjectPayable, error) {
	scope, err := projects.Payable(ctx, h.rt.Pool, a.id, a.item, a.who, write, h.rt.Now())
	if err != nil {
		return scope, nil, err
	}
	list, err := projectpayments.Payables(requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainMarketplace), ID: scope.Sponsor}), h.provider, scope)
	return scope, list, err
}

func (h customerProjects) preview(ctx context.Context, a asked, in projectpayments.Proposal) (projects.ChargePreview, error) {
	var out projects.ChargePreview
	scope, list, err := h.payables(ctx, a, true)
	if err == nil {
		out.Charge, err = projectpayments.Prepare(in, scope, a.who, list, h.rt.Now())
	}
	out.ApprovalDigest = out.Charge.ApprovalDigest()
	return out, err
}

// ProjectChargeApproval is the customer's yes to one exact payment.
type ProjectChargeApproval struct {
	projectpayments.Proposal
	ApprovalDigest string `json:"approval_digest"`
}

func (h customerProjects) charges(r chi.Router, works string) {
	db := h.rt.Pool
	r.Get(works+"/payables", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		_, list, err := h.payables(ctx, a, false)
		return map[string]any{"items": append([]domainkit.ProjectPayable{}, list...)}, err
	}, "id", "item_id"))
	r.Post(works+"/charges/preview", func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, "id", "item_id")
		var in projectpayments.Proposal
		if err == nil {
			err = httpx.DecodeJSON(w, r, &in, domainkit.MaxBody)
		}
		var out projects.ChargePreview
		if err == nil {
			out, err = h.preview(r.Context(), a, in)
		}
		respond(w, r, out, err)
	})
	r.Get(works+"/charges", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		list, err := projects.Charges(ctx, db, a.id, a.item, a.who, h.rt.Now())
		return map[string]any{"items": list}, err
	}, "id", "item_id"))
	r.Post(works+"/charges", func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, "id", "item_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in ProjectChargeApproval
		var preview projects.ChargePreview
		h.rt.CommandWithPre(w, r, "desk.project.approve_charge:"+a.item.String(), &in, func(ctx context.Context) (err error) {
			preview, err = h.preview(ctx, a, in.Proposal)
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			c, err := projects.Authorize(ctx, tx, a.id, a.item, a.who, in.ApprovalDigest, preview, h.rt.Now())
			return domainkit.Change{Status: http.StatusCreated, Body: c, Audit: &audit.Event{Action: "project.approve_charge", TargetType: "project_charge", TargetID: c.ID, Changes: map[string]any{"project_id": a.id, "amount_minor": c.Amount}}}, err
		})
	})
	charge := func(ctx context.Context, r *http.Request, a asked) (domainkit.ProjectCharge, domainkit.ProjectPayableRequest, error) {
		id, err := item(r, "charge_id")
		if err != nil {
			return domainkit.ProjectCharge{}, domainkit.ProjectPayableRequest{}, err
		}
		return projects.Charge(ctx, db, a.id, a.item, id, a.who, h.rt.Now())
	}
	r.Get(works+"/charges/{charge_id}", show(func(ctx context.Context, r *http.Request, a asked) (any, error) {
		c, _, err := charge(ctx, r, a)
		return c, err
	}, "id", "item_id"))
	// Accepted goods or an accepted visit prove that the money may go on.
	r.Get(works+"/charges/{charge_id}/release-proof", show(func(ctx context.Context, r *http.Request, a asked) (any, error) {
		c, _, err := charge(ctx, r, a)
		if err != nil {
			return nil, err
		}
		scope, list, err := h.payables(ctx, a, true)
		if err != nil {
			return nil, err
		}
		return projectpayments.AcceptedReleaseProof(c, scope, list)
	}, "id", "item_id"))
}

// occupancy is the customer's side of a change of who lives in a rented place.
func (h customerProjects) occupancy(r chi.Router) {
	const base = desk + "/occupancy-changes"
	r.Get(base, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		list, err := projects.Occupancies(ctx, h.rt.Pool, a.who)
		return map[string]any{"items": list}, err
	}))
	r.Post(base, func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.OccupancyInput
		h.rt.Command(w, r, "desk.occupancy.ask", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.AskOccupancy(ctx, tx, a.who, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "occupancy_change.asked", TargetType: "occupancy_change", TargetID: out.ID}}, err
		})
	})
	r.Post(base+"/{id}/withdraw", func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, "id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.VersionInput
		h.rt.Command(w, r, "desk.occupancy.withdraw:"+a.id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.WithdrawOccupancy(ctx, tx, a.id, a.who, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "occupancy_change.withdrawn", TargetType: "occupancy_change", TargetID: a.id}}, err
		})
	})
	r.Post(base+"/{id}/agree", func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, "id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.OccupancyAgreement
		h.rt.Command(w, r, "desk.occupancy.agree:"+a.id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.AgreeOccupancy(ctx, tx, a.id, a.who, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "occupancy_change.answered_by_joining", TargetType: "occupancy_change", TargetID: a.id, Changes: map[string]any{"decision": in.Decision}}}, err
		})
	})
}

func (h customerProjects) permissions(r chi.Router) {
	const base = desk + "/works-permissions"
	r.Get(base, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
		list, err := projects.Permissions(ctx, h.rt.Pool, a.who)
		return map[string]any{"items": list}, err
	}))
	r.Post(base, func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.PermissionInput
		h.rt.Command(w, r, "desk.works_permission.ask", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.AskPermission(ctx, tx, a.who, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "works_permission.asked", TargetType: "works_permission", TargetID: out.ID}}, err
		})
	})
	r.Post(base+"/{id}/withdraw", func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, "id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.VersionInput
		h.rt.Command(w, r, "desk.works_permission.withdraw:"+a.id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.WithdrawPermission(ctx, tx, a.id, a.who, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "works_permission.withdrawn", TargetType: "works_permission", TargetID: a.id}}, err
		})
	})
}

// site serves the contractor and the inspector of one contract. They act in
// Professional Services, which signs who they are.
func (h customerProjects) site(r chi.Router) {
	const base = desk + "/sites/{id}"
	who := func(r *http.Request) (account, contract ids.ID, err error) {
		if account, err = person(r, platform.DomainProfessionalServices); err == nil {
			contract, err = pathID(r)
		}
		return account, contract, err
	}
	r.Get(base, func(w http.ResponseWriter, r *http.Request) {
		account, contract, err := who(r)
		var out projects.Site
		if err == nil {
			out, err = projects.ReadSite(r.Context(), h.rt.Pool, contract, account, h.rt.Now())
		}
		respond(w, r, out, err)
	})
	r.Get(base+"/files/{item_id}", func(w http.ResponseWriter, r *http.Request) {
		account, contract, err := who(r)
		var file, media ids.ID
		if err == nil {
			file, err = item(r, "item_id")
		}
		if err == nil {
			media, err = projects.SiteFile(r.Context(), h.rt.Pool, contract, file, account, h.rt.Now())
		}
		respond(w, r, map[string]any{"media_id": media}, err)
	})
	r.Post(base, func(w http.ResponseWriter, r *http.Request) {
		account, contract, err := who(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.SiteReport
		h.rt.Command(w, r, "desk.site:"+contract.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if err := projects.ReportSite(ctx, tx, contract, account, in, h.rt.Now()); err != nil {
				return domainkit.Change{}, err
			}
			out, err := projects.ReadSite(ctx, tx, contract, account, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "project.site_report", TargetType: "project_contract", TargetID: contract, Changes: map[string]any{"action": in.Action}}}, err
		})
	})
}

// source answers the services that must not act without the customer's own
// current approval. Each question is checked against the stored records now.
func (h customerProjects) source(r chi.Router) {
	const base = domainkit.CustomerProjects + "/project-authorizations/{id}"
	grants := r.With(serviceauth.RequireCaller(platform.ProfessionalServicesService))
	grants.Get(base, read(func(ctx context.Context, id ids.ID) (any, error) {
		return projects.Grant(ctx, h.rt.Pool, id, h.rt.Now())
	}))
	grants.Get(base+"/defect-authority", read(func(ctx context.Context, id ids.ID) (any, error) {
		return projects.Defects(ctx, h.rt.Pool, id, h.rt.Now())
	}))
	grants.Get(base+"/schedule", func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		var out domainkit.ProjectSchedule
		if err == nil {
			out, err = projects.ApprovedSchedule(r.Context(), h.rt.Pool, id, r.URL.Query().Get("digest"), h.rt.Now())
		}
		respond(w, r, out, err)
	})
	r.With(serviceauth.RequireCaller(platform.ArtisanService)).Get(domainkit.ProjectPaymentsAwaited+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if p, _ := serviceauth.PrincipalFrom(r.Context()); err == nil && p.Delegation.HasActor() {
			err = apperrors.PermissionDenied("The service asks for itself.")
		}
		var list []domainkit.ProjectCharge
		if err == nil {
			list, err = projects.AwaitingSeller(r.Context(), h.rt.Pool, id, h.rt.Now())
		}
		respond(w, r, map[string]any{"items": list}, err)
	})
	r.With(serviceauth.RequireCaller(platform.ArtisanService, platform.PaymentService)).Get(base+"/charges/{charge_id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		var charge, customer ids.ID
		if err == nil {
			charge, err = item(r, "charge_id")
		}
		if err == nil {
			customer, err = ids.ParseV7(r.URL.Query().Get("sponsor_id"))
			if err != nil {
				err = apperrors.InvalidRequest("Name the sponsor.")
			}
		}
		if err == nil {
			// Payment speaks for the payer; a supplier never does.
			p, _ := serviceauth.PrincipalFrom(r.Context())
			d := p.Delegation
			if p.Service == platform.PaymentService && (d.ActorDomain != platform.DomainMarketplace || d.ActorID != customer) || p.Service == platform.ArtisanService && d.HasActor() {
				err = apperrors.PermissionDenied("This payment is not approved for this caller.")
			}
		}
		var out projectpayments.AuthorizedCharge
		if err == nil {
			out, err = projects.AuthorizedCharge(r.Context(), h.rt.Pool, id, charge, customer, r.URL.Query().Get("digest"), h.rt.Now())
		}
		respond(w, r, out, err)
	})
}

// holder is the caller of a workspace route. find checks, inside the command,
// that the workspace still speaks for a place.
func (h propertyClaims) holder(w http.ResponseWriter, r *http.Request) (account ids.ID, find func(context.Context) (projects.Holder, error), ok bool) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return ids.Nil, nil, false
	}
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return ids.Nil, nil, false
	}
	return who.AccountID, func(ctx context.Context) (projects.Holder, error) {
		c, err := h.seller(ctx, who, workspace)
		return projects.Holder{Account: c.Account, Org: c.Org}, err
	}, true
}

// mountWorksPermissions lets an owner or a company answer a tenant who asks
// to do works in their place.
func (h propertyClaims) mountWorksPermissions(r chi.Router) {
	const base = Prefix + "/workspaces/{id}/works-permissions"
	r.Get(base, func(w http.ResponseWriter, r *http.Request) {
		_, find, ok := h.holder(w, r)
		if !ok {
			return
		}
		place, err := find(r.Context())
		var list []projects.Permission
		if err == nil {
			list, err = projects.HolderPermissions(r.Context(), h.rt.Pool, place)
		}
		respond(w, r, map[string]any{"items": list}, err)
	})
	r.Get(base+"/{permission_id}/files/{position}", func(w http.ResponseWriter, r *http.Request) {
		_, find, ok := h.holder(w, r)
		if !ok {
			return
		}
		id, err := item(r, "permission_id")
		n, bad := strconv.Atoi(chi.URLParam(r, "position"))
		if err == nil && bad != nil {
			err = apperrors.InvalidRequest("Name a file by its position, from 0.")
		}
		var place projects.Holder
		if err == nil {
			place, err = find(r.Context())
		}
		source := string(platform.DomainIndividualOwner)
		if !place.Org.IsZero() {
			source = string(platform.DomainBusinessOperations)
		}
		var media ids.ID
		if err == nil {
			media, err = projects.PermissionFiles(r.Context(), h.rt.Pool, id, place, n)
		}
		var link any
		if err == nil {
			link, err = h.files.link(r.Context(), source, media, "WORKS_PERMISSION")
		}
		respond(w, r, link, err)
	})
	r.Post(base+"/{permission_id}/answer", func(w http.ResponseWriter, r *http.Request) {
		account, find, ok := h.holder(w, r)
		if !ok {
			return
		}
		id, err := item(r, "permission_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.PermissionAnswer
		var place projects.Holder
		h.rt.CommandWithPre(w, r, "works_permission.answer:"+id.String(), &in, func(ctx context.Context) (err error) {
			place, err = find(ctx)
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.AnswerPermission(ctx, tx, id, account, place, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "works_permission.answered", TargetType: "works_permission", TargetID: id, Changes: map[string]any{"decision": in.Decision}}}, err
		})
	})
}

// mountOccupancy lets the holder decide who may live in a rented place.
func (h propertyClaims) mountOccupancy(r chi.Router) {
	const base = Prefix + "/workspaces/{id}/occupancy-changes"
	r.Get(base, func(w http.ResponseWriter, r *http.Request) {
		_, find, ok := h.holder(w, r)
		if !ok {
			return
		}
		place, err := find(r.Context())
		var list []projects.Occupancy
		if err == nil {
			list, err = projects.HolderOccupancies(r.Context(), h.rt.Pool, place)
		}
		respond(w, r, map[string]any{"items": list}, err)
	})
	r.Post(base+"/{change_id}/answer", func(w http.ResponseWriter, r *http.Request) {
		account, find, ok := h.holder(w, r)
		if !ok {
			return
		}
		id, err := item(r, "change_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in projects.OccupancyAnswer
		var place projects.Holder
		h.rt.CommandWithPre(w, r, "occupancy.answer:"+id.String(), &in, func(ctx context.Context) (err error) {
			place, err = find(ctx)
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := projects.AnswerOccupancy(ctx, tx, id, account, place, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "occupancy_change.answered", TargetType: "occupancy_change", TargetID: id, Changes: map[string]any{"decision": in.Decision}}}, err
		})
	})
}
