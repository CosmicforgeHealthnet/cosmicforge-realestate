package market

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"gopkg.in/yaml.v3"
)

type shape struct {
	Ref        string           `yaml:"$ref"`
	Format     string           `yaml:"format"`
	Enum       []string         `yaml:"enum"`
	Required   []string         `yaml:"required"`
	Properties map[string]shape `yaml:"properties"`
}

// Every step a customer can take on an owner's record is a request that the
// owner side accepts: known fields, none missing, and values it knows.
func TestOwnerMovesFitTheOwnerContract(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/internal/openapi/individual-owner-service-domain.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Body struct {
				Content map[string]struct {
					Schema shape `yaml:"schema"`
				} `yaml:"content"`
			} `yaml:"requestBody"`
		} `yaml:"paths"`
		Components struct {
			Schemas map[string]shape `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	contracts := map[string]shape{}
	for path, ops := range doc.Paths {
		if op, ok := ops["post"]; ok {
			contracts[regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(strings.TrimPrefix(path, "/internal/v1/owner"), "{}")] = op.Body.Content["application/json"].Schema
		}
	}
	resolve := func(s shape) shape {
		for s.Ref != "" {
			s = doc.Components.Schemas[s.Ref[strings.LastIndex(s.Ref, "/")+1:]]
		}
		return s
	}
	amount, at, file := int64(500), time.Now(), ids.New()
	uuid := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`)
	source, err := os.ReadFile("deals.go")
	if err != nil {
		t.Fatal(err)
	}
	steps := regexp.MustCompile(`"([a-z_]+):([A-Z_]+)"`).FindAllStringSubmatch(string(source), -1)
	if len(steps) < 30 {
		t.Fatalf("%d steps found", len(steps))
	}
	option := map[string]string{"PROVIDE_EVIDENCE": "PROOF_OF_INCOME", "RAISE_CONDITION": "TITLE_SEARCH", "REPORT_PROBLEM": "PLUMBING"}
	terms := map[string]string{"SUBMIT_METER_READING": `{"utility_account_id":"` + ids.New().String() + `","reading_type":"PERIODIC","unit":"KWH","value":10}`}
	for _, step := range steps {
		kind, action := step[1], step[2]
		in := ActInput{Action: action, Version: 3, Statement: "Because of this", Option: option[action], StartsAt: &at, EndsOn: "2027-03-01", AmountMinor: &amount, Currency: "NGN", TermMonths: 12, Evidence: []ids.ID{file}, Items: json.RawMessage(`[]`), Terms: json.RawMessage(`{}`)}
		if terms[action] != "" {
			in.Terms = json.RawMessage(terms[action])
		}
		if kind == "sale" {
			in.Code = "TITLE_CLEARED"
		}
		m, err := ownerMove(Record{ID: ids.New(), SourceID: ids.New(), Kind: kind}, in, ids.New(), "once")
		if err != nil {
			t.Errorf("%s %s: %v", kind, action, err)
			continue
		}
		contract, known := contracts[uuid.ReplaceAllString(m.path, "{}")]
		contract = resolve(contract)
		if !known || len(contract.Properties) == 0 {
			t.Errorf("%s %s goes to %s, which is not in the contract", kind, action, m.path)
			continue
		}
		sent, _ := json.Marshal(m.body)
		var body map[string]any
		if err = json.Unmarshal(sent, &body); err != nil {
			t.Fatal(err)
		}
		for name, value := range body {
			field, ok := contract.Properties[name]
			field = resolve(field)
			text, isText := value.(string)
			switch {
			case !ok:
				t.Errorf("%s %s sends %s, which the owner side does not know", kind, action, name)
			case isText && len(field.Enum) > 0 && !slices.Contains(field.Enum, text):
				t.Errorf("%s %s sends %s %q", kind, action, name, text)
			case isText && field.Format == "uuid" && ids.MustParse(text).ValidateV7() != nil:
				t.Errorf("%s %s sends %s %q", kind, action, name, text)
			}
		}
		for _, name := range contract.Required {
			if body[name] == nil {
				t.Errorf("%s %s leaves out %s", kind, action, name)
			}
		}
	}
}
