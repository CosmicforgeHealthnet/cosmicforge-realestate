package market

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// A company's deal outlives the colleague who began it. The person who holds
// it hands it to another member of the company's group, who agrees. From then
// on the other person acts, signs and pays in it, also in what follows from
// it, and the first can only read what they did. The owner or company on the
// other side keeps the same customer and the same agreements.

// Handover is one deal on its way to a colleague, or arrived there.
type Handover struct {
	ID       ids.ID     `json:"id"`
	RecordID ids.ID     `json:"record_id"`
	Title    string     `json:"title"`
	From     string     `json:"from"`
	To       string     `json:"to"`
	Mine     bool       `json:"for_me"`
	Reason   string     `json:"reason"`
	State    string     `json:"state" schema:"enum=PROPOSED|ACCEPTED|DECLINED|REPLACED|EXPIRED"`
	Asked    time.Time  `json:"asked_at"`
	AnswerBy time.Time  `json:"answer_by"`
	Answered *time.Time `json:"answered_at"`
}

const handoverFields = `h.id,h.record_id,r.title,(SELECT f.invited_name FROM market_circle_members f WHERE f.circle_id=h.circle_id AND f.account_id=h.asked_by ORDER BY f.id DESC LIMIT 1),
 (SELECT t.invited_name FROM market_circle_members t WHERE t.circle_id=h.circle_id AND t.account_id=h.to_account ORDER BY t.id DESC LIMIT 1),h.to_account=$2,h.reason,
 CASE WHEN h.state='PROPOSED' AND h.answer_by<=now() THEN 'EXPIRED' ELSE h.state END,h.created_at,h.answer_by,h.answered_at FROM market_handovers h JOIN market_records r ON r.id=h.record_id`

// HandoverInput names the deal and the colleague.
type HandoverInput struct {
	RecordID ids.ID `json:"record_id" schema:"required"`
	MemberID ids.ID `json:"member_id" schema:"required"`
	Reason   string `json:"reason" schema:"required,min=3,max=500"`
}

// HandoverAnswer takes a deal over, or not.
type HandoverAnswer struct {
	Accept bool `json:"accept"`
}

// takenOver says whether the account holds a record that another account made.
func (s *Service) takenOver(ctx context.Context, account, record ids.ID) (yes bool, err error) {
	err = s.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM market_taken_over($1) WHERE id=$2)`, account, record).Scan(&yes)
	return yes, err
}

func (s *Service) handedAway(ctx context.Context, record ids.ID) (yes bool, err error) {
	err = s.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM market_records r WHERE r.id=$1 AND market_handed_away(r))`, record).Scan(&yes)
	return yes, err
}

func (s *Service) handovers(ctx context.Context, c *Call) (Page[Handover], error) {
	id, err := c.ID("id")
	if err != nil {
		return Page[Handover]{}, err
	}
	if _, err = s.member(ctx, s.RT.Pool, c.Account, id, "VIEW"); err != nil {
		return Page[Handover]{}, err
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT `+handoverFields+` WHERE h.circle_id=$1 ORDER BY h.id DESC LIMIT 200`, id, c.Account)
	if err != nil {
		return Page[Handover]{}, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Handover])
	return pageOf(list), err
}

func (s *Service) handover(ctx context.Context, tx pgx.Tx, account, id ids.ID) (Handover, error) {
	rows, err := tx.Query(ctx, `SELECT `+handoverFields+` WHERE h.id=$1`, id, account)
	if err != nil {
		return Handover{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Handover])
}

func (s *Service) proposeHandover(ctx context.Context, tx pgx.Tx, c *Call, in HandoverInput) (Done[Handover], error) {
	var none Done[Handover]
	id, err := c.ID("id")
	if err != nil {
		return none, err
	}
	circle, err := s.member(ctx, tx, c.Account, id, "VIEW")
	if err != nil {
		return none, err
	}
	if circle.Kind != "COMPANY" {
		return none, apperrors.Conflict("COMPANY_GROUP_REQUIRED", "Only a company's deal passes to another person. Ask a person of the platform for anything else.")
	}
	var origin ids.ID
	var title string
	err = tx.QueryRow(ctx, `SELECT r.account_id,r.title FROM market_records r JOIN market_circle_records x ON x.record_id=r.id AND x.circle_id=$1
 WHERE r.id=$2 AND r.ended_access_at IS NULL AND (r.account_id=$3 AND NOT market_handed_away(r) OR r.id IN (SELECT id FROM market_taken_over($3))) FOR UPDATE OF r`, id, in.RecordID, c.Account).Scan(&origin, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return none, apperrors.NotFound("NOT_FOUND", "Name a deal that you hold and that you share with this group.")
	}
	if err != nil {
		return none, err
	}
	var to *ids.ID
	var can []string
	err = tx.QueryRow(ctx, `SELECT account_id,permissions FROM market_circle_members WHERE id=$1 AND circle_id=$2 AND state='ACTIVE'`, in.MemberID, id).Scan(&to, &can)
	if errors.Is(err, pgx.ErrNoRows) {
		return none, apperrors.NotFound("NOT_FOUND", "This person is not in the group.")
	}
	if err != nil {
		return none, err
	}
	if *to == c.Account || *to == origin || !slices.Contains(can, "SIGN") {
		return none, apperrors.Conflict("REPLACEMENT_NOT_AUTHORISED", "Choose another member whom the company allows to sign.")
	}
	if _, err = tx.Exec(ctx, `UPDATE market_handovers SET state='REPLACED',answered_at=now() WHERE record_id=$1 AND state='PROPOSED'`, in.RecordID); err != nil {
		return none, err
	}
	key := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO market_handovers(id,circle_id,record_id,from_account,asked_by,to_account,reason,state,answer_by) VALUES($1,$2,$3,$4,$5,$6,$7,'PROPOSED',now()+interval '14 days')`, key, id, in.RecordID, origin, c.Account, *to, in.Reason); err != nil {
		return none, err
	}
	if err = raise(ctx, tx, *to, "DEAL_OFFERED_TO_YOU", "handover:"+key.String(), nil, "group", &id, title, nil, true); err != nil {
		return none, err
	}
	out, err := s.handover(ctx, tx, c.Account, key)
	if err != nil {
		return none, err
	}
	return done(out, "market.handover.proposed", "market_record", in.RecordID, map[string]any{"handover_id": key, "circle_id": id})
}

func (s *Service) answerHandover(ctx context.Context, tx pgx.Tx, c *Call, in HandoverAnswer) (Done[Handover], error) {
	var none Done[Handover]
	circle, err := c.ID("id")
	if err != nil {
		return none, err
	}
	id, err := c.ID("handover_id")
	if err != nil {
		return none, err
	}
	var record, origin, by ids.ID
	var title string
	err = tx.QueryRow(ctx, `SELECT h.record_id,h.from_account,h.asked_by,r.title FROM market_handovers h JOIN market_records r ON r.id=h.record_id
 WHERE h.id=$1 AND h.circle_id=$2 AND h.to_account=$3 AND h.state='PROPOSED' AND h.answer_by>now() FOR UPDATE OF h,r`, id, circle, c.Account).Scan(&record, &origin, &by, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return none, apperrors.NotFound("NOT_FOUND", "Nothing waits for your answer here.")
	}
	if err != nil {
		return none, err
	}
	state, action := "DECLINED", "market.handover.declined"
	if in.Accept {
		state, action = "ACCEPTED", "market.handover.accepted"
		// The company may have changed its mind since.
		if _, err = s.member(ctx, tx, c.Account, circle, "SIGN"); err != nil {
			return none, err
		}
		if _, err = tx.Exec(ctx, `UPDATE market_handovers o SET state='REPLACED' FROM market_records r,market_records x WHERE o.state='ACCEPTED' AND o.from_account=$1 AND x.id=$2 AND r.id=o.record_id AND market_same_deal(r,x)`, origin, record); err != nil {
			return none, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE market_handovers SET state=$2,answered_at=now() WHERE id=$1`, id, state); err != nil {
		return none, err
	}
	if err = raise(ctx, tx, by, "HANDOVER_"+state, "handover:"+id.String()+":answer", nil, "group", &circle, title, nil, true); err != nil {
		return none, err
	}
	if by != origin && in.Accept {
		if err = raise(ctx, tx, origin, "HANDOVER_ACCEPTED", "handover:"+id.String()+":answer", nil, "group", &circle, title, nil, false); err != nil {
			return none, err
		}
	}
	out, err := s.handover(ctx, tx, c.Account, id)
	if err != nil {
		return none, err
	}
	return done(out, action, "market_record", record, map[string]any{"handover_id": id, "circle_id": circle})
}

// signedFor adds to a signature who really gave it, since the other side
// knows the customer by the name of the first person.
func signedFor(statement, name string, at time.Time) string {
	note := fmt.Sprintf("Signed by %s, who acts for this customer since a handover inside the company. %s", name, at.UTC().Format("2006-01-02 15:04 UTC"))
	if statement != "" {
		note = statement + "\n" + note
	}
	return note
}
