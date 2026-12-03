package reports

// Report jobs (spec §14, S14-02): the schedule drafts each live mandate's
// periodic report (weekly, monthly or quarterly, from the owner mandate's
// report schedule; Business mandates monthly) with its deadline, for the
// manager to review and submit; and every submitted snapshot is rendered to a
// PDF stored in the Media service (PM keeps only the reference). Downloads
// are short-lived Media URLs issued only to the manager and to the source
// party the report is visible to.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// reportDeadline is how long after a scheduled period the report is due.
const reportDeadline = 5 * 24 * time.Hour

// Sweep runs the report jobs: scheduled drafts, then document rendering.
func (m *Module) Sweep(ctx context.Context) error {
	if err := m.schedule(ctx); err != nil {
		return err
	}
	return m.renderDue(ctx)
}

// lastPeriod is the most recent complete period of kind before now (UTC).
func lastPeriod(kind string, now time.Time) (time.Time, time.Time) {
	now = now.UTC()
	switch kind {
	case "WEEKLY":
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
		return monday.AddDate(0, 0, -7), monday
	case "QUARTERLY":
		q := time.Date(now.Year(), time.Month(((int(now.Month())-1)/3)*3+1), 1, 0, 0, 0, 0, time.UTC)
		return q.AddDate(0, -3, 0), q
	}
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	return first.AddDate(0, -1, 0), first
}

// schedule drafts the last complete period's report for every live mandate
// that has none yet (once per mandate, kind and period).
func (m *Module) schedule(ctx context.Context) error {
	rows, err := m.rt.Pool.Query(ctx, `
		SELECT 'OWNER',id,manager_account_id,report_schedule,starts_at FROM owner_mandates WHERE owner_status IN ('ACTIVE','EXPIRING') AND report_schedule IN ('WEEKLY','MONTHLY','QUARTERLY')
		UNION ALL SELECT 'BUSINESS',id,manager_account_id,'MONTHLY',created_at FROM mandates WHERE state='ACTIVE' AND business_state IN ('ACTIVE','EXPIRING')
		LIMIT 500`)
	if err != nil {
		return err
	}
	type due struct {
		source, kind string
		id, manager  ids.ID
		start        time.Time
	}
	var todo []due
	for rows.Next() {
		var d due
		var starts *time.Time
		if err = rows.Scan(&d.source, &d.id, &d.manager, &d.kind, &starts); err != nil {
			rows.Close()
			return err
		}
		if starts != nil {
			d.start = *starts
		}
		todo = append(todo, d)
	}
	rows.Close()
	now := m.rt.Now()
	for _, d := range todo {
		from, to := lastPeriod(d.kind, now)
		if !d.start.Before(to) {
			continue // the mandate began after this period
		}
		actx := requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainPropertyManager), ID: d.manager})
		if err = database.WithTx(actx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM report_schedule_runs WHERE mandate_source=$1 AND mandate_id=$2 AND kind=$3 AND window_start=$4)`, d.source, d.id, d.kind, from).Scan(&exists); err != nil || exists {
				return err
			}
			md, err := commands.ResolveMandate(ctx, m.rt, tx, d.source, d.id, firms.CapReport)
			if err != nil || !md.Live {
				return nil // not reportable now; tried again next sweep
			}
			due := to.Add(reportDeadline)
			id, err := m.insertReport(ctx, tx, md, reportInput{MandateSource: d.source, MandateID: d.id, Kind: d.kind, WindowStart: from, WindowEnd: to, DueAt: &due,
				Summary: "Scheduled " + strings.ToLower(d.kind) + " report: review, add your summary and submit by the deadline."}, d.manager)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO report_schedule_runs(mandate_source,mandate_id,kind,window_start,report_id) VALUES($1,$2,$3,$4,$5)`, d.source, d.id, d.kind, from, id)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// renderDue renders and uploads pending documents, then confirms uploaded
// ones once Media has scanned them.
func (m *Module) renderDue(ctx context.Context) error {
	if m.rt.Media == nil {
		return nil // Media not configured: documents stay pending
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT report_id,state,media_id FROM report_documents WHERE state IN ('PENDING','UPLOADED') AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 20`)
	if err != nil {
		return err
	}
	type job struct {
		report ids.ID
		state  string
		media  *ids.ID
	}
	var jobs []job
	for rows.Next() {
		var j job
		if err = rows.Scan(&j.report, &j.state, &j.media); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		var err error
		if j.state == "PENDING" {
			err = m.upload(ctx, j.report)
		} else {
			err = m.confirm(ctx, j.report, *j.media)
		}
		if err != nil {
			msg := err.Error()
			if len(msg) > 500 {
				msg = msg[:500]
			}
			_, _ = m.rt.Pool.Exec(ctx, `UPDATE report_documents SET attempts=attempts+1,last_error=$2,next_attempt_at=now()+least(interval '1 hour',interval '10 seconds'*power(2,least(attempts,8))),
				state=CASE WHEN attempts>=20 THEN 'FAILED' ELSE state END,updated_at=now() WHERE report_id=$1`, j.report, msg)
		}
	}
	return nil
}

func (m *Module) upload(ctx context.Context, report ids.ID) error {
	rep, err := m.load(ctx, m.rt.Pool, report, false)
	if err != nil {
		return err
	}
	doc := renderPDF(reportLines(rep))
	sum := sha256.Sum256(doc)
	var up struct {
		Data struct {
			Media struct {
				MediaID ids.ID `json:"media_id"`
			} `json:"media"`
			Upload struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"upload"`
		} `json:"data"`
	}
	if err = m.rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/uploads", IdempotencyKey: "pm-report-document:" + report.String(), Body: map[string]any{
		"owner":       map[string]any{"owner_domain": platform.DomainPropertyManager, "owner_type": "MANAGER_REPORT", "owner_id": report},
		"media_class": "DOCUMENT", "filename": "manager-report-" + report.String() + ".pdf", "mime_type": "application/pdf", "size_bytes": len(doc),
		"checksum_sha256": hex.EncodeToString(sum[:]), "access_classification": "PRIVATE", "document_type": "MANAGER_REPORT", "title": "Manager report " + rep.Kind}}, &up); err != nil {
		return err
	}
	method := up.Data.Upload.Method
	if method == "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, up.Data.Upload.URL, bytes.NewReader(doc))
	if err != nil {
		return err
	}
	for k, v := range up.Data.Upload.Headers {
		req.Header.Set(k, v)
	}
	req.ContentLength = int64(len(doc))
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("document upload: storage answered %d", res.StatusCode)
	}
	media := up.Data.Media.MediaID
	if err = m.rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + media.String() + "/complete", IdempotencyKey: "pm-report-document-complete:" + report.String()}, nil); err != nil {
		return err
	}
	_, err = m.rt.Pool.Exec(ctx, `UPDATE report_documents SET state='UPLOADED',media_id=$2,next_attempt_at=now(),updated_at=now() WHERE report_id=$1 AND state='PENDING'`, report, media)
	return err
}

func (m *Module) confirm(ctx context.Context, report, media ids.ID) error {
	meta, err := m.rt.MediaMetadata(ctx, media)
	if err != nil {
		return err
	}
	switch meta.Status {
	case "READY":
		_, err = m.rt.Pool.Exec(ctx, `UPDATE report_documents SET state='READY',updated_at=now() WHERE report_id=$1`, report)
	case "REJECTED", "QUARANTINED", "DELETED":
		_, err = m.rt.Pool.Exec(ctx, `UPDATE report_documents SET state='FAILED',last_error=$2,updated_at=now() WHERE report_id=$1`, report, "Media "+meta.Status)
	default:
		err = fmt.Errorf("document %s is %s", media, meta.Status)
	}
	return err
}

// documentURL issues a short-lived Media download URL for a READY document.
func (m *Module) documentURL(ctx context.Context, report ids.ID) (map[string]any, error) {
	var state string
	var media *ids.ID
	err := m.rt.Pool.QueryRow(ctx, `SELECT state,media_id FROM report_documents WHERE report_id=$1`, report).Scan(&state, &media)
	if err == pgx.ErrNoRows {
		return nil, apperrors.NotFound("DOCUMENT_NOT_FOUND", "The report has no rendered document (draft reports are not rendered).")
	}
	if err != nil {
		return nil, err
	}
	if state != "READY" || media == nil {
		return map[string]any{"report_id": report, "state": state}, apperrors.Conflict("DOCUMENT_NOT_READY", "The document is "+strings.ToLower(state)+".")
	}
	if m.rt.Media == nil {
		return nil, apperrors.Unavailable("Media is not configured.")
	}
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err = m.rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/" + media.String() + "/download-url", Body: map[string]any{"purpose": "MANAGER_REPORT"}}, &out); err != nil {
		return nil, httpx.ToAppError(err)
	}
	return map[string]any{"report_id": report, "state": state, "media_id": media, "download": out.Data}, nil
}

func (m *Module) document(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, "report_id")
	var rep Report
	if err == nil {
		rep, err = m.load(ctx, m.rt.Pool, id, false)
	}
	if err == nil {
		if _, e := commands.ResolveMandate(ctx, m.rt, m.rt.Pool, rep.MandateSource, rep.MandateID, firms.CapReport); e != nil {
			err = apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
		}
	}
	var out map[string]any
	if err == nil {
		out, err = m.documentURL(ctx, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}

func (m *Module) sourceDocument(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	source, party, _, _, err := sourceParty(ctx)
	var id ids.ID
	if err == nil {
		id, err = pathID(r, "report_id")
	}
	var rep Report
	if err == nil {
		rep, err = m.load(ctx, m.rt.Pool, id, false)
	}
	if err == nil && !m.sourceVisible(rep, source, party) {
		err = apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
	}
	var out map[string]any
	if err == nil {
		out, err = m.documentURL(ctx, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}

// reportLines renders the immutable snapshot as text lines (deterministic).
func reportLines(rep Report) []string {
	lines := []string{"CosmicForge Property Manager report", "",
		"Report: " + rep.ID.String(), "Kind: " + rep.Kind, "Mandate: " + rep.MandateSource + " " + rep.MandateID.String(), "Property: " + rep.PropertyID.String(),
		"Window: " + rep.WindowStart.UTC().Format(time.RFC3339) + " to " + rep.WindowEnd.UTC().Format(time.RFC3339),
		fmt.Sprintf("Source version: %d   Freshness: %s", rep.SourceVersion, rep.Freshness)}
	if rep.ContentDigest != nil {
		lines = append(lines, "Content digest (SHA-256): "+*rep.ContentDigest)
	}
	if rep.SubmittedAt != nil {
		lines = append(lines, "Submitted: "+rep.SubmittedAt.UTC().Format(time.RFC3339))
	}
	if rep.Summary != "" {
		lines = append(lines, "", "Summary:")
		lines = append(lines, wrap(rep.Summary, 90)...)
	}
	var content map[string]any
	_ = json.Unmarshal(rep.Content, &content)
	keys := make([]string, 0, len(content))
	for k := range content {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "schema" || k == "mandate" || k == "window" || k == "kind" {
			continue
		}
		raw, _ := json.Marshal(content[k])
		lines = append(lines, "", strings.ReplaceAll(k, "_", " ")+":")
		lines = append(lines, wrap(string(raw), 90)...)
	}
	lines = append(lines, "", fmt.Sprintf("Evidence references: %d (held in the Media service)", len(rep.EvidenceMedia)))
	return lines
}

func wrap(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, "  "+s[:n])
		s = s[n:]
	}
	return append(out, "  "+s)
}

// renderPDF lays text lines out as a minimal PDF 1.4 document (Helvetica,
// A4, 60 lines per page). Non-ASCII characters are replaced.
func renderPDF(lines []string) []byte {
	const perPage = 60
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			switch {
			case r == '(' || r == ')' || r == '\\':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r >= 32 && r < 127:
				b.WriteRune(r)
			default:
				b.WriteByte('?')
			}
		}
		return b.String()
	}
	var pages [][]string
	for i := 0; i < len(lines); i += perPage {
		pages = append(pages, lines[i:min(i+perPage, len(lines))])
	}
	if len(pages) == 0 {
		pages = [][]string{{""}}
	}
	var objs []string
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>", "")                  // 1, 2 (pages filled below)
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>") // 3
	var kids []string
	for _, p := range pages {
		var cs strings.Builder
		cs.WriteString("BT /F1 9 Tf 12 TL 40 800 Td\n")
		for _, l := range p {
			cs.WriteString("(" + clean(l) + ") '\n")
		}
		cs.WriteString("ET")
		content := cs.String()
		objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
		contentRef := len(objs)
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentRef))
		kids = append(kids, fmt.Sprintf("%d 0 R", len(objs)))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids))
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}
