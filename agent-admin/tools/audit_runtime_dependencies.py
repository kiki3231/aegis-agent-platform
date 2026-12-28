"""Check a freshly resolved Maven runtime list against the public OSV API."""

import argparse
import concurrent.futures
import datetime
import hashlib
import json
from pathlib import Path
import re
import sys
import urllib.request


MODULE = Path(__file__).resolve().parents[1]


def read_packages(text):
    packages = set()
    for line in text.splitlines():
        stripped = line.strip()
        if not stripped or stripped == "The following files have been resolved:":
            continue
        coordinate = stripped.split(" ", 1)[0]
        parts = coordinate.split(":")
        if len(parts) < 5:
            raise ValueError("Unexpected or truncated dependency coordinate: " + coordinate)
        if parts[-1] not in ("compile", "runtime"):
            raise ValueError("Unexpected dependency scope or malformed coordinate: " + coordinate)
        if len(parts) not in (5, 6) or not all(parts):
            raise ValueError("Malformed dependency coordinate: " + coordinate)
        packages.add((parts[0] + ":" + parts[1], parts[-2]))
    if not packages:
        raise ValueError("The resolved runtime dependency list is empty")
    return [{"name": name, "version": version} for name, version in sorted(packages)]


def fetch_json(url, payload=None):
    request = urllib.request.Request(
        url, data=None if payload is None else json.dumps(payload).encode("utf-8"),
        headers={"Content-Type": "application/json", "User-Agent": "Aegis-runtime-dependency-audit"})
    with urllib.request.urlopen(request, timeout=60) as response:
        return json.load(response)


def query_packages(packages, fetch=fetch_json):
    matches = [set() for _ in packages]
    for start in range(0, len(packages), 1000):
        pending = [(index, {"package": {"ecosystem": "Maven", "name": package["name"]},
                            "version": package["version"]})
                   for index, package in enumerate(packages[start:start + 1000], start)]
        seen_tokens = set()
        while pending:
            response = fetch("https://api.osv.dev/v1/querybatch", {"queries": [query for _, query in pending]})
            results = response.get("results")
            if not isinstance(results, list) or len(results) != len(pending):
                raise ValueError("Incomplete OSV batch response")
            next_page = []
            for (index, query), result in zip(pending, results):
                if not isinstance(result, dict):
                    raise ValueError("Invalid OSV result")
                advisories = result.get("vulns", [])
                if not isinstance(advisories, list):
                    raise ValueError("Invalid OSV advisory list")
                for advisory in advisories:
                    identifier = advisory["id"]
                    if not isinstance(identifier, str) or not identifier:
                        raise ValueError("Invalid OSV advisory identifier")
                    matches[index].add(identifier)
                token = result.get("next_page_token", "")
                if not isinstance(token, str):
                    raise ValueError("Invalid OSV pagination token")
                if token:
                    if (index, token) in seen_tokens:
                        raise ValueError("Repeated OSV pagination token")
                    seen_tokens.add((index, token))
                    next_page.append((index, {**query, "page_token": token}))
            pending = next_page
    return matches


def validate_exceptions(records, module=MODULE):
    validated = {}
    for record in records:
        key = (record["package"], record["version"], record["advisory"])
        if key in validated or not record.get("reason") or not record.get("sources"):
            raise ValueError("Duplicate or undocumented advisory exception")
        review_after = datetime.date.fromisoformat(record["review_after"])
        if datetime.datetime.now(datetime.timezone.utc).date() >= review_after:
            raise ValueError("Advisory exception expired and requires review: " + str(key))
        source = (module / record["source_path"]).resolve()
        if module.resolve() not in source.parents:
            raise ValueError("Exception source must stay inside agent-admin")
        actual = hashlib.sha256(source.read_text(encoding="utf-8").encode("utf-8")).hexdigest()
        if actual != record["source_sha256"]:
            raise ValueError("Advisory exception source changed and requires review: " + str(key))
        parser_owners = sorted(str(path.relative_to(module)).replace("\\", "/")
                               for path in (module / "src/main/java").rglob("*.java")
                               if re.search(r"Jwts\s*\.\s*parser\s*\(", path.read_text(encoding="utf-8")))
        if parser_owners != record["parser_owners"]:
            raise ValueError("JWT parser ownership changed and requires advisory review")
        validated[key] = record
    return validated


def classify(packages, matches, exceptions):
    findings = []
    used = set()
    for package, identifiers in zip(packages, matches):
        for identifier in sorted(identifiers):
            key = (package["name"], package["version"], identifier)
            excepted = key in exceptions
            if excepted:
                used.add(key)
            findings.append({**package, "advisory": identifier,
                             "status": "reviewed_not_applicable" if excepted else "blocked"})
    stale = sorted(set(exceptions) - used)
    return findings, stale


def run(arguments=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--runtime-list", required=True, type=Path)
    parser.add_argument("--report-dir", type=Path, default=MODULE.parent / "artifacts/admin-dependencies/gate")
    parser.add_argument("--exceptions", type=Path, default=MODULE / "dependency-advisory-exceptions.json")
    args = parser.parse_args(arguments)
    args.report_dir.mkdir(parents=True, exist_ok=True)
    report = {"queried_at": datetime.datetime.now(datetime.timezone.utc).isoformat(), "status": "error"}
    try:
        packages = read_packages(args.runtime_list.read_text(encoding="utf-8-sig"))
        exceptions = validate_exceptions(json.loads(args.exceptions.read_text(encoding="utf-8")))
        matches = query_packages(packages)
        identifiers = sorted(set().union(*matches))
        def detail(identifier):
            value = fetch_json("https://api.osv.dev/v1/vulns/" + identifier)
            if value.get("id") != identifier:
                raise ValueError("OSV advisory detail does not match requested identifier")
            return identifier, value
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as executor:
            details = dict(executor.map(detail, identifiers))
        findings, stale = classify(packages, matches, exceptions)
        blocked = [item for item in findings if item["status"] == "blocked"]
        report.update({"status": "failed" if blocked or stale else "passed", "packages": packages,
                       "findings": findings, "advisories": details, "stale_exceptions": stale,
                       "reviewed_exceptions": list(exceptions.values())})
        print("Resolved packages", len(packages), "distinct advisories", len(identifiers),
              "blocked matches", len(blocked), "stale exceptions", len(stale))
        return 1 if blocked or stale else 0
    except Exception as error:
        report["error"] = str(error)
        print("Dependency audit failed closed:", str(error), file=sys.stderr)
        return 2
    finally:
        (args.report_dir / "report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    sys.exit(run())
