package casework

import (
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// LegalData describes the matter.
type LegalData struct {
	Matter         string    `json:"matter" schema:"required,enum=PURCHASE|SALE|TENANCY|COMMERCIAL_LEASE|LAND_LEASE|MANAGEMENT_MANDATE|DEVELOPMENT|HOSPITALITY|AMENDMENT|OPINION|DISPUTE|OTHER"`
	ActsFor        string    `json:"acts_for" schema:"required,enum=BUYER|SELLER|OWNER|LANDLORD|TENANT|DEVELOPER|OPERATOR|MANAGER|LENDER"`
	Jurisdiction   string    `json:"jurisdiction" schema:"required,format=region"`
	AgreementRef   *ids.ID   `json:"agreement_ref"` // in the owning service
	AgreementV     int       `json:"agreement_version" schema:"min=0"`
	Questions      []string  `json:"questions" schema:"max=1000,items=50"`
	CompletionOn   core.Date `json:"completion_on" schema:"format=date"`
	PriceMinor     int64     `json:"price_minor" schema:"min=0"`
	Currency       string    `json:"currency" schema:"format=currency"`
	DepositMinor   int64     `json:"deposit_minor" schema:"min=0"`
	AdjustmentNote string    `json:"adjustment_note" schema:"max=1000"`
}

// PartyRecord is a party, representative or signatory.
type PartyRecord struct {
	Role              string `json:"role" schema:"required,enum=SELLER|BUYER|OWNER|LANDLORD|TENANT|DEVELOPER|OPERATOR|MANAGER|SIGNATORY|WITNESS|LENDER"`
	Name              string `json:"name" schema:"required,min=2,max=200"`
	Capacity          string `json:"capacity" schema:"required,enum=INDIVIDUAL|JOINT_OWNER|COMPANY|TRUSTEE|EXECUTOR|ATTORNEY|AGENT"`
	IdentityChecked   bool   `json:"identity_checked"`
	AuthorityVerified bool   `json:"authority_verified"`
	AuthorityBasis    string `json:"authority_basis" schema:"required,min=3,max=500"`
}

// Issue is a legal problem or contract risk.
type Issue struct {
	Title          string `json:"title" schema:"required,min=3,max=200"`
	Clause         string `json:"clause" schema:"max=100"`
	Risk           string `json:"risk" schema:"required,min=3,max=3000"`
	Severity       string `json:"severity" schema:"required,enum=LOW|MEDIUM|HIGH|CRITICAL"`
	Recommendation string `json:"recommendation" schema:"required,min=3,max=3000"`
}

// Condition is one step to completion or after it.
type Condition struct {
	Stage       string `json:"stage" schema:"required,enum=OFFER|DUE_DILIGENCE|PRE_COMPLETION|COMPLETION|POST_COMPLETION"`
	Kind        string `json:"kind" schema:"required,enum=CONDITION|CONSENT|STAMP_DUTY|REGISTRATION|PERFECTION|PAYMENT_EVIDENCE|DOCUMENT|OTHER"`
	Title       string `json:"title" schema:"required,min=3,max=300"`
	Responsible string `json:"responsible" schema:"required,min=2,max=100"`
	Mandatory   bool   `json:"mandatory"`
	Reference   string `json:"reference" schema:"max=200"`
}

// DraftReview is one version of an agreement under review.
type DraftReview struct {
	Document   string `json:"document" schema:"required,min=3,max=200"`
	Version    int    `json:"document_version" schema:"required,min=1"`
	Purpose    string `json:"purpose" schema:"required,enum=PREPARED|REVIEWED|AMENDMENT"`
	Outcome    string `json:"outcome" schema:"required,enum=ACCEPTABLE|CHANGES_NEEDED|REJECTED"`
	Notes      string `json:"notes" schema:"required,min=3,max=3000"`
	SourceRef  string `json:"source_ref" schema:"max=200"`
	SourceNote string `json:"source_note" schema:"max=500"`
}

// LegalNotice records a served notice.
type LegalNotice struct {
	Kind      string    `json:"kind" schema:"required,enum=COMPLETION|DEFAULT|TERMINATION|DEMAND|BREACH|OTHER"`
	Recipient string    `json:"recipient" schema:"required,min=2,max=200"`
	Method    string    `json:"method" schema:"required,enum=HAND|COURIER|REGISTERED_POST|EMAIL|AGENT"`
	ServedOn  core.Date `json:"served_on" schema:"required,format=date"`
	Reference string    `json:"reference" schema:"max=200"`
	Response  string    `json:"response" schema:"max=2000"`
}

func bySeverity(v Issue) string { return v.Severity }

func past(c *core.C, d core.Date) error {
	if t := core.Day(d); t != nil && t.After(c.Now()) {
		return core.Bad("DATE_IN_FUTURE", "This date cannot be in the future.")
	}
	return nil
}

func init() {
	register(discipline{kind: "LEGAL", tag: "Legal and conveyancing cases", reports: []string{"LEGAL_OPINION", "GENERAL_REPORT"}, assess: assessLegal, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("LEGAL", "legal", func(c *core.C, v engagements.Mandate, d *LegalData) error {
				if d.Jurisdiction != v.Jurisdiction {
					return core.Bad("WRONG_JURISDICTION", "The mandate is for %s.", v.Jurisdiction)
				}
				if d.DepositMinor > d.PriceMinor || (d.PriceMinor > 0) != (d.Currency != "") {
					return core.Bad("INVALID_PRICE", "Give the price with its currency and a deposit within it.")
				}
				return nil
			}),
			kindOf[PartyRecord]{kase: "LEGAL", path: "parties", kind: "IDENTITY", summary: "a party and its authority", check: func(_ *core.C, _ Case, p *PartyRecord) error {
				if p.Capacity != "INDIVIDUAL" && len(p.AuthorityBasis) < 10 {
					return core.Bad("AUTHORITY_REQUIRED", "Say what gives this party authority to act.")
				}
				return nil
			}}.routes(m),
			kindOf[Condition]{kase: "LEGAL", path: "conditions", kind: "CONDITION", summary: "a closing condition"}.routes(m),
			kindOf[DraftReview]{kase: "LEGAL", path: "reviews", kind: "DOCUMENT_REVIEW", summary: "a document review", proof: true}.routes(m),
			kindOf[LegalNotice]{kase: "LEGAL", path: "notices", kind: "NOTICE", summary: "a served legal notice", proof: true, check: func(c *core.C, _ Case, n *LegalNotice) error { return past(c, n.ServedOn) }}.routes(m),
		)
	}})
	stepRules["CONDITION"] = func(_ *core.C, _ Case, e Entry, in Step) error {
		if in.State == "DONE" && into[Condition](e.Data).Mandatory && len(e.EvidenceIDs)+len(in.EvidenceIDs) == 0 {
			return core.Bad("EVIDENCE_REQUIRED", "A mandatory condition is met by a document, not by a tick.")
		}
		return nil
	}
	register(discipline{kind: "TITLE", tag: "Title searches", reports: []string{"TITLE_REPORT", "GENERAL_REPORT"}, assess: assessTitle, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("TITLE", "title", func(_ *core.C, v engagements.Mandate, d *TitleData) error {
				if v.PropertyRef == nil && v.OriginType != "PROFESSIONAL_REQUEST" && v.PropertyLabel == "" {
					return core.Refuse("PROPERTY_REQUIRED", "A title search needs one exact property.")
				}
				return nil
			}),
			kindOf[Search]{kase: "TITLE", path: "searches", kind: "SEARCH", summary: "a registry search", check: func(c *core.C, k Case, s *Search) error {
				if s.ParcelRef != into[TitleData](k.Data).ParcelRef {
					return core.Bad("WRONG_PARCEL", "This search is for another parcel.")
				}
				return past(c, s.SearchedOn)
			}}.routes(m),
			kindOf[Link]{kase: "TITLE", path: "chain", kind: "TITLE_LINK", summary: "one link of the title chain", check: func(c *core.C, _ Case, l *Link) error { return past(c, l.DatedOn) }}.routes(m),
			kindOf[Interest]{kase: "TITLE", path: "interests", kind: "INTEREST", summary: "a recorded interest or claim", severity: func(i Interest) string { return i.Severity }}.routes(m),
			kindOf[Consistency]{kase: "TITLE", path: "consistency", kind: "CONSISTENCY", summary: "an identity or description check", proof: true}.routes(m),
		)
	}})
	stepRules["INTEREST"] = func(_ *core.C, _ Case, e Entry, in Step) error {
		if in.State == "DONE" && len(in.EvidenceIDs) == 0 {
			return core.Bad("EVIDENCE_REQUIRED", "Attach the release or discharge of this interest.")
		}
		return nil
	}
}

func assessLegal(f File) (r Result) {
	d := into[LegalData](f.Data)
	parties, meta := records[PartyRecord](f, "IDENTITY")
	if len(parties) < 2 && d.Matter != "OPINION" {
		r.missing(nil, "PARTIES", "Record both sides of the matter.")
	}
	for i, p := range parties {
		id := &meta[i].ID
		if !p.IdentityChecked {
			r.adverse(id, "IDENTITY", "The identity of %s is not checked.", p.Name)
		}
		if !p.AuthorityVerified {
			r.adverse(id, "AUTHORITY", "The authority of %s is not verified.", p.Name)
		} else if len(meta[i].EvidenceIDs) == 0 {
			r.missing(id, "AUTHORITY_EVIDENCE", "Attach what shows the authority of %s.", p.Name)
		}
	}
	issues(f, &r)
	stage := map[string][2]int{}
	conditions, meta := records[Condition](f, "CONDITION")
	for i, x := range conditions {
		n := stage[x.Stage]
		n[1]++
		if meta[i].State != "OPEN" {
			n[0]++
		} else if x.Mandatory && x.Stage != "POST_COMPLETION" {
			r.adverse(&meta[i].ID, "CONDITION_OPEN", "Open condition: %s.", x.Title)
		}
		stage[x.Stage] = n
	}
	reviews, meta := records[DraftReview](f, "DOCUMENT_REVIEW")
	latest := map[string]int{}
	for i, x := range reviews {
		if j, ok := latest[x.Document]; !ok || reviews[j].Version <= x.Version {
			latest[x.Document] = i
		}
	}
	for doc, i := range latest {
		if reviews[i].Outcome != "ACCEPTABLE" {
			r.adverse(&meta[i].ID, "DOCUMENT_NOT_ACCEPTABLE", "%s version %d is not acceptable.", doc, reviews[i].Version)
		}
	}
	if string(f.Conclusion) == "{}" {
		r.missing(nil, "CONCLUSION", "Record your conclusion.")
	}
	progress := map[string]string{}
	for k, n := range stage {
		progress[k] = core.Whole(int64(n[0])).RatString() + "/" + core.Whole(int64(n[1])).RatString()
	}
	r.Computed = map[string]any{"closing_progress": progress, "price_minor": d.PriceMinor, "deposit_minor": d.DepositMinor, "balance_minor": d.PriceMinor - d.DepositMinor, "currency": d.Currency, "note": "The parties and the property's own service decide on completion. This file transfers no title."}
	r.judge("READY_TO_COMPLETE", "NOT_READY")
	return r
}

func issues(f File, r *Result) {
	list, meta := records[Issue](f, "ISSUE")
	for i, x := range list {
		if meta[i].State == "OPEN" && (x.Severity == "HIGH" || x.Severity == "CRITICAL") {
			r.adverse(&meta[i].ID, "ISSUE_OPEN", "Unresolved %s issue: %s.", x.Severity, x.Title)
		}
	}
}

// TitleData names one exact parcel and how long a search stays usable.
type TitleData struct {
	ParcelRef    string `json:"parcel_ref" schema:"required,min=2,max=200"`
	Registry     string `json:"registry" schema:"required,min=3,max=200"`
	SearchDays   int    `json:"search_valid_days" schema:"required,min=1,max=365"`
	CurrentOwner string `json:"current_owner" schema:"required,min=2,max=200"`
}

// Search is one enquiry at a registry. An official result needs the
// document that the registry issued.
type Search struct {
	ParcelRef   string    `json:"parcel_ref" schema:"required,min=2,max=200"`
	Authority   string    `json:"authority" schema:"required,min=3,max=200"`
	Subject     string    `json:"subject" schema:"required,enum=TITLE|CHARTING|COURT|ACQUISITION|PROBATE|COMPANY_CHARGES|TAX|CAVEAT"`
	Reference   string    `json:"official_reference" schema:"max=200"`
	SearchedOn  core.Date `json:"searched_on" schema:"required,format=date"`
	Result      string    `json:"result" schema:"required,enum=NOTHING_ADVERSE|ADVERSE|DISPUTED|INCOMPLETE|UNAVAILABLE"`
	Provenance  string    `json:"provenance" schema:"required,enum=OFFICIAL_DOCUMENT|OFFICIAL_VERBAL|THIRD_PARTY"`
	Limitations string    `json:"limitations" schema:"max=1000"`
}

// Link is one change of ownership.
type Link struct {
	From       string    `json:"from" schema:"required,min=2,max=200"`
	To         string    `json:"to" schema:"required,min=2,max=200"`
	Instrument string    `json:"instrument" schema:"required,enum=ROOT_ALLOCATION|CERTIFICATE_OF_OCCUPANCY|DEED|GOVERNOR_CONSENT|GAZETTE|EXCISION|PROBATE|COURT_ORDER|CUSTOMARY_GRANT|LEASE|OTHER"`
	Reference  string    `json:"reference" schema:"max=200"`
	DatedOn    core.Date `json:"dated_on" schema:"required,format=date"`
	Registered bool      `json:"registered"`
	Verified   bool      `json:"verified"`
}

// Interest is a burden on the title.
type Interest struct {
	Kind        string `json:"kind" schema:"required,enum=MORTGAGE|CHARGE|LIEN|CAVEAT|LITIGATION|ACQUISITION|REVOCATION|RESTRICTION|LEASE|COMPETING_CLAIM"`
	Holder      string `json:"holder" schema:"required,min=2,max=200"`
	Reference   string `json:"reference" schema:"max=200"`
	Severity    string `json:"severity" schema:"required,enum=LOW|MEDIUM|HIGH|CRITICAL"`
	AmountMinor int64  `json:"amount_minor" schema:"min=0"`
	Currency    string `json:"currency" schema:"format=currency"`
	Detail      string `json:"detail" schema:"required,min=3,max=2000"`
}

// Consistency compares names and descriptions across documents.
type Consistency struct {
	Subject    string `json:"subject" schema:"required,enum=SELLER_IDENTITY|OWNER_IDENTITY|PROPERTY_DESCRIPTION|SURVEY_PLAN|AREA|SIGNATURE"`
	Consistent *bool  `json:"consistent" schema:"required"`
	Detail     string `json:"detail" schema:"required,min=3,max=2000"`
}

func assessTitle(f File) (r Result) {
	d := into[TitleData](f.Data)
	searches, meta := records[Search](f, "SEARCH")
	last := map[string]int{}
	for i, s := range searches {
		if j, ok := last[s.Subject]; !ok || searches[j].SearchedOn <= s.SearchedOn {
			last[s.Subject] = i
		}
	}
	if _, ok := last["TITLE"]; !ok {
		r.missing(nil, "SEARCH", "Record a search at the title registry.")
	}
	var until *time.Time
	for subject, i := range last {
		s, id := searches[i], &meta[i].ID
		ends := core.Day(s.SearchedOn).AddDate(0, 0, d.SearchDays)
		if until == nil || ends.Before(*until) {
			until = &ends
		}
		switch {
		case s.Result == "ADVERSE" || s.Result == "DISPUTED":
			r.adverse(id, "SEARCH_ADVERSE", "The %s search is %s.", subject, s.Result)
		case s.Result != "NOTHING_ADVERSE":
			r.adverse(id, "SEARCH_UNKNOWN", "The %s search is %s. Unknown is not clear.", subject, s.Result)
		case s.Provenance != "OFFICIAL_DOCUMENT" || s.Reference == "" || len(meta[i].EvidenceIDs) == 0:
			r.adverse(id, "SEARCH_NOT_OFFICIAL", "The %s search has no official document.", subject)
		case ends.Before(f.now):
			r.adverse(id, "SEARCH_EXPIRED", "The %s search is out of date. Search again.", subject)
		}
	}
	chain, meta := records[Link](f, "TITLE_LINK")
	order := make([]int, len(chain))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(chain[a].DatedOn, chain[b].DatedOn) })
	if len(chain) == 0 {
		r.missing(nil, "TITLE_CHAIN", "Record the title chain.")
	}
	for n, i := range order {
		x, id := chain[i], &meta[i].ID
		if n > 0 && chain[order[n-1]].To != x.From {
			r.adverse(id, "CHAIN_BROKEN", "%s sold, but the owner before was %s.", x.From, chain[order[n-1]].To)
		}
		if !x.Verified || len(meta[i].EvidenceIDs) == 0 {
			r.adverse(id, "LINK_UNVERIFIED", "The %s to %s is not verified with a document.", x.Instrument, x.To)
		}
		if !x.Registered {
			r.adverse(id, "LINK_UNREGISTERED", "The %s to %s is not registered.", x.Instrument, x.To)
		}
	}
	if n := len(order); n > 0 && chain[order[n-1]].To != d.CurrentOwner {
		r.adverse(nil, "OWNER_MISMATCH", "The chain ends with %s, not with %s.", chain[order[n-1]].To, d.CurrentOwner)
	}
	list, meta := records[Interest](f, "INTEREST")
	for i, x := range list {
		if meta[i].State != "DONE" {
			r.adverse(&meta[i].ID, "INTEREST_OPEN", "%s of %s is not discharged.", x.Kind, x.Holder)
		}
	}
	checks, meta := records[Consistency](f, "CONSISTENCY")
	for i, x := range checks {
		if !*x.Consistent && meta[i].State == "OPEN" {
			r.adverse(&meta[i].ID, "INCONSISTENT", "%s does not match: %s", x.Subject, x.Detail)
		}
	}
	issues(f, &r)
	r.Computed = map[string]any{"valid_until": until, "links": len(chain), "searches": len(searches), "note": "This is a finding on the date of the searches, not a guarantee of title."}
	r.judge("NO_ADVERSE_FINDING", "NOT_CLEAR")
	return r
}
