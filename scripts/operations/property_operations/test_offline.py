"""Fast checks without network, PostgreSQL, Go or runtime services."""
import copy
from pathlib import Path
import tempfile
import unittest

from catalogue import digest, dumps
from snapshot import MANIFEST, ROW_LIMIT, batches, measure, read, save, validate


class MarketTests(unittest.TestCase):
    def test_stay_desk_must_be_present_with_its_reviewed_definition(self):
        from passwordless import MARKET, NEW, structure
        from unittest.mock import patch
        empty = {"function": {}, "type": {}, "extension": {}}
        before = dict(empty, relation={"business_credentials": {}})
        after = dict(empty, relation={name: {} for name in NEW["BUSINESS"]})
        self.assertIn("stay_desk_requests", after["relation"])
        # Exercise the production table gate without constructing unrelated market functions.
        expected = {"functions": {}, "changes": {}, "new": {
            "stay_desk_requests": MARKET["BUSINESS"]["new"]["stay_desk_requests"]}}
        with patch.dict(MARKET, BUSINESS=expected):
            with self.assertRaisesRegex(ValueError, "unexpected new table definition for stay_desk_requests"):
                structure("BUSINESS", before, after)
            del after["relation"]["stay_desk_requests"]
            with self.assertRaisesRegex(ValueError, "missing=.*stay_desk_requests"):
                structure("BUSINESS", before, after)

    def test_only_exact_index_delta_allowed(self):
        from passwordless import MARKET, check_market_tables
        index = {"inquiries": MARKET["OWNER"]["changes"]["inquiries"]}
        before = {"inquiries": {"indexes": {"old": {"valid": True}}, "columns": ["id"]}}
        after = copy.deepcopy(before)
        after["inquiries"]["indexes"].update(copy.deepcopy(index["inquiries"]["indexes"]["added"]))
        check_market_tables(before, after, index)
        for key in ("old", "inquiries_customer"):
            bad = copy.deepcopy(after)
            bad["inquiries"]["indexes"][key]["valid"] = False
            with self.assertRaisesRegex(ValueError, "unexpected market"):
                check_market_tables(before, bad, index)
        after["inquiries"]["columns"].append("drift")
        with self.assertRaisesRegex(ValueError, "unexpected market"):
            check_market_tables(before, after, index)


class BundleTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "source"
        self.origin = self.source / "OWNER"
        self.origin.mkdir(parents=True)
        self.objects = {"relation": {
            "sample": {"kind": "r", "columns": [{"name": "id"}]},
            "sample_seq": {"kind": "S", "columns": [], "sequence": {"min": 1, "max": 80}},
        }}
        self.spec = {"origins": {"OWNER": {"objects": self.objects}}}
        self.file = self.origin / "sample.copy"
        self.file.write_bytes(b"one\\t\\n\n\\N\ntwo\n")
        self.meta = {"schema": digest(self.objects), "tables": {"sample": measure(self.file)},
                     "sequences": {"sample_seq": [5, False]}, "finance": {}, "inventory": {}}
        self.pin = save(self.source, self.spec, {"OWNER": self.meta})

    def test_roundtrip(self):
        self.assertEqual(read(self.source, self.root / "restore", self.spec, self.pin), {"OWNER": self.meta})
        self.assertEqual(self.meta["tables"]["sample"]["rows"], 3)
        self.assertEqual((self.root / "restore/OWNER/sample.copy").read_bytes(), self.file.read_bytes())

    def test_drift_rejected(self):
        with self.assertRaisesRegex(ValueError, "catalogue"):
            read(self.source, self.root / "other", dict(self.spec, revision=2), self.pin)
        self.file.write_bytes(b"x\ny\nz\n")
        with self.assertRaisesRegex(ValueError, "checksum"):
            read(self.source, self.root / "bad", self.spec, self.pin)
        (self.source / MANIFEST).write_text(dumps({"format": 99}), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "pin"):
            read(self.source, self.root / "untrusted", self.spec, self.pin)

    def test_missing_extra_or_corrupt_sequence_rejected(self):
        for state in ([0, True], [81, False], [True, False], [1, 0], ["1", True]):
            record = copy.deepcopy(self.meta)
            record["sequences"]["sample_seq"] = state
            with self.assertRaisesRegex(ValueError, "sequence"):
                validate(record, self.objects, self.origin)
        extra = self.origin / "unexpected.copy"
        extra.write_bytes(b"")
        with self.assertRaisesRegex(ValueError, "extra"):
            validate(self.meta, self.objects, self.origin)
        extra.unlink()
        self.file.unlink()
        with self.assertRaisesRegex(ValueError, "missing"):
            validate(self.meta, self.objects, self.origin)

    def test_record_terminator_rejected(self):
        for payload in (b"\\.\n", b"before\n\\.\nafter\n", b"partial"):
            self.file.write_bytes(payload)
            with self.assertRaisesRegex(ValueError, "boundary"):
                measure(self.file)

    def test_bounded_batches(self):
        self.file.write_bytes(b"abc\\n\n" * (ROW_LIMIT + 3))
        self.meta["tables"]["sample"] = measure(self.file)
        chunks = list(batches(self.origin, self.meta, self.root / "chunks"))
        self.assertEqual([x[0][2] for x in chunks], [ROW_LIMIT, 3])
        self.assertEqual(b"".join(x[0][1].read_bytes() for x in chunks), self.file.read_bytes())


if __name__ == "__main__":
    unittest.main()
