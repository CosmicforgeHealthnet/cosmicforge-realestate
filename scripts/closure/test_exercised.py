"""The coverage check must notice every kind of gap that it exists for."""
import contextlib
import io
import json
import pathlib
import sys
import tempfile
import unittest

import yaml

sys.path.insert(0, str(pathlib.Path(__file__).parent))
import exercised  # noqa: E402

ANSWER = {"type": "object", "required": ["data"], "properties": {"data": {"type": "object", "required": ["id"], "properties": {"id": {"type": "string"}}}}}


def operation(name, answer=ANSWER):
    return {"operationId": name, "tags": ["Test"], "responses": {
        "200": {"content": {"application/json": {"schema": answer}}}, "default": {"content": {"application/json": {"schema": {"type": "object"}}}}}}


def call(path, status=200, layer="gateway", test="TestA", response=None, method="GET"):
    return {"method": method, "path": exercised.PREFIX + path, "status": status, "layer": layer, "test": test, "response": response or {"data": {"id": "1"}}}


class Coverage(unittest.TestCase):
    def setUp(self):
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        self.home = pathlib.Path(home.name)
        self.saved = {k: getattr(exercised, k) for k in ("CONTRACT", "OUT", "EXCLUSIONS")}
        self.addCleanup(lambda: [setattr(exercised, k, v) for k, v in self.saved.items()])
        exercised.CONTRACT, exercised.OUT, exercised.EXCLUSIONS = (self.home / n for n in ("c.yaml", "o.csv", "x.json"))
        self.paths = {exercised.PREFIX + "/a": {"get": operation("a")}, exercised.PREFIX + "/b/{id}": {"get": operation("b")}}
        self.calls = [call("/a"), call("/b/7")]
        self.passed = [{"Test": "TestA", "Action": "pass"}]

    def run_tool(self, *flags):
        exercised.CONTRACT.write_text(yaml.safe_dump({"paths": self.paths}))
        log, results = self.home / "calls", self.home / "results"
        log.write_text("".join(json.dumps(c) + "\n" for c in self.calls))
        results.write_text("".join(json.dumps(r) + "\n" for r in self.passed))
        sys.argv, old = ["exercised.py", *flags, str(log), "--results", str(results)], sys.argv
        out = io.StringIO()
        try:
            with contextlib.redirect_stdout(out):
                exercised.main()
            return 0, out.getvalue()
        except SystemExit as e:
            return int(e.code or 0), out.getvalue()
        finally:
            sys.argv = old

    def refused(self, why):
        code, out = self.run_tool("--check")
        self.assertEqual(code, 1, out)
        self.assertIn(why, out)

    def settle(self):
        """Commits the evidence of a good run, as a developer does."""
        self.run_tool()
        self.assertEqual(self.run_tool("--check")[0], 0)

    def test_good(self):
        self.settle()

    def test_operation_without_a_test(self):
        self.settle()
        self.paths[exercised.PREFIX + "/new"] = {"post": operation("new")}
        self.refused("POST /api/v1/marketplace/new: no success through the gateway")

    def test_refusal_is_no_success(self):
        self.settle()
        self.calls[1]["status"] = 404
        self.refused("GET /api/v1/marketplace/b/{id}: no success through the gateway")

    def test_service_alone_is_not_enough(self):
        self.settle()
        self.calls[1]["layer"] = "marketplace-service"
        self.refused("no success through the gateway")

    def test_failed_test_proves_nothing(self):
        self.settle()
        self.passed[0]["Action"] = "fail"
        self.refused("no success through the gateway")

    def test_undocumented_route(self):
        self.settle()
        self.calls.append(call("/secret"))
        self.refused("/secret 200: not in the contract")

    def test_answer_differs_from_the_contract(self):
        self.settle()
        self.calls[0]["response"] = {"data": {"id": 5}}
        self.refused("is not of type 'string'")

    def test_undocumented_status(self):
        self.settle()
        self.calls.append(call("/a", 202))
        self.refused("status 202 is not in the contract")

    def test_lost_evidence(self):
        self.settle()
        exercised.OUT.write_text(exercised.OUT.read_text().replace("verified through the gateway", "NOT VERIFIED", 1))
        self.refused("the committed evidence says")

    def test_two_operations_with_one_id(self):
        self.settle()
        self.paths[exercised.PREFIX + "/b/{id}"]["get"]["operationId"] = "a"
        self.refused("operationId a stands for")

    def test_answer_without_a_description(self):
        self.settle()
        self.paths[exercised.PREFIX + "/a"] = {"get": operation("a", {"type": "object", "properties": {"data": {"type": "object"}}})}
        self.refused("its answer 200 is not described")

    def test_exclusions(self):
        name = "GET /api/v1/marketplace/b/{id}"
        reason = "No partner offers this yet, so nobody can confirm it."
        self.settle()
        exercised.EXCLUSIONS.write_text(json.dumps({name: reason}))
        self.refused("succeeds, and may not be excluded")
        self.calls.pop()
        self.refused("no test saw its refusal")
        self.calls.append(call("/b/7", 503))
        self.settle()
        self.assertIn("waits for somebody outside", exercised.OUT.read_text())
        exercised.EXCLUSIONS.write_text(json.dumps({name: "later"}))
        self.refused("an exclusion needs an operation that exists and a reason")
        exercised.EXCLUSIONS.write_text(json.dumps({"GET /nothing": reason}))
        self.refused("an exclusion needs an operation that exists and a reason")


if __name__ == "__main__":
    unittest.main()
