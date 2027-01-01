package apischema

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFilledWritesEmptyListsAsLists(t *testing.T) {
	type part struct {
		Names []string        `json:"names"`
		Raw   json.RawMessage `json:"raw"`
		Left  []int           `json:"left,omitempty"`
	}
	type whole struct {
		part
		At    time.Time       `json:"at"`
		One   *part           `json:"one"`
		None  *part           `json:"none"`
		Many  []part          `json:"many"`
		ByKey map[string]part `json:"by_key"`
		Any   any             `json:"any"`
		Heads map[string]int  `json:"heads"`
	}
	in := &whole{One: &part{}, Many: []part{{Names: []string{"a"}}, {}}, ByKey: map[string]part{"k": {}}, Any: map[string]any{"list": []string(nil), "n": 1}}
	got, err := json.Marshal(Filled(in))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"names":[],"raw":null,"at":"0001-01-01T00:00:00Z","one":{"names":[],"raw":null},"none":null,"many":[{"names":["a"],"raw":null},{"names":[],"raw":null}],"by_key":{"k":{"names":[],"raw":null}},"any":{"list":[],"n":1},"heads":{}}`
	if string(got) != want {
		t.Fatalf("%s", got)
	}
	if in.Names != nil || in.One.Names != nil || in.Many[1].Names != nil || in.ByKey["k"].Names != nil {
		t.Fatal("the value itself was changed")
	}
	for _, v := range []any{nil, 3, "x", (*whole)(nil), []string{"a"}} {
		a, _ := json.Marshal(v)
		if b, _ := json.Marshal(Filled(v)); string(a) != string(b) {
			t.Fatalf("%s became %s", a, b)
		}
	}
}
