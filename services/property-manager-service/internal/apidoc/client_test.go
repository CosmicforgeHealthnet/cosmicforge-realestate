package apidoc

import (
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"testing"
)

func TestClientDefinitions(t *testing.T) {
	paths := PublicOpenAPI()["paths"].(schema)
	sources, proxies := 0, 0
	for _, rt := range registry().Routes() {
		if rt.Audience == api.Internal {
			continue
		}
		var op schema
		for _, v := range paths["/api/v1/property-manager"+rt.Path].(schema) {
			if v.(schema)["operationId"] == operationID("", rt) {
				op = v.(schema)
			}
		}
		ps, _ := op["parameters"].([]any)
		if rt.Path == "/fees/{obligation_id}" || rt.Path == "/fees/{obligation_id}/readback" {
			found := false
			for _, p := range ps {
				q := p.(schema)
				if q["in"] == "query" && q["name"] == "firm_id" {
					found = true
				}
			}
			if !found {
				t.Errorf("%s missing firm scope", rt.Path)
			}
		}
		for _, p := range ps {
			par := p.(schema)
			if par["name"] == "mandate_source" && par["in"] == "path" {
				sources++
				if fmt.Sprint(par["schema"].(schema)["enum"]) != "[OWNER BUSINESS]" {
					t.Errorf("%s source", rt.Path)
				}
			}
			if par["name"] == "mandate_id" && par["schema"].(schema)["format"] != "uuid" {
				t.Errorf("%s id", rt.Path)
			}
		}
		response := op["responses"].(schema)[fmt.Sprint(rt.Status)].(schema)
		if rt.Status == 204 {
			if response["content"] != nil {
				t.Error("body on 204")
			}
			continue
		}
		data := response["content"].(schema)["application/json"].(schema)["schema"].(schema)["properties"].(schema)["data"].(schema)
		if key := map[string]string{"/applications": "screening_policy", "/viewings": "access_code_issued", "/tenancies": "move_out", "/maintenance": "job"}[rt.Path]; key != "" {
			fields := data["properties"].(schema)["items"].(schema)["items"].(schema)["properties"].(schema)
			for _, k := range []string{"id", "property_id", "state", "status", "version", key} {
				if fields[k] == nil {
					t.Errorf("%s missing %s", rt.Path, k)
				}
			}
			if fields["access_code"] != nil {
				t.Fatal("admission code exposed")
			}
			if key == "move_out" {
				for _, k := range []string{"recent_notices", "template_required", "notice_options", "checklists"} {
					if fields[k] == nil {
						t.Errorf("tenancy missing %s", k)
					}
				}
			}
		}
		if data["properties"] == nil && data["items"] == nil {
			t.Errorf("%s %s lacks data definition", rt.Method, rt.Path)
		}
		if rt.Method == "GET" && (rt.Path == "/fees" || rt.Path == "/payouts" || rt.Path == "/delegated-commands") {
			want := map[string]bool{"firm_id": true, "limit": true, "offset": true}
			maximum := 500
			if rt.Path == "/delegated-commands" {
				maximum = 200
				for _, name := range []string{"action", "outcome", "workspace", "view", "mandate_source", "mandate_id", "command_key", "key_id"} {
					want[name] = true
				}
				row := data["properties"].(schema)["items"].(schema)["items"].(schema)["properties"].(schema)
				if row["details_withheld"].(schema)["type"] != "boolean" {
					t.Error("receipt visibility flag missing")
				}
			}
			if rt.Path == "/payouts" {
				want["obligation_id"] = true
				maximum = 200
			}
			for _, v := range ps {
				p := v.(schema)
				if p["in"] != "query" {
					continue
				}
				name := p["name"].(string)
				delete(want, name)
				if name == "limit" && p["schema"].(schema)["maximum"] != maximum {
					t.Errorf("%s wrong limit", rt.Path)
				}
			}
			if len(want) != 0 || data["properties"].(schema)["has_more"].(schema)["type"] != "boolean" {
				t.Errorf("incomplete %s pagination %v", rt.Path, want)
			}
		}
		if rt.Tag == "09 Professional services" {
			proxies++
		}
	}
	if sources != 46 || proxies != 45 {
		t.Fatalf("path sources %d, proxies %d", sources, proxies)
	}
	op := paths["/api/v1/property-manager/professional-services/{mandate_source}/{mandate_id}/requests"].(schema)["post"].(schema)
	props := op["requestBody"].(schema)["content"].(schema)["application/json"].(schema)["schema"].(schema)["properties"].(schema)
	if props["offering_id"] == nil || props["authority_reference"] != nil || props["origin_id"] != nil || props["property_ref"] != nil {
		t.Fatal("request authority must be server-bound")
	}
}

func TestAgreementClientTerms(t *testing.T) {
	for _, path := range []string{"/agreements/{agreement_id}", "/agreements/{agreement_id}/amendments/{amendment_id}"} {
		data := success(api.Route{Path: path, Method: "GET"})["properties"].(schema)
		terms := data["terms"].(schema)["properties"].(schema)
		if terms["price"].(schema)["properties"].(schema)["total_minor"].(schema)["format"] != "int64" || terms["amendment"].(schema)["properties"].(schema)["proration"] == nil {
			t.Fatal("missing agreement money or amendment terms", path)
		}
	}
}

func TestInspectionPositionContract(t *testing.T) {
	paths := PublicOpenAPI()["paths"].(schema)
	op := paths["/api/v1/property-manager/field-tasks/{task_id}/inspection"].(schema)["post"].(schema)
	input := op["requestBody"].(schema)["content"].(schema)["application/json"].(schema)["schema"].(schema)
	props := input["properties"].(schema)
	for name, bound := range map[string]int{"latitude": 90, "longitude": 180} {
		field := props[name].(schema)
		if field["type"] != "number" || field["minimum"] != -bound || field["maximum"] != bound {
			t.Fatal("coordinate bounds", name, field)
		}
	}
	if input["if"] == nil || input["then"] == nil || input["else"] == nil {
		t.Fatal("missing location consent constraints")
	}
}

func TestManagedPropertyTerms(t *testing.T) {
	for path, field := range map[string]string{"/commercial": "obligations", "/land": "development_obligations"} {
		response := success(api.Route{Path: path, Method: "GET"})["properties"].(schema)
		item := response["items"].(schema)["items"].(schema)
		props := item["properties"].(schema)
		if props["version_no"] == nil || props["permitted_uses"] == nil || response["page"] == nil {
			t.Fatal("missing property version or paging", path)
		}
		terms := props["terms"].(schema)["properties"].(schema)
		details := terms[field].(schema)["items"].(schema)["properties"].(schema)
		if details["description"] == nil {
			t.Fatal("missing obligation text", path)
		}
		if path == "/land" {
			if terms["restoration_required"].(schema)["type"] != "boolean" || details["deadline_months"] == nil || props["parcel_id"] == nil {
				t.Fatal("land restrictions missing")
			}
		} else {
			if len(item["oneOf"].([]schema)) != 3 || props["total_expected_minor"] == nil || props["respond_by"] == nil || details["first_due"].(schema)["format"] != "date" || props["applicant_ref_id"] != nil {
				t.Fatal("incorrect commercial terms, intent or budget schema")
			}
		}
	}
}

func TestManagerReadbackDefinitions(t *testing.T) {
	for path, field := range map[string]string{"/housekeeping-tasks": "subject_id", "/supply-handovers": "expires_at", "/rent-obligations": "settled_minor", "/deposit-obligations": "released_minor", "/listings": "pricing"} {
		shape := success(api.Route{Path: path, Method: "GET"})["properties"].(schema)
		row := shape["items"].(schema)["items"].(schema)
		fields := row["properties"].(schema)
		if fields[field] == nil || fields["id"] == nil || fields["payment_intent_ref"] != nil || fields["attributes"] != nil || fields["assigned_to"] != nil {
			t.Fatal("incorrect public projection", path)
		}
		if fields["status"] != nil && len(row["oneOf"].([]schema)) != 2 {
			t.Fatal("missing source branches", path)
		}
	}
}
