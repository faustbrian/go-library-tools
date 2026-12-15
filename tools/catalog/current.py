#!/usr/bin/env python3
"""Generate and check the current Golib consumer catalog.

The milestone catalog in docs/ecosystem is frozen to the verified
compatibility cohort. This tool derives a separate current catalog from the
latest published release tag of every module, across /vN major paths, and
checks that a catalog lists no major older than the latest published tag.
Both commands read the public Go module proxy, so they run on a schedule or by
hand, never in the per-pull-request offline gate.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import datetime
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SOURCES = ROOT / "release/cohesion-sources.json"
CURRENT = ROOT / "docs/ecosystem/current"
ENGINEERING = ROOT / "docs/ecosystem/catalog-engineering.json"
CONSUMER_KINDS = {"public library", "adapter"}
PROXY = os.environ.get("GOLIB_CATALOG_PROXY", "https://proxy.golang.org")
RELEASE = re.compile(r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")
MAJOR_ELEMENT = re.compile(r"^v([2-9]|[1-9][0-9]+)$")
MAX_MAJOR = 50
TIMEOUT_SECONDS = 30
WORKERS = 8


def escape(module_path: str) -> str:
    """Return the module proxy's case-encoded path."""
    return re.sub(r"[A-Z]", lambda match: "!" + match.group(0).lower(), module_path)


def fetch(url: str, attempts: int = 3, sleep=time.sleep) -> bytes | None:
    """Return the body, or None when the proxy has no such module or version.

    Timeouts, connection failures, rate limits and server errors are retried
    with backoff;
    the last failure is raised.
    """
    for attempt in range(1, attempts + 1):
        try:
            with urllib.request.urlopen(url, timeout=TIMEOUT_SECONDS) as response:  # noqa: S310 - fixed HTTPS proxy
                return response.read(16 << 20)
        except urllib.error.HTTPError as error:
            if error.code in (404, 410):
                return None
            if (error.code < 500 and error.code != 429) or attempt == attempts:
                raise
        except (urllib.error.URLError, TimeoutError):
            if attempt == attempts:
                raise
        sleep(2 ** attempt)
    raise AssertionError("unreachable")


def release_key(version: str) -> tuple[int, int, int]:
    match = RELEASE.fullmatch(version)
    if match is None:
        raise ValueError(f"not a release version: {version}")
    return tuple(int(part) for part in match.groups())


RETRACT_RANGE = re.compile(r"\[\s*(v[^,\s]+)\s*,\s*(v[^\]\s]+)\s*\]")
RETRACT_VERSION = re.compile(r"(?<![\w.\[,-])(v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)")


def retracted(go_mod: str) -> list[tuple[str, str]]:
    """Return the (low, high) version ranges a go.mod retracts."""
    ranges = []
    block = False
    for raw in go_mod.splitlines():
        line = raw.split("//", 1)[0].strip()
        if block and line.startswith(")"):
            block = False
            continue
        if line.startswith("retract"):
            line = line.removeprefix("retract").strip()
            if line.startswith("("):
                block = True
                line = line[1:].strip()
        elif not block:
            continue
        for low, high in RETRACT_RANGE.findall(line):
            ranges.append((low, high))
        for version in RETRACT_VERSION.findall(RETRACT_RANGE.sub("", line)):
            ranges.append((version, version))
    return ranges


def releases(module_path: str, fetcher=fetch) -> list[str]:
    """Return the published, non-retracted release versions of one module
    path, oldest first. Retractions come from the newest version's go.mod."""
    body = fetcher(f"{PROXY}/{escape(module_path)}/@v/list")
    if body is None:
        return []
    versions = [line.strip() for line in body.decode().splitlines()]
    published = sorted((version for version in versions if RELEASE.fullmatch(version)), key=release_key)
    if not published:
        return []
    go_mod = fetcher(f"{PROXY}/{escape(module_path)}/@v/{published[-1]}.mod")
    ranges = [
        (release_key(low), release_key(high))
        for low, high in retracted(go_mod.decode() if go_mod else "")
        if RELEASE.fullmatch(low) and RELEASE.fullmatch(high)
    ]
    return [version for version in published if not any(low <= release_key(version) <= high for low, high in ranges)]


def split_major(module_path: str) -> tuple[str, int]:
    """Split a module path into its base path and major version."""
    elements = module_path.split("/")
    if len(elements) > 3 and MAJOR_ELEMENT.fullmatch(elements[-1]):
        return "/".join(elements[:-1]), int(elements[-1][1:])
    return module_path, 1


def major_path(base: str, major: int) -> str:
    return base if major <= 1 else f"{base}/v{major}"


def latest_major(base: str, fetcher=fetch, minimum: int = 1) -> tuple[str, str] | None:
    """Return the highest-major (module path, version) published for base.

    Majors are probed upward from minimum; two consecutive majors without
    releases end the search, so one skipped major is still found.
    """
    found = None
    misses = 0
    for major in range(max(1, minimum), MAX_MAJOR + 1):
        path = major_path(base, major)
        versions = releases(path, fetcher)
        if versions:
            found = (path, versions[-1])
            misses = 0
        elif major > 1:
            misses += 1
            if misses == 2:
                break
    return found


def origin_commit(module_path: str, version: str, fetcher=fetch) -> str:
    body = fetcher(f"{PROXY}/{escape(module_path)}/@v/{version}.info")
    if body is None:
        raise ValueError(f"proxy has no info for {module_path}@{version}")
    origin = json.loads(body).get("Origin") or {}
    commit = origin.get("Hash", "")
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError(f"proxy info for {module_path}@{version} has no commit")
    return commit


def stale_majors(catalog: dict, fetcher=fetch) -> list[str]:
    """Return one finding per catalog module whose major is older than the latest tag."""
    def inspect(module: dict) -> str | None:
        listed = module["module_path"]
        base, major = split_major(listed)
        latest = latest_major(base, fetcher, minimum=major + 1)
        if latest is None:
            return None
        return f"{listed} lists v{major}; latest published tag is {latest[0]}@{latest[1]}"

    with concurrent.futures.ThreadPoolExecutor(max_workers=WORKERS) as executor:
        findings = list(executor.map(inspect, catalog.get("modules", [])))
    return sorted(finding for finding in findings if finding)


def non_consumer_repositories(engineering: dict) -> set[str]:
    """Return repositories whose root module the consumer view never lists,
    such as the public tool, by its kind in the engineering catalog."""
    return {
        module["repository"]
        for module in engineering.get("modules", [])
        if module.get("directory") == "." and module.get("kind") not in CONSUMER_KINDS
    }


def missing_repositories(catalog: dict, sources: dict, fetcher=fetch, exempt: frozenset = frozenset()) -> list[str]:
    """Return one finding per source repository with a published root release
    that the catalog does not list under any major. Repositories in exempt,
    whose root module is not a consumer library or adapter, are skipped."""
    listed = {split_major(module["module_path"])[0] for module in catalog.get("modules", [])}

    def inspect(entry: dict) -> str | None:
        repository = entry["repository"]
        if repository in listed or repository in exempt:
            return None
        latest = latest_major(repository, fetcher)
        if latest is None:
            return None
        return f"{repository} is published as {latest[0]}@{latest[1]} but the catalog does not list it"

    with concurrent.futures.ThreadPoolExecutor(max_workers=WORKERS) as executor:
        findings = list(executor.map(inspect, sources.get("repositories", [])))
    return sorted(finding for finding in findings if finding)


def run(command: list[str], cwd: Path) -> str:
    result = subprocess.run(command, cwd=cwd, capture_output=True, text=True, check=False)
    if result.returncode != 0:
        raise RuntimeError(f"{' '.join(command)} failed in {cwd}: {result.stderr.strip()}")
    return result.stdout


def checkout(repository: str, commit: str, directory: Path) -> None:
    directory.mkdir(parents=True)
    run(["git", "init", "--quiet"], directory)
    run(["git", "fetch", "--quiet", "--depth", "1", f"https://{repository}", commit], directory)
    run(["git", "checkout", "--quiet", "--detach", "FETCH_HEAD"], directory)


def repoint(module: dict, old_path: str, new_path: str) -> dict:
    """Return module with every path reference to old_path moved to new_path.

    Versioned references such as pkg.go.dev links are rebuilt for the new
    path instead of keeping the old version.
    """
    pattern = re.compile(re.escape(old_path) + r'(?=["/])')
    moved = json.loads(pattern.sub(new_path, json.dumps(module)))
    documentation = (moved.get("cohesion") or {}).get("documentation") or {}
    if str(documentation.get("pkg_go_dev", "")).startswith(f"https://pkg.go.dev/{old_path}@"):
        documentation["pkg_go_dev"] = f"https://pkg.go.dev/{new_path}"
    return moved


def tag_versions(projection: dict, fetcher=fetch) -> list[str]:
    """Bind each releasable module to its latest published tag and return notes.

    A module is re-pointed to the highest major with a published release,
    which can be newer than the tag's manifest (a nested adapter tagged after
    the root) or older (a manifest already naming an unreleased major). A
    published module still marked planned is listed as active. A releasable
    module with no published release under any major is marked not
    releasable, so the consumer view lists only installable versions.
    """
    notes = []
    for index, module in enumerate(projection["modules"]):
        if not module.get("releasable"):
            continue
        listed = module["module_path"]
        latest = latest_major(split_major(listed)[0], fetcher)
        if latest is None:
            module["releasable"] = False
            notes.append(f"dropped {listed}: no published release under any major")
            continue
        if latest[0] != listed:
            module = projection["modules"][index] = repoint(module, listed, latest[0])
            notes.append(f"re-pointed {listed} to {latest[0]}")
        module["version"] = latest[1].removeprefix("v")
        cohesion = module.get("cohesion") or {}
        if cohesion.get("lifecycle_status") == "planned":
            cohesion["lifecycle_status"] = "active"
            notes.append(f"listed {latest[0]} as active: its manifest still says planned")
    return notes


REFERENCE_FIELDS = ("optional_owned_dependencies", "adapters", "companions")


def align_references(projections: list[dict]) -> None:
    """Point cross-module selection references at each module's listed major."""
    listed = {
        split_major(module["module_path"])[0]: module["module_path"]
        for projection in projections for module in projection["modules"] if module.get("releasable")
    }
    for projection in projections:
        for module in projection["modules"]:
            cohesion = module.get("cohesion") or {}
            for field in REFERENCE_FIELDS:
                if isinstance(cohesion.get(field), list):
                    cohesion[field] = sorted({listed.get(split_major(path)[0], path) for path in cohesion[field]})


def generate(golib: str, output: Path, *, today: str) -> list[str]:
    sources = json.loads(SOURCES.read_text())
    skipped: list[str] = []
    with tempfile.TemporaryDirectory(prefix="golib-current-catalog.") as task:
        work = Path(task)
        (work / "bundle/projections").mkdir(parents=True)
        rows = []
        projections = []
        for index, entry in enumerate(sorted(sources["repositories"], key=lambda item: item["repository"])):
            repository = entry["repository"]
            latest = latest_major(repository)
            if latest is None:
                skipped.append(f"skipped {repository}: no published root release")
                continue
            commit = origin_commit(*latest)
            checkout(repository, commit, work / f"repos/{index:03d}")
            projection = json.loads(run([golib, "cohesion", "catalog", "engineering", "--json"], work / f"repos/{index:03d}"))
            skipped.extend(tag_versions(projection))
            projections.append((repository, f"projections/{index:03d}.json", projection))
            print(f"{repository}: {latest[0]}@{latest[1]} ({commit[:12]})", file=sys.stderr)
        align_references([projection for _, _, projection in projections])
        for repository, name, projection in projections:
            data = (json.dumps(projection, indent=2, ensure_ascii=False) + "\n").encode()
            (work / "bundle" / name).write_bytes(data)
            rows.append({"repository": repository, "projection": name, "sha256": hashlib.sha256(data).hexdigest()})
        first = json.loads((work / "bundle" / rows[0]["projection"]).read_text())
        manifest = {
            "schema_version": 1,
            "design_language": {"version": first["design_language"]["version"], "sha256": first["design_language"]["sha256"]},
            "repositories": rows,
        }
        (work / "bundle/cohesion-inputs.json").write_text(json.dumps(manifest, indent=2) + "\n")
        run([golib, "cohesion", "aggregate", "generate", "--inputs", str(work / "bundle/cohesion-inputs.json"), "--output", str(work / "out")], ROOT)
        output.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(work / "out/catalog-consumer.json", output / "catalog-consumer.json")
        markdown = (work / "out/catalog-consumer.md").read_text()
        title, _, rest = markdown.partition("\n\n")
        note = (
            f"Generated by `tools/catalog/current.py` on {today} from the latest published release tag "
            "of every module across `/vN` major paths. It is a selection aid, not a verified "
            "compatibility set; the frozen [compatibility cohort catalog](../catalog-consumer.md) "
            "lists the versions verified together."
        )
        (output / "catalog-consumer.md").write_text(f"{title}\n\n{note}\n\n{rest}")
    return skipped


def main(arguments: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    generate_command = commands.add_parser("generate", help="regenerate the current catalog (online)")
    generate_command.add_argument("--golib", required=True, help="golib binary that renders projections")
    generate_command.add_argument("--output", default=str(CURRENT))
    check_command = commands.add_parser("check", help="fail when a listed major is older than the latest tag (online)")
    check_command.add_argument("--catalog", default=str(CURRENT / "catalog-consumer.json"))
    for command in (generate_command, check_command):
        command.add_argument("--sources", default=str(SOURCES), help="source lock naming every repository")
        command.add_argument("--engineering", default=str(ENGINEERING), help="catalog naming each root module's kind")
    options = parser.parse_args(arguments)
    sources = json.loads(Path(options.sources).read_text())
    if options.command == "generate":
        notes = generate(options.golib, Path(options.output), today=datetime.date.today().isoformat())
        for line in notes:
            print(line, file=sys.stderr)
        catalog_path = Path(options.output) / "catalog-consumer.json"
    else:
        catalog_path = Path(options.catalog)
    catalog = json.loads(catalog_path.read_text())
    exempt = frozenset(non_consumer_repositories(json.loads(Path(options.engineering).read_text())))
    findings = missing_repositories(catalog, sources, exempt=exempt)
    if options.command == "check":
        findings += stale_majors(catalog)
    for finding in findings:
        print(finding, file=sys.stderr)
    if findings:
        print(f"{len(findings)} catalog finding(s); run tools/catalog/current.py generate", file=sys.stderr)
        return 1
    print("every published module is listed at its latest published major")
    return 0


if __name__ == "__main__":
    sys.exit(main())
