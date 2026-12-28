"""Offline checks for final staging evidence. No hosted credentials required."""
import json
from pathlib import Path
import runpy
import tempfile
import unittest
from unittest.mock import patch

if __package__:
    from .provider_candidate_cases import CandidateEvidenceTest  # noqa: F401
else:
    from provider_candidate_cases import CandidateEvidenceTest  # noqa: F401

MODULE = runpy.run_path(str(Path(__file__).with_name("provider-evidence.py")))


class ReviewEvidenceTest(unittest.TestCase):
    def test_require_complete(self):
        rows = [{"id": str(i), "reviewed_evidence_passed": True,
                 "status_in_reviewed_matrix": "DONE"} for i in range(428)]
        services = ["verification-service", "artisan-service", "admin-service",
                    "media-document-service", "notification-service"]
        evidence = {"requirements": rows, "journeys": rows[:43], "five_gates_passed": True,
                    "legacy_v5": rows[:133],
                    "legacy_document_sha256": "c77223aa0d0a40d66142d17a012ef8cf1861ff977ade28458f1b4dc340a67ebc",
                    "test_totals": {"pass": 1},
                    "passing_logs": [f"backend-tests-{x}" for x in range(13)] +
                    ["backend-tests-e2e-provider", "backend-tests-e2e-professional",
                     "backend-tests-e2e-platform"],
                    "verified_load_scenarios": ["crew", "rental", "role_pause", "stock"],
                    "outboxes": [{"service": s, "pending": 0, "dead": 0} for s in services]}
        check = MODULE["review_gaps"]
        self.assertEqual(check(evidence), [])
        self.assertTrue(check({}))
        for key, value in [("requirements", rows[:-1]), ("journeys", []), ("legacy_v5", []),
                           ("legacy_document_sha256", "unverified"),
                           ("five_gates_passed", False), ("test_totals", {"pass": 12, "skip": 1}),
                           ("passing_logs", evidence["passing_logs"][:-1]), ("nonpassing_cases", 1),
                           ("verified_load_scenarios", ["crew", "stock"]), ("outboxes", [])]:
            with self.subTest(key=key):
                self.assertTrue(check({**evidence, key: value}))
        evidence["outboxes"][0]["dead"] = 1
        self.assertIn("unresolved outbox deliveries", check(evidence))
        rows[60]["status_in_reviewed_matrix"] = "IN_PROGRESS"
        self.assertIn("60", check(evidence))

    def test_artifacts_need_real_passes(self):
        matrix = b'{"journeys":[],"requirements":[]}'
        with tempfile.TemporaryDirectory() as tmp, patch("subprocess.check_output", return_value=matrix):
            folder = Path(tmp) / "backend-tests-1"
            folder.mkdir()
            path = folder / "test-results.jsonl"
            def results(*cases):
                path.write_text("\n".join(json.dumps({"Test": case, "Action": action})
                                           for case, action in cases), encoding="utf-8")
                return MODULE["journey_results"]("test", folder.parent)
            self.assertEqual(results(("Example", "run"))["passing_logs"], [])
            evidence = results(("Example", "pass"), ("Example/skipped", "skip"))
            self.assertEqual(evidence["passing_logs"], ["backend-tests-1"])
            self.assertEqual(evidence["nonpassing_cases"], 1)
            self.assertEqual(results(("Example", "pass"), ("Example", "pass"))["nonpassing_cases"], 1)

    def test_revision_report(self):
        sha = "a" * 40
        gates = {key: {"status": "missing"} for key in MODULE["GATES"]}
        gates["backend"] = {"status": "in_progress", "html_url": "https://example.org/run", "run_attempt": 2}
        data = {"sha": sha, "gates": gates, "review_gaps": ["J39"]}
        report = MODULE["staging_report"]
        pending = report(data)
        self.assertIn("Backend test evidence is unavailable", pending)
        self.assertIn("[backend](https://example.org/run) | in_progress | 2", pending)
        self.assertNotIn("Automated evidence checks passed", pending)
        data.update({"test_totals": dict.fromkeys(("pass", "fail", "skip", "duplicate"), 0),
                     "nonpassing_cases": 0, "verified_load_scenarios": [], "outboxes": [],
                     "unresolved_outboxes": [], "requirements": [], "contention": ["raw input excluded"],
                     "journeys": [{"id": "J39", "status_in_reviewed_matrix": "IN_PROGRESS",
                                   "reviewed_evidence_passed": False, "source_check": None,
                                   "tests": {"TestPath": {"source": "tests/e2e/path_test.go", "result": "missing"}}}]})
        result = report(data)
        self.assertIn(f"/blob/{sha}/tests/e2e/path_test.go", result)
        self.assertIn("| J39 | IN_PROGRESS | unverified |", result)
        self.assertNotIn("raw input excluded", result)
        self.assertNotIn("VENDOR_ARTISAN_BACKEND_COMPLETE", result)
        data["review_gaps"] = []
        self.assertIn("VENDOR_ARTISAN_BACKEND_COMPLETE", report(data))

    def test_measured_stress_runs(self):
        package = "services/artisan-service/tests/integration"
        def observation(test, output, source=package):
            return json.dumps({"Test": test, "Package": source, "Action": "output", "Output": output})
        records = [
            observation("TestMultiSellerCommitments", "contention=stock requests=100 outcomes=map[200:1 409:99]"),
            observation("TestMultiSellerCommitments", "role pause blocked 100 attempts (8 confirmed in flight) with no reservation or stock movement"),
            observation("TestCompanyFieldTeams", "contention=crew requests=100 outcomes=map[201:1 409:99]"),
            observation("TestRentalReservationContention", "contention=rental requests=2 outcomes=map[200:1 409:1]"),
            observation("TestRentalReservationContention", "contention=rental requests=100 outcomes=map[200:2 409:98]"),
            observation("TestRentalReservationContention", "contention=rental requests=100 outcomes=map[200:1 409:99]", "tests/e2e"),
        ]
        with tempfile.TemporaryDirectory() as tmp, patch("subprocess.check_output", return_value=b'{"journeys":[],"requirements":[]}'):
            path = Path(tmp) / "test-results.jsonl"
            def measures():
                path.write_text("\n".join(records), encoding="utf-8")
                return MODULE["journey_results"]("test", path.parent)["verified_load_scenarios"]
            self.assertEqual(measures(), ["crew", "role_pause", "stock"])
            records.append(observation("TestRentalReservationContention", "contention=rental requests=100 outcomes=map[200:1 409:99]"))
            self.assertEqual(measures(), ["crew", "rental", "role_pause", "stock"])
            target = "services/vendor-artisan-service/tests/integration"
            matrix = {"requirements": [], "journeys": [], "section_sources": {"1": [target + "/case_test.go"]}}
            with patch("subprocess.check_output", return_value=json.dumps(matrix).encode()):
                self.assertEqual(measures(), [])
                records[:] = [row.replace(package, target) for row in records]
                self.assertEqual(measures(), ["crew", "rental", "role_pause", "stock"])


if __name__ == "__main__":
    unittest.main()
