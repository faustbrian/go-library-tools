import importlib.util
import json
import unittest
import urllib.error
from pathlib import Path
from unittest import mock

spec = importlib.util.spec_from_file_location("current", Path(__file__).with_name("current.py"))
current = importlib.util.module_from_spec(spec)
spec.loader.exec_module(current)

PROXY = current.PROXY
MODULES = {
    "github.com/faustbrian/go-postgres": ["v1.0.0", "v1.1.0"],
    "github.com/faustbrian/go-postgres/v2": ["v2.0.0"],
    "github.com/faustbrian/go-postgres/v3": ["v3.0.0", "v3.2.1", "v3.10.0", "v3.11.0-rc.1"],
    "github.com/faustbrian/go-clock": ["v1.1.0", "v1.2.0"],
    "github.com/faustbrian/go-skip": ["v1.0.0"],
    "github.com/faustbrian/go-skip/v3": ["v3.0.0"],
    "github.com/faustbrian/go-Upper": ["v1.0.0"],
}


def fake_fetch(url):
    path, _, suffix = url.removeprefix(PROXY + "/").partition("/@v/")
    module = path.replace("!u", "U")
    if suffix == "list":
        versions = MODULES.get(module)
        return None if versions is None else ("\n".join(versions) + "\n").encode()
    if suffix == "v3.2.1.info" and module.endswith("/v3"):
        return json.dumps({"Version": "v3.2.1", "Origin": {"VCS": "git", "Hash": "a" * 40}}).encode()
    if suffix.endswith(".info"):
        return json.dumps({"Version": "v1.0.0"}).encode()
    return None


class CurrentCatalogTest(unittest.TestCase):
    def test_escape_encodes_upper_case(self):
        self.assertEqual(current.escape("github.com/faustbrian/go-Upper"), "github.com/faustbrian/go-!upper")

    def test_releases_are_sorted_semantically_without_prereleases(self):
        self.assertEqual(current.releases("github.com/faustbrian/go-postgres/v3", fake_fetch), ["v3.0.0", "v3.2.1", "v3.10.0"])
        self.assertEqual(current.releases("github.com/faustbrian/go-missing", fake_fetch), [])

    def test_split_major(self):
        self.assertEqual(current.split_major("github.com/faustbrian/go-postgres/v3"), ("github.com/faustbrian/go-postgres", 3))
        self.assertEqual(current.split_major("github.com/faustbrian/go-postgres"), ("github.com/faustbrian/go-postgres", 1))
        self.assertEqual(current.split_major("github.com/faustbrian/go-v2"), ("github.com/faustbrian/go-v2", 1))
        self.assertEqual(current.split_major("github.com/faustbrian/go-queue/adapters/rabbitmq/v2"), ("github.com/faustbrian/go-queue/adapters/rabbitmq", 2))

    def test_latest_major_probes_across_majors_and_one_gap(self):
        self.assertEqual(current.latest_major("github.com/faustbrian/go-postgres", fake_fetch), ("github.com/faustbrian/go-postgres/v3", "v3.10.0"))
        self.assertEqual(current.latest_major("github.com/faustbrian/go-skip", fake_fetch), ("github.com/faustbrian/go-skip/v3", "v3.0.0"))
        self.assertEqual(current.latest_major("github.com/faustbrian/go-clock", fake_fetch), ("github.com/faustbrian/go-clock", "v1.2.0"))
        self.assertIsNone(current.latest_major("github.com/faustbrian/go-missing", fake_fetch))
        self.assertIsNone(current.latest_major("github.com/faustbrian/go-postgres", fake_fetch, minimum=4))

    def test_origin_commit(self):
        self.assertEqual(current.origin_commit("github.com/faustbrian/go-postgres/v3", "v3.2.1", fake_fetch), "a" * 40)
        with self.assertRaisesRegex(ValueError, "has no commit"):
            current.origin_commit("github.com/faustbrian/go-clock", "v1.2.0", fake_fetch)
        with self.assertRaisesRegex(ValueError, "has no info"):
            current.origin_commit("github.com/faustbrian/go-clock", "v9.9.9", lambda url: None)

    def test_stale_majors_flags_only_older_majors(self):
        catalog = {"modules": [
            {"module_path": "github.com/faustbrian/go-postgres"},
            {"module_path": "github.com/faustbrian/go-postgres/v2"},
            {"module_path": "github.com/faustbrian/go-postgres/v3"},
            {"module_path": "github.com/faustbrian/go-clock"},
        ]}
        self.assertEqual(current.stale_majors(catalog, fake_fetch), [
            "github.com/faustbrian/go-postgres lists v1; latest published tag is github.com/faustbrian/go-postgres/v3@v3.10.0",
            "github.com/faustbrian/go-postgres/v2 lists v2; latest published tag is github.com/faustbrian/go-postgres/v3@v3.10.0",
        ])

    def test_tag_versions_repoints_modules_released_at_a_newer_major(self):
        module = {
            "module_path": "github.com/faustbrian/go-postgres", "releasable": True, "version": "1.1.0",
            "packages": [{"import_path": "github.com/faustbrian/go-postgres/pool"}],
            "cohesion": {"documentation": {"pkg_go_dev": "https://pkg.go.dev/github.com/faustbrian/go-postgres@v1.1.0"}},
            "owned_dependencies": ["github.com/faustbrian/go-postgresql"],
        }
        projection = {"modules": [module]}
        current.tag_versions(projection, fake_fetch)
        moved = projection["modules"][0]
        self.assertEqual(moved["module_path"], "github.com/faustbrian/go-postgres/v3")
        self.assertEqual(moved["version"], "3.10.0")
        self.assertEqual(moved["packages"][0]["import_path"], "github.com/faustbrian/go-postgres/v3/pool")
        self.assertEqual(moved["cohesion"]["documentation"]["pkg_go_dev"], "https://pkg.go.dev/github.com/faustbrian/go-postgres/v3@v1.1.0")
        self.assertEqual(moved["owned_dependencies"], ["github.com/faustbrian/go-postgresql"])

    def test_tag_versions_uses_tags_and_drops_unpublished(self):
        projection = {"modules": [
            {"module_path": "github.com/faustbrian/go-clock", "releasable": True, "version": "1.1.0"},
            {"module_path": "github.com/faustbrian/go-missing", "releasable": True, "version": "1.0.0"},
            {"module_path": "github.com/faustbrian/go-clock/examples", "releasable": False, "version": "unreleased"},
        ]}
        current.tag_versions(projection, fake_fetch)
        self.assertEqual(projection["modules"][0]["version"], "1.2.0")
        self.assertFalse(projection["modules"][1]["releasable"])
        self.assertEqual(projection["modules"][2]["version"], "unreleased")

    def test_fetch_maps_missing_to_none_and_retries_transient_errors(self):
        missing = urllib.error.HTTPError("u", 410, "gone", {}, None)
        with mock.patch.object(current.urllib.request, "urlopen", side_effect=missing):
            self.assertIsNone(current.fetch("https://proxy.example/x", sleep=lambda _: None))
        response = mock.MagicMock()
        response.__enter__.return_value.read.return_value = b"v1.0.0\n"
        failure = urllib.error.HTTPError("u", 502, "error", {}, None)
        with mock.patch.object(current.urllib.request, "urlopen", side_effect=[TimeoutError(), failure, response]) as opened:
            self.assertEqual(current.fetch("https://proxy.example/x", sleep=lambda _: None), b"v1.0.0\n")
            self.assertEqual(opened.call_count, 3)
        with mock.patch.object(current.urllib.request, "urlopen", side_effect=failure):
            with self.assertRaises(urllib.error.HTTPError):
                current.fetch("https://proxy.example/x", sleep=lambda _: None)
        forbidden = urllib.error.HTTPError("u", 403, "forbidden", {}, None)
        with mock.patch.object(current.urllib.request, "urlopen", side_effect=forbidden) as opened:
            with self.assertRaises(urllib.error.HTTPError):
                current.fetch("https://proxy.example/x", sleep=lambda _: None)
            self.assertEqual(opened.call_count, 1)
        with mock.patch.object(current.urllib.request, "urlopen", side_effect=urllib.error.URLError("down")):
            with self.assertRaises(urllib.error.URLError):
                current.fetch("https://proxy.example/x", sleep=lambda _: None)

    def test_check_command_exit_codes(self):
        directory = Path(self.id().replace(".", "_"))
        with mock.patch.object(current, "stale_majors", return_value=["x lists v1; latest published tag is x/v2@v2.0.0"]):
            with mock.patch.object(Path, "read_text", return_value='{"modules": []}'):
                self.assertEqual(current.main(["check", "--catalog", str(directory)]), 1)
        with mock.patch.object(current, "stale_majors", return_value=[]):
            with mock.patch.object(Path, "read_text", return_value='{"modules": []}'):
                self.assertEqual(current.main(["check", "--catalog", str(directory)]), 0)


if __name__ == "__main__":
    unittest.main()
