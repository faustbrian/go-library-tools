package gates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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
	want := []string{
		ignoreTestCommit + ":docs/example.md:generic-api-key:12",
		"testdata/fixture.json:github-pat:3",
		"nested/dir/file.go:aws-access-token:0",
		"docs/with space.md:generic-api-key:4",
	}
	if !slices.Equal(ignore.entries, want) {
		t.Fatalf("fingerprints = %q", ignore.entries)
	}
	for _, empty := range []string{"", "\n", "# only a comment\n"} {
		ignore, err := parseGitleaksIgnore([]byte(empty))
		if err != nil || len(ignore.entries) != 0 {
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
		"comment-like path":     ignoreTestCommit + ":#" + marker + ".md:generic-api-key:1",
		"bidi override path":    "docs/\u202e" + marker + ".md:generic-api-key:1",
		"zero width path":       "docs/\u200b" + marker + ".md:generic-api-key:1",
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
		if err != nil || len(ignore.entries) != 0 {
			t.Fatalf("absent ignore = %#v, %v", ignore, err)
		}
	})
	t.Run("directory is not an ignore file", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".gitleaksignore"), 0o700); err != nil {
			t.Fatal(err)
		}
		ignore, err := loadRepositoryGitleaksIgnore(root)
		if err != nil || len(ignore.entries) != 0 {
			t.Fatalf("directory ignore = %#v, %v", ignore, err)
		}
	})
	t.Run("valid file", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, ".gitleaksignore"), []byte("docs/a.md:generic-api-key:1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ignore, err := loadRepositoryGitleaksIgnore(root)
		if err != nil || !slices.Equal(ignore.entries, []string{"docs/a.md:generic-api-key:1"}) {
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

// The pinned scanner honours gitleaks' own fingerprint semantics: a
// path-bound entry clears that exact path, rule and line in history and the
// current tree, a commit-bound entry clears only that commit's history
// finding, and printed fingerprints round-trip into a passing ignore file.
// A hostile caller Git environment (log formats, showRoot, inter-hunk
// context, bigFileThreshold, a personal attributes file marking *.txt -diff,
// GIT_DIFF_OPTS, a template whose info/attributes marks everything -diff, the
// XDG default attributes file and inherited command-scope GIT_CONFIG_* entries)
// proves the scanner runs isolated and keeps every finding and attribution.
func TestRepositoryGitleaksIgnorePinnedScanner(t *testing.T) {
	if os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("opt-in pinned scanner integration")
	}
	hostileRoot := t.TempDir()
	hostile := filepath.Join(hostileRoot, "hostile.gitconfig")
	attributes := filepath.Join(hostileRoot, "attributes")
	templateDirectory := filepath.Join(hostileRoot, "template")
	for name, content := range map[string]string{
		hostile: "[log]\n\tshowSignature = true\n\tdecorate = full\n\tdate = relative\n\tabbrevCommit = true\n\tshowRoot = false\n" +
			"[format]\n\tpretty = oneline\n[color]\n\tui = always\n[diff]\n\tnoprefix = true\n\tmnemonicPrefix = true\n\trelative = true\n\tinterHunkContext = 3\n" +
			"[core]\n\tbigFileThreshold = 1k\n\tattributesFile = " + attributes + "\n",
		attributes: "*.txt -diff\n",
		filepath.Join(templateDirectory, "info", "attributes"): "* -diff\n",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", hostile)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_DIFF_OPTS", "--unified=3")
	t.Setenv("GIT_TEMPLATE_DIR", templateDirectory)
	xdg := filepath.Join(hostileRoot, "xdg")
	if err := os.MkdirAll(filepath.Join(xdg, "git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "git", "attributes"), []byte("*.txt -diff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.bigFileThreshold")
	t.Setenv("GIT_CONFIG_VALUE_0", "1k")
	credential := func(seed string) string {
		return "api_key=" + strings.Join([]string{seed, "1b2C3d4E5f6G7h8", "I9j0K1l2M3n4O5p6", "Q7r8S9t0U1v2W3x4"}, "") + "\n"
	}
	root, _ := gitleaksRepository(t, map[string]string{
		"README.md": "fixture\n",
		"a.txt":     credential("A"),
		"b.txt":     credential("B"),
	})
	executor, cleanup, err := NewProcessExecutor(root, io.Discard, io.Discard)
	if err != nil {
		t.Fatal("executor setup failed")
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error("executor cleanup failed")
		}
	})
	runner := Runner{Root: root, Executor: executor}
	ignorePath := filepath.Join(root, ".gitleaksignore")
	writeIgnore := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(ignorePath, []byte("# reviewed\n"+strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scan := func(lines ...string) error {
		t.Helper()
		writeIgnore(lines...)
		return runner.Secrets(t.Context())
	}
	printFingerprints := func() []string {
		t.Helper()
		var printed bytes.Buffer
		printer := runner
		printer.Output = &printed
		if err := printer.SecretFingerprints(t.Context()); err != nil {
			t.Fatalf("print fingerprints: %v", err)
		}
		for _, seed := range []string{"A", "B", "C"} {
			if strings.Contains(printed.String(), strings.TrimSpace(credential(seed))[len("api_key="):]) {
				t.Fatal("printed fingerprints contain secret material")
			}
		}
		if _, err := parseGitleaksIgnore(printed.Bytes()); err != nil {
			t.Fatalf("printed fingerprints do not parse: %v", err)
		}
		return strings.Fields(printed.String())
	}
	printed := printFingerprints()
	history, current := make(map[string]string), make(map[string]string)
	for _, fingerprint := range printed {
		fields := strings.Split(fingerprint, ":")
		if len(fields) == 4 {
			history[fields[1]] = fingerprint
		} else {
			current[fields[0]] = fingerprint
		}
	}
	if len(printed) != 4 || history["a.txt"] == "" || history["b.txt"] == "" || current["a.txt"] == "" || current["b.txt"] == "" {
		t.Fatalf("printed fingerprints = %q, want commit-bound and path-bound entries for both findings under a hostile Git configuration", printed)
	}
	rootCommit := strings.Split(history["a.txt"], ":")[0]
	if strings.Split(history["b.txt"], ":")[0] != rootCommit || !strings.HasSuffix(history["a.txt"], ":1") {
		t.Fatalf("root-commit findings lost their commit or line: %q", printed)
	}
	if err := scan(printed...); err != nil {
		t.Fatalf("printed fingerprints did not clear their findings: %v", err)
	}
	if again := printFingerprints(); len(again) != 0 {
		t.Fatalf("fingerprints remain after their entries: %q", again)
	}
	// A path-bound entry clears the same path, rule and line in history too,
	// so it survives a squash merge that changes the commit.
	if err := scan(current["a.txt"], current["b.txt"]); err != nil {
		t.Fatalf("path-bound entries did not clear history findings: %v", err)
	}
	otherLine := strings.TrimSuffix(current["b.txt"], ":1") + ":2"
	if otherLine == current["b.txt"] {
		t.Fatalf("unexpected finding line in %q", current["b.txt"])
	}
	if err := scan(current["a.txt"], otherLine); !singleFinding(err, "secrets-history") {
		t.Fatalf("an entry for a different line cleared the finding: %v", err)
	}
	otherPath := "c.txt" + strings.TrimPrefix(current["b.txt"], "b.txt")
	if err := scan(current["a.txt"], otherPath); !singleFinding(err, "secrets-history") {
		t.Fatalf("an entry for a different path cleared the finding: %v", err)
	}
	// A commit-bound entry clears only that commit's history finding.
	if err := scan(history["a.txt"], history["b.txt"], current["a.txt"]); !singleFinding(err, "secrets-current-tree") {
		t.Fatalf("commit-bound entry cleared a current-tree finding: %v", err)
	}
	if err := scan(history["a.txt"], current["a.txt"]); !singleFinding(err, "secrets-history") {
		t.Fatalf("second history finding did not fail alone: %v", err)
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
	if err := os.WriteFile(target, []byte(strings.Join(printed, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ignorePath); err != nil {
		t.Fatal(err)
	}
	if err := runner.Secrets(t.Context()); !errors.Is(err, errRepositoryGitleaksIgnore) {
		t.Fatalf("symlinked ignore error = %v", err)
	}
	if err := os.Remove(ignorePath); err != nil {
		t.Fatal(err)
	}

	// Changed-range scans apply the same entries.
	git := func(args ...string) string {
		t.Helper()
		command := exec.CommandContext(t.Context(), "git", args...)
		command.Dir = root
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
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
		return runner.SecretsChanges(t.Context(), base)
	}
	if err := changed(); !singleFinding(err, "secrets-history") {
		t.Fatalf("changed credential was not found: %v", err)
	}
	writeIgnore(current["a.txt"], current["b.txt"])
	var added string
	for _, fingerprint := range printFingerprints() {
		if strings.HasPrefix(fingerprint, "c.txt:") {
			added = fingerprint
		}
	}
	if added == "" {
		t.Fatal("no path-bound fingerprint printed for the changed finding")
	}
	writeIgnore(current["a.txt"], current["b.txt"], added)
	if err := changed(); err != nil {
		t.Fatalf("changed-range scan ignored a reviewed path-bound entry: %v", err)
	}

	// Two credentials added in one commit with one unchanged line between them
	// keep their own line numbers and commit under diff.interHunkContext.
	commitFile := func(name, content string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "--", name)
		git("-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "fixture")
		return git("rev-parse", "HEAD")
	}
	commitFile("d.txt", "first\nplain\nthird\n")
	twoLines := commitFile("d.txt", credential("D")+"plain\n"+credential("E"))
	got := printFingerprints()
	want := []string{
		twoLines + ":d.txt:generic-api-key:1", twoLines + ":d.txt:generic-api-key:3",
		"d.txt:generic-api-key:1", "d.txt:generic-api-key:3",
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("separated credentials printed %q, want %q", got, want)
	}
	// A secret in a file above core.bigFileThreshold, added and then removed,
	// is still reported from history.
	writeIgnore(current["a.txt"], current["b.txt"], added, want[0], want[1], want[2], want[3])
	bigCommit := commitFile("big.txt", credential("G")+strings.Repeat("padding line\n", 200))
	if err := os.Remove(filepath.Join(root, "big.txt")); err != nil {
		t.Fatal(err)
	}
	git("add", "--all", "--", "big.txt")
	git("-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "-qm", "fixture")
	big := bigCommit + ":big.txt:generic-api-key:1"
	if got := printFingerprints(); !slices.Equal(got, []string{big}) {
		t.Fatalf("large-file history finding printed %q, want %q", got, big)
	}
	// A commit-bound entry does not suppress the same location in another commit.
	// Name the entries rather than index the sorted list: the commit SHA can
	// sort on either side of "d.txt", so indexes would pick different kinds.
	writeIgnore(current["a.txt"], current["b.txt"], added,
		twoLines+":d.txt:generic-api-key:1", twoLines+":d.txt:generic-api-key:3", "d.txt:generic-api-key:3", big)
	commitFile("d.txt", credential("F")+"plain\n"+credential("E"))
	if err := runner.Secrets(t.Context()); !singleFinding(err, "secrets-history") {
		t.Fatalf("a commit-bound entry suppressed the same location in another commit: %v", err)
	}
}

// singleFinding reports whether a scan failed in stage with exactly one
// redacted finding location.
func singleFinding(err error, stage string) bool {
	return err != nil && strings.Contains(err.Error(), stage+":") && strings.Contains(err.Error(), "secret-findings") &&
		strings.Count(err.Error(), "secret-location ") == 1
}

// SecretFingerprints prints only validated fingerprints, decodes quoted scanner
// output so a newline in a path cannot forge entries, skips and counts
// fingerprints that cannot be entries, and refuses unexpected output.
func TestSecretFingerprintsPrintsOnlyValidatedIdentities(t *testing.T) {
	for _, scenario := range []string{"findings", "clean", "skipped", "unexpected output", "scanner failure", "exit 1 with marker text"} {
		t.Run(scenario, func(t *testing.T) {
			root, _, write, commit := changedSecretFixture(t)
			write("README.md", "fixture\n")
			head := commit()
			const leaked = "api_key=must-not-appear"
			runner := Runner{Root: root, Executor: workspaceExecutor{directory: t.TempDir(), emptySourceInventory: true, run: func(ctx context.Context, command Command) error {
				if command.Name == "git" {
					return runFixtureGit(ctx, command)
				}
				if isGitleaksBuild(command) {
					return nil
				}
				if filepath.Base(command.Name) != gitleaksCompilerTool.name {
					return errors.New("unexpected command")
				}
				history := command.Args[0] == "git"
				emit := func(fingerprints ...string) {
					for _, fingerprint := range fingerprints {
						_, _ = io.WriteString(command.Stdout, strconv.Quote(fingerprint)+"\n")
					}
				}
				switch scenario {
				case "clean":
					return nil
				case "scanner failure":
					_, _ = io.WriteString(command.Stderr, leaked+"\nexit status 1\n")
					return errors.New("exit status 1")
				case "unexpected output":
					_, _ = io.WriteString(command.Stdout, leaked+"\n")
				case "exit 1 with marker text":
					emit("docs/a.md:generic-api-key:3")
					_, _ = io.WriteString(command.Stderr, "exit status 42\n")
					return exitStatusError{code: 1, cause: errors.New("exit status 1")}
				case "skipped":
					if history {
						emit(head+":docs/a.md:generic-api-key:3",
							strings.Repeat("a", 64)+":docs/a.md:generic-api-key:3",
							"docs/forged.md:generic-api-key:9\n"+head+":docs/b.md:generic-api-key:1")
						emit("docs/history-shape.md:generic-api-key:4")
					} else {
						emit("docs/a:b.md:generic-api-key:3", "docs/a.md:generic-api-key:3",
							"#notes.md:generic-api-key:1", head+":docs/forged.md:generic-api-key:2",
							"docs/\u202ehidden.md:generic-api-key:5")
					}
				default:
					if history {
						emit(head+":docs/a.md:generic-api-key:3", head+":docs/a.md:generic-api-key:3")
					} else {
						emit("docs/a.md:generic-api-key:3")
					}
				}
				return exitStatusError{code: 42, cause: errors.New("exit status 42")}
			}}}
			var output bytes.Buffer
			runner.Output = &output
			err := runner.SecretFingerprints(t.Context())
			if strings.Contains(output.String(), leaked) || strings.Contains(output.String(), "forged") || strings.Contains(output.String(), "notes") || strings.Contains(output.String(), "history-shape") || (err != nil && strings.Contains(err.Error(), leaked)) {
				t.Fatalf("scanner text leaked or was forged: output=%q error=%v", output.String(), err)
			}
			switch scenario {
			case "findings", "skipped":
				want := head + ":docs/a.md:generic-api-key:3\ndocs/a.md:generic-api-key:3\n"
				if scenario == "skipped" {
					want += "# 7 finding(s) have fingerprints that cannot be .gitleaksignore entries and were not printed\n"
				}
				if err != nil || output.String() != want {
					t.Fatalf("printed = %q, error = %v", output.String(), err)
				}
				if _, err := parseGitleaksIgnore(output.Bytes()); err != nil {
					t.Fatalf("printed fingerprints do not parse: %v", err)
				}
			case "clean":
				if err != nil || output.Len() != 0 {
					t.Fatalf("clean printed = %q, error = %v", output.String(), err)
				}
			default:
				if err == nil || output.Len() != 0 {
					t.Fatalf("%s printed = %q, error = %v", scenario, output.String(), err)
				}
			}
		})
	}
}

// The scanner is built once with the caller's environment and then runs, in
// both modes and from the gate and the printer, isolated from caller Git
// configuration, attributes and templates; the snapshot uses the same empty
// template, and the history scan keeps its pinned log options.
func TestGitleaksScannerIsolatedFromCallerGitConfiguration(t *testing.T) {
	for _, mode := range []string{"full", "changed", "printer"} {
		t.Run(mode, func(t *testing.T) {
			root, _, write, commit := changedSecretFixture(t)
			write("README.md", "base\n")
			base := commit()
			write("README.md", "head\n")
			commit()
			var builds, scans, snapshot []Command
			var template string
			runner := Runner{Root: root, Executor: workspaceExecutor{directory: t.TempDir(), emptySourceInventory: true, run: func(ctx context.Context, command Command) error {
				if command.Name == "git" {
					if len(command.Args) > 2 && command.Args[0] == "init" {
						template, _ = strings.CutPrefix(command.Args[2], "--template=")
					}
					if slices.Contains(command.Args, "bundle") || slices.Contains(command.Args, "init") || slices.Contains(command.Args, "fetch") ||
						(len(command.Args) > 2 && command.Args[0] == "-C" && filepath.Base(command.Args[1]) == "history" && command.Args[2] == "cat-file") {
						snapshot = append(snapshot, command)
					}
					return runFixtureGit(ctx, command)
				}
				if isGitleaksBuild(command) {
					builds = append(builds, command)
					return nil
				}
				if filepath.Base(command.Name) != gitleaksCompilerTool.name {
					return errors.New("unexpected command")
				}
				for _, name := range []string{"GIT_TEMPLATE_DIR", "HOME"} {
					if entries, err := os.ReadDir(command.Env[name]); err != nil || len(entries) != 0 {
						t.Errorf("scanner %s directory is missing or not empty: %v", name, err)
					}
				}
				scans = append(scans, command)
				return nil
			}}}
			var err error
			switch mode {
			case "changed":
				err = runner.SecretsChanges(t.Context(), base)
			case "printer":
				err = runner.SecretFingerprints(t.Context())
			default:
				err = runner.Secrets(t.Context())
			}
			if err != nil || len(builds) != 1 || len(scans) != 2 || scans[0].Args[0] != "git" || scans[1].Args[0] != "dir" {
				t.Fatalf("builds = %d, scans = %d, error = %v", len(builds), len(scans), err)
			}
			for name := range builds[0].Env {
				if strings.HasPrefix(name, "GIT_") {
					t.Fatalf("scanner build overrides the caller's Git environment: %q", name)
				}
			}
			if template == "" {
				t.Fatal("history snapshot was not created from an explicit template")
			}
			home := filepath.Join(filepath.Dir(template), "home")
			want := map[string]string{
				"GOWORK": "off", "HOME": home, "XDG_CONFIG_HOME": home,
				"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_COUNT": "0",
				"GIT_CONFIG_PARAMETERS": "", "GIT_ATTR_NOSYSTEM": "1", "GIT_DIFF_OPTS": "", "GIT_TEMPLATE_DIR": template,
			}
			for _, scan := range scans {
				if !maps.Equal(scan.Env, want) || !scan.isolatedGit {
					t.Fatalf("%s scan environment = %v (isolated %t), want %v", scan.Args[0], scan.Env, scan.isolatedGit, want)
				}
			}
			if builds[0].isolatedGit {
				t.Fatal("scanner build dropped the caller's Git environment")
			}
			snapshotWant := map[string]string{
				"HOME": home, "XDG_CONFIG_HOME": home, "GIT_CONFIG_GLOBAL": os.DevNull,
				"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_COUNT": "0", "GIT_CONFIG_PARAMETERS": "",
			}
			// Changed-range runs also check that both range commits exist.
			wantSnapshot := 3
			if mode == "changed" {
				wantSnapshot = 5
			}
			if len(snapshot) != wantSnapshot {
				t.Fatalf("snapshot bundle, init, fetch and cat-file commands = %d, want %d", len(snapshot), wantSnapshot)
			}
			for _, command := range snapshot {
				if slices.Contains(command.Args, "bundle") {
					// Reading the caller's repository keeps the caller's Git setup.
					if !maps.Equal(command.Env, map[string]string{"LC_ALL": "C"}) || command.isolatedGit {
						t.Fatalf("bundle environment = %v (isolated %t), want the caller's", command.Env, command.isolatedGit)
					}
					continue
				}
				if !maps.Equal(command.Env, snapshotWant) || !command.isolatedGit {
					t.Fatalf("snapshot %q environment = %v (isolated %t), want %v", command.Args, command.Env, command.isolatedGit, snapshotWant)
				}
			}
			var options []string
			for _, argument := range scans[0].Args {
				if value, ok := strings.CutPrefix(argument, "--log-opts="); ok {
					options = strings.Fields(value)
				}
			}
			for _, option := range strings.Fields(gitleaksLogFormatOptions) {
				if !slices.Contains(options, option) {
					t.Fatalf("log options %q lack %q", options, option)
				}
			}
		})
	}
}

func runFixtureGit(ctx context.Context, command Command) error {
	process := exec.CommandContext(ctx, command.Name, command.Args...)
	process.Dir, process.Stdout, process.Stderr = command.Dir, command.Stdout, command.Stderr
	process.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	return process.Run()
}

// commandLine names a command by its executable's base name and arguments, so
// tests recognise the built gitleaks scanner as well as go and git commands.
func commandLine(command Command) string {
	return filepath.Base(command.Name) + " " + strings.Join(command.Args, " ")
}

// isGitleaksBuild reports the one-off build of the pinned scanner binary.
func isGitleaksBuild(command Command) bool {
	return command.Name == "go" && len(command.Args) > 0 && command.Args[0] == "build" && slices.Contains(command.Args, gitleaksCompilerTool.command)
}

// An isolated scanner command drops every inherited GIT_* variable, such as
// GIT_ATTR_SOURCE, GIT_DIR or command-scope GIT_CONFIG_* entries, before its
// own environment applies; other commands keep them.
func TestProcessEnvironmentIsolatesInheritedGitVariables(t *testing.T) {
	t.Setenv("GIT_ATTR_SOURCE", "HEAD")
	t.Setenv("GIT_DIR", "/caller/repository")
	t.Setenv("GIT_CONFIG_KEY_0", "diff.interHunkContext")
	executor, cleanup, err := NewProcessExecutor(t.TempDir(), io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	process, ok := executor.(*processExecutor)
	if !ok {
		t.Fatal("unexpected executor type")
	}
	isolated := process.commandEnvironment(Command{isolatedGit: true, Env: map[string]string{"GIT_CONFIG_COUNT": "0"}})
	for _, entry := range isolated {
		if strings.HasPrefix(entry, "GIT_") && entry != "GIT_CONFIG_COUNT=0" {
			t.Fatalf("isolated command inherited %q", entry)
		}
	}
	if !slices.Contains(isolated, "GIT_CONFIG_COUNT=0") {
		t.Fatal("isolated command lost its own Git environment")
	}
	if ordinary := process.commandEnvironment(Command{}); !slices.Contains(ordinary, "GIT_DIR=/caller/repository") {
		t.Fatal("ordinary command lost the caller's Git environment")
	}
}

// A history inventory or bundle refused for repository ownership reports a
// stable class without echoing Git's message or the repository path, and both
// run with LC_ALL=C so the match holds under translated locales; other
// failures stay generic.
func TestHistoryBundleOwnershipRefusalIsClassified(t *testing.T) {
	const dubious = "fatal: detected dubious ownership in repository at '/private/owner-marker'\n"
	for _, scenario := range []struct{ step, stderr, want string }{
		{"for-each-ref", dubious, "gitleaks history inventory failed: repository ownership not trusted by git"},
		{"for-each-ref", "fatal: private-failure-marker\n", "gitleaks history inventory failed or exceeded output limit"},
		{"bundle", dubious, "history bundle creation failed: repository ownership not trusted by git"},
		{"bundle", "fatal: private-failure-marker\n", "bounded history bundle creation failed"},
	} {
		root, _, write, commit := changedSecretFixture(t)
		write("README.md", "fixture\n")
		commit()
		runner := Runner{Root: root, Executor: workspaceExecutor{directory: t.TempDir(), emptySourceInventory: true, run: func(ctx context.Context, command Command) error {
			if command.Name == "git" && (slices.Contains(command.Args, "for-each-ref") || slices.Contains(command.Args, "bundle")) && command.Env["LC_ALL"] != "C" {
				t.Errorf("classified Git command %q runs without LC_ALL=C", command.Args)
			}
			if command.Name == "git" && slices.Contains(command.Args, scenario.step) {
				_, _ = io.WriteString(command.Stderr, scenario.stderr)
				return errors.New("exit status 128")
			}
			if command.Name == "git" {
				return runFixtureGit(ctx, command)
			}
			return errors.New("unexpected command")
		}}}
		err := runner.Secrets(t.Context())
		if err == nil || !strings.Contains(err.Error(), scenario.want) || strings.Contains(err.Error(), "marker") {
			t.Fatalf("%s failure = %v, want %q", scenario.step, err, scenario.want)
		}
	}
}
