"""Negative topology checks. No Docker, credentials, command runner or network."""
import copy
import unittest

import yaml

from topology import (ADDRESSES, FINAL, FINAL_IMAGES, GATEWAY, ORIGIN_FLAGS, PO, RETIRED, STAGE,
                      candidate_artifact, image_key, project, proposal, validate)


class TopologyTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.current = yaml.safe_load((STAGE / "docker-compose.yml").read_text(encoding="utf-8"))["services"]

    def test_exact_projection_and_no_source_changes(self):
        before = copy.deepcopy(self.current)
        reviewed = proposal()
        self.assertEqual(self.current, before)
        self.assertEqual(reviewed["final_database_owners"], FINAL)
        self.assertEqual(set(reviewed["required_final_digest_keys"]), FINAL_IMAGES)
        self.assertEqual(len(reviewed["overlay"]["remove_units_after_retirement"]), 6)
        self.assertFalse(reviewed["activated"] or reviewed["executable"])
        self.assertIn("artisan-service", reviewed["acl"]["retain_broker_variables"])
        for entry in reviewed["overlay"]["planned_units"].values():
            self.assertFalse(entry["enabled"])
            self.assertEqual(entry["database"], "property_operations_db")
            self.assertEqual([k for k in entry["private_input_names"] if "DATABASE_URL" in k],
                             ["DATABASE_URL_FILE"])

    def test_command_secrets_and_compatibility_destinations(self):
        for unit, name in (("admin-api", "INDIVIDUAL_OWNER_SERVICE_URL"),
                           ("marketplace-worker", "BUSINESS_OPERATIONS_SERVICE_URL"),
                           ("professional-services-api", "PROPERTY_OPERATIONS_SERVICE_URL"),
                           ("property-operations-migrate", "PROPERTY_OPERATIONS_CUTOVER_CONFIRMATION")):
            services = copy.deepcopy(self.current)
            services[unit]["environment"][name] = "http://admin-api:8080"
            with self.assertRaises(ValueError):
                project(services)
        services = copy.deepcopy(self.current)
        services["property-operations-api"]["volumes"] = services["property-operations-migrate"]["volumes"]
        with self.assertRaises(ValueError):
            project(services)

    def test_sha_and_exact_manifest(self):
        revision = "b" * 40
        manifest = "# staging @ " + revision + "\n"
        for index, name in enumerate(sorted(FINAL_IMAGES), 1):
            manifest += f"{image_key(name)}=sha256:{index:064x}\n"
        candidate_artifact(manifest, revision)
        for text in [manifest.replace(revision, "a" * 40), manifest.replace("sha256:", "sha1:"),
                     manifest + manifest.splitlines()[-1], manifest.split("\n", 1)[1],
                     manifest.replace(image_key(PO), image_key("individual-owner-service")),
                     manifest.replace("VENDOR_ARTISAN_SERVICE", "ARTISAN_SERVICE"),
                     manifest + "".join(image_key(name) + "=sha256:" + "1" * 64 + "\n" for name in RETIRED)]:
            with self.assertRaises(ValueError):
                candidate_artifact(text, revision)

    def test_fails_closed_on_switches_and_mixed_writers(self):
        for unit, name in ((GATEWAY, ORIGIN_FLAGS[0]), ("property-operations-worker", ORIGIN_FLAGS[1])):
            services, _ = project(self.current)
            services[unit]["environment"][name] = "true"
            with self.assertRaises(ValueError):
                validate(services)
        services, _ = project(self.current)
        services[GATEWAY]["environment"][sorted(ADDRESSES)[0]] = "http://property-operations-api:8080"
        with self.assertRaises(ValueError):
            validate(services)

    def test_missing_and_duplicate_workers(self):
        services, _ = project(self.current)
        entry = services.pop("property-operations-worker")
        with self.assertRaises(ValueError):
            validate(services)
        services["shadow-worker"] = services["property-operations-worker"] = entry
        for mode in ("api", "migrate"):
            services["shadow-" + mode] = services["property-operations-" + mode]
        with self.assertRaises(ValueError):
            validate(services)

    def test_side_effect_and_route_guards(self):
        for unit, key, value in (("notification-worker", "NOTIFY_PUSH_PROVIDER", "external"),
                                 ("payment-api", "PAYMENT_LIVE_COLLECTIONS_ENABLED", "true"),
                                 ("artisan-api", "BUSINESS_OPERATIONS_SERVICE_URL", "http://missing.invalid"),
                                 (GATEWAY, "GATEWAY_UPSTREAM_VENDOR_ARTISAN_SERVICE_URL", "http://admin-api:8080")):
            services, _ = project(self.current)
            services[unit]["environment"][key] = value
            with self.assertRaises(ValueError):
                validate(services)


if __name__ == "__main__":
    unittest.main()
