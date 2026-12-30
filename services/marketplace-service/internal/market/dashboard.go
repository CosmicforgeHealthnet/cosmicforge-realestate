package market

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Task is something that waits for the customer.
type Task struct {
	Kind     string     `json:"kind"`
	ID       ids.ID     `json:"id"`
	Family   string     `json:"family"`
	Title    string     `json:"title"`
	State    string     `json:"state"`
	Actions  []string   `json:"actions"`
	DueAt    *time.Time `json:"due_at"`
	Overdue  bool       `json:"overdue"`
	For      *ids.ID    `json:"group_id"`
	Priority int        `json:"priority"`
}

func (s *Service) taskList(ctx context.Context, account ids.ID) ([]Task, error) {
	rows, err := s.RT.Pool.Query(ctx, `WITH mine AS (
 SELECT r.*,NULL::uuid AS circle FROM market_records r WHERE r.account_id=$1 AND r.ended_access_at IS NULL
 UNION ALL SELECT r.*,x.circle_id FROM market_circle_members m JOIN market_circles c ON c.id=m.circle_id AND c.closed_at IS NULL JOIN market_circle_records x ON x.circle_id=c.id JOIN market_records r ON r.id=x.record_id AND r.account_id<>$1 AND r.ended_access_at IS NULL WHERE m.account_id=$1 AND m.state='ACTIVE' AND m.permissions && '{ACT,SIGN}'::text[])
 SELECT * FROM (
 SELECT 'RECORD' AS kind,id,family,title,state,(SELECT array_agg(a) FROM unnest(next_actions) a WHERE NOT a=ANY($2)) AS actions,respond_by AS due,circle FROM mine WHERE EXISTS (SELECT 1 FROM unnest(next_actions) a WHERE NOT a=ANY($2))
 UNION ALL SELECT 'APPLICATION_DRAFT',a.id,'APPLICATION',p.title,'DRAFT','{SUBMIT}',NULL,NULL FROM market_applications a JOIN market_properties p ON p.id=a.property_id WHERE a.account_id=$1 AND a.state='DRAFT'
 UNION ALL SELECT 'STAY_PAYMENT',id,'STAY','',state,'{PAY}',hold_expires_at,NULL FROM checkouts WHERE account_id=$1 AND state='HELD' AND hold_expires_at>now()
 UNION ALL SELECT 'CASE',id,'CASE',category,state,'{ANSWER}',respond_by,NULL FROM market_cases WHERE account_id=$1 AND state='INFORMATION_NEEDED'
 UNION ALL SELECT 'SHARED_COST',e.id,e.kind,e.title,'OPEN','{SETTLE}',e.due_on::timestamptz,e.circle_id FROM market_expense_shares h JOIN market_circle_members m ON m.id=h.member_id JOIN market_expenses e ON e.id=h.expense_id WHERE m.account_id=$1 AND m.state='ACTIVE' AND h.settled_minor<h.amount_minor AND NOT EXISTS (SELECT 1 FROM market_expenses x WHERE x.corrects_id=e.id)
 UNION ALL SELECT 'UTILITY_BILL',b.id,u.kind,u.supplier,b.state,'{PAY_SUPPLIER,DISPUTE}',b.due_on::timestamptz,NULL FROM market_utility_bills b JOIN market_utilities u ON u.id=b.utility_id WHERE u.account_id=$1 AND b.kind='BILL' AND b.state='OPEN' AND b.paid_minor<b.mine_minor
 UNION ALL SELECT 'TRUST_ITEM',id,kind,title,state,'{RENEW}',expires_at,NULL FROM market_trust_items WHERE account_id=$1 AND state IN ('VERIFIED','ACTIVE','EXPIRED') AND expires_at<now()+interval '30 days'
 UNION ALL SELECT 'PROFILE',id,'ACCOUNT','','INCOMPLETE','{CONFIRM_EMAIL}',NULL,NULL FROM domain_accounts WHERE id=$1 AND email_verified_at IS NULL
 ) t ORDER BY due NULLS LAST,id LIMIT 200`, account, optional)
	if err != nil {
		return nil, err
	}
	out, now := []Task{}, s.RT.Now()
	for rows.Next() {
		var t Task
		if err = rows.Scan(&t.Kind, &t.ID, &t.Family, &t.Title, &t.State, &t.Actions, &t.DueAt, &t.For); err != nil {
			return nil, err
		}
		t.Priority = 3
		if t.DueAt != nil {
			t.Overdue = t.DueAt.Before(now)
			switch left := t.DueAt.Sub(now); {
			case left < 24*time.Hour:
				t.Priority = 1
			case left < 7*24*time.Hour:
				t.Priority = 2
			}
		}
		out = append(out, t)
	}
	slices.SortStableFunc(out, func(a, b Task) int { return a.Priority - b.Priority })
	return out, rows.Err()
}

// TaskPage says what waits and whether the answer is current.
type TaskPage struct {
	Items   []Task `json:"items"`
	Current bool   `json:"checked_with_source"`
}

func (s *Service) tasks(ctx context.Context, c *Call) (TaskPage, error) {
	current, err := s.fresh(ctx, c.Account, false)
	if err != nil {
		return TaskPage{}, err
	}
	list, err := s.taskList(ctx, c.Account)
	return TaskPage{list, current}, err
}

// Day is one entry of the calendar.
type Day struct {
	Kind   string     `json:"kind"`
	ID     ids.ID     `json:"id"`
	Family string     `json:"family"`
	Title  string     `json:"title"`
	State  string     `json:"state"`
	At     time.Time  `json:"at"`
	Until  *time.Time `json:"until"`
	AllDay bool       `json:"all_day"`
}

// Calendar is everything with a date.
type Calendar struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Items   []Day     `json:"items"`
	Current bool      `json:"checked_with_source"`
}

func (s *Service) days(ctx context.Context, account ids.ID, from, to time.Time, limit int) ([]Day, error) {
	rows, err := s.RT.Pool.Query(ctx, `WITH r AS (SELECT * FROM market_records WHERE account_id=$1 AND ended_access_at IS NULL AND state NOT IN ('CANCELLED','WITHDRAWN','REJECTED','DECLINED','EXPIRED'))
 SELECT * FROM (
 SELECT CASE family WHEN 'VIEWING' THEN 'VIEWING' WHEN 'STAY' THEN 'CHECK_IN' WHEN 'REPAIR' THEN 'REPAIR_VISIT' ELSE family||'_STARTS' END AS kind,id,family,title,state,starts_at AS at,CASE WHEN family='VIEWING' THEN ends_at END AS until,family NOT IN ('VIEWING','REPAIR') AS day FROM r WHERE starts_at IS NOT NULL
 UNION ALL SELECT CASE family WHEN 'STAY' THEN 'CHECK_OUT' ELSE family||'_ENDS' END,id,family,title,state,ends_at,NULL,true FROM r WHERE ends_at IS NOT NULL AND family<>'VIEWING'
 UNION ALL SELECT 'ANSWER_DUE',id,family,title,state,respond_by,NULL,false FROM r WHERE respond_by IS NOT NULL AND cardinality(next_actions)>0
 UNION ALL SELECT 'CHECK_IN',id,'STAY','',state,date_from::timestamptz,date_to::timestamptz,true FROM checkouts WHERE account_id=$1 AND state='CONFIRMED'
 UNION ALL SELECT 'CHECK_OUT',id,'STAY','',state,date_to::timestamptz,NULL,true FROM checkouts WHERE account_id=$1 AND state='CONFIRMED'
 UNION ALL SELECT 'SHARED_COST_DUE',e.id,e.kind,e.title,'OPEN',e.due_on::timestamptz,NULL,true FROM market_expense_shares h JOIN market_circle_members m ON m.id=h.member_id JOIN market_expenses e ON e.id=h.expense_id WHERE m.account_id=$1 AND m.state='ACTIVE' AND e.due_on IS NOT NULL AND h.settled_minor<h.amount_minor AND NOT EXISTS (SELECT 1 FROM market_expenses x WHERE x.corrects_id=e.id)
 UNION ALL SELECT 'BILL_DUE',b.id,u.kind,u.supplier,b.state,b.due_on::timestamptz,NULL,true FROM market_utility_bills b JOIN market_utilities u ON u.id=b.utility_id WHERE u.account_id=$1 AND b.due_on IS NOT NULL AND b.state='OPEN'
 UNION ALL SELECT 'SUPPLY_INTERRUPTED',b.id,u.kind,u.supplier,b.state,b.period_from::timestamptz,b.period_to::timestamptz,true FROM market_utility_bills b JOIN market_utilities u ON u.id=b.utility_id WHERE u.account_id=$1 AND b.kind='INTERRUPTION'
 UNION ALL SELECT 'DOCUMENT_EXPIRES',id,kind,title,state,expires_at,NULL,true FROM market_trust_items WHERE account_id=$1 AND expires_at IS NOT NULL AND state IN ('ACTIVE','VERIFIED')
 ) d WHERE coalesce(until,at)>=$2 AND at<$3 ORDER BY at,id,kind LIMIT $4`, account, from, to, limit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Day])
	if out == nil {
		out = []Day{}
	}
	return out, err
}

func (s *Service) calendar(ctx context.Context, c *Call) (Calendar, error) {
	now := s.RT.Now().UTC()
	out := Calendar{From: now.Truncate(24 * time.Hour), To: now.Truncate(24*time.Hour).AddDate(0, 0, 62)}
	for _, x := range []struct {
		name string
		to   *time.Time
	}{{"from", &out.From}, {"to", &out.To}} {
		if v := c.Q(x.name); v != "" {
			t, err := time.Parse(time.DateOnly, v)
			if err != nil {
				return out, bad(x.name, "Write a date as 2027-01-31.")
			}
			*x.to = t
		}
	}
	if !out.To.After(out.From) || out.To.Sub(out.From) > 400*24*time.Hour {
		return out, bad("to", "Ask for up to 400 days.")
	}
	var err error
	if out.Current, err = s.fresh(ctx, c.Account, false); err != nil {
		return out, err
	}
	out.Items, err = s.days(ctx, c.Account, out.From, out.To, 1000)
	return out, err
}

// Happening is a line of the activity.
type Happening struct {
	Kind   string    `json:"kind"`
	ID     ids.ID    `json:"id"`
	Family string    `json:"family"`
	Title  string    `json:"title"`
	What   string    `json:"what"`
	Mine   bool      `json:"done_by_me"`
	At     time.Time `json:"at"`
}

func (s *Service) activityList(ctx context.Context, account ids.ID, before time.Time, limit int) ([]Happening, error) {
	rows, err := s.RT.Pool.Query(ctx, `SELECT * FROM (
 (SELECT 'RECORD' AS kind,r.id,r.family,r.title,t.state AS what,false AS mine,t.at FROM market_record_steps t JOIN market_records r ON r.id=t.record_id WHERE r.account_id=$1 AND t.at<$2 ORDER BY t.at DESC LIMIT $3)
 UNION ALL (SELECT 'RECORD',r.id,r.family,r.title,a.action,true,a.at FROM market_record_actions a JOIN market_records r ON r.id=a.record_id WHERE a.account_id=$1 AND a.at<$2 ORDER BY a.at DESC LIMIT $3)
 UNION ALL (SELECT 'CASE',c.id,c.area,c.category,e.kind,e.author='CUSTOMER',e.created_at FROM market_case_entries e JOIN market_cases c ON c.id=e.case_id WHERE c.account_id=$1 AND NOT e.internal AND e.created_at<$2 ORDER BY e.created_at DESC LIMIT $3)
 UNION ALL (SELECT 'SHARE',h.id,h.purpose,h.recipient,r.action,false,r.at FROM market_trust_reads r JOIN market_trust_shares h ON h.id=r.share_id WHERE h.account_id=$1 AND r.at<$2 ORDER BY r.at DESC LIMIT $3)
 ) x ORDER BY at DESC,id LIMIT $3`, account, before, limit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Happening])
	if out == nil {
		out = []Happening{}
	}
	return out, err
}

func (s *Service) activity(ctx context.Context, c *Call) (Page[Happening], error) {
	before := s.RT.Now().AddDate(1, 0, 0)
	if v := c.Q("cursor"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return Page[Happening]{}, bad("cursor", "This cursor cannot be read.")
		}
		before = t
	}
	limit, err := limitOf(c.Q("limit"), 50, 100)
	if err != nil {
		return Page[Happening]{}, err
	}
	list, err := s.activityList(ctx, c.Account, before, limit)
	out := pageOf(list)
	if len(list) == limit {
		out.Next = list[limit-1].At.UTC().Format(time.RFC3339Nano)
	}
	return out, err
}

// Paper is a document of a customer or a record that holds one.
type Paper struct {
	Kind     string     `json:"kind"`
	ID       ids.ID     `json:"id"`
	MediaID  *ids.ID    `json:"media_id"`
	Title    string     `json:"title"`
	State    string     `json:"state"`
	Expires  *time.Time `json:"expires_at"`
	OpenWith string     `json:"open_with"`
	At       time.Time  `json:"at"`
}

func (s *Service) papers(ctx context.Context, c *Call) (Page[Paper], error) {
	kind := strings.ToUpper(c.Q("kind"))
	rows, err := s.RT.Pool.Query(ctx, `SELECT * FROM (
 SELECT 'TRUST' AS kind,t.id,m AS media,t.title,t.state,t.expires_at,'/documents/'||m||'/link' AS way,t.created_at AS at FROM market_trust_items t,unnest(t.media) m WHERE t.account_id=$1 AND t.state<>'WITHDRAWN'
 UNION ALL SELECT 'APPLICATION',a.id,(e->>'media_id')::uuid,e->>'evidence_type',a.state,NULL,'/documents/'||(e->>'media_id')||'/link',a.updated_at FROM market_applications a,jsonb_array_elements(coalesce(a.content->'evidence','[]')) e WHERE a.account_id=$1 AND a.state<>'DISCARDED' AND jsonb_typeof(a.content->'evidence')='array'
 UNION ALL SELECT 'CASE',k.id,m,k.category,k.state,NULL,'/documents/'||m||'/link',e.created_at FROM market_case_entries e JOIN market_cases k ON k.id=e.case_id,unnest(e.media) m WHERE k.account_id=$1 AND e.author='CUSTOMER'
 UNION ALL SELECT 'UTILITY',b.id,x.m,u.supplier,b.state,NULL,'/documents/'||x.m||'/link',b.created_at FROM market_utility_bills b JOIN market_utilities u ON u.id=b.utility_id CROSS JOIN LATERAL (VALUES (b.media_id),(b.receipt_id)) x(m) WHERE u.account_id=$1 AND x.m IS NOT NULL
 UNION ALL SELECT 'AGREEMENT',id,NULL,title,state,ends_at,'/transactions/'||id,changed_at FROM market_records WHERE account_id=$1 AND ended_access_at IS NULL AND (family IN ('AGREEMENT','TENANCY','PURCHASE','LAND','COMMERCIAL_LEASE','LETTER_OF_INTENT','RESERVATION'))
 ) d WHERE $2='' OR kind=$2 ORDER BY at DESC,id LIMIT 300`, c.Account, kind)
	if err != nil {
		return Page[Paper]{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Paper])
	return pageOf(list), err
}

func (s *Service) openPaper(w http.ResponseWriter, r *http.Request) {
	private(w)
	id, err := pathID(r, "media_id")
	if err == nil {
		// Media says whose file it is; somebody else's does not exist here.
		if err = s.RT.VerifyEvidence(r.Context(), domainkit.ActorID(r.Context()), []ids.ID{id}); refused(err) {
			err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
	}
	var link json.RawMessage
	if err == nil {
		link, err = s.RT.MediaLink(r.Context(), id, "VIEW")
	}
	s.reply(w, r, link, err)
}

// Home is the start page. Each section stands alone: one that cannot be read
// says so in unavailable, and the others are still shown.
type Home struct {
	Name        string           `json:"display_name"`
	Tasks       []Task           `json:"tasks"`
	TaskCount   int              `json:"task_count"`
	Next        []Day            `json:"next"`
	Open        map[string]int64 `json:"open_by_family"`
	Unread      int64            `json:"unread_alerts"`
	Saved       int64            `json:"saved_places"`
	Searches    int64            `json:"saved_searches"`
	Compared    int64            `json:"comparisons"`
	Drafts      int64            `json:"drafts"`
	Cases       int64            `json:"open_cases"`
	Orders      int64            `json:"open_orders"`
	Groups      []Circle         `json:"groups"`
	Recent      []Card           `json:"recent_places"`
	Activity    []Happening      `json:"activity"`
	Journeys    []string         `json:"journeys"`
	Current     bool             `json:"checked_with_source"`
	Unavailable []string         `json:"unavailable"`
}

func (s *Service) home(ctx context.Context, c *Call) (Home, error) {
	out := Home{Tasks: []Task{}, Next: []Day{}, Open: map[string]int64{}, Groups: []Circle{}, Recent: []Card{}, Activity: []Happening{}, Unavailable: []string{}, Journeys: []string{"RENT", "BUY", "SHORT_LET", "HOTELS_AND_RESORTS", "COMMERCIAL", "LAND", "NEW_DEVELOPMENTS"}}
	current, err := s.fresh(ctx, c.Account, false)
	if err != nil {
		return out, err
	}
	if out.Current = current; !current {
		out.Unavailable = append(out.Unavailable, "transactions_may_be_old")
	}
	var mu sync.Mutex
	var wait sync.WaitGroup
	for name, read := range map[string]func() error{
		"tasks": func() error {
			list, err := s.taskList(ctx, c.Account)
			out.TaskCount, out.Tasks = len(list), list[:min(len(list), 5)]
			return err
		},
		"calendar": func() error {
			now := s.RT.Now()
			list, err := s.days(ctx, c.Account, now, now.AddDate(0, 0, 31), 5)
			out.Next = list
			return err
		},
		"transactions": func() error {
			rows, err := s.RT.Pool.Query(ctx, `SELECT family,count(*) FROM market_records r WHERE account_id=$1 AND ended_access_at IS NULL AND (NOT state=ANY(`+closed+`) OR cardinality(next_actions)>0) GROUP BY 1`, c.Account)
			if err != nil {
				return err
			}
			var family string
			var n int64
			open := map[string]int64{}
			_, err = pgx.ForEachRow(rows, []any{&family, &n}, func() error { open[family] = n; return nil })
			out.Open = open
			return err
		},
		"counts": func() error {
			return s.RT.Pool.QueryRow(ctx, `SELECT (SELECT display_name FROM domain_accounts WHERE id=$1),(SELECT count(*) FROM market_alerts WHERE account_id=$1 AND read_at IS NULL),(SELECT count(*) FROM market_saved_properties WHERE account_id=$1),(SELECT count(*) FROM market_saved_searches WHERE account_id=$1),(SELECT count(*) FROM market_comparisons WHERE account_id=$1),
 (SELECT count(*) FROM market_applications WHERE account_id=$1 AND state='DRAFT'),(SELECT count(*) FROM market_cases WHERE account_id=$1 AND state IN ('OPEN','IN_REVIEW','INFORMATION_NEEDED','APPEALED')),(SELECT count(*) FROM commerce_checkouts WHERE account_id=$1 AND state NOT IN ('DRAFT','CANCELLED','EXPIRED','COMPLETED'))`, c.Account).
				Scan(&out.Name, &out.Unread, &out.Saved, &out.Searches, &out.Compared, &out.Drafts, &out.Cases, &out.Orders)
		},
		"groups": func() error {
			list, err := s.circles(ctx, s.RT.Pool, c.Account, nil)
			out.Groups = append(out.Groups, list...)
			return err
		},
		"recent": func() error {
			list, err := cards(ctx, s.RT.Pool, `SELECT `+cardFields+` FROM market_recent v JOIN market_properties p ON p.id=v.property_id WHERE v.account_id=$1 AND v.kind='VIEW' AND p.state='LIVE' ORDER BY v.seen_at DESC LIMIT 6`, c.Account)
			out.Recent = append(out.Recent, list...)
			return err
		},
		"activity": func() error {
			list, err := s.activityList(ctx, c.Account, s.RT.Now().AddDate(1, 0, 0), 5)
			out.Activity = append(out.Activity, list...)
			return err
		},
	} {
		wait.Go(func() {
			if err := read(); err != nil {
				s.RT.Log.WarnContext(ctx, "dashboard section failed", "section", name, "code", apperrors.CodeOf(err))
				mu.Lock()
				out.Unavailable = append(out.Unavailable, name)
				mu.Unlock()
			}
		})
	}
	wait.Wait()
	slices.Sort(out.Unavailable)
	return out, nil
}
