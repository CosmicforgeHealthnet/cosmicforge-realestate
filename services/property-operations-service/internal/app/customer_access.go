package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/relations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// passChange notes the step and makes Marketplace read the customer again.
// The code itself is in no event and no audit entry.
func passChange(ctx context.Context, rt *domainkit.Runtime, status int, body any, v relations.Pass, customer ids.ID, side, action string) (domainkit.Change, error) {
	out := domainkit.Change{Status: status, Body: body, Audit: &audit.Event{Action: "access." + strings.ToLower(action), TargetType: "access_pass", TargetID: v.ID, Changes: map[string]any{"side": side, "state": v.State}}}
	var err error
	out.Events, err = customerChanged(ctx, rt, v.ID, customer)
	return out, err
}

// mountCustomerAccess serves the customer's side through Marketplace.
func mountCustomerAccess(r chi.Router, rt *domainkit.Runtime, codes relations.Codes) {
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), serviceauth.RequireCaller(platform.MarketplaceService), httpx.MaxBody(domainkit.MaxBody))
		const base = desk + "/access"
		me := func(who ids.ID) relations.Party { return relations.Party{Side: relations.Customer, Actor: who} }
		r.Get(base, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			list, err := relations.Passes(ctx, rt.Pool, me(a.who), ids.Nil, rt.Now())
			return map[string]any{"items": list}, err
		}))
		r.Get(base+"/{id}", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			return relations.FindPass(ctx, rt.Pool, me(a.who), a.id, rt.Now())
		}, "id"))
		// The code is not kept in the answers that a repeated request reads.
		r.Post(base+"/{id}/code", show(func(ctx context.Context, _ *http.Request, a asked) (out any, err error) {
			err = database.WithTx(ctx, rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
				v, err := relations.OpenCode(ctx, tx, me(a.who), codes, a.id, rt.Now())
				out = v
				return err
			})
			return out, err
		}, "id"))
		r.Post(base+"/{id}/steps", func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r, "id")
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.PassStep
			rt.Command(w, r, "access.step:"+a.id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				v, customer, err := relations.StepPass(ctx, tx, me(a.who), a.id, in, rt.Now())
				if err != nil {
					return domainkit.Change{}, err
				}
				return passChange(ctx, rt, http.StatusOK, v, v, customer, relations.Customer, in.Action)
			})
		})
		r.Post(desk+"/financing-status", func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.Financing
			rt.Command(w, r, "financing.status", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				out, err := relations.TellFinancing(ctx, tx, a.who, in, rt.Now())
				return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "financing.status_told", TargetType: "financing_request", TargetID: in.Request, Changes: map[string]any{"status": in.Status}}}, err
			})
		})
	})
}

// mountHolderAccess serves who operates the locks: the owner, or staff whose
// company lets them manage the property.
func (h propertyClaims) mountHolderAccess(r chi.Router, listed func(capability string, read func(ctx context.Context, p relations.Party, property ids.ID) (any, error)) http.HandlerFunc) {
	const base = Prefix + "/workspaces/{id}/customer-access"
	r.Get(base, listed("pms:read", func(ctx context.Context, p relations.Party, property ids.ID) (any, error) {
		list, err := relations.Passes(ctx, h.rt.Pool, p, property, h.rt.Now())
		return map[string]any{"items": list}, err
	}))
	r.Get(Prefix+"/workspaces/{id}/financing-statuses", listed("pms:read", func(ctx context.Context, p relations.Party, property ids.ID) (any, error) {
		list, err := relations.Financings(ctx, h.rt.Pool, p, property)
		return map[string]any{"items": list}, err
	}))
	r.Get(base+"/{pass_id}", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "pass_id")
		var p relations.Party
		if err == nil {
			p, err = party(r.Context())
		}
		var out relations.Pass
		if err == nil {
			out, err = relations.FindPass(r.Context(), h.rt.Pool, p, id, h.rt.Now())
		}
		if err == nil {
			err = may(r.Context(), p, "pms:read", out.Property)
		}
		respond(w, r, out, err)
	})
	r.Post(base, func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		var in relations.PassInput
		var p relations.Party
		h.rt.CommandWithPre(w, r, "access.give", &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			if in.Property, err = h.originProperty(ctx, p, in.Property); err != nil {
				return err
			}
			return may(ctx, p, "pms:write", in.Property)
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			v, customer, err := relations.GivePass(ctx, tx, p, h.personal, in, h.rt.Now())
			if err != nil {
				return domainkit.Change{}, err
			}
			return passChange(ctx, h.rt, http.StatusCreated, v, v, customer, relations.Holder, "ISSUED")
		})
	})
	r.Post(base+"/{pass_id}/steps", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "pass_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in relations.PassStep
		var p relations.Party
		h.rt.CommandWithPre(w, r, "access.step:"+id.String(), &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			v, err := relations.FindPass(ctx, h.rt.Pool, p, id, h.rt.Now())
			if err == nil {
				err = may(ctx, p, "pms:write", v.Property)
			}
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			v, customer, err := relations.StepPass(ctx, tx, p, id, in, h.rt.Now())
			if err != nil {
				return domainkit.Change{}, err
			}
			return passChange(ctx, h.rt, http.StatusOK, v, v, customer, relations.Holder, in.Action)
		})
	})
}

// sweepAccess ends the access of everybody whose visit, stay or lease ended.
func sweepAccess(rt *domainkit.Runtime) func(context.Context) error {
	return func(ctx context.Context) error {
		return database.WithTx(ctx, rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			ended, err := relations.EndPasses(ctx, tx, rt.Now())
			for pass, customer := range ended {
				list, e := customerChanged(ctx, rt, pass, customer)
				err = errors.Join(err, e)
				for _, v := range list {
					err = errors.Join(err, rt.Outbox.Add(ctx, tx, v))
				}
			}
			return err
		})
	}
}

// mountCustomerDeals serves progress, shared files and remedies to the
// customer of a deal, through Marketplace.
func mountCustomerDeals(r chi.Router, rt *domainkit.Runtime) {
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), serviceauth.RequireCaller(platform.MarketplaceService), httpx.MaxBody(domainkit.MaxBody))
		r.Get(desk+"/deals/{source}/{kind}/{id}", show(func(ctx context.Context, r *http.Request, a asked) (any, error) {
			return relations.DealProgress(ctx, rt.Pool, a.who, relations.Deal{Source: chi.URLParam(r, "source"), Kind: chi.URLParam(r, "kind"), Record: a.id}, rt.Now())
		}, "id"))
		// Marketplace makes the link: the holder shared the file with it.
		r.Post(desk+"/deal-files/{id}/read", show(func(ctx context.Context, _ *http.Request, a asked) (out any, err error) {
			err = database.WithTx(ctx, rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
				media, err := relations.ReadDealFile(ctx, tx, a.who, a.id, rt.Now())
				out = map[string]any{"media_id": media}
				return err
			})
			return out, err
		}, "id"))
		r.Get(desk+"/viewing-slots/{id}", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			list, err := relations.Slots(ctx, rt.Pool, a.id)
			return map[string]any{"items": list}, err
		}, "id"))
		me := func(who ids.ID) relations.Party { return relations.Party{Side: relations.Customer, Actor: who} }
		const base = desk + "/remedies"
		r.Get(base, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			list, err := relations.Remedies(ctx, rt.Pool, me(a.who), ids.Nil)
			return map[string]any{"items": list}, err
		}))
		r.Get(base+"/{id}", show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			return relations.FindRemedy(ctx, rt.Pool, me(a.who), a.id)
		}, "id"))
		r.Post(base, func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.RemedyInput
			rt.Command(w, r, "remedy.ask", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				v, err := relations.AskRemedy(ctx, tx, me(a.who), in, rt.Now())
				if err != nil {
					return domainkit.Change{}, err
				}
				return remedyChange(ctx, rt, http.StatusCreated, v, a.who, relations.Customer, "asked")
			})
		})
		r.Post(base+"/{id}/steps", func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r, "id")
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.RemedyStep
			rt.Command(w, r, "remedy.step:"+a.id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				v, customer, err := relations.StepRemedy(ctx, tx, me(a.who), a.id, in, rt.Now())
				if err != nil {
					return domainkit.Change{}, err
				}
				return remedyChange(ctx, rt, http.StatusOK, v, customer, relations.Customer, in.Action)
			})
		})
	})
}

func remedyChange(ctx context.Context, rt *domainkit.Runtime, status int, v relations.Remedy, customer ids.ID, side, action string) (domainkit.Change, error) {
	out := domainkit.Change{Status: status, Body: v, Audit: &audit.Event{Action: "remedy." + strings.ToLower(action), TargetType: "remedy", TargetID: v.ID, Changes: map[string]any{"side": side, "state": v.State}}}
	var err error
	out.Events, err = customerChanged(ctx, rt, v.ID, customer)
	return out, err
}

// mountHolderDeals lets the owner, or staff of the company, share files with
// a customer and answer a remedy.
func (h propertyClaims) mountHolderDeals(r chi.Router, listed func(capability string, read func(ctx context.Context, p relations.Party, property ids.ID) (any, error)) http.HandlerFunc) {
	const files, remedies = Prefix + "/workspaces/{id}/customer-files", Prefix + "/workspaces/{id}/remedies"
	r.Get(files, listed("pms:read", func(ctx context.Context, p relations.Party, property ids.ID) (any, error) {
		list, err := relations.SharedDealFiles(ctx, h.rt.Pool, p, property)
		return map[string]any{"items": list}, err
	}))
	r.Get(remedies, listed("pms:read", func(ctx context.Context, p relations.Party, property ids.ID) (any, error) {
		list, err := relations.Remedies(ctx, h.rt.Pool, p, property)
		return map[string]any{"items": list}, err
	}))
	r.Get(Prefix+"/workspaces/{id}/construction-files/{file_id}", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "file_id")
		var p relations.Party
		if err == nil {
			p, err = party(r.Context())
		}
		var f relations.BuildingFile
		if err == nil {
			f, err = relations.FindBuildingFile(r.Context(), h.rt.Pool, p, id)
		}
		if err == nil {
			err = may(r.Context(), p, "pms:read", f.Property)
		}
		var out any
		if err == nil {
			out, err = h.files.link(r.Context(), f.Source, f.Media, "construction-record")
		}
		respond(w, r, out, err)
	})
	r.Post(files, func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		var in relations.DealFileInput
		var p relations.Party
		h.rt.CommandWithPre(w, r, "customer_file.share", &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			if in.Property, err = h.originProperty(ctx, p, in.Property); err != nil {
				return err
			}
			if err = may(ctx, p, "pms:write", in.Property); err != nil {
				return err
			}
			side, err := h.files.of(p.Domain())
			if err != nil {
				return err
			}
			ctx = holderMediaContext(ctx, side, p)
			if err = side.VerifyEvidence(ctx, p.Uploader(), []ids.ID{in.Media}); err != nil {
				return err
			}
			return side.ShareMediaWith(ctx, in.Media, platform.MarketplaceService)
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			v, customer, err := relations.ShareDealFile(ctx, tx, p, in, h.rt.Now())
			return h.fileChange(ctx, http.StatusCreated, v, customer, "shared", err)
		})
	})
	r.Post(files+"/{file_id}/withdraw", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "file_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct{}
		var p relations.Party
		h.rt.CommandWithPre(w, r, "customer_file.withdraw:"+id.String(), &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			f, err := relations.SharedDealFile(ctx, h.rt.Pool, p, id)
			if err == nil {
				err = may(ctx, p, "pms:write", f.Property)
			}
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			v, customer, err := relations.WithdrawDealFile(ctx, tx, p, id, h.rt.Now())
			return h.fileChange(ctx, http.StatusOK, v, customer, "withdrawn", err)
		})
	})
	r.Post(remedies+"/{remedy_id}/steps", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "remedy_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in relations.RemedyStep
		var p relations.Party
		h.rt.CommandWithPre(w, r, "remedy.step:"+id.String(), &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			v, err := relations.FindRemedy(ctx, h.rt.Pool, p, id)
			if err == nil {
				err = may(ctx, p, "pms:write", v.Property)
			}
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			v, customer, err := relations.StepRemedy(ctx, tx, p, id, in, h.rt.Now())
			if err != nil {
				return domainkit.Change{}, err
			}
			return remedyChange(ctx, h.rt, http.StatusOK, v, customer, relations.Holder, in.Action)
		})
	})
}

func (h propertyClaims) fileChange(ctx context.Context, status int, v relations.DealFile, customer ids.ID, action string, err error) (domainkit.Change, error) {
	if err != nil {
		return domainkit.Change{}, err
	}
	out := domainkit.Change{Status: status, Body: v, Audit: &audit.Event{Action: "customer_file." + action, TargetType: "customer_file", TargetID: v.ID, Changes: map[string]any{"category": v.Category}}}
	out.Events, err = customerChanged(ctx, h.rt, v.ID, customer)
	return out, err
}
