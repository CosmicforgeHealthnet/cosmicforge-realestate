package apidoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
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
	Request pmRequest `json:"request"`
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
	return pmItem{Name: rt.Method + " " + rt.Path, Request: req}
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

// MergePostman regenerates the "04 Property Manager" folder, grouped into
// sub-folders by route tag, keeping every other folder untouched.
func MergePostman(raw []byte) ([]byte, error) {
	var col collection
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &col); err != nil {
		return nil, err
	}
	byTag := map[string][]any{}
	var tags []string
	for _, rt := range api.Sorted(registry().Routes()) {
		if _, ok := byTag[rt.Tag]; !ok {
			tags = append(tags, rt.Tag)
		}
		byTag[rt.Tag] = append(byTag[rt.Tag], postmanItem(rt))
	}
	subs := make([]any, 0, len(tags))
	for _, t := range tags {
		subs = append(subs, folder{Name: t, Item: byTag[t]})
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
