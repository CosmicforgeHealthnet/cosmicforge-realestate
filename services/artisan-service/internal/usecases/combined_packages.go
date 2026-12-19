package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func mixedChanged() error {
	return apperrors.Conflict("PACKAGE_CHANGED", "Refresh the package, product availability and installation slot.")
}
func mixedError(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return mixedChanged()
	}
	return e
}

type mixedChecks struct{ goods, work saleChecks }

func (s *svc) checkMixed(ctx context.Context, p domainkit.MixedPackage) (mixedChecks, error) {
	var c mixedChecks
	var e error
	c.goods, e = s.verifySale(ctx, domainkit.CommerceQuote{Lines: []domainkit.QuotedLine{p.Goods}, Expires: s.rt.Now().Add(10 * time.Minute)})
	if e != nil {
		return c, e
	}
	if p.Equipment != nil {
		var needed bool
		if e = s.rt.Pool.QueryRow(ctx, "SELECT operator_required FROM vendor_equipment WHERE id=$1 AND product_id=$2", p.Equipment.Equipment, p.Goods.Product).Scan(&needed); e != nil {
			return c, mixedError(e)
		}
		if needed {
			if len(c.goods.scopes) != 1 {
				return c, mixedChanged()
			}
			if _, e = s.activeCover(ctx, c.goods.scopes[0].Category, "EQUIPMENT", nil); e != nil {
				return c, e
			}
		}
	}
	scope, e := getBookingScope(ctx, s.rt.Pool, p.Service.ID, p.Service.Version, false)
	if e != nil {
		return c, e
	}
	if len(c.goods.scopes) != 1 || (p.Partnership == nil && (scope.Workspace != c.goods.scopes[0].Workspace || scope.LegalProof != c.goods.scopes[0].LegalProof)) ||
		p.Partnership != nil && (scope.Workspace == c.goods.scopes[0].Workspace || scope.LegalProof == c.goods.scopes[0].LegalProof) {
		return c, mixedChanged()
	}
	c.work, e = s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, s.rt.Now().AddDate(1, 0, 0)}, Role)
	return c, e
}
func (c mixedChecks) lock(ctx context.Context, tx pgx.Tx, p *domainkit.MixedPackage, create bool) error {
	if e := c.goods.lockNewSale(ctx, tx, domainkit.CommerceQuote{Lines: []domainkit.QuotedLine{p.Goods}}); e != nil {
		return e
	}
	scope, e := getBookingScope(ctx, tx, p.Service.ID, p.Service.Version, true)
	if e != nil {
		return e
	}
	if scope != c.work.scopes[0] || !c.goods.validUntil.After(time.Now()) || !c.work.validUntil.After(time.Now()) {
		return mixedChanged()
	}
	if p.Equipment != nil {
		return lockOperatorPackage(ctx, tx, p, create)
	}
	line, e := quoteProduct(ctx, tx, p.Goods.CommerceLine, nil)
	if e != nil {
		return e
	}
	rows, e := tx.Query(ctx, publicOfferings+" AND s.id=$1 AND s.version=$2", p.Service.ID, p.Service.Version)
	if e != nil {
		return e
	}
	offer, e := pgx.CollectExactlyOneRow(rows, scanPublicService)
	if e != nil {
		return mixedError(e)
	}
	if !fixedVisit(offer, false) || offer.Crew > 1 && scope.Requirement != "BUSINESS_REGISTRATION" || offer.Currency != "NGN" || offer.Rate > 9000000000000000 || line.Amount <= 0 || line.Amount > 9000000000000000 {
		return mixedChanged()
	}
	if !create && (!reflect.DeepEqual(line, p.Goods) || !reflect.DeepEqual(offer, p.Service)) {
		return mixedChanged()
	}
	p.Goods, p.Service = line, offer
	return nil
}

func (s *svc) createMixedPackage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Maintenance bool                   `json:"maintenance,omitempty"`
		Equipment   *ids.ID                `json:"equipment_id,omitempty"`
		Installer   *ids.ID                `json:"installer_workspace_id,omitempty"`
		WorkTerms   string                 `json:"installation_terms,omitempty"`
		Workspace   ids.ID                 `json:"workspace_id"`
		Previous    *ids.ID                `json:"previous_id,omitempty"`
		Name        string                 `json:"name"`
		Terms       string                 `json:"cancellation_terms"`
		Goods       domainkit.CommerceLine `json:"goods"`
		Service     ids.ID                 `json:"service_id"`
		Revision    int64                  `json:"service_version"`
	}
	var c mixedChecks
	var p domainkit.MixedPackage
	pre := func(ctx context.Context) error {
		if !jobText(in.Name) || len(in.Name) > 150 || !jobText(in.Terms) || !validStockQuantity(in.Goods.Quantity, in.Goods.Unit) || in.Goods.RequestedQuantity != "" || in.Goods.RequestedUnit != "" {
			return apperrors.InvalidRequest("Specify a package name, cancellation and refund terms, a stock quantity and service.")
		}
		if e := financeOwner(ctx, s.rt.Pool, in.Workspace); e != nil {
			return e
		}
		p = domainkit.MixedPackage{ID: ids.New(), Version: 1, Name: in.Name, Cancellation: in.Terms, Dependency: "COLLECT_BEFORE_INSTALL", Goods: domainkit.QuotedLine{CommerceLine: in.Goods}, Service: domainkit.PublicService{ID: in.Service, Version: in.Revision}}
		if in.Maintenance {
			if in.Equipment != nil {
				return mixedChanged()
			}
			p.Dependency = "COLLECT_BEFORE_MAINTENANCE"
		}
		if in.Equipment != nil {
			if in.Equipment.ValidateV7() != nil || in.Goods.Quantity != "1" || in.Goods.Unit != "PIECE" {
				return mixedChanged()
			}
			p.Equipment = &domainkit.OperatorOffer{Equipment: *in.Equipment}
			p.Dependency = "OPERATOR_BEFORE_HIRE"
		}
		if in.Installer != nil {
			if in.Installer.ValidateV7() != nil || *in.Installer == in.Workspace || !jobText(in.WorkTerms) || in.WorkTerms == in.Terms {
				return mixedChanged()
			}
			if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
				return e
			}
			p.Partnership = &domainkit.PackagePartnership{Terms: in.WorkTerms}
		} else if in.WorkTerms != "" {
			return mixedChanged()
		}
		var e error
		c, e = s.checkMixed(ctx, p)
		if e != nil {
			return e
		}
		if c.goods.scopes[0].Workspace != in.Workspace || in.Installer != nil && c.work.scopes[0].Workspace != *in.Installer {
			return mixedChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "combined.package.create", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := financeOwner(ctx, tx, in.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if e := c.lock(ctx, tx, &p, true); e != nil {
			return domainkit.Change{}, e
		}
		if in.Previous != nil {
			e := tx.QueryRow(ctx, `SELECT version+1 FROM provider_mixed_packages WHERE id=$1 AND workspace_id=$2 AND published_at IS NOT NULL FOR SHARE`, in.Previous, in.Workspace).Scan(&p.Version)
			if e != nil {
				return domainkit.Change{}, mixedError(e)
			}
		}
		installer, e := partnershipNames(ctx, tx, c, &p)
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO provider_mixed_packages(id,workspace_id,product_id,service_id,created_by,previous_id,version,snapshot)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, p.ID, in.Workspace, p.Goods.Product, p.Service.ID, domainkit.ActorID(ctx), in.Previous, p.Version, p)
		if e == nil && tag.RowsAffected() != 1 {
			e = mixedChanged()
		}
		if e == nil && p.Partnership != nil {
			_, e = tx.Exec(ctx, `INSERT INTO provider_package_partners(package_id,installer,installer_owner,seller_verification,installer_verification,terms_digest)
 VALUES($1,$2,$3,$4,$5,$6)`, p.ID, *in.Installer, installer, c.goods.scopes[0].LegalProof, c.work.scopes[0].LegalProof, p.Partnership.Digest)
		}
		return domainkit.Change{Status: 201, Body: p, Audit: &audit.Event{Action: "combined.package.create", TargetType: "mixed_package", TargetID: p.ID}}, e
	})
}

func (s *svc) publishMixedPackage(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Version int64 `json:"version"`
	}
	var c mixedChecks
	var p domainkit.MixedPackage
	pre := func(ctx context.Context) error {
		err := s.rt.Pool.QueryRow(ctx, `SELECT snapshot FROM provider_mixed_packages WHERE id=$1 AND created_by=$2 AND version=$3 AND published_at IS NULL`, id, domainkit.ActorID(ctx), in.Version).Scan(&p)
		if err != nil {
			return mixedError(err)
		}
		c, err = s.checkMixed(ctx, p)
		return err
	}
	s.rt.CommandWithPre(w, r, "combined.package.publish", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := c.lock(ctx, tx, &p, false); err != nil {
			return domainkit.Change{}, err
		}
		if p.Partnership != nil {
			if e := requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			if e := checkPartnership(ctx, tx, p.ID, p.Partnership.Digest, c.work.scopes[0], &c.goods.scopes[0], true); e != nil {
				return domainkit.Change{}, e
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE provider_mixed_packages SET published_at=clock_timestamp() WHERE id=$1 AND created_by=$2 AND version=$3 AND published_at IS NULL`, id, domainkit.ActorID(ctx), in.Version)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, mixedChanged()
		}
		err = s.emit(ctx, tx, "artisan.package.published.v1", "mixed_package", id, map[string]any{"id": id, "version": in.Version})
		return domainkit.Change{Body: p, Audit: &audit.Event{Action: "combined.package.publish", TargetType: "mixed_package", TargetID: id}}, err
	})
}

const activeMixed = ` p.published_at IS NOT NULL AND (NOT (p.snapshot ? 'partnership') OR EXISTS(
 SELECT FROM provider_package_partner_status a JOIN provider_workspaces w ON w.id=a.installer AND w.created_by=a.installer_owner AND w.closed_at IS NULL
 WHERE a.package_id=p.id AND a.state='ACCEPTED' AND a.terms_digest=p.snapshot#>>'{partnership,terms_digest}')) AND NOT EXISTS(SELECT FROM provider_mixed_packages n WHERE n.previous_id=p.id AND n.published_at IS NOT NULL) `

func (s *svc) mixedPackages(public bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if public {
			if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
				domainkit.Fail(w, r, commitmentMissing())
				return
			}
			goodsAccess := strings.Replace(saleScopeSQL, "$1::uuid[]", "ARRAY[item.product_id]", 1)
			s.privatePage(w, r, `SELECT p.id,p.snapshot FROM provider_mixed_packages p CROSS JOIN LATERAL (SELECT p.product_id,p.service_id,p.snapshot) item WHERE $1::uuid IS NOT NULL AND ($2::uuid IS NULL OR p.id<$2) AND `+activeMixed+`
 AND EXISTS(SELECT FROM vendor_products v WHERE v.id=p.product_id AND v.state='PUBLISHED' AND v.version=(p.snapshot->'goods'->>'product_version')::bigint)
 AND (NOT (p.snapshot ? 'equipment') OR EXISTS(SELECT FROM vendor_equipment eq JOIN vendor_warehouses wh ON wh.id=eq.warehouse_id WHERE eq.id=(p.snapshot#>>'{equipment,equipment_id}')::uuid AND eq.product_id=p.product_id AND eq.state='SAFE' AND eq.inspection_until>now() AND wh.closed_at IS NULL))
 AND EXISTS(`+goodsAccess+`) AND EXISTS(`+publicOfferings+` AND s.id=item.service_id AND s.version=(item.snapshot->'service'->>'version')::bigint)
 AND (p.snapshot ? 'partnership' OR (SELECT count(DISTINCT g.role) FROM provider_role_grants g WHERE g.workspace_id=p.workspace_id AND g.state='ACTIVE')=2) ORDER BY p.id DESC LIMIT 51`)
			return
		}
		workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
			return
		}
		s.privatePage(w, r, `SELECT p.id,p.snapshot||jsonb_build_object('published_at',p.published_at,'partnership_state',a.state)
 FROM provider_mixed_packages p LEFT JOIN provider_package_partner_status a ON a.package_id=p.id
 WHERE ((p.created_by=$1 AND p.workspace_id=$3) OR (a.installer_owner=$1 AND a.installer=$3)) AND ($2::uuid IS NULL OR p.id<$2) ORDER BY p.id DESC LIMIT 51`, workspace)
	}
}

func (s *svc) mixedQuote(w http.ResponseWriter, r *http.Request) {
	var in domainkit.MixedQuoteRequest
	var roster string
	var p domainkit.MixedPackage
	var c mixedChecks
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, in.Buyer) || in.Checkout.ValidateV7() != nil {
			return commitmentMissing()
		}
		e := s.rt.Pool.QueryRow(ctx, "SELECT snapshot FROM provider_mixed_packages p WHERE p.id=$1 AND p.version=$2 AND "+activeMixed, in.Package, in.Version).Scan(&p)
		if e != nil {
			return mixedError(e)
		}
		if p.Equipment != nil {
			return mixedChanged()
		}
		c, e = s.checkMixed(ctx, p)
		if e == nil && p.Service.Crew > 1 {
			roster, e = s.reviewInstallationCrew(ctx, in.Slot, p.Service)
		}
		return e
	}
	s.rt.CommandWithPre(w, r, "combined.quote", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := c.lock(ctx, tx, &p, false); e != nil {
			return domainkit.Change{}, e
		}
		if p.Partnership != nil {
			if e := checkPartnership(ctx, tx, p.ID, p.Partnership.Digest, c.work.scopes[0], &c.goods.scopes[0], true); e != nil {
				return domainkit.Change{}, e
			}
		}
		if !slices.Contains(p.Service.PropertyTypes, in.Property) {
			return domainkit.Change{}, mixedChanged()
		}
		q := domainkit.CommerceQuote{ID: ids.New(), Checkout: in.Checkout, Kind: "SUPPLY_AND_INSTALL", Currency: "NGN", Lines: []domainkit.QuotedLine{p.Goods}, Amount: p.Goods.Amount, Expires: s.rt.Now().UTC().Truncate(time.Microsecond).Add(9 * time.Minute)}
		if p.Dependency == "COLLECT_BEFORE_MAINTENANCE" {
			q.Kind = "SUPPLY_AND_MAINTAIN"
		}
		if c.goods.validUntil.Before(q.Expires) {
			return domainkit.Change{}, mixedChanged()
		}
		var slot domainkit.ServiceSlot
		e := tx.QueryRow(ctx, `SELECT t.id,t.starts_at,t.ends_at,t.region,t.zone`+availableSlots+`
 AND t.id=$1 AND t.service_id=$2 AND t.service_version=$3 AND t.series_id IS NULL AND t.starts_at>$4 AND t.ends_at<$5
 AND NOT EXISTS(SELECT FROM artisan_service_bookings b WHERE b.slot_id=t.id AND (b.state='CONFIRMED' OR b.state='HELD' AND b.expires_at>now()))`, in.Slot, p.Service.ID, p.Service.Version, q.Expires, c.work.validUntil).Scan(&slot.ID, &slot.Start, &slot.End, &slot.Region, &slot.Zone)
		if e != nil {
			return domainkit.Change{}, mixedError(e)
		}
		slot.Start, slot.End = slot.Start.UTC(), slot.End.UTC()
		q.Visit = &domainkit.MixedVisit{Partnership: p.Partnership, Package: p.ID, Version: p.Version, Name: p.Name, Cancellation: p.Cancellation, Dependency: p.Dependency, Booking: ids.New(), Terms: domainkit.BookingTerms{Service: p.Service, Slot: slot, Property: in.Property}}
		q.Categories = quoteCategories(q, c.goods.scopes)
		raw, e := json.Marshal(q)
		if e != nil {
			return domainkit.Change{}, e
		}
		q.Digest = security.SHA256Hex(raw)
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, q.ID, in.Buyer, q.Checkout, q.Digest, q, q.Expires)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, mixedChanged()
		}
		_, e = tx.Exec(ctx, `INSERT INTO provider_mixed_checkouts(quote_id,package_id,service_scope,labour_minor) VALUES($1,$2,$3,$4)`, q.ID, p.ID, c.work.scopes[0], p.Service.Rate)
		if e != nil {
			return domainkit.Change{}, e
		}
		if p.Service.Crew > 1 {
			team, err := readInstallationRoster(ctx, tx, slot.ID, p.Service, true)
			if err != nil {
				return domainkit.Change{}, err
			}
			digest, err := team.digest()
			if err != nil {
				return domainkit.Change{}, err
			}
			if digest != roster {
				return domainkit.Change{}, workerChanged()
			}
			_, e = tx.Exec(ctx, "INSERT INTO provider_package_crews(quote_id,slot_id,crew_size,roster_digest) VALUES($1,$2,$3,$4)", q.ID, slot.ID, p.Service.Crew, digest)
		}
		return domainkit.Change{Body: q, Audit: &audit.Event{Action: "combined.quote", TargetType: "commerce_quote", TargetID: q.ID}}, e
	})
}
