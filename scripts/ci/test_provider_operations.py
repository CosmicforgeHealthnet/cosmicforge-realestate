'''Negative checks for the Provider operations and catalogue guards.'''
import unittest

import provider_integrity as integrity
import provider_operations as ops


class ProviderOperationsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.src = {f.name: ops.read(f) for f in ops.SRC.glob("*.go") if not f.name.endswith("_test.go")}
        cls.rows = ops.subscriptions(cls.src)
        cls.tests = ops.read(ops.SERVICE / "tests/integration/provider_operations_test.go")
        cls.broker = ops.read(ops.ROOT / "infrastructure/docker/staging/broker.conf")

    def test_exact_consumer_grant(self):
        ops.verify_subscriptions(self.rows, self.tests, self.broker)
        weakened = self.broker.replace("artisan-service-payment-collected.realestate.finance.payment.collected.v1",
                                       "artisan-service-payment-collected.>")
        with self.assertRaisesRegex(ValueError, "subject permission"):
            ops.verify_subscriptions(self.rows, self.tests, weakened)

    def test_subscription_missing_from_fixture(self):
        bad = self.tests.replace('"media.ready.v1"', '"media.unregistered.v1"')
        with self.assertRaisesRegex(ValueError, "quarantine test"):
            ops.verify_subscriptions(self.rows, bad, self.broker)

    def test_unbounded_renewal(self):
        altered = self.src.copy()
        altered["renewal_notices.go"] = altered["renewal_notices.go"].replace("LIMIT cardinality($1::uuid[])", "")
        with self.assertRaisesRegex(ValueError, "queueRenewals"):
            list(ops.sweeps(altered))

    def test_unbounded_expiry(self):
        altered = self.src.copy()
        altered["field_sync.go"] = altered["field_sync.go"].replace("LIMIT 100 FOR UPDATE SKIP LOCKED", "")
        with self.assertRaisesRegex(ValueError, "expireField"):
            list(ops.sweeps(altered))

    def test_money_and_time_types(self):
        sample = "\n## settlement\n\nTable. Index count 1.\n\nid uuid, amount_minor bigint, created_at timestamp with time zone\n- PRIMARY KEY (id)\n"
        integrity.check_catalogue(sample, "")
        for old, new in (("bigint", "numeric(20,3)"), ("with time zone", "without time zone"),
                         ("PRIMARY KEY", "INDEX"), ("id uuid", "id text")):
            with self.subTest(replacement=new), self.assertRaises(ValueError):
                integrity.check_catalogue(sample.replace(old, new), "")

    def test_project_evidence_cannot_exempt_earnings(self):
        for name, internal, auth in (
            ("POST /vendor-artisan/project-supply/contracts/{id}/payables", True, "serviceToken"),
            ("POST /project-supply/{id}/earnings", False, "bearerAuth"),
        ):
            header = {"name": "Idempotency-Key", "in": "header", "required": not internal}
            op = {"security": [{auth: []}], "responses": {"200": {}, "default": {}}, "parameters": [header]}
            integrity.validate_operation(name, op, internal)
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "idempotency"):
                header["required"] = internal
                integrity.validate_operation(name, op, internal)

    def test_missing_role_or_command_key(self):
        op = {"security": [{"bearerAuth": []}], "responses": {"201": {}, "default": {}},
              "parameters": [{"name": "Idempotency-Key", "in": "header", "required": True}]}
        name = "POST /vendor/products"
        integrity.validate_operation(name, op, False)
        for missing in ("security", "parameters", "responses"):
            with self.subTest(missing=missing), self.assertRaises(ValueError):
                integrity.validate_operation(name, {k: v for k, v in op.items() if k != missing}, False)


if __name__ == "__main__":
    unittest.main()
