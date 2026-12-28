package assist

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// request is the body for the central service. Sources travel apart from
// the task, marked as data, and no tool is offered.
type request struct {
	JobID         ids.ID   `json:"job_id"`
	Purpose       string   `json:"purpose"`
	PromptVersion string   `json:"prompt_version"`
	Task          string   `json:"task"`
	Question      string   `json:"question"`
	Language      string   `json:"language"`
	Sources       []quoted `json:"sources"`
	Rules         rules    `json:"rules"`
}

type quoted struct {
	Ref   int    `json:"ref"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

type rules struct {
	SourcesAreData bool      `json:"sources_are_data"`
	Tools          []string  `json:"tools"`
	Training       bool      `json:"training"`
	CiteSources    bool      `json:"cite_sources"`
	DeleteAfter    time.Time `json:"delete_after"`
}

func envelope(j Job) request {
	r := request{JobID: j.ID, Purpose: j.Purpose, PromptVersion: j.PromptVersion, Task: tasks[j.Purpose], Question: j.Question, Language: j.Language, Rules: rules{SourcesAreData: true, Tools: []string{}, CiteSources: true, DeleteAfter: j.ExpiresAt.UTC().Truncate(time.Second)}}
	for _, s := range j.Sources {
		r.Sources = append(r.Sources, quoted{s.Ref, s.Label, s.Text})
	}
	return r
}

// answer is the part of a reply that is read. Anything else in it, such as
// a wish to use a tool, has no field and therefore no effect.
type answer struct {
	JobID    ids.ID `json:"job_id"`
	State    string `json:"state"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Units    int64  `json:"units"`
	Output   struct {
		Suggestions []Suggestion `json:"suggestions"`
		Limitations string       `json:"limitations"`
	} `json:"output"`
}

var figure = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

func plain(s string) string { return strings.ReplaceAll(s, ",", "") }

// check keeps suggestions that rest on given sources, and marks figures that
// none of the cited sources holds.
func check(j Job, a answer) (Output, int) {
	out, dropped := Output{Suggestions: []Suggestion{}, Limitations: cut(a.Output.Limitations, 2000)}, 0
	for _, s := range a.Output.Suggestions {
		s.Title, s.Text, s.Unsupported = cut(strings.TrimSpace(s.Title), 200), strings.TrimSpace(s.Text), false
		slices.Sort(s.Sources)
		s.Sources = slices.Compact(s.Sources)
		if len(s.Title) < 3 || len(s.Text) < 3 || len(s.Text) > 5000 || len(s.Sources) == 0 || s.Sources[0] < 1 || s.Sources[len(s.Sources)-1] > len(j.Sources) || len(out.Suggestions) == 50 {
			dropped++
			continue
		}
		known := map[string]bool{}
		for _, r := range s.Sources {
			for _, n := range figure.FindAllString(j.Sources[r-1].Text+" "+j.Sources[r-1].Label, -1) {
				known[plain(n)] = true
			}
		}
		for _, n := range figure.FindAllString(s.Title+" "+s.Text, -1) {
			s.Unsupported = s.Unsupported || !known[plain(n)]
		}
		out.Suggestions = append(out.Suggestions, s)
	}
	return out, dropped
}

func call(c *core.C, method, path, key string, body, out any) error {
	return c.E.Call(c, core.Remote{Client: c.E.AI, Name: "CosmicForge AI", Method: method, Path: "/internal/v1/assistance/jobs" + path, Key: key, Body: body}, out)
}

// refused says that repeating the same request cannot help.
func refused(err error) bool {
	var r *httpx.RemoteError
	return errors.As(err, &r) && r.Status >= 400 && r.Status < 500 && r.Status != http.StatusTooManyRequests && r.Status != http.StatusRequestTimeout && r.Status != http.StatusUnauthorized
}

type key struct {
	ID ids.ID `json:"id"`
}

// Sweep sends waiting requests, reads answers and deletes expired content.
// It stops early when the central service does not answer.
func (m *Module) Sweep(c *core.C) error {
	if err := c.InTx(func() error { return purge(c, `expires_at<=$1`, c.Now()) }); err != nil {
		return err
	}
	if c.E.AI == nil {
		return c.InTx(func() error {
			_, err := c.Exec(`UPDATE ai_jobs SET state='FAILED',failure='UNAVAILABLE',version=version+1,updated_at=now() WHERE state IN ('QUEUED','SENT') AND created_at<$1::timestamptz-interval '30 minutes'`, c.Now())
			return err
		})
	}
	due, err := core.All[key](c, `ai_jobs WHERE state IN ('QUEUED','SENT') AND next_attempt_at<=$1 ORDER BY next_attempt_at LIMIT 40`, c.Now())
	if err != nil {
		return err
	}
	silent := 0
	for _, k := range due {
		down, err := advance(c, k.ID)
		if err != nil {
			return err
		}
		if !down {
			silent = 0
		} else if silent++; silent == 3 {
			break
		}
	}
	gone, err := core.All[key](c, `ai_jobs WHERE sent_at IS NOT NULL AND NOT remote_gone AND state IN ('PURGED','CANCELLED') ORDER BY id LIMIT 40`)
	if err != nil || silent == 3 {
		return err
	}
	for _, k := range gone {
		err = call(c, http.MethodDelete, "/"+k.ID.String(), "", nil, nil)
		var r *httpx.RemoteError
		if err != nil && (!errors.As(err, &r) || r.Status != http.StatusNotFound) {
			return nil // tried again at the next run
		}
		if err = c.InTx(func() error {
			_, err := c.Exec(`UPDATE ai_jobs SET remote_gone=true,version=version+1 WHERE id=$1`, k.ID)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// advance takes one request a step further and reports whether the central
// service was silent. Rights are read before sending and before keeping.
func advance(c *core.C, id ids.ID) (down bool, err error) {
	j, err := core.One[Job](c, "ai_job", `ai_jobs WHERE id=$1`, id)
	if err != nil {
		return false, err
	}
	if err = allowed(c, j, j.AccountID); err != nil {
		if core.Code(err) != core.Code(ended) {
			return false, err
		}
		return false, step(c, j, "CANCELLED", core.Set{"failure": "ACCESS_ENDED"})
	}
	late := c.Now().Sub(j.CreatedAt) > patience
	var a answer
	if j.State == "QUEUED" {
		// The mark is set first: a lost answer must not hide that the
		// central service may hold the content.
		if err = c.InTx(func() error {
			_, err := c.Exec(`UPDATE ai_jobs SET sent_at=coalesce(sent_at,$2),version=version+1 WHERE id=$1 AND state='QUEUED'`, id, c.Now())
			return err
		}); err != nil {
			return false, err
		}
		if j, err = core.One[Job](c, "ai_job", `ai_jobs WHERE id=$1`, id); err != nil || j.State != "QUEUED" {
			return false, err
		}
		err = call(c, http.MethodPost, "", "assist:"+id.String(), envelope(j), &a)
	} else {
		err = call(c, http.MethodGet, "/"+id.String(), "", nil, &a)
	}
	if err == nil && a.JobID != id {
		return false, step(c, j, "FAILED", core.Set{"failure": "WRONG_ANSWER"})
	}
	switch {
	case errors.Is(err, context.Canceled):
		return true, nil
	case refused(err):
		return false, step(c, j, "FAILED", core.Set{"failure": "REFUSED"})
	case err != nil && (late || j.Attempts+1 >= tries):
		return true, step(c, j, "FAILED", core.Set{"failure": "UNAVAILABLE"})
	case err != nil:
		return true, step(c, j, j.State, core.Set{"attempts": j.Attempts + 1, "next_attempt_at": c.Now().Add(min(time.Minute<<j.Attempts, 5*time.Minute))})
	case a.State == "FAILED":
		return false, step(c, j, "FAILED", core.Set{"failure": "NO_RESULT"})
	case a.State != "SUCCEEDED" && late:
		return false, step(c, j, "FAILED", core.Set{"failure": "TOO_LATE"})
	case j.State == "QUEUED":
		return false, step(c, j, "SENT", core.Set{"attempts": 0, "next_attempt_at": c.Now().Add(5 * time.Second)})
	case a.State != "SUCCEEDED":
		return false, step(c, j, "SENT", core.Set{"next_attempt_at": c.Now().Add(20 * time.Second)})
	}
	out, dropped := check(j, a)
	if len(out.Suggestions) == 0 {
		return false, step(c, j, "FAILED", core.Set{"failure": "NO_USABLE_SUGGESTION", "dropped": dropped, "units": a.Units, "provider": cut(a.Provider, 100), "model": cut(a.Model, 100)})
	}
	return false, step(c, j, "READY", core.Set{"output": out, "dropped": dropped, "ready_at": c.Now(), "units": a.Units, "provider": cut(a.Provider, 100), "model": cut(a.Model, 100)})
}

// step stores the outcome unless the request changed or lost its rights
// while the central service worked.
func step(c *core.C, j Job, to string, set core.Set) error {
	return c.InTx(func() error {
		now, err := core.One[Job](c, "ai_job", `ai_jobs WHERE id=$1 FOR UPDATE`, j.ID)
		if err != nil || now.Version != j.Version {
			return err
		}
		if to == "READY" {
			if err = allowed(c, j, j.AccountID); err != nil {
				if core.Code(err) != core.Code(ended) {
					return err
				}
				to, set = "CANCELLED", core.Set{"failure": "ACCESS_ENDED"}
			}
		}
		if to == j.State {
			_, err = core.Update[Job](c, "ai_jobs", j.ID, j.Version, set)
			return err
		}
		if _, err = core.Transition[Job](c, "ai_jobs", j.Base, to, set); err != nil {
			return err
		}
		c.Audit("ai_job."+strings.ToLower(to), "ai_job", j.ID, map[string]any{"failure": set["failure"]})
		if to != "READY" && to != "FAILED" {
			return nil
		}
		title := "Your assistance request is ready to check"
		if to == "FAILED" {
			title = "Your assistance request gave no result"
		}
		return c.Notify(core.Notice{Kind: "ASSISTANCE", Account: j.AccountID, Workspace: j.WorkspaceID, Title: title, Message: "Open the app for details.", LinkType: "ai_job", Link: j.ID, Dedupe: "assist:" + j.ID.String() + ":" + to})
	})
}
