"""Run the complete pinned integration sources in their retained Go packages.

Invoke from services/property-operations-service with ordinary go test arguments:
    python -B origins/full_regression.py -race -count=1 -json -timeout=90m ./...
The overlay replaces partial helper files, never appends a second copy of a
test. No persistent files, extra Go modules, or extra package runs are needed.
"""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import passwordless_tests as passwordless
import verify_provider_tests as port


# SHA256 over each sorted source filename, NUL, LF-normalized source and NUL.
# Both complete directories match port.PIN. Works in a shallow CI checkout.
SOURCES = {
    "owner": ("5c8e68bd5440795f2b69e0dd874ae43f114161f59e9bffe978362d3b032aa73a", 145),
    "business": ("e7fa4bbc994896769737355b9da9fb7ad89d91292d311a102afbe777081e9ab2", 275),
}


def replace(text, old, new, occurrences=1):
    if text.count(old) != occurrences:
        raise ValueError(f"review regression fixture hook: {old}")
    return text.replace(old, new)


# The Owner handoff test covers the original Postman and OpenAPI files.
# Require every extension exactly once before comparing all original paths.
# TestGeneratedFilesAreCurrent independently pins the extension inventory.
OWNER_CONTRACT = r'''	var spec struct {
		Operations []string `json:"x-owner-operations"`
	}
	candidate := map[string]int{}
	for file, count := range map[string]int{"project-payment": 10, "passport": 11} {
		spec.Operations = nil
		data, err := os.ReadFile("../../../../../../contracts/schemas/property-operations-" + file + ".schema.json")
		if err != nil || json.Unmarshal(data, &spec) != nil || len(spec.Operations) != count {
			t.Fatal("invalid Owner extension inventory", file)
		}
		for _, name := range spec.Operations {
			candidate[name] = 0
		}
	}
	// Reads for the appointed manager. The Owner extension test
	// (origins/owner/internal/apidoc) compares both with their own contract.
	for _, name := range []string{
		"GET /internal/v1/owner/managed/properties/{property_id}/controls",
		"GET /internal/v1/owner/managed/properties/{property_id}/reservations",
	} {
		candidate[name] = 0
	}
	var legacy []testkit.Route
	for _, r := range routes {
		name := r.Method + " " + strings.TrimSuffix(r.Path, "/")
		if _, ok := candidate[name]; ok {
			candidate[name]++
		} else {
			legacy = append(legacy, r)
		}
	}
	for name, count := range candidate {
		if count != 1 {
			t.Fatalf("registered %d routes for %s", count, name)
		}
	}
	return legacy'''


# Whoever screened an application no longer decides it, even with the approval
# of the organisation. The archived test let one manager do both. Now the same
# person is refused and a colleague, whom the signed command names, decides.
SAME_MANAGER = '''	if st, raw := send("APPLICATION_DECIDE", decide, &approvalID); st != 201 || state() != "APPROVED" {
'''
DISTINCT_MANAGER = '''	if st, raw := send("APPLICATION_DECIDE", decide, &approvalID); st != 403 || state() != "SCREENING" {
		t.Fatalf("the reviewer decided %d %s", st, raw)
	}
	reviewer := send
	send = func(action string, payload map[string]any, approval *ids.ID) (int, []byte) {
		if approval == nil {
			return reviewer(action, payload, approval)
		}
		return c.rootCall("/internal/v1/business-supply/delegated-commands", map[string]any{"command_id": ids.New(), "account_id": mgr, "performed_by": ids.New(),
			"assignment_id": a.ID, "property_id": c.property.ID, "action": action, "capability": "residential:write", "payload": payload,
			"digest": commandDigest(action, a.ID, payload), "approval_request_id": *approval}, auth)
	}
''' + SAME_MANAGER


# The archived agreement ran until 1 January 2027, so these tests stopped
# passing that day. The same twelve months now start on the first of this
# month, and an agreement whose term is over is refused before it is signed.
AGREEMENT_TERM = 'StartsOn: "2026-01-01", EndsOn: "2027-01-01",'
CURRENT_TERM = 'StartsOn: firstOfMonth(0), EndsOn: firstOfMonth(12),'
FIRST_OF_MONTH = '''
func firstOfMonth(months int) string {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}
'''
AMENDED_TERM = "ends_at::date='2027-07-01'`, assignment)"
CURRENT_AMENDED_TERM = "ends_at::date=$2::date`, assignment, firstOfMonth(18))"
ACCEPTANCE = '''		t.Fatal("no assignment before both acceptances")
	}
	acc := h.post(o, "/manager-agreements/"+agreement.String()+"/accept", map[string]any{"digest": pm.agreement.Digest})
	h.expect(acc, 200, "")
'''
ENDED = '''		t.Fatal("no assignment before both acceptances")
	}
	pm.agreement.EndsOn = firstOfMonth(0)
	h.expect(h.post(o, "/manager-agreements/"+agreement.String()+"/accept", map[string]any{"digest": pm.agreement.Digest}), 409, "AGREEMENT_ENDED")
	if pm.agreement.State != "PENDING_SIGNATURES" {
		t.Fatal("an ended agreement was signed")
	}
	pm.agreement.EndsOn = firstOfMonth(12)
	acc :='''


def adapt(origin, name, original):
    text = port.adapt(origin, name, original, None)
    text = passwordless.adapt(origin, name, text)
    if origin == "owner":
        if name == "contract_test.go":
            text = replace(text, '"../../../../', '"../../../../../../', 2)
            text = replace(text, '"../../../notification-service/', '"../../../../../notification-service/')
            text = replace(text, "\treturn routes\n", OWNER_CONTRACT + "\n")
        if name == "manager_appointments_test.go":
            text = replace(text, AGREEMENT_TERM, CURRENT_TERM) + FIRST_OF_MONTH
            text = replace(text, AMENDED_TERM, CURRENT_AMENDED_TERM)
            text = replace(text, ACCEPTANCE, ENDED + ACCEPTANCE.partition("acc :=")[2])
        if name in {"lifecycle_test.go", "event_compat_test.go", "specpaths_test.go"}:
            text = replace(text, '"../../../../', '"../../../../../../')
    else:
        if name in {"commercial_catalogue_test.go", "partner_webhooks_test.go", "reservation_database_security_test.go"}:
            text = replace(text, '"../../../..', '"../../../../../..')
        if name == "delegated_commands_test.go":
            text = replace(text, SAME_MANAGER, DISTINCT_MANAGER)
        if name == "annex_d_upgrade_test.go":
            text = replace(text, "len(domains) != 72 { // 71 + viewing (00046)", "len(domains) != 73 { // 71 + viewing (00046) + market_offers (00061)")
        # These restricted roles share the handler's private fixture. Translate
        # only its two grants. Keep the specific REVOKEs and the standalone
        # public-schema migration and deployment ACL fixtures intact.
        permissions = {
            "crm_history_test.go": "SELECT",
            "pms_access_test.go": "SELECT,INSERT,UPDATE",
            "pms_arrivals_test.go": "SELECT,INSERT,UPDATE",
            "pms_automation_test.go": "SELECT",
            "pms_reconciliation_test.go": "SELECT,INSERT,UPDATE",
        }
        if name in permissions:
            for grant in ("USAGE ON", permissions[name] + " ON ALL TABLES IN"):
                old = f'"GRANT {grant} SCHEMA public TO " + quoted'
                text = replace(text, old, old.replace("SCHEMA public", "SCHEMA po_business"))
    return text


def overlay(directory):
    targets, present, needed = {}, {o: set() for o in SOURCES}, {o: set() for o in SOURCES}
    for origin, (expected, ordinary) in SOURCES.items():
        src = port.REPO / "archive" / port.ORIGINS[origin] / "tests" / "integration"
        dst = port.HERE / origin / "tests" / "integration"
        files = sorted(src.glob("*_test.go"), key=lambda p: p.name)
        digest = hashlib.sha256()
        names = set()
        for source in files:
            text = source.read_text(encoding="utf-8")
            digest.update(source.name.encode() + b"\0" + text.encode() + b"\0")
            tests = re.findall(r"^func (Test\w+)\(", text, re.M)
            if not text.startswith("//go:build "):
                names.update(tests)
            target = dst / source.name
            ported = source.name in passwordless.PORTED[origin]
            translated = target.read_text(encoding="utf-8") if ported else adapt(origin, source.name, text)
            running = re.findall(r"^func (Test\w+)\(", translated, re.M)
            present[origin].update(running)
            for test, now in zip(tests, passwordless.expected(origin, source.name, tests)):
                if test == now and test not in running:
                    raise ValueError(f"{source.name} lost {test}")
                needed[origin].add(now)
            if not ported and set(running) - set(tests):
                raise ValueError("test declarations changed: " + source.name)
            fixture = (origin, source.name) in {("owner", "harness_test.go"), ("business", "auth_test.go")}
            if fixture and translated.count("originfixture.New(") != 1:
                raise ValueError("the handler harness must use its private origin schema")
            if target.is_file() and target.read_text(encoding="utf-8") == translated:
                continue
            temp = directory / origin / source.name
            temp.parent.mkdir(exist_ok=True)
            temp.write_text(translated, encoding="utf-8", newline="\n")
            targets[str(target)] = str(temp)
        if digest.hexdigest() != expected or len(names) != ordinary:
            raise ValueError("review the complete pinned test inventory for " + origin)
        if needed[origin] - present[origin]:
            raise ValueError(f"no replacement for an archived test: {sorted(needed[origin] - present[origin])}")
    path = directory / "overlay.json"
    path.write_text(json.dumps({"Replace": targets}), encoding="utf-8")
    return path


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="po-origin-tests-") as tmp:
        path = overlay(Path(tmp))
        args = sys.argv[1:] or ["./origins/owner/tests/integration", "./origins/business/tests/integration"]
        raise SystemExit(subprocess.call(["go", "test", "-overlay=" + str(path), *args], cwd=port.HERE.parent))
