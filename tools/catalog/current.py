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

    Timeouts, connection failures and server errors are retried with backoff;
    the last failure is raised.
    """
    for attempt in range(1, attempts + 1):
        try:
            with urllib.request.urlopen(url, timeout=TIMEOUT_SECONDS) as response:  # noqa: S310 - fixed HTTPS proxy
                return response.read(16 << 20)
        except urllib.error.HTTPError as error:
            if error.code in (404, 410):
                return None
            if error.code < 500 or attempt == attempts:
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


def releases(module_path: str, fetcher=fetch) -> list[str]:
    """Return the published release versions of one module path, oldest first."""
    body = fetcher(f"{PROXY}/{escape(module_path)}/@v/list")
    if body is None:
        return []
    versions = [line.strip() for line in body.decode().splitlines()]
    return sorted((version for version in versions if RELEASE.fullmatch(version)), key=release_key)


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
    """Return module with every reference to old_path moved to new_path."""
    pattern = re.compile(re.escape(old_path) + r'(?=["/@])')
    return json.loads(pattern.sub(new_path, json.dumps(module)))


def tag_versions(projection: dict, fetcher=fetch) -> None:
    """Replace each releasable module's manifest version with its latest tag.

    A module released at a newer major than the tag's manifest lists, such
    as a nested adapter tagged after the root, is re-pointed to that major's
    path. A releasable module with no published release is marked not
    releasable, so the consumer view lists only installable versions.
    """
    for index, module in enumerate(projection["modules"]):
        if not module.get("releasable"):
            continue
        base, major = split_major(module["module_path"])
        newer = latest_major(base, fetcher, minimum=major + 1)
        if newer is not None:
            module = projection["modules"][index] = repoint(module, module["module_path"], newer[0])
        versions = releases(module["module_path"], fetcher)
        if versions:
            module["version"] = versions[-1].removeprefix("v")
        else:
            module["releasable"] = False


def generate(golib: str, output: Path, *, today: str) -> list[str]:
    sources = json.loads(SOURCES.read_text())
    skipped: list[str] = []
    with tempfile.TemporaryDirectory(prefix="golib-current-catalog.") as task:
        work = Path(task)
        (work / "bundle/projections").mkdir(parents=True)
        rows = []
        for index, entry in enumerate(sorted(sources["repositories"], key=lambda item: item["repository"])):
            repository = entry["repository"]
            latest = latest_major(repository)
            if latest is None:
                skipped.append(f"{repository}: no published root release")
                continue
            commit = origin_commit(*latest)
            checkout(repository, commit, work / f"repos/{index:03d}")
            projection = json.loads(run([golib, "cohesion", "catalog", "engineering", "--json"], work / f"repos/{index:03d}"))
            tag_versions(projection)
            name = f"projections/{index:03d}.json"
            data = (json.dumps(projection, indent=2, ensure_ascii=False) + "\n").encode()
            (work / "bundle" / name).write_bytes(data)
            rows.append({"repository": repository, "projection": name, "sha256": hashlib.sha256(data).hexdigest()})
            print(f"{repository}: {latest[0]}@{latest[1]} ({commit[:12]})", file=sys.stderr)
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
    options = parser.parse_args(arguments)
    if options.command == "generate":
        skipped = generate(options.golib, Path(options.output), today=datetime.date.today().isoformat())
        for line in skipped:
            print(f"skipped {line}", file=sys.stderr)
        return 0
    findings = stale_majors(json.loads(Path(options.catalog).read_text()))
    for finding in findings:
        print(finding, file=sys.stderr)
    if findings:
        print(f"{len(findings)} catalog module(s) list an outdated major; run tools/catalog/current.py generate", file=sys.stderr)
        return 1
    print("every listed major matches its latest published tag")
    return 0


if __name__ == "__main__":
    sys.exit(main())
