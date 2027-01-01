package apischema

import (
	"reflect"
	"slices"
	"testing"
)

func TestAnswerSaysWhatIsAlwaysThere(t *testing.T) {
	type base struct {
		ID string `json:"id"`
	}
	type line struct {
		Name string `json:"name"`
		Note string `json:"note,omitempty"`
	}
	type view struct {
		base
		Lines []line  `json:"lines"`
		Ends  *string `json:"ends"`
		Until *string `json:"until,omitempty"`
		Sum   int     `json:"sum,omitzero"`
		Title string  `json:"title" schema:"required"`
		Kind  string  `json:"kind" schema:"enum=A|B"`
		Money string  `json:"money" schema:"format=currency"`
		Stage *string `json:"stage" schema:"enum=NEW"`
	}
	of := reflect.TypeOf(view{})
	answer := AnswerSchema(of)
	if got := answer["required"].([]string); !slices.Equal(got, []string{"id", "lines", "ends", "title", "kind", "money", "stage"}) {
		t.Fatalf("always there: %v", got)
	}
	props := answer["properties"].(map[string]any)
	if props["ends"].(map[string]any)["nullable"] != true {
		t.Fatal("an empty pointer is written as null")
	}
	if got := props["lines"].(map[string]any)["items"].(map[string]any)["required"].([]string); !slices.Equal(got, []string{"name"}) {
		t.Fatalf("of a line: %v", got)
	}
	if got := props["kind"].(map[string]any)["enum"].([]string); !slices.Equal(got, []string{"A", "B", ""}) {
		t.Fatalf("a choice not made: %v", got)
	}
	if got := props["money"].(map[string]any)["pattern"]; got != "^[A-Z]{3}$|^$" {
		t.Fatalf("a currency not given: %v", got)
	}
	if got := props["stage"].(map[string]any)["enum"].([]any); !slices.Equal(got, []any{"NEW", nil}) {
		t.Fatalf("a stage that is null: %v", got)
	}
	if got := Schema(of)["properties"].(map[string]any)["kind"].(map[string]any)["enum"].([]string); !slices.Equal(got, []string{"A", "B"}) {
		t.Fatalf("a choice of a request: %v", got)
	}
	// What a request needs is what Validate refuses without.
	if got := Schema(of)["required"].([]string); !slices.Equal(got, []string{"title"}) {
		t.Fatalf("a request: %v", got)
	}
}
