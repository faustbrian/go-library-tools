package gates

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const ignoreTestCommit = "0123456789abcdef0123456789abcdef01234567"

func TestParseGitleaksIgnoreAcceptsOnlyExactFingerprints(t *testing.T) {
	content := strings.Join([]string{
		"# reviewed false positives",
		"",
		ignoreTestCommit + ":docs/example.md:generic-api-key:12",
		"testdata/fixture.json:github-pat:3",
		"nested/dir/file.go:aws-access-token:0",
		"docs/with space.md:generic-api-key:4",
	}, "\n") + "\n"
	ignore, err := parseGitleaksIgnore([]byte(content))
	if err != nil {
		t.Fatalf("parse error = %v", err)
	}
	if !slices.Equal(ignore.history, []string{ignoreTestCommit + ":docs/example.md:generic-api-key:12"}) {
		t.Fatalf("history fingerprints = %q", ignore.history)
	}
	if !slices.Equal(ignore.current, []string{"testdata/fixture.json:github-pat:3", "nested/dir/file.go:aws-access-token:0", "docs/with space.md:generic-api-key:4"}) {
		t.Fatalf("current fingerprints = %q", ignore.current)
	}
	for _, empty := range []string{"", "\n", "# only a comment\n"} {
		ignore, err := parseGitleaksIgnore([]byte(empty))
		if err != nil || len(ignore.history) != 0 || len(ignore.current) != 0 {
			t.Fatalf("empty ignore %q = %#v, %v", empty, ignore, err)
		}
	}
}

func TestParseGitleaksIgnoreRejectsEverythingElseWithoutEchoingContent(t *testing.T) {
	const marker = "secretmarker"
	for name, line := range map[string]string{
		"path only":             "docs/" + marker + ".md",
		"rule only":             "generic-api-key",
		"path and rule":         "docs/" + marker + ".md:generic-api-key",
		"wildcard path":         "docs/*.md:generic-api-key:1",
		"glob class":            "docs/[ab]" + marker + ".md:generic-api-key:1",
		"question glob":         "docs/" + marker + "?.md:generic-api-key:1",
		"wildcard rule":         "docs/" + marker + ".md:*:1",
		"wildcard line":         "docs/" + marker + ".md:generic-api-key:*",
		"empty path":            ":generic-api-key:1",
		"empty rule":            "docs/" + marker + ".md::1",
		"empty line":            "docs/" + marker + ".md:generic-api-key:",
		"negative line":         "docs/" + marker + ".md:generic-api-key:-1",
		"leading zero line":     "docs/" + marker + ".md:generic-api-key:01",
		"parent path":           "../" + marker + ".md:generic-api-key:1",
		"inner parent path":     "docs/../" + marker + ".md:generic-api-key:1",
		"absolute path":         "/etc/" + marker + ":generic-api-key:1",
		"dot path":              ".:generic-api-key:1",
		"backslash path":        "docs\\" + marker + ".md:generic-api-key:1",
		"short commit":          "0123456:docs/" + marker + ".md:generic-api-key:1",
		"uppercase commit":      strings.ToUpper(ignoreTestCommit) + ":docs/" + marker + ".md:generic-api-key:1",
		"sha256 commit":         strings.Repeat("a", 64) + ":docs/" + marker + ".md:generic-api-key:1",
		"extra field":           ignoreTestCommit + ":docs/" + marker + ".md:generic-api-key:1:2",
		"uppercase rule":        "docs/" + marker + ".md:Generic-API-Key:1",
		"leading whitespace":    " docs/" + marker + ".md:generic-api-key:1",
		"trailing whitespace":   "docs/" + marker + ".md:generic-api-key:1 ",
		"carriage return":       "docs/" + marker + ".md:generic-api-key:1\r",
		"control character":     "docs/\t" + marker + ".md:generic-api-key:1",
		"invalid utf8":          "docs/\xff" + marker + ".md:generic-api-key:1",
		"oversized line number": "docs/" + marker + ".md:generic-api-key:12345678901",
	} {
		t.Run(name, func(t *testing.T) {
			content := "# header\n" + line + "\n"
			_, err := parseGitleaksIgnore([]byte(content))
			if !errors.Is(err, errRepositoryGitleaksIgnore) || !strings.Contains(err.Error(), "line 2") {
				t.Fatalf("parse error = %v", err)
			}
			if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "generic-api-key") {
				t.Fatalf("diagnostic echoed ignore content: %v", err)
			}
		})
	}
	duplicate := "docs/a.md:generic-api-key:1\ndocs/a.md:generic-api-key:1\n"
	if _, err := parseGitleaksIgnore([]byte(duplicate)); !errors.Is(err, errRepositoryGitleaksIgnore) || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("duplicate fingerprint error = %v", err)
	}
	if _, err := parseGitleaksIgnore(make([]byte, maximumGitleaksIgnoreBytes+1)); !errors.Is(err, errRepositoryGitleaksIgnore) {
		t.Fatalf("oversized ignore error = %v", err)
	}
	var many strings.Builder
	for index := 0; index <= maximumGitleaksIgnoreEntries; index++ {
		fmt.Fprintf(&many, "docs/a.md:generic-api-key:%d\n", index+1)
	}
	if _, err := parseGitleaksIgnore([]byte(many.String())); !errors.Is(err, errRepositoryGitleaksIgnore) || !strings.Contains(err.Error(), "entries") {
		t.Fatalf("entry limit error = %v", err)
	}
}

func TestLoadRepositoryGitleaksIgnoreRequiresRegularFile(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		ignore, err := loadRepositoryGitleaksIgnore(t.TempDir())
		if err != nil || len(ignore.history)+len(ignore.current) != 0 {
			t.Fatalf("absent ignore = %#v, %v", ignore, err)
		}
	})
	t.Run("directory is not an ignore file", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".gitleaksignore"), 0o700); err != nil {
			t.Fatal(err)
		}
		ignore, err := loadRepositoryGitleaksIgnore(root)
		if err != nil || len(ignore.history)+len(ignore.current) != 0 {
			t.Fatalf("directory ignore = %#v, %v", ignore, err)
		}
	})
	t.Run("valid file", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".gitleaksignore"), []byte("docs/a.md:generic-api-key:1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ignore, err := loadRepositoryGitleaksIgnore(root)
		if err != nil || !slices.Equal(ignore.current, []string{"docs/a.md:generic-api-key:1"}) {
			t.Fatalf("valid ignore = %#v, %v", ignore, err)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "reviewed")
		if err := os.WriteFile(target, []byte("docs/a.md:generic-api-key:1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, ".gitleaksignore")); err != nil {
			t.Fatal(err)
		}
		if _, err := loadRepositoryGitleaksIgnore(root); !errors.Is(err, errRepositoryGitleaksIgnore) || strings.Contains(err.Error(), "reviewed") {
			t.Fatalf("symlink ignore error = %v", err)
		}
	})
	t.Run("oversized file", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".gitleaksignore"), make([]byte, maximumGitleaksIgnoreBytes+1), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadRepositoryGitleaksIgnore(root); !errors.Is(err, errRepositoryGitleaksIgnore) {
			t.Fatalf("oversized ignore error = %v", err)
		}
	})
	t.Run("uninspectable root", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(root, []byte("inert"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadRepositoryGitleaksIgnore(root); err == nil || err.Error() != "inspect repository-owned .gitleaksignore" {
			t.Fatalf("inspection error = %v", err)
		}
	})
}

// The pinned scanner honours exactly the reviewed fingerprints: commit-bound
// entries in the history scan, path-bound entries in the current-tree scan, a
// second finding still fails, and the same rules apply to changed-range scans.
func TestRepositoryGitleaksIgnorePinnedScanner(t *testing.T) {
	if os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("opt-in pinned scanner integration")
	}
	// A personal log or date format changes the patch headers gitleaks parses
	// and drops commit attribution, so the fixture uses a neutral Git config.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	credential := func(seed string) string {
		return "api_key=" + strings.Join([]string{seed, "1b2C3d4E5f6G7h8", "I9j0K1l2M3n4O5p6", "Q7r8S9t0U1v2W3x4"}, "") + "\n"
	}
	root, configPath := gitleaksRepository(t, map[string]string{
		"README.md": "fixture\n",
		"a.txt":     credential("A"),
		"b.txt":     credential("B"),
	})
	fingerprints := func(mode string) map[string]string {
		t.Helper()
		findings, output, err := runGitleaksIntegration(t, root, configPath, mode)
		byFile := make(map[string]string)
		for _, finding := range findings {
			byFile[filepath.ToSlash(finding.File)] = finding.Fingerprint
		}
		if err == nil || byFile["a.txt"] == "" || byFile["b.txt"] == "" {
			t.Fatalf("%s baseline findings = %#v, error = %v, output = %q", mode, findings, err, output)
		}
		return byFile
	}
	history, current := fingerprints("git"), fingerprints("dir")
	if strings.Count(history["a.txt"], ":") != 3 || strings.Count(current["a.txt"], ":") != 2 {
		t.Fatalf("unexpected fingerprint shapes: %q / %q", history["a.txt"], current["a.txt"])
	}
	executor, cleanup, err := NewProcessExecutor(root, io.Discard, io.Discard)
	if err != nil {
		t.Fatal("executor setup failed")
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error("executor cleanup failed")
		}
	})
	ignorePath := filepath.Join(root, ".gitleaksignore")
	scan := func(lines ...string) error {
		t.Helper()
		if err := os.WriteFile(ignorePath, []byte("# reviewed\n"+strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return Runner{Root: root, Executor: executor}.Secrets(t.Context())
	}
	if err := scan(history["a.txt"], history["b.txt"], current["a.txt"], current["b.txt"]); err != nil {
		t.Fatalf("exact fingerprints for every finding did not suppress them: %v", err)
	}
	err = scan(history["a.txt"], history["b.txt"], current["a.txt"])
	if !singleFinding(err, "secrets-current-tree") {
		t.Fatalf("second current-tree finding did not fail alone: %v", err)
	}
	err = scan(history["a.txt"], current["a.txt"], current["b.txt"])
	if !singleFinding(err, "secrets-history") {
		t.Fatalf("second history finding did not fail alone: %v", err)
	}
	// Path-bound entries never reach the history scan, so they cannot suppress
	// the same path, rule and line in every commit.
	err = scan(current["a.txt"], current["b.txt"])
	if err == nil || !strings.Contains(err.Error(), "secrets-history") {
		t.Fatalf("path-bound fingerprints suppressed history findings: %v", err)
	}
	for _, malformed := range [][]string{{"a.txt:*:1"}, {"a.txt"}, {history["a.txt"], "*"}} {
		if err := scan(malformed...); !errors.Is(err, errRepositoryGitleaksIgnore) {
			t.Fatalf("malformed ignore %q error = %v", malformed, err)
		}
	}
	if err := os.Remove(ignorePath); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "reviewed")
	if err := os.WriteFile(target, []byte(strings.Join([]string{history["a.txt"], history["b.txt"], current["a.txt"], current["b.txt"]}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ignorePath); err != nil {
		t.Fatal(err)
	}
	if err := (Runner{Root: root, Executor: executor}).Secrets(t.Context()); !errors.Is(err, errRepositoryGitleaksIgnore) {
		t.Fatalf("symlinked ignore error = %v", err)
	}
	if err := os.Remove(ignorePath); err != nil {
		t.Fatal(err)
	}

	// Changed-range scans apply the same reviewed fingerprints.
	git := func(args ...string) string {
		t.Helper()
		command := exec.CommandContext(t.Context(), "git", args...)
		command.Dir = root
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		output, err := command.Output()
		if err != nil {
			t.Fatalf("git %v failed", args)
		}
		return strings.TrimSpace(string(output))
	}
	base := git("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(root, "c.txt"), []byte(credential("C")), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "--", "c.txt")
	git("-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "fixture")
	changed := func() error {
		return Runner{Root: root, Executor: executor}.SecretsChanges(t.Context(), base)
	}
	if err := changed(); !singleFinding(err, "secrets-history") {
		t.Fatalf("changed credential was not found: %v", err)
	}
	added := fingerprints("git")["c.txt"]
	addedCurrent := fingerprints("dir")["c.txt"]
	if err := os.WriteFile(ignorePath, []byte(added+"\n"+addedCurrent+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := changed(); err != nil {
		t.Fatalf("changed-range scan ignored reviewed fingerprints: %v", err)
	}
	if err := os.WriteFile(ignorePath, []byte(added+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := changed(); !singleFinding(err, "secrets-current-tree") {
		t.Fatalf("changed current-tree finding escaped without its fingerprint: %v", err)
	}
}

// singleFinding reports whether a scan failed in stage with exactly one
// redacted finding location.
func singleFinding(err error, stage string) bool {
	return err != nil && strings.Contains(err.Error(), stage+":") && strings.Contains(err.Error(), "secret-findings") &&
		strings.Count(err.Error(), "secret-location ") == 1
}
