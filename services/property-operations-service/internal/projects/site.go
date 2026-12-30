package projects

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Milestone is a stage of the work. The contractor reports it, the inspector
// looks at it and the customer decides.
type Milestone struct {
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

func milestones(ctx context.Context, q database.Querier, now time.Time, where string, args ...any) ([]Milestone, error) {
	list, err := all[Milestone](ctx, q, `SELECT id,works_id,position,name,description,after_ids,needs,starts_on,ends_on,cost_minor,state,report,percent,finding,inspected_at,decision,accepted_at,version,false FROM property_operations.customer_project_milestones `+where, args...)
	for i, m := range list {
		list[i].Late = m.State != "ACCEPTED" && m.State != "DROPPED" && m.Ends.AddDate(0, 0, 1).Before(now)
	}
	return list, err
}

var fileKinds = []string{"SURVEY", "DESIGN", "STRUCTURAL", "APPROVAL", "QUANTITIES", "SOIL", "ENVIRONMENT", "PHOTO", "VIDEO", "WALKTHROUGH", "REPORT", "CERTIFICATE", "WARRANTY", "MANUAL", "OTHER"}

// MilestonePlan is one planned stage. after names earlier positions.
type MilestonePlan struct {
	Works       *ids.ID  `json:"works_id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	After       []int    `json:"after"`
	Needs       []string `json:"needs"`
	Starts      string   `json:"starts_on"`
	Ends        string   `json:"ends_on"`
	Cost        int64    `json:"cost_minor"`
}

// MilestonesInput replaces the stages that nobody has started.
type MilestonesInput struct {
	Version    int64           `json:"version"`
	Milestones []MilestonePlan `json:"milestones"`
}

// SetMilestones plans the stages. Stages with a report stay as they are and
// new ones follow them.
func SetMilestones(ctx context.Context, tx pgx.Tx, id, who ids.ID, in MilestonesInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "DRAFT", "ACTIVE")
	if err != nil {
		return err
	}
	if in.Version != p.Version {
		return stale()
	}
	if len(in.Milestones) > 100 {
		return apperrors.InvalidRequest("Plan up to 100 stages.")
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_files SET milestone_id=NULL WHERE milestone_id IN (SELECT id FROM property_operations.customer_project_milestones WHERE project_id=$1 AND state='PLANNED')`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM property_operations.customer_project_milestones WHERE project_id=$1 AND state='PLANNED'`, id); err != nil {
		return err
	}
	kept := 0
	if err = tx.QueryRow(ctx, `SELECT coalesce(max(position),0) FROM property_operations.customer_project_milestones WHERE project_id=$1`, id).Scan(&kept); err != nil {
		return err
	}
	planned := make([]ids.ID, len(in.Milestones))
	var cost int64
	for i, m := range in.Milestones {
		planned[i] = ids.New()
		from, to, err := period(m.Starts, m.Ends)
		if err != nil {
			return err
		}
		if n := len(strings.TrimSpace(m.Name)); n < 2 || len(m.Name) > 200 || len(m.Description) > 2000 || m.Cost < 0 || m.Cost > maxMinor || len(m.Needs) > 15 {
			return apperrors.InvalidRequest("Give every stage a name and a cost that is not negative.")
		}
		if cost += m.Cost; cost > p.budget() {
			return apperrors.Conflict("BUDGET_EXCEEDED", "The planned stages cost more than the project's budget.")
		}
		after := []ids.ID{}
		for _, a := range m.After {
			if a < 1 || a > i {
				return apperrors.InvalidRequest("A stage can only follow stages before it in the list.")
			}
			after = append(after, planned[a-1])
		}
		for _, n := range m.Needs {
			if !slices.Contains(fileKinds, n) {
				return apperrors.InvalidRequest("Unknown kind of evidence: " + n + ".")
			}
		}
		if m.Works != nil {
			w, err := one(ctx, tx, id, *m.Works, "")
			if err != nil {
				return err
			}
			if w.State == "REVOKED" || w.Receipt != nil {
				return stale()
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_milestones(id,project_id,works_id,position,name,description,after_ids,needs,starts_on,ends_on,cost_minor,state,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'PLANNED',$12,$12)`,
			planned[i], id, m.Works, kept+i+1, strings.TrimSpace(m.Name), m.Description, after, append([]string{}, m.Needs...), from, to, m.Cost, now); err != nil {
			return err
		}
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "STAGES_PLANNED", by: sponsor, actor: who, summary: "The stages were planned."}, now)
}

// StageDecision is what the customer decides about a stage.
type StageDecision struct {
	Version int64  `json:"version"`
	Action  string `json:"action"`
	Note    string `json:"note"`
}

var stageMoves = map[string]struct {
	from []string
	to   string
}{
	"ACCEPT": {[]string{"INSPECTED"}, "ACCEPTED"},
	"REWORK": {[]string{"REPORTED", "INSPECTED", "FAILED"}, "REWORK"},
	"HOLD":   {[]string{"PLANNED", "IN_PROGRESS", "REPORTED", "INSPECTED", "FAILED", "REWORK"}, "HELD"},
	"RESUME": {[]string{"HELD"}, "IN_PROGRESS"},
	"DROP":   {[]string{"PLANNED", "HELD", "FAILED", "REWORK"}, "DROPPED"},
}

// DecideStage accepts, sends back, holds, resumes or drops a stage. A stage
// is accepted only after the independent inspector passed it.
func DecideStage(ctx context.Context, tx pgx.Tx, id, stage, who ids.ID, in StageDecision, now time.Time) error {
	if _, err := mine(ctx, tx, id, who, "ACTIVE"); err != nil {
		return err
	}
	m, err := stageOf(ctx, tx, id, stage, now)
	if err != nil {
		return err
	}
	move, ok := stageMoves[in.Action]
	if !ok || len(in.Note) > 2000 || in.Action != "ACCEPT" && in.Action != "RESUME" && len(strings.TrimSpace(in.Note)) < 3 {
		return apperrors.InvalidRequest("Decide ACCEPT, REWORK, HOLD, RESUME or DROP, and say why unless you accept.")
	}
	if m.Version != in.Version || !slices.Contains(move.from, m.State) {
		return apperrors.Conflict("STAGE_STATE_CHANGED", "The stage is "+m.State+"; read it again.")
	}
	var at *time.Time
	if move.to == "ACCEPTED" {
		at = &now
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_milestones SET state=$2,decision=$3,accepted_at=$4,version=version+1,updated_at=$5 WHERE id=$1`, stage, move.to, in.Note, at, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "STAGE", id: stage, action: "STAGE_" + move.to, by: sponsor, actor: who, summary: clip(in.Note)}, now)
}

func clip(v string) string {
	if r := []rune(v); len(r) > 500 {
		return string(r[:500])
	}
	return v
}

func stageOf(ctx context.Context, tx pgx.Tx, project, stage ids.ID, now time.Time) (Milestone, error) {
	list, err := milestones(ctx, tx, now, `WHERE id=$1 AND project_id=$2 FOR UPDATE`, stage, project)
	if err != nil {
		return Milestone{}, err
	}
	if len(list) == 0 {
		return Milestone{}, apperrors.NotFound("STAGE_NOT_FOUND", "There is no such stage in this project.")
	}
	return list[0], nil
}

// FileInput adds a paper or a picture. captured_at and the place are what the
// device said; they prove nothing by themselves.
type FileInput struct {
	Stage     *ids.ID    `json:"milestone_id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Media     *ids.ID    `json:"media_id"`
	Report    *ids.ID    `json:"report_id"`
	Replaces  *ids.ID    `json:"replaces"`
	Captured  *time.Time `json:"captured_at"`
	Latitude  *float64   `json:"latitude"`
	Longitude *float64   `json:"longitude"`
}

// File is one entry of the project's papers.
type File struct {
	ID        ids.ID     `json:"id"`
	Stage     *ids.ID    `json:"milestone_id"`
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

const fileFields = `id,milestone_id,kind,title,report_id,standing,replaces,state,given_by,captured_at,latitude,longitude,doubts,created_at`

// addFile keeps a paper with everything that is odd about it. A file is not
// refused for being doubtful: people decide, and they see the doubt.
func addFile(ctx context.Context, tx pgx.Tx, p Project, in FileInput, by string, who ids.ID, now time.Time) (ids.ID, error) {
	if !slices.Contains(fileKinds, in.Kind) || len(strings.TrimSpace(in.Title)) < 2 || len(in.Title) > 200 || (in.Media == nil) == (in.Report == nil) || (in.Latitude == nil) != (in.Longitude == nil) {
		return ids.Nil, apperrors.InvalidRequest("Give a kind, a title and one file or one signed report.")
	}
	if in.Latitude != nil && (math.Abs(*in.Latitude) > 90 || math.Abs(*in.Longitude) > 180) {
		return ids.Nil, apperrors.InvalidRequest("The place is not on a map.")
	}
	standing, doubts := "AS_GIVEN", []string{}
	if in.Report != nil {
		standing = "SIGNED_REPORT"
	}
	if in.Stage != nil {
		if _, err := stageOf(ctx, tx, p.ID, *in.Stage, now); err != nil {
			return ids.Nil, err
		}
	}
	if in.Replaces != nil {
		tag, err := tx.Exec(ctx, `UPDATE property_operations.customer_project_files SET state='REPLACED' WHERE id=$1 AND project_id=$2 AND state='LIVE' AND (account_id=$3 OR $4)`, in.Replaces, p.ID, who, by == sponsor)
		if err != nil {
			return ids.Nil, err
		}
		if tag.RowsAffected() == 0 {
			return ids.Nil, stale()
		}
	}
	if in.Media != nil {
		var same, other bool
		if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(project_id=$2 AND state='LIVE'),false),coalesce(bool_or(project_id<>$2),false) FROM property_operations.customer_project_files WHERE media_id=$1`, in.Media, p.ID).Scan(&same, &other); err != nil {
			return ids.Nil, err
		}
		if same {
			doubts = append(doubts, "SAME_FILE_TWICE")
		}
		if other {
			doubts = append(doubts, "USED_IN_ANOTHER_PROJECT")
		}
	}
	if picture := slices.Contains([]string{"PHOTO", "VIDEO", "WALKTHROUGH"}, in.Kind); picture || in.Captured != nil {
		switch {
		case in.Captured == nil:
			doubts = append(doubts, "TIME_UNKNOWN")
		case in.Captured.After(now.Add(10*time.Minute)) || in.Captured.Before(p.Starts.AddDate(0, 0, -30)):
			doubts = append(doubts, "TIME_DOUBTFUL")
		}
		far, known, err := farFromPlace(ctx, tx, p, in)
		if err != nil {
			return ids.Nil, err
		}
		if far {
			doubts = append(doubts, "FAR_FROM_THE_PLACE")
		} else if picture && !known {
			doubts = append(doubts, "PLACE_UNKNOWN")
		}
	}
	id := ids.New()
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.customer_project_files(id,project_id,milestone_id,kind,title,media_id,report_id,standing,replaces,state,given_by,account_id,captured_at,latitude,longitude,doubts,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'LIVE',$10,$11,$12,$13,$14,$15,$16)`,
		id, p.ID, in.Stage, in.Kind, strings.TrimSpace(in.Title), in.Media, in.Report, standing, in.Replaces, by, who, in.Captured, in.Latitude, in.Longitude, doubts, now)
	return id, err
}

// farFromPlace compares with the coordinates of the property record, when
// both are known. Two kilometres allow for large sites and weak devices.
func farFromPlace(ctx context.Context, q database.Querier, p Project, in FileInput) (far, known bool, err error) {
	if in.Latitude == nil {
		return false, false, nil
	}
	var lat, long *float64
	err = q.QueryRow(ctx, `SELECT latitude,longitude FROM property_operations.project_place($1)`, p.ID).Scan(&lat, &long)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (lat == nil || long == nil) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	rad := math.Pi / 180
	a, b := *lat*rad, *in.Latitude*rad
	h := math.Pow(math.Sin((b-a)/2), 2) + math.Cos(a)*math.Cos(b)*math.Pow(math.Sin((*in.Longitude-*long)*rad/2), 2)
	return 2*6371*math.Asin(math.Min(1, math.Sqrt(h))) > 2, true, nil
}

// AddFile is a paper by the customer, another buyer or a representative.
func AddFile(ctx context.Context, tx pgx.Tx, id, who ids.ID, in FileInput, now time.Time) error {
	p, err := load(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	r, may, err := role(ctx, tx, p, who, now)
	if err != nil {
		return err
	}
	by := sponsor
	if r == representative {
		if by = representative; !contains(may, "EVIDENCE") {
			return apperrors.PermissionDenied("You were not asked to give evidence.")
		}
	} else if r == invited {
		return apperrors.PermissionDenied("Answer the invitation first.")
	}
	if p.State == "CANCELLED" {
		return stale()
	}
	file, err := addFile(ctx, tx, p, in, by, who, now)
	if err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "FILE", id: file, action: "FILE_ADDED", by: by, actor: who, summary: in.Kind}, now)
}

// FileOf finds the stored file behind an entry for somebody who may see it.
func FileOf(ctx context.Context, q database.Querier, id, file, who ids.ID, now time.Time) (ids.ID, error) {
	p, err := load(ctx, q, id, "")
	if err != nil {
		return ids.Nil, err
	}
	r, _, err := role(ctx, q, p, who, now)
	if err == nil && r == invited {
		err = errNoProject
	}
	if err != nil {
		return ids.Nil, err
	}
	var media *ids.ID
	err = q.QueryRow(ctx, `SELECT media_id FROM property_operations.customer_project_files WHERE id=$1 AND project_id=$2 AND state<>'WITHDRAWN' AND ($3 OR kind IN ('PHOTO','VIDEO','WALKTHROUGH','DESIGN','STRUCTURAL','APPROVAL','MANUAL'))`, file, id, r != representative).Scan(&media)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && media == nil {
		return ids.Nil, apperrors.NotFound("PROJECT_FILE_NOT_FOUND", "There is no such file for you in this project.")
	}
	if err != nil {
		return ids.Nil, err
	}
	return *media, nil
}

// Site is what a contractor or an inspector sees of the project behind their
// contract. It names no customer and no price of anybody else.
type Site struct {
	Contract   ids.ID      `json:"contract_id"`
	Title      string      `json:"title"`
	Kind       string      `json:"kind"`
	Brief      Brief       `json:"brief"`
	Role       string      `json:"role"`
	State      string      `json:"state"`
	Units      []Unit      `json:"units"`
	Milestones []Milestone `json:"milestones"`
	Files      []File      `json:"files"`
	Changes    []Change    `json:"changes"`
}

// siteOf proves the professional behind a report. The assignment is read
// again on every step, so a revoked contractor is out at once.
func siteOf(ctx context.Context, q database.Querier, contract, who ids.ID, now time.Time) (Project, Works, string, error) {
	list, err := worksOf(ctx, q, `WHERE contract_id=$1 AND $2 IN (contractor,inspector)`, contract, who)
	if err != nil {
		return Project{}, Works{}, "", err
	}
	if len(list) == 0 {
		return Project{}, Works{}, "", errNoGrant
	}
	p, w, err := current(ctx, q, list[0].ID, false, now)
	if err != nil {
		return p, w, "", err
	}
	if w.Grant.Inspector == who {
		return p, w, "INSPECTOR", nil
	}
	return p, w, "CONTRACTOR", nil
}

// ReadSite shows the site of one contract to its two professionals.
func ReadSite(ctx context.Context, q database.Querier, contract, who ids.ID, now time.Time) (Site, error) {
	p, w, as, err := siteOf(ctx, q, contract, who, now)
	if err != nil {
		return Site{}, err
	}
	s := Site{Contract: contract, Title: p.Title, Kind: p.Kind, Brief: p.Brief, Role: as, State: p.State}
	if s.Units, err = units(ctx, q, p.ID); err != nil {
		return s, err
	}
	if s.Milestones, err = milestones(ctx, q, now, `WHERE works_id=$1 ORDER BY position,id`, w.ID); err != nil {
		return s, err
	}
	if s.Files, err = all[File](ctx, q, `SELECT `+fileFields+` FROM property_operations.customer_project_files WHERE project_id=$1 AND state='LIVE' AND (account_id=$2 OR milestone_id IN (SELECT id FROM property_operations.customer_project_milestones WHERE works_id=$3) OR kind IN ('SURVEY','DESIGN','STRUCTURAL','APPROVAL','QUANTITIES','SOIL','ENVIRONMENT')) ORDER BY id LIMIT 500`, p.ID, who, w.ID); err != nil {
		return s, err
	}
	s.Changes, err = all[Change](ctx, q, `SELECT `+changeFields+` FROM property_operations.customer_project_changes WHERE works_id=$1 ORDER BY id LIMIT 200`, w.ID)
	return s, err
}

// SiteFile finds a stored file for a professional of the contract.
func SiteFile(ctx context.Context, q database.Querier, contract, file, who ids.ID, now time.Time) (ids.ID, error) {
	s, err := ReadSite(ctx, q, contract, who, now)
	if err != nil {
		return ids.Nil, err
	}
	var media *ids.ID
	if slices.ContainsFunc(s.Files, func(f File) bool { return f.ID == file }) {
		err = q.QueryRow(ctx, `SELECT media_id FROM property_operations.customer_project_files WHERE id=$1`, file).Scan(&media)
	}
	if err == nil && media == nil {
		err = apperrors.NotFound("PROJECT_FILE_NOT_FOUND", "There is no such file for you in this project.")
	}
	if err != nil {
		return ids.Nil, err
	}
	return *media, nil
}

// SiteReport is one step on site by the contractor or the inspector.
type SiteReport struct {
	Action  string      `json:"action"`
	Stage   *ids.ID     `json:"milestone_id"`
	Version int64       `json:"version"`
	Percent int         `json:"percent"`
	Text    string      `json:"text"`
	Files   []FileInput `json:"files"`
	Change  ChangeInput `json:"change"`
}

// ReportSite records what a professional says about the site.
func ReportSite(ctx context.Context, tx pgx.Tx, contract, who ids.ID, in SiteReport, now time.Time) error {
	list, err := worksOf(ctx, tx, `WHERE contract_id=$1 AND $2 IN (contractor,inspector)`, contract, who)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errNoGrant
	}
	if _, err = load(ctx, tx, list[0].Project, " FOR UPDATE"); err != nil {
		return err
	}
	p, w, as, err := siteOf(ctx, tx, contract, who, now)
	if err != nil {
		return err
	}
	builder := map[string]bool{"START": true, "REPORT": true, "ASK_CHANGE": true, "ADD_FILES": true}
	if in.Action != "ADD_FILES" && builder[in.Action] != (as == "CONTRACTOR") || !builder[in.Action] && in.Action != "PASS" && in.Action != "FAIL" {
		return apperrors.PermissionDenied("The contractor may START, REPORT, ASK_CHANGE and ADD_FILES; the inspector may PASS, FAIL and ADD_FILES.")
	}
	if len(in.Text) > 2000 || len(in.Files) > 20 || in.Percent < 0 || in.Percent > 100 {
		return apperrors.InvalidRequest("Write up to 2000 characters and add up to 20 files.")
	}
	if in.Action == "ASK_CHANGE" {
		in.Change.Works = &w.ID
		c, err := addChange(ctx, tx, p, in.Change, as, who, now)
		if err != nil {
			return err
		}
		return record(ctx, tx, step{project: p.ID, subject: "CHANGE", id: c.ID, action: "CHANGE_ASKED", by: as, actor: who, summary: clip(c.Reason)}, now)
	}
	if in.Stage == nil {
		return apperrors.InvalidRequest("Name the stage.")
	}
	m, err := stageOf(ctx, tx, p.ID, *in.Stage, now)
	if err != nil {
		return err
	}
	if m.Works == nil || *m.Works != w.ID {
		return apperrors.NotFound("STAGE_NOT_FOUND", "There is no such stage in this contract.")
	}
	if m.Version != in.Version {
		return stale()
	}
	for _, f := range in.Files {
		f.Stage, f.Report = in.Stage, nil
		if _, err = addFile(ctx, tx, p, f, as, who, now); err != nil {
			return err
		}
	}
	from, to := map[string][]string{"START": {"PLANNED", "REWORK"}, "REPORT": {"IN_PROGRESS", "REWORK"}, "PASS": {"REPORTED"}, "FAIL": {"REPORTED"}, "ADD_FILES": {m.State}}[in.Action],
		map[string]string{"START": "IN_PROGRESS", "REPORT": "REPORTED", "PASS": "INSPECTED", "FAIL": "FAILED", "ADD_FILES": m.State}[in.Action]
	if !slices.Contains(from, m.State) || in.Action == "ADD_FILES" && (len(in.Files) == 0 || m.State == "ACCEPTED" || m.State == "DROPPED") {
		return apperrors.Conflict("STAGE_STATE_CHANGED", "The stage is "+m.State+"; read it again.")
	}
	said := len(strings.TrimSpace(in.Text)) >= 3
	switch in.Action {
	case "START":
		var waiting int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM property_operations.customer_project_milestones WHERE id=ANY($1) AND state NOT IN ('ACCEPTED','DROPPED')`, m.After).Scan(&waiting); err != nil {
			return err
		}
		if waiting > 0 {
			return apperrors.Conflict("EARLIER_STAGE_OPEN", "An earlier stage was not accepted yet.")
		}
		_, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_milestones SET state=$2,version=version+1,updated_at=$3 WHERE id=$1`, m.ID, to, now)
	case "REPORT":
		var missing []string
		if err = tx.QueryRow(ctx, `SELECT array(SELECT n FROM unnest($2::text[]) n WHERE NOT EXISTS (SELECT FROM property_operations.customer_project_files f WHERE f.milestone_id=$1 AND f.state='LIVE' AND f.kind=n))`, m.ID, m.Needs).Scan(&missing); err != nil {
			return err
		}
		if len(missing) > 0 || !said {
			return apperrors.Conflict("STAGE_EVIDENCE_MISSING", "Describe the work and add the evidence this stage needs: "+strings.Join(missing, ", ")+".")
		}
		_, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_milestones SET state=$2,report=$3,percent=$4,finding='',inspected_by=NULL,inspected_at=NULL,version=version+1,updated_at=$5 WHERE id=$1`, m.ID, to, in.Text, in.Percent, now)
	case "PASS", "FAIL":
		if !said {
			return apperrors.InvalidRequest("Say what you found.")
		}
		_, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_milestones SET state=$2,finding=$3,inspected_by=$4,inspected_at=$5,version=version+1,updated_at=$5 WHERE id=$1`, m.ID, to, in.Text, who, now)
	}
	if err != nil {
		return err
	}
	return record(ctx, tx, step{project: p.ID, subject: "STAGE", id: m.ID, action: "SITE_" + in.Action, by: as, actor: who, summary: clip(in.Text)}, now)
}
