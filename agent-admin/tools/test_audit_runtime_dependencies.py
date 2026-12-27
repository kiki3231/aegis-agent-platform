import json
import hashlib
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import audit_runtime_dependencies as audit


class DependencyAuditTest(unittest.TestCase):
    def test_runtime_coordinates_include_classifiers_and_deduplicate(self):
        self.assertEqual([{"name": "example:native", "version": "1.0"}], audit.read_packages(
            "   example:native:jar:linux-x86_64:1.0:runtime\n   example:native:jar:1.0:compile -- module native"))

    def test_empty_or_unexpected_scope_fails(self):
        for text in ("No dependencies", "   example:lib:jar:1.0:test"):
            with self.assertRaises(ValueError):
                audit.read_packages(text)

    def test_truncated_coordinate_cannot_hide_beside_a_valid_coordinate(self):
        with self.assertRaises(ValueError):
            audit.read_packages("   example:valid:jar:1.0:runtime\n   example:truncated:jar:1.0")

    def test_pagination_is_complete(self):
        calls = []
        def fetch(url, payload):
            calls.append(payload)
            if len(calls) == 1:
                return {"results": [{"vulns": [{"id": "first"}], "next_page_token": "next"}]}
            self.assertEqual("next", payload["queries"][0]["page_token"])
            return {"results": [{"vulns": [{"id": "second"}]}]}
        self.assertEqual([{"first", "second"}], audit.query_packages([{"name": "a:b", "version": "1"}], fetch))

    def test_incomplete_or_repeated_page_fails(self):
        package = [{"name": "a:b", "version": "1"}]
        with self.assertRaises(ValueError):
            audit.query_packages(package, lambda *args: {"results": []})
        with self.assertRaises(ValueError):
            audit.query_packages(package, lambda *args: {"results": [{"next_page_token": "repeat"}]})

    def test_malformed_advisory_containers_fail(self):
        for value in ("", {}, None):
            with self.subTest(value=value), self.assertRaises(ValueError):
                audit.query_packages([{"name": "a:b", "version": "1"}],
                                     lambda *args: {"results": [{"vulns": value}]})

    def test_malformed_pagination_tokens_fail(self):
        for value in (False, [], {}, 1):
            with self.subTest(value=value), self.assertRaises(ValueError):
                audit.query_packages([{"name": "a:b", "version": "1"}],
                                     lambda *args: {"results": [{"next_page_token": value}]})

    def test_only_exact_package_version_and_advisory_are_reviewed(self):
        packages = [{"name": "a:b", "version": "1"}, {"name": "a:b", "version": "2"}]
        findings, stale = audit.classify(packages, [{"known", "new"}, {"known"}], {("a:b", "1", "known"): {}})
        self.assertEqual(1, sum(item["status"] == "reviewed_not_applicable" for item in findings))
        self.assertEqual(2, sum(item["status"] == "blocked" for item in findings))
        self.assertEqual([], stale)

    def test_stale_exception_requires_removal(self):
        _, stale = audit.classify([{"name": "a:b", "version": "2"}], [set()], {("a:b", "1", "known"): {}})
        self.assertEqual([("a:b", "1", "known")], stale)

    def test_changed_exception_source_fails(self):
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            (module / "source.java").write_text("changed", encoding="utf-8")
            record = {"package": "a:b", "version": "1", "advisory": "known", "reason": "reviewed",
                      "sources": ["https://example.com"], "source_path": "source.java", "source_sha256": "stale",
                      "review_after": "9999-01-01"}
            with self.assertRaises(ValueError):
                audit.validate_exceptions([record], module)

    def test_expired_exception_fails_even_when_its_source_is_unchanged(self):
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            (module / "source.java").write_text("same", encoding="utf-8")
            record = {"package": "a:b", "version": "1", "advisory": "known", "reason": "reviewed",
                      "sources": ["https://example.com"], "source_path": "source.java",
                      "source_sha256": hashlib.sha256(b"same").hexdigest(), "parser_owners": [],
                      "review_after": "1900-01-01"}
            with self.assertRaisesRegex(ValueError, "expired"):
                audit.validate_exceptions([record], module)

    def test_network_failure_returns_nonzero_and_error_report(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            runtime = root / "runtime.txt"
            runtime.write_text("   example:library:jar:1:compile", encoding="utf-8")
            exceptions = root / "exceptions.json"
            exceptions.write_text("[]", encoding="utf-8")
            with patch.object(audit, "query_packages", side_effect=TimeoutError("OSV unavailable")):
                self.assertEqual(2, audit.run(["--runtime-list", str(runtime), "--exceptions", str(exceptions),
                                              "--report-dir", str(root / "report")]))
            self.assertEqual("error", json.loads((root / "report/report.json").read_text())["status"])


if __name__ == "__main__":
    unittest.main()
