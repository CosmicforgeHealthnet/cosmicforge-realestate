package projects

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func fill(ctx context.Context, q database.Querier, v *View, who ids.ID, full bool, now time.Time) (err error) {
	p := v.Project
	if full {
		stored, err := load(ctx, q, p.ID, "")
		if err != nil {
			return err
		}
		m, err := money(ctx, q, stored)
		if err != nil {
			return err
		}
		v.Money = &m
		if p.Acquisition != nil {
			if v.Consents, err = all[Agreement](ctx, q, `SELECT x.name,coalesce((SELECT CASE WHEN k.agreed THEN 'AGREED' ELSE 'REFUSED' END FROM property_operations.customer_project_consents k WHERE k.project_id=$1 AND k.customer_id=x.customer_id AND k.plan_version=$2),'WAITING'),x.customer_id=$3
 FROM property_operations.acquisition_parties x WHERE x.acquisition_id=$4 AND x.state='CONFIRMED' AND x.customer_id<>$5 ORDER BY x.created_at,x.id`, p.ID, p.Plan, who, p.Acquisition, stored.Customer); err != nil {
				return err
			}
			if err = q.QueryRow(ctx, `SELECT coalesce(held_origin,'') FROM property_operations.acquisitions WHERE id=$1`, p.Acquisition).Scan(&v.HeldIn); err != nil {
				return err
			}
		}
		if v.Changes, err = all[Change](ctx, q, `SELECT `+changeFields+` FROM property_operations.customer_project_changes WHERE project_id=$1 ORDER BY id LIMIT 500`, p.ID); err != nil {
			return err
		}
		if v.People, err = all[Person](ctx, q, `SELECT id,name,permissions,state,until,version,false FROM property_operations.customer_project_people WHERE project_id=$1 ORDER BY id LIMIT 200`, p.ID); err != nil {
			return err
		}
	} else if v.People, err = all[Person](ctx, q, `SELECT id,name,permissions,state,until,version,true FROM property_operations.customer_project_people WHERE project_id=$1 AND customer_id=$2 AND state='ACTIVE'`, p.ID, who); err != nil {
		return err
	}
	if v.Units, err = units(ctx, q, p.ID); err != nil {
		return err
	}
	if v.Milestones, err = milestones(ctx, q, now, `WHERE project_id=$1 ORDER BY position,id`, p.ID); err != nil {
		return err
	}
	list, err := worksOf(ctx, q, `WHERE project_id=$1 ORDER BY id`, p.ID)
	if err != nil {
		return err
	}
	for _, w := range list {
		v.Works = append(v.Works, w.view(full))
	}
	if v.Files, err = all[File](ctx, q, `SELECT `+fileFields+` FROM property_operations.customer_project_files WHERE project_id=$1 AND ($2 OR kind IN ('PHOTO','VIDEO','WALKTHROUGH','DESIGN','STRUCTURAL','APPROVAL','MANUAL')) ORDER BY id LIMIT 1000`, p.ID, full); err != nil {
		return err
	}
	if v.Aftercare, err = all[Care](ctx, q, `SELECT id,unit_id,kind,title,due_on,every_days,done_at,note,version FROM property_operations.customer_project_aftercare WHERE project_id=$1 ORDER BY due_on,id LIMIT 500`, p.ID); err != nil {
		return err
	}
	if v.History, err = all[Event](ctx, q, `SELECT subject,subject_id,action,actor_role,summary,created_at FROM property_operations.customer_project_events WHERE project_id=$1 AND ($2 OR subject IN ('PROJECT','STAGE','FILE')) ORDER BY id DESC LIMIT 500`, p.ID, full); err != nil {
		return err
	}
	if !full {
		for i := range v.Milestones {
			v.Milestones[i].Cost = 0
		}
	}
	v.NextActions = v.next()
	return nil
}

// next says what the caller can do now, in the order of the work.
func (v View) next() []string {
	out := []string{}
	add := func(ok bool, action string) {
		if ok {
			out = append(out, action)
		}
	}
	if v.Role == buyer {
		for _, c := range v.Consents {
			add(c.Mine && c.Answer == "WAITING" && (v.State == "DRAFT" || v.State == "ACTIVE"), "ANSWER_PLAN")
		}
		return out
	}
	if v.Role != sponsor {
		add(contains(v.Permissions, "EVIDENCE") && v.State != "CANCELLED", "ADD_FILE")
		add(contains(v.Permissions, "REPORT_DEFECT"), "REPORT_DEFECT")
		return out
	}
	open, accepted, entered := false, false, true
	switch v.State {
	case "DRAFT":
		add(true, "CHANGE_PLAN")
		add(v.MayBuild, "START")
	case "ACTIVE":
		add(v.MayBuild, "PROPOSE_WORKS")
		for _, w := range v.Works {
			add(w.State == "PENDING", "APPROVE_WORKS")
			open = open || w.State != "REVOKED" && !w.HandedOver
			accepted = accepted || w.HandedOver
		}
		for _, m := range v.Milestones {
			add(m.State == "INSPECTED" || m.State == "FAILED", "DECIDE_STAGE")
			open = open || m.State != "ACCEPTED" && m.State != "DROPPED"
		}
		for _, c := range v.Changes {
			add(c.State == "PROPOSED", "ANSWER_CHANGE")
		}
		add(accepted && !open, "COMPLETE")
	case "COMPLETED":
		for _, u := range v.Units {
			entered = entered && (u.State != "BUILT" || u.Record != nil)
		}
		add(!entered && v.HeldIn != "", "RECORD_UNITS")
		add(!entered && v.HeldIn == "", "RECEIVE_IN_PROPERTY_OPERATIONS")
		add(true, "PLAN_AFTERCARE")
	}
	return out
}

// Item is a project in a list.
type Item struct {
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

// List shows the projects that concern one customer.
func List(ctx context.Context, q database.Querier, who ids.ID, now time.Time) ([]Item, error) {
	return all[Item](ctx, q, `SELECT p.id,p.title,p.kind,p.state,CASE WHEN p.customer_id=$1 THEN 'CUSTOMER' WHEN b.yes THEN 'CO_BUYER' WHEN m.state='INVITED' THEN 'INVITED' ELSE 'REPRESENTATIVE' END,p.starts_on,p.ends_on,
 s.total,s.accepted,s.late,p.version,p.updated_at FROM property_operations.customer_projects p
 LEFT JOIN property_operations.customer_project_people m ON m.project_id=p.id AND m.customer_id=$1 AND m.state IN ('INVITED','ACTIVE') AND m.until>$2
 CROSS JOIN LATERAL (SELECT EXISTS(SELECT FROM property_operations.acquisition_parties x WHERE x.acquisition_id=p.acquisition_id AND x.customer_id=$1 AND x.state='CONFIRMED') AS yes) b
 CROSS JOIN LATERAL (SELECT count(*)::int AS total,(count(*) FILTER (WHERE state='ACCEPTED'))::int AS accepted,(count(*) FILTER (WHERE state NOT IN ('ACCEPTED','DROPPED') AND ends_on<$2::timestamptz::date))::int AS late FROM property_operations.customer_project_milestones WHERE project_id=p.id) s
 WHERE p.customer_id=$1 OR b.yes OR m.id IS NOT NULL ORDER BY p.updated_at DESC,p.id DESC LIMIT 200`, who, now)
}
