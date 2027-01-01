package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/projectcharge"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Building on what a customer bought, or renewing what they rent. The project
// is kept by Property Operations next to the purchase; the contractor and the
// inspector work in Professional Services, suppliers in Vendor and Artisan,
// and only Payment moves money. This is the customer's side of it.

const projectsPath = deskPrefix + "/projects"

// Cashier says what one payment of a project costs and from which wallet it
// is paid. The rates belong to Payment.
type Cashier interface {
	ProjectTerms(ctx context.Context, buyer ids.ID, bill domainkit.ProjectPayable, amount int64) (ProjectTerms, error)
	Purse(ctx context.Context, buyer ids.ID, currency string) (Purse, error)
	KeepDeposit(ctx context.Context, p Purse, d Deposit) error
}

// Purse is the customer's wallet and how Payment names its holder.
type Purse struct {
	Wallet, Identity ids.ID
	Party, Entity    string
}

// Deposit is money that stays the customer's while it is held.
type Deposit struct {
	ID                           ids.ID
	Business, Currency, Evidence string
	Amount                       int64
	Until                        time.Time
}

// ProjectTerms are the wallet, the fee policy and what it makes of an amount.
type ProjectTerms struct {
	Wallet, Policy ids.ID
	Version        string
	// Amount is what the customer pays, with tax. It can be one kobo less
	// than asked, where rounding the tax allows no exact amount.
	Amount, Tax, Fee int64
	Custody          bool
	Until            time.Time
}

// ProjectBrief is what the customer wants, in their words.
type ProjectBrief struct {
	Purpose      string   `json:"purpose" schema:"required,max=1000"`
	Storeys      int      `json:"storeys" schema:"min=0,max=200"`
	Requirements []string `json:"requirements" schema:"items=50"`
	Constraints  []string `json:"constraints" schema:"items=50"`
	Jurisdiction string   `json:"jurisdiction" schema:"max=80"`
	Notes        string   `json:"notes" schema:"max=4000"`
}

// ConstructionProject keeps the original budget, approved changes,
// commitments, approved payments and the estimate to finish apart.
type ConstructionProject struct {
	ID          ids.ID             `json:"id"`
	Acquisition *ids.ID            `json:"acquisition_id"`
	Permission  *ids.ID            `json:"permission_id"`
	Title       string             `json:"title"`
	Kind        string             `json:"kind"`
	Brief       ProjectBrief       `json:"brief"`
	State       string             `json:"state"`
	EndReason   string             `json:"end_reason"`
	Currency    string             `json:"currency"`
	Starts      time.Time          `json:"starts_on"`
	Ends        time.Time          `json:"ends_on"`
	Plan        int64              `json:"plan_version"`
	CompletedAt *time.Time         `json:"completed_at"`
	Version     int64              `json:"version"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
	Role        string             `json:"role"`
	Permissions []string           `json:"permissions"`
	MayBuild    bool               `json:"may_build"`
	Barrier     string             `json:"barrier"`
	Money       *ProjectMoney      `json:"money"`
	Consents    []ProjectConsent   `json:"consents"`
	Units       []ProjectUnit      `json:"units"`
	Milestones  []ProjectMilestone `json:"milestones"`
	Works       []ProjectWorks     `json:"works"`
	Files       []ProjectFile      `json:"files"`
	Changes     []ProjectChange    `json:"changes"`
	People      []ProjectPerson    `json:"people"`
	Aftercare   []ProjectCare      `json:"aftercare"`
	History     []ProjectEvent     `json:"history"`
	NextActions []string           `json:"next_actions"`
	Notice      string             `json:"notice"`
	HeldIn      string             `json:"held_in"`
}

// ProjectMoney keeps five different amounts apart.
type ProjectMoney struct {
	Currency  string `json:"currency"`
	Original  int64  `json:"original_budget_minor"`
	Changes   int64  `json:"approved_changes_minor"`
	Budget    int64  `json:"budget_minor"`
	Committed int64  `json:"committed_minor"`
	Approved  int64  `json:"approved_for_payment_minor"`
	Free      int64  `json:"uncommitted_minor"`
	ToFinish  int64  `json:"estimate_to_finish_minor"`
}

// ProjectConsent is what one co-buyer said about the current plan.
type ProjectConsent struct {
	Buyer  string `json:"buyer"`
	Answer string `json:"answer"`
	Mine   bool   `json:"mine"`
}

// ProjectUnit is a planned or finished building or unit. record_id names it
// in the property record after the handover.
type ProjectUnit struct {
	ID        ids.ID  `json:"id"`
	Parent    *ids.ID `json:"parent_id"`
	Kind      string  `json:"kind"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Floor     *int32  `json:"floor"`
	Bedrooms  *int32  `json:"bedrooms"`
	Bathrooms *int32  `json:"bathrooms"`
	Area      *int32  `json:"area_sqm"`
	State     string  `json:"state"`
	Note      string  `json:"note"`
	Record    *ids.ID `json:"record_id"`
}

// ProjectMilestone is a stage: the contractor reports it, the inspector looks
// at it and the customer decides.
type ProjectMilestone struct {
	ID          ids.ID     `json:"id"`
	Works       *ids.ID    `json:"works_id"`
	Position    int        `json:"position"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	After       []ids.ID   `json:"after"`
	Needs       []string   `json:"needs"`
	Starts      time.Time  `json:"starts_on"`
	Ends        time.Time  `json:"ends_on"`
	Cost        int64      `json:"cost_minor"`
	State       string     `json:"state"`
	Report      string     `json:"report"`
	Percent     int        `json:"percent"`
	Finding     string     `json:"finding"`
	InspectedAt *time.Time `json:"inspected_at"`
	Decision    string     `json:"decision"`
	AcceptedAt  *time.Time `json:"accepted_at"`
	Version     int64      `json:"version"`
	Late        bool       `json:"late"`
}

// ProjectWorks is an offered or approved contract with one contractor and an
// inspector who is somebody else.
type ProjectWorks struct {
	ID         ids.ID    `json:"id"`
	Contract   ids.ID    `json:"contract_id"`
	Contractor ids.ID    `json:"contractor_account_id"`
	Company    *ids.ID   `json:"contractor_company_id"`
	Inspector  ids.ID    `json:"inspector_account_id"`
	Scope      string    `json:"scope"`
	State      string    `json:"state"`
	Reason     string    `json:"revoked_reason"`
	Expires    time.Time `json:"expires_at"`
	Budget     *int64    `json:"budget_minor"`
	Version    int64     `json:"version"`
	Digest     string    `json:"digest"`
	Quantities int64     `json:"quantities_version"`
	Seal       string    `json:"quantities_digest"`
	HandedOver bool      `json:"handed_over"`
	CreatedAt  time.Time `json:"created_at"`
}

// ProjectFile is a paper or a picture. standing says what it is worth and
// doubts what does not fit; a picture never proves work by itself.
type ProjectFile struct {
	ID        ids.ID     `json:"id"`
	Milestone *ids.ID    `json:"milestone_id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Report    *ids.ID    `json:"report_id"`
	Standing  string     `json:"standing"`
	Replaces  *ids.ID    `json:"replaces"`
	State     string     `json:"state"`
	GivenBy   string     `json:"given_by"`
	Captured  *time.Time `json:"captured_at"`
	Latitude  *float64   `json:"latitude"`
	Longitude *float64   `json:"longitude"`
	Doubts    []string   `json:"doubts"`
	CreatedAt time.Time  `json:"created_at"`
}

// ProjectChange is a change of cost, scope or time. It counts once approved.
type ProjectChange struct {
	ID         ids.ID     `json:"id"`
	Works      *ids.ID    `json:"works_id"`
	Kind       string     `json:"kind"`
	Reason     string     `json:"reason"`
	Amount     int64      `json:"amount_minor"`
	Ends       *time.Time `json:"ends_on"`
	AskedBy    string     `json:"asked_by"`
	State      string     `json:"state"`
	Answer     string     `json:"answer"`
	AnsweredAt *time.Time `json:"answered_at"`
	Version    int64      `json:"version"`
	CreatedAt  time.Time  `json:"created_at"`
}

// ProjectPerson is a representative of the customer.
type ProjectPerson struct {
	ID          ids.ID    `json:"id"`
	Name        string    `json:"name"`
	Permissions []string  `json:"permissions"`
	State       string    `json:"state"`
	Until       time.Time `json:"until"`
	Version     int64     `json:"version"`
	Mine        bool      `json:"mine"`
}

// ProjectCare is something to do after the handover.
type ProjectCare struct {
	ID      ids.ID     `json:"id"`
	Unit    *ids.ID    `json:"unit_id"`
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	Due     time.Time  `json:"due_on"`
	Every   *int       `json:"every_days"`
	DoneAt  *time.Time `json:"done_at"`
	Note    string     `json:"note"`
	Version int64      `json:"version"`
}

// ProjectEvent is one line of the history, which is never rewritten.
type ProjectEvent struct {
	Subject   string    `json:"subject"`
	SubjectID ids.ID    `json:"subject_id"`
	Action    string    `json:"action"`
	By        string    `json:"by"`
	Summary   string    `json:"summary"`
	At        time.Time `json:"at"`
}

// ProjectItem is a project in the list.
type ProjectItem struct {
	ID        ids.ID    `json:"id"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	Role      string    `json:"role"`
	Starts    time.Time `json:"starts_on"`
	Ends      time.Time `json:"ends_on"`
	Stages    int       `json:"stages"`
	Accepted  int       `json:"stages_accepted"`
	Late      int       `json:"stages_late"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// WorksPermission is the answer of an owner to a tenant who wants to do works.
type WorksPermission struct {
	ID         ids.ID     `json:"id"`
	Source     string     `json:"source_domain"`
	Tenancy    ids.ID     `json:"tenancy_id"`
	Property   ids.ID     `json:"property_id"`
	Unit       *ids.ID    `json:"unit_id"`
	Title      string     `json:"title"`
	Works      string     `json:"works"`
	State      string     `json:"state"`
	Conditions string     `json:"conditions"`
	Until      *time.Time `json:"until"`
	AnsweredAt *time.Time `json:"answered_at"`
	Files      int        `json:"files"`
	Version    int64      `json:"version"`
	CreatedAt  time.Time  `json:"created_at"`
}

// ---------------------------------------------------------------- what the customer sends

// ProjectPlanInput is the plan of a draft.
type ProjectPlanInput struct {
	Version int64        `json:"version" schema:"min=0"`
	Title   string       `json:"title" schema:"required,max=200"`
	Kind    string       `json:"kind" schema:"required,enum=NEW_BUILD|EXTENSION|RENOVATION|FIT_OUT"`
	Brief   ProjectBrief `json:"brief" schema:"required"`
	Budget  int64        `json:"budget_minor" schema:"min=1"`
	Starts  string       `json:"starts_on" schema:"required,format=date"`
	Ends    string       `json:"ends_on" schema:"required,format=date"`
}

// ProjectInput names the purchase, or the permission of the owner.
type ProjectInput struct {
	Acquisition *ids.ID      `json:"acquisition_id"`
	Permission  *ids.ID      `json:"permission_id"`
	Title       string       `json:"title" schema:"required,max=200"`
	Kind        string       `json:"kind" schema:"required,enum=NEW_BUILD|EXTENSION|RENOVATION|FIT_OUT"`
	Brief       ProjectBrief `json:"brief" schema:"required"`
	Budget      int64        `json:"budget_minor" schema:"min=1"`
	Starts      string       `json:"starts_on" schema:"required,format=date"`
	Ends        string       `json:"ends_on" schema:"required,format=date"`
}

// ProjectVersion names what the customer saw.
type ProjectVersion struct {
	Version int64 `json:"version" schema:"min=1"`
}

// ProjectReason ends something and says why.
type ProjectReason struct {
	Version int64  `json:"version" schema:"min=1"`
	Reason  string `json:"reason" schema:"required,max=1000"`
}

// ProjectAgreement is a co-buyer's word about one version of the plan.
type ProjectAgreement struct {
	Plan  int64 `json:"plan_version" schema:"min=1"`
	Agree bool  `json:"agree"`
}

// ProjectPersonInput names a member of a group of the customer.
type ProjectPersonInput struct {
	GroupID     ids.ID   `json:"group_id"`
	Member      ids.ID   `json:"member_id"`
	Name        string   `json:"name" schema:"required,max=200"`
	Permissions []string `json:"permissions" schema:"required,items=3"`
	Days        int      `json:"days" schema:"min=1,max=730"`
}

// ProjectInvitationAnswer is the representative's own answer.
type ProjectInvitationAnswer struct {
	Accept bool `json:"accept"`
}

// ProjectUnitPlan is one building, or a unit in it.
type ProjectUnitPlan struct {
	Kind      string `json:"kind" schema:"required,enum=BUILDING|UNIT"`
	Code      string `json:"code" schema:"required,max=40"`
	In        string `json:"in" schema:"max=40"`
	Name      string `json:"name" schema:"required,max=160"`
	Floor     *int32 `json:"floor"`
	Bedrooms  *int32 `json:"bedrooms"`
	Bathrooms *int32 `json:"bathrooms"`
	Area      *int32 `json:"area_sqm"`
}

// ProjectUnitsInput replaces the planned buildings and units.
type ProjectUnitsInput struct {
	Version int64             `json:"version" schema:"min=1"`
	Units   []ProjectUnitPlan `json:"units" schema:"required,items=500"`
}

// ProjectWorksInput offers a contract. The design report must be signed for
// this customer and this project.
type ProjectWorksInput struct {
	Contractor    ids.ID    `json:"contractor_account_id"`
	Company       *ids.ID   `json:"contractor_company_id"`
	Inspector     ids.ID    `json:"inspector_account_id"`
	Scope         string    `json:"scope" schema:"required,max=4000"`
	Budget        int64     `json:"budget_minor" schema:"min=1"`
	Expires       time.Time `json:"expires_at"`
	DesignMandate *ids.ID   `json:"design_mandate_id"`
	DesignReport  *ids.ID   `json:"design_report_id"`
}

// ProjectSeal names the exact version that is approved or ended.
type ProjectSeal struct {
	Version int64  `json:"version" schema:"min=1"`
	Digest  string `json:"digest" schema:"required,max=64"`
	Reason  string `json:"reason" schema:"max=1000"`
}

// ProjectStagePlan is one planned stage. after names stages before it in this list,
// counted from 1; needs names kinds of evidence.
type ProjectStagePlan struct {
	Works       *ids.ID  `json:"works_id"`
	Name        string   `json:"name" schema:"required,max=200"`
	Description string   `json:"description" schema:"max=2000"`
	After       []int    `json:"after" schema:"items=50"`
	Needs       []string `json:"needs" schema:"items=15"`
	Starts      string   `json:"starts_on" schema:"required,format=date"`
	Ends        string   `json:"ends_on" schema:"required,format=date"`
	Cost        int64    `json:"cost_minor" schema:"min=0"`
}

// ProjectStagesInput sets the stages that did not begin.
type ProjectStagesInput struct {
	Version    int64              `json:"version" schema:"min=1"`
	Milestones []ProjectStagePlan `json:"milestones" schema:"required,items=100"`
}

// ProjectStageDecision never pays. REWORK sends the stage back.
type ProjectStageDecision struct {
	Version int64  `json:"version" schema:"min=1"`
	Action  string `json:"action" schema:"required,enum=ACCEPT|REWORK|HOLD|RESUME|DROP"`
	Note    string `json:"note" schema:"max=2000"`
}

// ProjectFileInput adds a paper or a picture.
type ProjectFileInput struct {
	Milestone *ids.ID    `json:"milestone_id"`
	Kind      string     `json:"kind" schema:"required,enum=SURVEY|DESIGN|STRUCTURAL|APPROVAL|QUANTITIES|SOIL|ENVIRONMENT|PHOTO|VIDEO|WALKTHROUGH|REPORT|CERTIFICATE|WARRANTY|MANUAL|OTHER"`
	Title     string     `json:"title" schema:"required,max=200"`
	Media     *ids.ID    `json:"media_id"`
	Report    *ids.ID    `json:"report_id"`
	Replaces  *ids.ID    `json:"replaces"`
	Captured  *time.Time `json:"captured_at"`
	Latitude  *float64   `json:"latitude"`
	Longitude *float64   `json:"longitude"`
}

// ProjectChangeInput changes cost, scope or time.
type ProjectChangeInput struct {
	Works  *ids.ID `json:"works_id"`
	Kind   string  `json:"kind" schema:"required,enum=SCOPE|COST|TIME"`
	Reason string  `json:"reason" schema:"required,max=2000"`
	Amount int64   `json:"amount_minor"`
	Ends   string  `json:"ends_on" schema:"format=date"`
}

// ProjectChangeAnswer decides what a contractor asked for.
type ProjectChangeAnswer struct {
	Version int64  `json:"version" schema:"min=1"`
	Accept  bool   `json:"accept"`
	Note    string `json:"note" schema:"max=2000"`
}

// ProjectUnitBuilt compares a planned unit with what stands there.
type ProjectUnitBuilt struct {
	ID        ids.ID `json:"id"`
	Built     bool   `json:"built"`
	Note      string `json:"note" schema:"max=500"`
	Name      string `json:"name" schema:"max=160"`
	Floor     *int32 `json:"floor"`
	Bedrooms  *int32 `json:"bedrooms"`
	Bathrooms *int32 `json:"bathrooms"`
	Area      *int32 `json:"area_sqm"`
}

// ProjectCompletion accounts for every planned building and unit.
type ProjectCompletion struct {
	Version int64              `json:"version" schema:"min=1"`
	Units   []ProjectUnitBuilt `json:"units" schema:"items=500"`
}

// ProjectCareInput plans something after the handover.
type ProjectCareInput struct {
	Unit  *ids.ID `json:"unit_id"`
	Kind  string  `json:"kind" schema:"required,enum=CLEANING|SERVICING|INSPECTION|WARRANTY_CHECK"`
	Title string  `json:"title" schema:"required,max=200"`
	Due   string  `json:"due_on" schema:"required,format=date"`
	Every *int    `json:"every_days" schema:"min=1,max=3650"`
}

// ProjectCareDone closes a task.
type ProjectCareDone struct {
	Version int64  `json:"version" schema:"min=1"`
	Note    string `json:"reason" schema:"max=1000"`
}

// WorksPermissionInput asks the owner of a rented place.
type WorksPermissionInput struct {
	Tenancy  ids.ID   `json:"tenancy_id"`
	Works    string   `json:"works" schema:"required,max=2000"`
	Evidence []ids.ID `json:"evidence" schema:"items=20"`
}

// ProjectDefectInput reports a defect after the handover. reference is chosen
// by the caller, so that a repeated report stays one report.
type ProjectDefectInput struct {
	Works      ids.ID `json:"works_id"`
	Reference  ids.ID `json:"reference"`
	Acceptance ids.ID `json:"acceptance_id"`
	Handover   string `json:"handover_digest" schema:"required,max=64"`
	Issue      string `json:"issue" schema:"required,max=1500"`
}

// ProjectBill is an order or a visit that can be paid.
type ProjectBill struct {
	Kind      string  `json:"kind"`
	Line      ids.ID  `json:"line_id"`
	Request   ids.ID  `json:"request_id"`
	Reference ids.ID  `json:"reference_id"`
	Invoice   *ids.ID `json:"invoice_id"`
	Category  string  `json:"category_key"`
	Amount    int64   `json:"amount_minor"`
	Currency  string  `json:"currency"`
	Received  bool    `json:"received"`
}

// ProjectPaymentInput asks what one payment would be. amount_minor includes
// tax.
type ProjectPaymentInput struct {
	Works     ids.ID `json:"works_id"`
	Reference ids.ID `json:"reference_id"`
	Phase     string `json:"phase" schema:"required,enum=DEPOSIT|INSTALLMENT|MILESTONE|FINAL"`
	Amount    int64  `json:"amount_minor" schema:"min=1"`
}

// ProjectPaymentTerms is one exact payment to say yes to. Send it back
// unchanged; anything else needs new terms.
type ProjectPaymentTerms struct {
	Works          ids.ID    `json:"works_id"`
	ID             ids.ID    `json:"charge_id"`
	Reference      ids.ID    `json:"reference_id"`
	Phase          string    `json:"phase" schema:"required,enum=DEPOSIT|INSTALLMENT|MILESTONE|FINAL"`
	Amount         int64     `json:"amount_minor" schema:"min=1"`
	Tax            int64     `json:"tax_minor" schema:"min=0"`
	Fee            int64     `json:"fee_minor" schema:"min=0"`
	Currency       string    `json:"currency" schema:"max=3"`
	Expires        time.Time `json:"expires_at"`
	ApprovalDigest string    `json:"approval_digest" schema:"required,max=64"`
}

// ProjectPayment is an approved payment and what became of it.
type ProjectPayment struct {
	ID        ids.ID             `json:"charge_id"`
	Works     ids.ID             `json:"works_id"`
	Kind      string             `json:"kind"`
	Reference ids.ID             `json:"reference_id"`
	Phase     string             `json:"phase"`
	Amount    int64              `json:"amount_minor"`
	Tax       int64              `json:"tax_minor"`
	Currency  string             `json:"currency"`
	Expires   time.Time          `json:"expires_at"`
	Approved  *time.Time         `json:"approved_at"`
	State     string             `json:"state"`
	Progress  *ProjectPaid       `json:"payment"`
	Checkout  *ProjectPayingLink `json:"checkout"`
}

// ProjectPaid is what Payment itself says.
type ProjectPaid struct {
	Collection string `json:"collection_state"`
	Settlement string `json:"settlement_state"`
	Funded     bool   `json:"funding_confirmed"`
	Allocated  bool   `json:"set_aside"`
	Review     bool   `json:"review_required"`
	Refunded   int64  `json:"refunded_minor"`
	Reversed   int64  `json:"reversed_minor"`
	Pending    int64  `json:"refund_pending_minor"`
}

// ProjectRefund is what the customer learns of money that comes back. How
// the payment was shared out stays between the contractor and Payment.
type ProjectRefund struct {
	Refund   ids.ID      `json:"refund_id"`
	Case     ids.ID      `json:"case_id"`
	Amount   int64       `json:"amount_minor"`
	Currency string      `json:"currency"`
	State    string      `json:"state"`
	Receipt  ProjectPaid `json:"receipt"`
}

// ProjectPayingLink is where the customer pays. Coming back from there proves
// nothing; read the payment.
type ProjectPayingLink struct {
	Intent ids.ID `json:"intent_id"`
	State  string `json:"state"`
	URL    string `json:"checkout_url"`
}

// ProjectWorksRef names the contract of a payment.
type ProjectWorksRef struct {
	Works ids.ID `json:"works_id"`
}

// ---------------------------------------------------------------- reading

func (s *Service) project(ctx context.Context, c *Call) (ConstructionProject, error) {
	var out ConstructionProject
	id, err := c.ID("id")
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, projectsPath+"/"+id.String(), "", nil, &out)
	}
	return out, err
}

// OwnProject tells whether an account is the customer of a project that can
// still hire somebody.
func (s *Service) OwnProject(ctx context.Context, account, id ids.ID) error {
	var p ConstructionProject
	if err := s.call(ctx, account, ids.Nil, http.MethodGet, projectsPath+"/"+id.String(), "", nil, &p); err != nil {
		return err
	}
	if p.Role != "CUSTOMER" || p.State != "DRAFT" && p.State != "ACTIVE" {
		return apperrors.PermissionDenied("Only the customer of a running project can hire somebody for it.")
	}
	return nil
}

func part[Out any](s *Service, of func(ConstructionProject) []Out) func(context.Context, *Call) (Page[Out], error) {
	return func(ctx context.Context, c *Call) (Page[Out], error) {
		p, err := s.project(ctx, c)
		return pageOf(of(p)), err
	}
}

func (s *Service) projectList(ctx context.Context, c *Call) (Page[ProjectItem], error) {
	var out Page[ProjectItem]
	err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, projectsPath, "", nil, &out)
	return pageOf(out.Items), err
}

// ProjectBudget adds what Payment confirms. paid_minor is left out when
// Payment cannot be asked: an unknown amount is not zero.
type ProjectBudget struct {
	ProjectMoney
	Paid *int64 `json:"paid_minor"`
}

func (s *Service) projectBudget(ctx context.Context, c *Call) (ProjectBudget, error) {
	p, err := s.project(ctx, c)
	if err == nil && p.Money == nil {
		err = apperrors.PermissionDenied("Money is shown to the buyers of the place only.")
	}
	if err != nil {
		return ProjectBudget{}, err
	}
	out := ProjectBudget{ProjectMoney: *p.Money}
	if p.Role != "CUSTOMER" || s.Payments == nil {
		return out, nil
	}
	var sum int64
	var mu sync.Mutex
	g, inner := errgroup.WithContext(ctx)
	g.SetLimit(8)
	for _, w := range p.Works {
		var list Page[struct {
			Charge domainkit.ProjectCharge `json:"charge"`
		}]
		if err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, projectsPath+"/"+p.ID.String()+"/works/"+w.ID.String()+"/charges", "", nil, &list); err != nil {
			return out, nil
		}
		for _, x := range list.Items {
			g.Go(func() error {
				r, err := projectcharge.ReadReceipt(inner, s.Payments, x.Charge)
				if err != nil && !absent(err) {
					return err
				}
				if err == nil && r.Funded {
					mu.Lock()
					sum += x.Charge.Amount - r.Refunded - r.Reversed
					mu.Unlock()
				}
				return nil
			})
		}
	}
	if g.Wait() == nil {
		out.Paid = &sum
	}
	return out, nil
}

func absent(err error) bool {
	var app *apperrors.Error
	var remote *httpx.RemoteError
	return errors.As(err, &app) && app.Status == http.StatusNotFound || errors.As(err, &remote) && remote.Status == http.StatusNotFound
}

// projectFile gives a short link to a paper. Property Operations says whether
// this person may see it.
func (s *Service) projectFile(w http.ResponseWriter, r *http.Request) {
	private(w)
	c := callOf(r)
	link, err := func() (json.RawMessage, error) {
		id, err := c.ID("id")
		if err != nil {
			return nil, err
		}
		file, err := c.ID("file_id")
		if err != nil {
			return nil, err
		}
		var found struct {
			Media ids.ID `json:"media_id"`
		}
		if err = s.call(r.Context(), c.Account, ids.Nil, http.MethodGet, projectsPath+"/"+id.String()+"/files/"+file.String(), "", nil, &found); err != nil {
			return nil, err
		}
		return s.RT.MediaLink(r.Context(), found.Media, "VIEW")
	}()
	s.reply(w, r, link, err)
}

// worksOf is the path of the contract that a request names.
func worksOf(c *Call, named ids.ID) (string, error) {
	id, err := c.ID("id")
	if err != nil {
		return "", err
	}
	if named.IsZero() {
		if named, err = ids.ParseV7(c.Q("works_id")); err != nil {
			return "", bad("works_id", "Name one contract of the project.")
		}
	}
	return projectsPath + "/" + id.String() + "/works/" + named.String(), nil
}

func ofWorks[Out any](s *Service, step string) func(context.Context, *Call) (Out, error) {
	return func(ctx context.Context, c *Call) (Out, error) {
		var out Out
		base, err := worksOf(c, ids.Nil)
		if err == nil {
			err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, base+step, "", nil, &out)
		}
		return out, err
	}
}

func (s *Service) projectDefects(ctx context.Context, c *Call) (domainkit.ProjectDefects, error) {
	step := "/defects"
	if before := c.Q("before"); before != "" {
		if _, err := ids.ParseV7(before); err != nil {
			return domainkit.ProjectDefects{}, bad("before", "Use the reference of the last defect.")
		}
		step += "?before=" + before
	}
	return ofWorks[domainkit.ProjectDefects](s, step)(ctx, c)
}

func (s *Service) projectBills(ctx context.Context, c *Call) (Page[ProjectBill], error) {
	list, err := ofWorks[Page[domainkit.ProjectPayable]](s, "/payables")(ctx, c)
	out := []ProjectBill{}
	for _, b := range list.Items {
		out = append(out, ProjectBill{Kind: b.Kind, Line: b.Line, Request: b.Request, Reference: b.Reference, Invoice: b.Invoice, Category: b.Category, Amount: b.Amount, Currency: b.Currency, Received: b.ReceiptDigest != ""})
	}
	return pageOf(out), err
}

// ---------------------------------------------------------------- steps

// projectStep sends one step to where the project is kept. part is the path
// after the project; {x} in it is taken from the request's own path.
func projectStep[In any](s *Service, step func(c *Call) (string, error), body func(ctx context.Context, c *Call, in In) (any, error)) func(context.Context, *Call, In, string) (ConstructionProject, error) {
	return func(ctx context.Context, c *Call, in In, key string) (ConstructionProject, error) {
		var out ConstructionProject
		id, err := c.ID("id")
		if err != nil {
			return out, err
		}
		path, err := step(c)
		if err != nil {
			return out, err
		}
		b, err := body(ctx, c, in)
		if err != nil {
			return out, err
		}
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, projectsPath+"/"+id.String()+path, key, b, &out)
		return out, err
	}
}

func to(path string) func(*Call) (string, error) {
	return func(*Call) (string, error) { return path, nil }
}

func toItem(before, name, after string) func(*Call) (string, error) {
	return func(c *Call) (string, error) {
		id, err := c.ID(name)
		return before + "/" + id.String() + after, err
	}
}

func changedProject[In any](action string) func(context.Context, pgx.Tx, *Call, In, ConstructionProject) (Done[ConstructionProject], error) {
	return func(ctx context.Context, tx pgx.Tx, c *Call, _ In, p ConstructionProject) (Done[ConstructionProject], error) {
		if err := markRecords(ctx, tx, c.Account); err != nil {
			return Done[ConstructionProject]{}, err
		}
		return done(p, "market.project."+action, "customer_project", p.ID, map[string]any{"state": p.State, "version": p.Version})
	}
}

func (s *Service) createProject(ctx context.Context, c *Call, in ProjectInput, key string) (ConstructionProject, error) {
	var out ConstructionProject
	err := s.call(ctx, c.Account, ids.Nil, http.MethodPost, projectsPath, key, in, &out)
	return out, err
}

func (s *Service) projectPerson(ctx context.Context, c *Call, in ProjectPersonInput) (any, error) {
	if _, err := s.member(ctx, s.RT.Pool, c.Account, in.GroupID, "VIEW"); err != nil {
		return nil, err
	}
	var account ids.ID
	err := s.RT.Pool.QueryRow(ctx, `SELECT account_id FROM market_circle_members WHERE circle_id=$1 AND id=$2 AND state='ACTIVE' AND account_id IS NOT NULL`, in.GroupID, in.Member).Scan(&account)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = bad("member_id", "Name somebody who joined the group in group_id.")
		}
		return nil, err
	}
	return map[string]any{"customer_id": account, "name": in.Name, "permissions": in.Permissions, "days": in.Days}, nil
}

// addPaper lets the services of the project read the file. Everybody who sees
// it there is checked again when they open it.
func (s *Service) addPaper(ctx context.Context, c *Call, in ProjectFileInput) (any, error) {
	if in.Media != nil {
		if err := s.RT.VerifyEvidence(ctx, c.Account, []ids.ID{*in.Media}); err != nil {
			return nil, err
		}
		if err := s.RT.ShareMediaWith(ctx, *in.Media, append([]platform.Service{platform.ProfessionalServicesService}, evidenceReaders...)...); err != nil {
			return nil, err
		}
	}
	return in, nil
}

func (s *Service) reportDefect(ctx context.Context, c *Call, in ProjectDefectInput, key string) (domainkit.ProjectDefects, error) {
	var out domainkit.ProjectDefects
	base, err := worksOf(c, in.Works)
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, base+"/defects", key, domainkit.ProjectDefectInput{Reference: in.Reference, Acceptance: in.Acceptance, Handover: in.Handover, Issue: in.Issue}, &out)
	}
	return out, err
}

// ---------------------------------------------------------------- payments

type chargeProposal struct {
	ID        ids.ID    `json:"charge_id"`
	Reference ids.ID    `json:"reference_id"`
	Wallet    ids.ID    `json:"payer_wallet_id"`
	Policy    ids.ID    `json:"policy_id"`
	Version   string    `json:"policy_version"`
	Phase     string    `json:"phase"`
	Mode      string    `json:"mode"`
	Amount    int64     `json:"amount_minor"`
	Tax       int64     `json:"tax_minor"`
	Fee       int64     `json:"fee_minor"`
	Custody   bool      `json:"requires_custody"`
	Expires   time.Time `json:"expires_at"`
	Digest    string    `json:"approval_digest,omitempty"`
}

// quote computes a payment from the bill as it is now.
func (s *Service) quote(ctx context.Context, c *Call, base string, in ProjectPaymentInput, id ids.ID, expires time.Time) (chargeProposal, error) {
	p := chargeProposal{ID: id, Reference: in.Reference, Phase: in.Phase, Mode: domainkit.ProjectInApp, Amount: in.Amount, Expires: expires}
	if s.Cashier == nil || s.Payments == nil {
		return p, projectcharge.Unavailable()
	}
	var bills Page[domainkit.ProjectPayable]
	if err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, base+"/payables", "", nil, &bills); err != nil {
		return p, err
	}
	i := slices.IndexFunc(bills.Items, func(b domainkit.ProjectPayable) bool { return b.Reference == in.Reference })
	if i < 0 {
		return p, apperrors.NotFound("PROJECT_BILL_NOT_FOUND", "There is no such order or visit to pay in this contract.")
	}
	if in.Amount > bills.Items[i].Amount {
		return p, bad("amount_minor", "This is more than the bill.")
	}
	t, err := s.Cashier.ProjectTerms(ctx, c.Account, bills.Items[i], in.Amount)
	if err != nil {
		return p, err
	}
	if in.Phase == "DEPOSIT" {
		t.Amount, t.Tax, t.Fee = in.Amount, 0, 0
	}
	p.Amount, p.Wallet, p.Policy, p.Version, p.Tax, p.Fee, p.Custody = t.Amount, t.Wallet, t.Policy, t.Version, t.Tax, t.Fee, t.Custody
	if t.Until.Before(p.Expires) {
		p.Expires = t.Until.UTC().Truncate(time.Microsecond)
	}
	return p, nil
}

func (s *Service) paymentTerms(ctx context.Context, c *Call, in ProjectPaymentInput) (ProjectPaymentTerms, error) {
	base, err := worksOf(c, in.Works)
	if err != nil {
		return ProjectPaymentTerms{}, err
	}
	p, err := s.quote(ctx, c, base, in, ids.New(), s.RT.Now().Add(12*time.Hour).UTC().Truncate(time.Microsecond))
	if err != nil {
		return ProjectPaymentTerms{}, err
	}
	var preview struct {
		Digest string `json:"approval_digest"`
	}
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, base+"/charges/preview", "", p, &preview); err != nil {
		return ProjectPaymentTerms{}, err
	}
	return ProjectPaymentTerms{Works: in.Works, ID: p.ID, Reference: p.Reference, Phase: p.Phase, Amount: p.Amount, Tax: p.Tax, Fee: p.Fee, Currency: "NGN", Expires: p.Expires, ApprovalDigest: preview.Digest}, nil
}

func (s *Service) approvePayment(ctx context.Context, c *Call, in ProjectPaymentTerms, key string) (ProjectPayment, error) {
	if err := s.confirmed(ctx, c); err != nil {
		return ProjectPayment{}, err
	}
	base, err := worksOf(c, in.Works)
	if err != nil {
		return ProjectPayment{}, err
	}
	p, err := s.quote(ctx, c, base, ProjectPaymentInput{Works: in.Works, Reference: in.Reference, Phase: in.Phase, Amount: in.Amount}, in.ID, in.Expires.UTC())
	if err != nil {
		return ProjectPayment{}, err
	}
	if p.Amount != in.Amount || p.Tax != in.Tax || p.Fee != in.Fee || !p.Expires.Equal(in.Expires) {
		return ProjectPayment{}, projectcharge.Changed()
	}
	p.Digest = in.ApprovalDigest
	var charge domainkit.ProjectCharge
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, base+"/charges", key, p, &charge); err != nil {
		return ProjectPayment{}, err
	}
	return paymentOf(charge, nil), nil
}

func paymentOf(c domainkit.ProjectCharge, at *time.Time) ProjectPayment {
	return ProjectPayment{ID: c.ID, Works: c.Grant, Kind: c.Payable.Kind, Reference: c.Payable.Reference, Phase: c.Phase, Amount: c.Amount, Tax: c.Tax, Currency: c.Payable.Currency, Expires: c.Expires, Approved: at, State: "APPROVED"}
}

func (s *Service) projectPayments(ctx context.Context, c *Call) (Page[ProjectPayment], error) {
	list, err := ofWorks[Page[struct {
		Charge domainkit.ProjectCharge `json:"charge"`
		At     time.Time               `json:"authorized_at"`
	}]](s, "/charges")(ctx, c)
	out := []ProjectPayment{}
	for _, x := range list.Items {
		out = append(out, paymentOf(x.Charge, &x.At))
	}
	return pageOf(out), err
}

func (s *Service) charge(ctx context.Context, c *Call, named ids.ID) (string, domainkit.ProjectCharge, error) {
	var out domainkit.ProjectCharge
	base, err := worksOf(c, named)
	var id ids.ID
	if err == nil {
		id, err = c.ID("charge_id")
	}
	if err != nil {
		return "", out, err
	}
	if s.Payments == nil {
		return "", out, projectcharge.Unavailable()
	}
	path := base + "/charges/" + id.String()
	return path, out, s.call(ctx, c.Account, ids.Nil, http.MethodGet, path, "", nil, &out)
}

// projectPayment asks Payment what happened. Before the customer paid there
// is nothing to find there.
func (s *Service) projectPayment(ctx context.Context, c *Call) (ProjectPayment, error) {
	_, charge, err := s.charge(ctx, c, ids.Nil)
	if err != nil {
		return ProjectPayment{}, err
	}
	r, err := projectcharge.ReadReceipt(ctx, s.Payments, charge)
	if absent(err) {
		return paymentOf(charge, nil), nil
	}
	return paid(charge, r), err
}

func progress(r projectcharge.Receipt) ProjectPaid {
	return ProjectPaid{Collection: r.Collection, Settlement: r.Settlement, Funded: r.Funded, Allocated: r.Allocation != nil, Review: r.Review, Refunded: r.Refunded, Reversed: r.Reversed, Pending: r.Pending}
}

func paid(c domainkit.ProjectCharge, r projectcharge.Receipt) ProjectPayment {
	p, now := paymentOf(c, nil), progress(r)
	p.Progress = &now
	switch {
	case r.Review || r.Refunded > 0 || r.Reversed > 0 || r.Pending > 0:
		p.State = "UNDER_REVIEW"
	case r.Allocation != nil && slices.ContainsFunc(r.Allocation.Lines, func(l projectcharge.AllocationLine) bool { return l.Released > 0 }):
		p.State = "RELEASED"
	case r.Allocation != nil:
		p.State = "SET_ASIDE"
	case r.Funded:
		p.State = "PAID"
	default:
		p.State = "PAYING"
	}
	return p
}

func (s *Service) payCharge(ctx context.Context, c *Call, in ProjectWorksRef, _ string) (ProjectPayment, error) {
	if err := s.confirmed(ctx, c); err != nil {
		return ProjectPayment{}, err
	}
	_, charge, err := s.charge(ctx, c, in.Works)
	if err != nil {
		return ProjectPayment{}, err
	}
	var email string
	if err = s.RT.Pool.QueryRow(ctx, `SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'`, c.Account).Scan(&email); err != nil {
		return ProjectPayment{}, err
	}
	if s.Cashier == nil {
		return ProjectPayment{}, apperrors.Unavailable("Payments are not configured.")
	}
	purse, err := s.Cashier.Purse(ctx, c.Account, "NGN")
	if err == nil {
		err = s.Vouch(ctx, c.Account, purse)
	}
	if err != nil {
		return ProjectPayment{}, err
	}
	link, err := projectcharge.Start(ctx, s.Payments, charge, email, s.RT.Now())
	if err != nil && httpx.ToAppError(err).Code == "COMMERCE_ENTITLEMENT_MISMATCH" {
		// Payment takes no money until the seller has confirmed this charge.
		return ProjectPayment{}, apperrors.Conflict("SELLER_NOT_READY", "The supplier or artisan has to confirm this payment before you can pay it.").WithCause(err)
	}
	p := paymentOf(charge, nil)
	p.State, p.Checkout = "PAYING", &ProjectPayingLink{Intent: link.Intent, State: link.State, URL: link.URL}
	return p, err
}

func (s *Service) setAside(ctx context.Context, c *Call, in ProjectWorksRef, _ string) (ProjectPayment, error) {
	_, charge, err := s.charge(ctx, c, in.Works)
	if err != nil {
		return ProjectPayment{}, err
	}
	r, err := projectcharge.Allocate(ctx, s.Payments, charge)
	return paid(charge, r), err
}

// release follows the acceptance of the goods or the visit, and needs its own
// decision of the customer.
func (s *Service) release(ctx context.Context, c *Call, in ProjectWorksRef, _ string) (ProjectPayment, error) {
	if err := s.confirmed(ctx, c); err != nil {
		return ProjectPayment{}, err
	}
	path, charge, err := s.charge(ctx, c, in.Works)
	if err != nil {
		return ProjectPayment{}, err
	}
	var proof projectcharge.ReleaseProof
	if err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, path+"/release-proof", "", nil, &proof); err != nil {
		return ProjectPayment{}, err
	}
	r, err := projectcharge.Release(ctx, s.Payments, charge, proof, s.RT.Now())
	return paid(charge, r), err
}

func (s *Service) projectRefund(ctx context.Context, c *Call) (ProjectRefund, error) {
	_, charge, err := s.charge(ctx, c, ids.Nil)
	var id ids.ID
	if err == nil {
		id, err = c.ID("refund_id")
	}
	if err != nil {
		return ProjectRefund{}, err
	}
	r, err := projectcharge.Refund(ctx, s.Payments, charge, id)
	return ProjectRefund{Refund: r.Refund, Case: r.Case, Amount: r.Amount, Currency: r.Currency, State: r.State, Receipt: progress(r.Receipt)}, err
}

func paidStep[In any](action string) func(context.Context, pgx.Tx, *Call, In, ProjectPayment) (Done[ProjectPayment], error) {
	return func(_ context.Context, _ pgx.Tx, c *Call, _ In, p ProjectPayment) (Done[ProjectPayment], error) {
		return done(p, "market.project."+action, "project_charge", p.ID, map[string]any{"amount_minor": p.Amount, "state": p.State})
	}
}

// ---------------------------------------------------------------- works in a rented place

const worksPath = deskPrefix + "/works-permissions"

func (s *Service) worksPermissions(ctx context.Context, c *Call) (Page[WorksPermission], error) {
	var out Page[WorksPermission]
	err := s.call(ctx, c.Account, ids.Nil, http.MethodGet, worksPath, "", nil, &out)
	return pageOf(out.Items), err
}

func (s *Service) askWorks(ctx context.Context, c *Call, in WorksPermissionInput, key string) (WorksPermission, error) {
	var out WorksPermission
	var source ids.ID
	// The customer knows the tenancy by its record here.
	err := s.RT.Pool.QueryRow(ctx, `SELECT source_id FROM market_records WHERE id=$1 AND account_id=$2 AND family='TENANCY'`, in.Tenancy, c.Account).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperrors.NotFound("TENANCY_NOT_FOUND", "There is no such tenancy in your records.")
	}
	if err == nil {
		err = s.lend(ctx, c.Account, in.Evidence)
	}
	if err != nil {
		return out, err
	}
	err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, worksPath, key, map[string]any{"tenancy_id": source, "works": in.Works, "evidence": append([]ids.ID{}, in.Evidence...)}, &out)
	return out, err
}

func (s *Service) withdrawWorks(ctx context.Context, c *Call, in ProjectVersion, key string) (WorksPermission, error) {
	var out WorksPermission
	id, err := c.ID("id")
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, worksPath+"/"+id.String()+"/withdraw", key, in, &out)
	}
	return out, err
}

func askedWorks[In any](action string) func(context.Context, pgx.Tx, *Call, In, WorksPermission) (Done[WorksPermission], error) {
	return func(ctx context.Context, tx pgx.Tx, c *Call, _ In, p WorksPermission) (Done[WorksPermission], error) {
		if err := markRecords(ctx, tx, c.Account); err != nil {
			return Done[WorksPermission]{}, err
		}
		return done(p, "market.works_permission."+action, "works_permission", p.ID, map[string]any{"state": p.State})
	}
}

func (s *Service) projectRoutes() []Route {
	const tag, money, rented = "Construction projects", "Project payments", "Works in a rented place"
	which := q("works_id", "The contract, by its id in works")
	return []Route{
		get("/projects", tag, "My building projects, also those where I help somebody", s.projectList),
		remote(s, "POST", "/projects", tag, "Open a project on a place I bought, or for works that the owner allowed. No landlord account is needed", s.createProject, changedProject[ProjectInput]("created"), created),
		get("/projects/{id}", tag, "Everything about one project. may_build says whether the right to build stands now, and barrier what is missing", s.project),
		remote(s, "PATCH", "/projects/{id}/brief", tag, "Change the plan of a draft. Every other buyer agrees again", projectStep(s, to("/plan"), asIs[ProjectPlanInput]), changedProject[ProjectPlanInput]("planned")),
		remote(s, "POST", "/projects/{id}/start", tag, "Begin. The right to build and the agreement of all buyers are checked now", projectStep(s, to("/start"), asIs[ProjectVersion]), changedProject[ProjectVersion]("started")),
		remote(s, "POST", "/projects/{id}/consents", tag, "Agree to the plan as another buyer of the place, or refuse", projectStep(s, to("/consent"), asIs[ProjectAgreement]), changedProject[ProjectAgreement]("consent")),
		remote(s, "POST", "/projects/{id}/cancel", tag, "End a project before it is finished. Contracts must be ended first", projectStep(s, to("/cancel"), asIs[ProjectReason]), changedProject[ProjectReason]("cancelled")),
		remote(s, "POST", "/projects/{id}/people", tag, "Ask a member of my group to look after the project for a time. They never approve money or contracts", projectStep(s, to("/people"), s.projectPerson), changedProject[ProjectPersonInput]("person_invited")),
		remote(s, "POST", "/projects/{id}/people/answer", tag, "Accept or decline to represent somebody", projectStep(s, to("/people/answer"), asIs[ProjectInvitationAnswer]), changedProject[ProjectInvitationAnswer]("person_answered")),
		remote(s, "DELETE", "/projects/{id}/people/{person_id}", tag, "End a representation at once", projectStep(s, toItem("/people", "person_id", "/end"), nothing), changedProject[None]("person_ended")),
		remote(s, "POST", "/projects/{id}/units", tag, "Plan the buildings and units", projectStep(s, to("/units"), asIs[ProjectUnitsInput]), changedProject[ProjectUnitsInput]("units_planned")),
		get("/projects/{id}/budget", tag, "Original budget, approved changes, commitments, approved payments and the estimate to finish, apart from each other", s.projectBudget),
		get("/projects/{id}/works", tag, "The contracts of the project. Professionals are found, invited and compared under /professionals/requests and /professionals/tenders with this project as project_ref", part(s, func(p ConstructionProject) []ProjectWorks { return p.Works })),
		remote(s, "POST", "/projects/{id}/works", tag, "Offer a contract to a verified contractor with an inspector who is somebody else", projectStep(s, to("/works"), asIs[ProjectWorksInput]), changedProject[ProjectWorksInput]("works_offered")),
		remote(s, "POST", "/projects/{id}/works/{works_id}/approve", tag, "Approve the contract exactly as it was shown. It commits the budget and pays nothing", confirmed(s, projectStep(s, toItem("/works", "works_id", "/approve"), asIs[ProjectSeal])), changedProject[ProjectSeal]("works_approved"), stepUp),
		remote(s, "POST", "/projects/{id}/works/{works_id}/revoke", tag, "End a contract. Contractor and inspector lose access at once", projectStep(s, toItem("/works", "works_id", "/revoke"), asIs[ProjectSeal]), changedProject[ProjectSeal]("works_revoked")),
		get("/projects/{id}/works/{works_id}/quantities", tag, "The bill of quantities as the inspector reviewed it", func(ctx context.Context, c *Call) (domainkit.ProjectSchedule, error) {
			id, err := c.ID("works_id")
			var out domainkit.ProjectSchedule
			if err != nil {
				return out, err
			}
			base, err := worksOf(c, id)
			if err == nil {
				err = s.call(ctx, c.Account, ids.Nil, http.MethodGet, base+"/schedule", "", nil, &out)
			}
			return out, err
		}),
		remote(s, "POST", "/projects/{id}/works/{works_id}/quantities", tag, "Approve exactly this bill of quantities. Suppliers can be asked after that", confirmed(s, projectStep(s, toItem("/works", "works_id", "/schedule"), asIs[ProjectSeal])), changedProject[ProjectSeal]("quantities_approved"), stepUp),
		get("/projects/{id}/milestones", tag, "The stages, what they wait for and which are late", part(s, func(p ConstructionProject) []ProjectMilestone { return p.Milestones })),
		remote(s, "PUT", "/projects/{id}/milestones", tag, "Plan the stages, their order, dates, cost and evidence", projectStep(s, to("/milestones"), asIs[ProjectStagesInput]), changedProject[ProjectStagesInput]("milestones_planned")),
		remote(s, "POST", "/projects/{id}/milestones/{milestone_id}/decision", tag, "Accept inspected work, send it back, hold it or drop it. This never pays anybody", projectStep(s, toItem("/milestones", "milestone_id", "/decision"), asIs[ProjectStageDecision]), changedProject[ProjectStageDecision]("milestone_decided")),
		get("/projects/{id}/inspections", tag, "The stages that were reported or inspected, with what the inspector found", part(s, func(p ConstructionProject) []ProjectMilestone {
			return slices.DeleteFunc(p.Milestones, func(m ProjectMilestone) bool { return m.InspectedAt == nil && m.State != "REPORTED" })
		})),
		get("/projects/{id}/files", tag, "Papers and pictures, what each is worth and what does not fit", part(s, func(p ConstructionProject) []ProjectFile { return p.Files })),
		remote(s, "POST", "/projects/{id}/files", tag, "Add a survey, a design, an approval or evidence", projectStep(s, to("/files"), s.addPaper), changedProject[ProjectFileInput]("file_added")),
		route("GET", "/projects/{id}/files/{file_id}/link", tag, "A short-lived link to one paper or picture", nil, typeOf[anything](), s.projectFile),
		get("/projects/{id}/changes", tag, "Changes of cost, scope and time, and who asked for them", part(s, func(p ConstructionProject) []ProjectChange { return p.Changes })),
		remote(s, "POST", "/projects/{id}/changes", tag, "Change the cost, the scope or the end of a running project", projectStep(s, to("/changes"), asIs[ProjectChangeInput]), changedProject[ProjectChangeInput]("changed")),
		remote(s, "POST", "/projects/{id}/changes/{change_id}/answer", tag, "Approve or refuse what the contractor asked for", projectStep(s, toItem("/changes", "change_id", "/answer"), asIs[ProjectChangeAnswer]), changedProject[ProjectChangeAnswer]("change_answered")),
		get("/projects/{id}/handover", tag, "The finished works as the inspector approved them, with quantities, waste and warranties", ofWorks[domainkit.ProjectReceipt](s, "/handover"), which),
		remote(s, "POST", "/projects/{id}/handover", tag, "Accept exactly this handover. Bills stay separate decisions", func(ctx context.Context, c *Call, in ProjectHandoverInput, key string) (ConstructionProject, error) {
			return confirmed(s, projectStep(s, to("/works/"+in.Works.String()+"/handover"), func(context.Context, *Call, ProjectHandoverInput) (any, error) {
				return ProjectSeal{Version: in.Version, Digest: in.Digest}, nil
			}))(ctx, c, in, key)
		}, changedProject[ProjectHandoverInput]("handover_accepted"), stepUp),
		route("POST", "/projects/{id}/handover/photo", tag, "A short-lived link to a picture of an accepted visit", typeOf[ProjectPhotoInput](), typeOf[anything](), ask(s, s.projectPhoto), keyless),
		get("/projects/{id}/defects", tag, "Defects reported after the handover, their repair and what the inspector found", s.projectDefects, which, q("before", "The reference of the last defect of the previous page")),
		remote(s, "POST", "/projects/{id}/defects", tag, "Report a defect. The contractor repairs and the inspector decides", s.reportDefect, func(_ context.Context, _ pgx.Tx, c *Call, in ProjectDefectInput, d domainkit.ProjectDefects) (Done[domainkit.ProjectDefects], error) {
			return done(d, "market.project.defect_reported", "customer_project", in.Reference, map[string]any{"works_id": in.Works})
		}, created),
		remote(s, "POST", "/projects/{id}/complete", tag, "Close the project with what was really built. Finished units enter the property record once, now or when the purchase is received in Property Operations", confirmed(s, projectStep(s, to("/complete"), asIs[ProjectCompletion])), changedProject[ProjectCompletion]("completed"), stepUp),
		remote(s, "POST", "/projects/{id}/units/record", tag, "Try again to enter finished units into the property record", projectStep(s, to("/units/record"), nothing), changedProject[None]("units_recorded")),
		get("/projects/{id}/aftercare", tag, "Servicing, inspections and warranty checks after the handover", part(s, func(p ConstructionProject) []ProjectCare { return p.Aftercare })),
		remote(s, "POST", "/projects/{id}/aftercare", tag, "Plan something after the handover", projectStep(s, to("/aftercare"), asIs[ProjectCareInput]), changedProject[ProjectCareInput]("aftercare_planned")),
		remote(s, "POST", "/projects/{id}/aftercare/{task_id}/done", tag, "Mark it done. A repeated task gets its next date", projectStep(s, toItem("/aftercare", "task_id", "/done"), asIs[ProjectCareDone]), changedProject[ProjectCareDone]("aftercare_done")),

		get("/projects/{id}/orders", money, "Orders and visits of one contract that can be paid, and whether they were received", s.projectBills, which),
		route("POST", "/projects/{id}/charges/terms", money, "What one payment would be, with tax. Nothing is approved", typeOf[ProjectPaymentInput](), typeOf[ProjectPaymentTerms](), ask(s, s.paymentTerms), keyless),
		get("/projects/{id}/charges", money, "The payments I approved in one contract", s.projectPayments, which),
		remote(s, "POST", "/projects/{id}/charges", money, "Approve exactly these terms. Accepting work never does this", s.approvePayment, paidStep[ProjectPaymentTerms]("payment_approved"), created, stepUp),
		get("/projects/{id}/charges/{charge_id}", money, "One payment, as Payment knows it", s.projectPayment, which),
		remote(s, "POST", "/projects/{id}/charges/{charge_id}/checkout", money, "Pay an approved payment. Returning from the payment page proves nothing; read the payment", s.payCharge, paidStep[ProjectWorksRef]("payment_started"), stepUp),
		remote(s, "POST", "/projects/{id}/charges/{charge_id}/set-aside", money, "Set confirmed money aside for the supplier or artisan. They do not have it yet", s.setAside, paidStep[ProjectWorksRef]("payment_set_aside")),
		remote(s, "POST", "/projects/{id}/charges/{charge_id}/release", money, "Release set-aside money after the goods or the visit were accepted", s.release, paidStep[ProjectWorksRef]("payment_released"), stepUp),
		get("/projects/{id}/charges/{charge_id}/refunds/{refund_id}", money, "What became of a refund", s.projectRefund, which),

		get("/works-permissions", rented, "What I asked the owner to allow in the place I rent", s.worksPermissions),
		remote(s, "POST", "/works-permissions", rented, "Ask the owner to allow works. tenancy_id is my own tenancy record", s.askWorks, askedWorks[WorksPermissionInput]("asked"), created),
		remote(s, "POST", "/works-permissions/{id}/withdraw", rented, "Take back a request or give up a permission", s.withdrawWorks, askedWorks[ProjectVersion]("withdrawn")),
	}
}

// ProjectHandoverInput accepts one inspected handover.
type ProjectHandoverInput struct {
	Works   ids.ID `json:"works_id"`
	Version int64  `json:"version" schema:"min=1"`
	Digest  string `json:"digest" schema:"required,max=64"`
}

// ProjectPhotoInput names a picture of a visit in the handover.
type ProjectPhotoInput struct {
	Works   ids.ID `json:"works_id"`
	Request ids.ID `json:"request_id"`
	Booking ids.ID `json:"booking_id"`
	Digest  string `json:"report_digest" schema:"required,max=64"`
	Phase   string `json:"phase" schema:"required,enum=BEFORE|AFTER"`
	Index   int    `json:"index" schema:"min=0,max=100"`
}

func (s *Service) projectPhoto(ctx context.Context, c *Call, in ProjectPhotoInput) (json.RawMessage, error) {
	var out json.RawMessage
	base, err := worksOf(c, in.Works)
	if err == nil {
		err = s.call(ctx, c.Account, ids.Nil, http.MethodPost, base+"/photo", "", domainkit.ProjectPhoto{Request: in.Request, Booking: in.Booking, Digest: in.Digest, Phase: in.Phase, Index: in.Index}, &out)
	}
	return out, err
}

// ask is a question that needs a body. It changes nothing.
func ask[In, Out any](s *Service, fn func(context.Context, *Call, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		private(w)
		var in In
		var out Out
		err := httpx.DecodeJSON(w, r, &in, 64<<10)
		if err == nil {
			out, err = fn(r.Context(), callOf(r), in)
		}
		s.reply(w, r, out, err)
	}
}

func nothing(context.Context, *Call, None) (any, error) { return map[string]any{}, nil }

// confirmed refuses what binds the customer unless they proved a short time
// ago that it is them.
func confirmed[In, Out any](s *Service, fn func(context.Context, *Call, In, string) (Out, error)) func(context.Context, *Call, In, string) (Out, error) {
	return func(ctx context.Context, c *Call, in In, key string) (Out, error) {
		if err := s.confirmed(ctx, c); err != nil {
			var none Out
			return none, err
		}
		return fn(ctx, c, in, key)
	}
}
