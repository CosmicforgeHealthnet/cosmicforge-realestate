package apidoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const folderDescription = "Property Manager (property-manager-service). Generated from the service route registry (go run ./cmd/apidocgen); do not edit by hand. " +
	"Gateway requests use {{property_manager_access_token}}; _Internal requests call the service directly with a service JWT ({{service_token}})."

type collection struct {
	Info     json.RawMessage   `json:"info"`
	Event    json.RawMessage   `json:"event,omitempty"`
	Variable []variable        `json:"variable"`
	Item     []json.RawMessage `json:"item"`
}

type variable struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Type  string `json:"type"`
}

type folder struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Item        []any  `json:"item"`
}

type kv struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type pmURL struct {
	Raw   string   `json:"raw"`
	Host  []string `json:"host"`
	Path  []string `json:"path"`
	Query []kv     `json:"query,omitempty"`
}

type pmBody struct {
	Mode    string `json:"mode"`
	Raw     string `json:"raw"`
	Options struct {
		Raw struct {
			Language string `json:"language"`
		} `json:"raw"`
	} `json:"options"`
}

type pmRequest struct {
	Method      string  `json:"method"`
	Header      []kv    `json:"header"`
	URL         pmURL   `json:"url"`
	Description string  `json:"description"`
	Body        *pmBody `json:"body,omitempty"`
}

type pmItem struct {
	Name    string    `json:"name"`
	Event   []pmEvent `json:"event,omitempty"`
	Request pmRequest `json:"request"`
}

type pmEvent struct {
	Listen string `json:"listen"`
	Script struct {
		Type string   `json:"type"`
		Exec []string `json:"exec"`
	} `json:"script"`
}

// captureTest asserts the documented status and, for a create, stores the
// new id in a collection variable named after the resource (reports ->
// report_id) so later requests can use it.
func captureTest(rt api.Route) []pmEvent {
	if rt.Status == 0 {
		return nil
	}
	exec := []string{fmt.Sprintf("pm.test(%q, function () { pm.response.to.have.status(%d); });", fmt.Sprintf("status %d", rt.Status), rt.Status)}
	segs := strings.Split(strings.Trim(rt.Path, "/"), "/")
	if last := segs[len(segs)-1]; rt.Status == 201 && rt.Method == "POST" && !strings.HasPrefix(last, "{") {
		name := strings.ReplaceAll(strings.TrimSuffix(last, "s"), "-", "_") + "_id"
		exec = append(exec, "var body = pm.response.json();", fmt.Sprintf("if (body && body.data && body.data.id) { pm.collectionVariables.set(%q, body.data.id); }", name))
	}
	ev := pmEvent{Listen: "test"}
	ev.Script.Type, ev.Script.Exec = "text/javascript", exec
	return []pmEvent{ev}
}

var neededVars = []string{"gateway_url", "property_manager_access_token", "property_manager_service_url", "service_token"}

func postmanItem(rt api.Route) pmItem {
	path := paramRE.ReplaceAllString(rt.Path, "{{$1}}")
	headers := []kv{{Key: "Content-Type", Value: "application/json"}}
	host, prefix := "{{gateway_url}}", []string{"api", "v1", domain}
	switch rt.Audience {
	case api.Actor:
		headers = append(headers, kv{Key: "Authorization", Value: "Bearer {{property_manager_access_token}}"})
	case api.Internal:
		host, prefix = "{{property_manager_service_url}}", []string{"internal", "v1"}
		headers = append(headers, kv{Key: "Authorization", Value: "Bearer {{service_token}}"})
	}
	if rt.Mutating() && !rt.NoIdempotencyKey {
		headers = append(headers, kv{Key: "Idempotency-Key", Value: "{{$guid}}"})
	}
	segs := append([]string(nil), prefix...)
	for _, p := range strings.Split(path, "/") {
		if p != "" {
			segs = append(segs, p)
		}
	}
	u := pmURL{Raw: host + "/" + strings.Join(segs, "/"), Host: []string{host}, Path: segs}
	for _, q := range rt.Query {
		u.Query = append(u.Query, kv{Key: q.Name, Value: "{{" + q.Name + "}}"})
	}
	if len(u.Query) > 0 {
		var qs []string
		for _, q := range u.Query {
			qs = append(qs, q.Key+"="+q.Value)
		}
		u.Raw += "?" + strings.Join(qs, "&")
	}
	req := pmRequest{Method: rt.Method, Header: headers, URL: u, Description: rt.Summary}
	if t := rt.ReqType(); t != nil {
		ex, _ := json.MarshalIndent(example(t, 0), "", "  ")
		b := &pmBody{Mode: "raw", Raw: string(ex)}
		b.Options.Raw.Language = "json"
		req.Body = b
	}
	return pmItem{Name: rt.Method + " " + rt.Path, Event: captureTest(rt), Request: req}
}

var (
	idType   = reflect.TypeOf(ids.ID{})
	timeType = reflect.TypeOf(time.Time{})
)

// example renders a placeholder request body: UUID fields become Postman
// variables named after the field, enums take their first value.
func example(t reflect.Type, depth int) any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t == idType || t == timeType || depth > 3 {
		return nil
	}
	out := map[string]any{}
	s := api.Schema(t)
	props, _ := s["properties"].(map[string]any)
	for name, raw := range props {
		p := raw.(map[string]any)
		switch {
		case p["format"] == "uuid":
			out[name] = "{{" + name + "}}"
		case p["format"] == "date-time":
			out[name] = "2026-12-01T09:00:00Z"
		case p["enum"] != nil:
			out[name] = p["enum"].([]string)[0]
		case p["type"] == "integer":
			out[name] = 1
		case p["type"] == "boolean":
			out[name] = true
		case p["type"] == "array":
			out[name] = []any{}
		case p["type"] == "object":
			out[name] = map[string]any{}
		default:
			out[name] = ""
		}
	}
	return out
}

// Folders are the spec §26 sub-folders of "04 Property Manager", in order.
var Folders = []string{"00 Auth & Security", "01 Profile & Verification", "02 Firms & Staff", "03 Directory", "04 Packages & Pricing", "05 Appointments & Agreements",
	"06 Mandates & Permissions", "07 Portfolio & Dashboard", "08 Tasks & Fieldwork", "09 Listings & Viewings", "10 Tenants & Agreements", "11 Maintenance & Providers",
	"12 Commercial & Land", "13 Sales & Professionals", "14 Short-let & Hotel", "15 Reports & Approvals", "16 Fees & Payouts", "17 Performance & Disputes",
	"18 Communication", "19 Access & Insurance", "20 Offline & Handover", "21 Privacy & Closure", "_Internal", "_Webhooks", "_Admin"}

// folderOfSegment maps an actor/public route's first path segment to its folder.
var folderOfSegment = map[string]int{
	"auth": 0, "me": 0, "account-links": 0, "link-requests": 0, "sessions": 0, "security-events": 0, "devices": 0,
	"profile": 1, "verification-cases": 1,
	"firms": 2, "memberships": 2, "staff-invitations": 2, "scope-grants": 2, "shifts": 2,
	"directory": 3,
	"packages":  4, "price-books": 4, "capacity-rules": 4, "service-areas": 4, "price-quotes": 4,
	"appointment-requests": 5, "agreements": 5,
	"mandates": 6, "owner-mandates": 6, "delegated-actions": 6, "delegated-commands": 6,
	"dashboard-preferences": 7, "guide-progress": 7, "dashboard": 7, "portfolio": 7,
	"field-tasks": 8, "inspection-templates": 8,
	"listings": 9, "viewings": 9,
	"applications": 10, "tenancies": 10, "rent-obligations": 10, "deposit-obligations": 10,
	"vendors": 11, "supply-offers": 11, "supply-handovers": 11, "orders": 11, "warranties": 11, "rentals": 11, "maintenance": 11, "artisans": 11, "provider-matches": 11, "maintenance-quotes": 11,
	"professionals": 13, "professional-services": 13, "professional-appointments": 13, "sales": 13, "commercial": 12, "property-controls": 12, "land": 12,
	"reservations": 14, "guest-requests": 14, "night-audits": 14, "housekeeping-tasks": 14,
	"reports": 15, "approval-requests": 15,
	"fees": 16, "fee-statements": 16, "earnings": 16, "payouts": 16, "payout-beneficiary": 16, "reconciliation-tasks": 16,
	"performance": 17, "ratings": 17, "complaints": 17,
	"communication-contexts": 18, "notification-status": 18, "preferences": 18,
	"keys": 19, "insurance-incidents": 19,
	"offline-sync": 20, "handover-cases": 20,
	"privacy-requests": 21, "account": 21, "consents": 21,
}

// folderOfCategory places typed delegated-command examples.
var folderOfCategory = map[string]int{"LISTING": 9, "VIEWING": 9, "APPLICATION": 10, "AGREEMENT": 10, "TENANCY": 10, "MAINTENANCE": 11, "COMMERCIAL": 12, "LAND": 12,
	"SALE": 13, "PROFESSIONAL": 13, "SHORTLET": 14, "HOTEL": 14, "ACCESS": 19, "INSURANCE": 19, "APPROVAL": 15, "REPORT": 15}

var folderDescriptions = map[int]string{
	12: "Commercial and land work is done through typed delegated commands at the source (examples below).",
	14: "Short-let and hotel operations are typed delegated commands executed by the Owner service or the Business PMS (examples below); the hospitality report is under 15.",
	22: "Signed service-to-service routes (service JWT); called by the owner service, Business, admin-service or the gateway as each route states.",
	23: "property-manager-service receives no provider webhooks: payment, verification, media and notification outcomes arrive by signed readback or JetStream events.",
	24: "Routes only admin-service may call (case decisions, moderation, remedies, payout decisions).",
}

// FolderOf returns the folder index of a route.
func FolderOf(rt api.Route) (int, bool) {
	if rt.Audience == api.Internal {
		if strings.HasPrefix(rt.Path, "/admin/") || rt.Callers == "admin-service" {
			return 24, true
		}
		return 22, true
	}
	seg := strings.SplitN(strings.TrimPrefix(rt.Path, "/"), "/", 2)[0]
	i, ok := folderOfSegment[seg]
	return i, ok
}

// commandExample is a representative typed delegated command request.
func commandExample(category, key string, fields []string) pmItem {
	payload := map[string]any{}
	for _, f := range fields {
		payload[f] = "{{" + f + "}}"
	}
	rt := api.Route{Method: "POST", Path: "/delegated-commands", Audience: api.Actor}
	it := postmanItem(rt)
	it.Name = "POST /delegated-commands — " + key
	it.Request.Description = category + " action " + key + " sent to the mandate's source (Owner or Business), which re-authorizes and decides; required payload fields shown."
	body, _ := json.MarshalIndent(map[string]any{"mandate_source": "OWNER", "mandate_id": "{{mandate_id}}", "action": key, "payload": payload}, "", "  ")
	b := &pmBody{Mode: "raw", Raw: string(body)}
	b.Options.Raw.Language = "json"
	it.Request.Body = b
	return it
}

// MergePostman regenerates the "04 Property Manager" folder in the spec §26
// sub-folders, keeping every other folder untouched.
func MergePostman(raw []byte) ([]byte, error) {
	var col collection
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &col); err != nil {
		return nil, err
	}
	items := make([][]any, len(Folders))
	for _, rt := range api.Sorted(registry().Routes()) {
		i, ok := FolderOf(rt)
		if !ok {
			return nil, fmt.Errorf("apidoc: route %s %s has no Postman folder", rt.Method, rt.Path)
		}
		items[i] = append(items[i], postmanItem(rt))
	}
	for _, a := range commands.Registry {
		i := folderOfCategory[a.Category]
		items[i] = append(items[i], commandExample(a.Category, a.Key, a.Fields))
	}
	subs := make([]any, 0, len(Folders))
	for i, name := range Folders {
		if items[i] == nil {
			items[i] = []any{}
		}
		subs = append(subs, folder{Name: name, Description: folderDescriptions[i], Item: items[i]})
	}
	found := false
	for i, it := range col.Item {
		var f struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(it, &f) != nil || f.Name != Folder {
			continue
		}
		b, err := rawJSON(folder{Name: Folder, Description: folderDescription, Item: subs})
		if err != nil {
			return nil, err
		}
		col.Item[i], found = b, true
	}
	if !found {
		return nil, fmt.Errorf("apidoc: folder %q not found", Folder)
	}
	have := map[string]bool{}
	for _, v := range col.Variable {
		have[v.Key] = true
	}
	for _, n := range neededVars {
		if !have[n] {
			col.Variable = append(col.Variable, variable{Key: n, Value: "", Type: "string"})
		}
	}
	return indent(col)
}

func rawJSON(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
