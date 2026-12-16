package gates

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
)

// The floor replaces golangci-lint and NilAway with glippy. Each former floor
// linter keeps a named glippy replacement, and the floor reads only the
// module's committed baseline, so no module can weaken the rule set.
func TestLintFloorPolicyKeepsEveryFormerFloorCheck(t *testing.T) {
	for _, setting := range []string{
		"version = 1\n",
		`presets = ["correctness", "suspicious"]`,
		// bodyclose, errcheck and the govet analyzers outside go vet's default
		// set come with the suspicious and correctness presets; these name
		// rules no preset enables.
		`missing-enum-switch-case = "error"`, `missing-enum-map-key = "error"`, // exhaustive
		`missing-sum-type-case = "error"`,                                                                           // gochecksumtype
		`unwrapped-error-format = "error"`, `error-type-assertion = "error"`, `sentinel-error-comparison = "error"`, // errorlint
		`call-without-context = "error"`, `database-call-without-context-variant = "error"`, // noctx
		`callee-drops-context = "error"`,     // contextcheck
		`ineffective-assignment = "error"`,   // ineffassign
		`nil-flow = "error"`,                 // nilaway
		`unused-identifier = "error"`,        // unused
		"discarded-errors-in-tests = true\n", // NilAway also reported test files
		"map-reads = true\n",
		"report-non-sentinel-comparisons = true\n",
		"require-reason = true\n", // nolintlint
		"[lint.baseline]\npath = \".glippy-baseline.json\"\nreport-stale = true\n",
	} {
		if !strings.Contains(lintFloorPolicy, setting) {
			t.Errorf("floor policy lacks %q", setting)
		}
	}
	for _, weakening := range []string{"default-signifies-exhaustive = true", "fail-on = \"error\"", "expiry-cutoff", "[cache]"} {
		if strings.Contains(lintFloorPolicy, weakening) {
			t.Errorf("floor policy contains %q", weakening)
		}
	}
	if !strings.Contains(lintFloorPolicy, `path = "`+lintBaselineFile+`"`) {
		t.Errorf("floor policy does not read %s", lintBaselineFile)
	}
}

// The context and lifecycle rules stay at "warn" so they report without a
// fail-on change that would weaken every other warn-level floor rule.
func TestLintFloorPolicyCarriesTheContextAndLifecycleRules(t *testing.T) {
	for _, rule := range []string{
		"context/no-background", "context/no-stored-context", "lifecycle/no-process-control",
		"http/no-default-client", "http/client-timeout",
	} {
		if setting := `"` + rule + `" = "warn"`; !strings.Contains(lintFloorPolicy, setting) {
			t.Errorf("floor policy lacks %q", setting)
		}
	}
}

func TestLintFloorBuildsPinnedGlippyAndRunsItWithTheEmbeddedPolicy(t *testing.T) {
	root, task := t.TempDir(), t.TempDir()
	writeBaseline(t, root)
	var manifest []byte
	var configuration string
	executor := workspaceExecutor{directory: task, run: func(ctx context.Context, command Command) error {
		if len(command.Args) > 0 && command.Args[0] == "build" {
			if !strings.HasPrefix(command.Dir, task+string(filepath.Separator)) || command.Env["GOWORK"] != "off" || command.Env["GOFLAGS"] != "" {
				t.Fatal("floor tool build escaped its owned workspace")
			}
			if !slices.Equal(command.Args[:2], []string{"build", "-mod=mod"}) || command.Args[len(command.Args)-1] != "github.com/faustbrian/glippy/cmd/glippy" {
				t.Fatalf("floor build arguments = %q", command.Args)
			}
			var err error
			manifest, err = os.ReadFile(filepath.Join(command.Dir, "go.mod"))
			return err
		}
		if filepath.Base(command.Name) != lintFloorCompilerTool.name {
			return nil
		}
		if command.Dir != root || command.Env["GOWORK"] != "off" || ctx != t.Context() {
			t.Fatal("floor analysis lost module scope, workspace isolation or context")
		}
		path, found := strings.CutPrefix(command.Args[1], "--config=")
		if command.Args[0] != "lint" || !found || command.Args[len(command.Args)-1] != "./..." {
			t.Fatalf("floor analysis arguments = %q", command.Args)
		}
		content, err := os.ReadFile(path)
		configuration = string(content)
		return err
	}}
	module := inventory.Module{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}}
	if err := (Runner{Root: root, Executor: executor}).lintFloors(t.Context(), &bytes.Buffer{}, []inventory.Module{module}); err != nil {
		t.Fatalf("lintFloors() error = %v", err)
	}
	if !bytes.Contains(manifest, []byte("github.com/faustbrian/glippy "+glippyVersion)) {
		t.Errorf("floor build manifest lacks pinned glippy %s:\n%s", glippyVersion, manifest)
	}
	if configuration != lintFloorPolicy {
		t.Error("floor analysis did not read the embedded policy")
	}
	if entries, err := os.ReadDir(task); err != nil || len(entries) != 0 {
		t.Fatalf("floor tool or configuration remained after analysis: %v", entries)
	}
}

func TestLintFloorRequiresARegularBaselineBeforeAnalysis(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, root string){
		"missing": func(*testing.T, string) {},
		"directory": func(t *testing.T, root string) {
			if err := os.Mkdir(filepath.Join(root, lintBaselineFile), 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"symlink": func(t *testing.T, root string) {
			if err := os.Symlink(filepath.Join(root, "elsewhere.json"), filepath.Join(root, lintBaselineFile)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			prepare(t, root)
			executor := workspaceExecutor{directory: t.TempDir(), run: func(context.Context, Command) error {
				t.Fatal("floor ran without a baseline")
				return nil
			}}
			module := inventory.Module{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}}
			err := (Runner{Root: root, Executor: executor}).lintFloors(t.Context(), &bytes.Buffer{}, []inventory.Module{module})
			if !errors.Is(err, errLintFloorToolFailure) || errors.Is(err, errLintFloorFindings) || !strings.Contains(err.Error(), lintBaselineFile) {
				t.Fatalf("lintFloors() error = %v, want a baseline tool failure", err)
			}
		})
	}
}

func TestLintFloorPropagatesBuildFailureAndCleansUp(t *testing.T) {
	task := t.TempDir()
	root := t.TempDir()
	writeBaseline(t, root)
	executor := workspaceExecutor{directory: task, run: func(_ context.Context, command Command) error {
		if command.Args[0] == "build" {
			return errors.New("module download refused")
		}
		return nil
	}}
	module := inventory.Module{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}}
	err := (Runner{Root: root, Executor: executor}).lintFloors(t.Context(), &bytes.Buffer{}, []inventory.Module{module})
	if !errors.Is(err, errLintFloorToolFailure) || !strings.Contains(err.Error(), ". lint-floor: tool failure: compiler tool build") {
		t.Fatalf("lintFloors() error = %v", err)
	}
	if entries, err := os.ReadDir(task); err != nil || len(entries) != 0 {
		t.Fatalf("floor artifacts remained after failure: %v", entries)
	}
}

func TestLintBaselinesGenerateEachLintEnabledModuleWithOneBuild(t *testing.T) {
	root, task := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	var builds int
	var generated []string
	executor := workspaceExecutor{directory: task, run: func(_ context.Context, command Command) error {
		switch {
		case command.Args[0] == "build":
			builds++
		case command.Args[0] == "mod":
			generated = append(generated, "download "+command.Dir)
		case slices.Equal(command.Args[2:], []string{"--generate-baseline=" + lintBaselineFile, "./..."}):
			generated = append(generated, "generate "+command.Dir)
		case slices.Equal(command.Args[2:], []string{"--reporter=text", "--color=never", "./..."}):
			generated = append(generated, "verify "+command.Dir)
		default:
			t.Fatalf("unexpected command %q", command.Args)
		}
		return nil
	}}
	runner := Runner{Root: root, Executor: executor, Catalog: inventory.Inventory{Modules: []inventory.Module{
		{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}},
		{Directory: "nested", ModulePath: "example.com/target/nested", Gates: map[string]bool{"lint": true}},
		{Directory: "fixture", ModulePath: "example.com/target/fixture", Gates: map[string]bool{"lint": false}},
	}}}
	if err := runner.LintBaselines(t.Context(), []string{".", "nested", "fixture"}); err != nil {
		t.Fatalf("LintBaselines() error = %v", err)
	}
	nested := filepath.Join(root, "nested")
	want := []string{"download " + root, "generate " + root, "download " + root, "verify " + root, "download " + nested, "generate " + nested, "download " + nested, "verify " + nested}
	if builds != 1 || !slices.Equal(generated, want) {
		t.Fatalf("builds = %d, generated = %q", builds, generated)
	}
	if entries, err := os.ReadDir(task); err != nil || len(entries) != 0 {
		t.Fatalf("baseline tool or configuration remained: %v", entries)
	}
}

// A baseline never covers suppression problems, so a fresh baseline the floor
// then rejects must fail instead of being reported as written.
func TestLintBaselinesRejectABaselineTheFloorDoesNotPass(t *testing.T) {
	executor := workspaceExecutor{directory: t.TempDir(), run: func(_ context.Context, command Command) error {
		if slices.Contains(command.Args, "--reporter=text") {
			return errors.New("exit status 2")
		}
		return nil
	}}
	runner := Runner{Root: t.TempDir(), Executor: executor, Catalog: inventory.Inventory{Modules: []inventory.Module{
		{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}},
	}}}
	if err := runner.LintBaselines(t.Context(), []string{"."}); err == nil || !strings.Contains(err.Error(), ". lint-baseline: fresh baseline does not pass the floor: exit status 2") {
		t.Fatalf("LintBaselines() error = %v", err)
	}
}

func writeBaseline(t *testing.T, directory string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, lintBaselineFile), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The real floor over a small module proves the shrink-only baseline: a fresh
// baseline passes, a new finding fails, and a fixed finding fails as stale
// until the baseline is generated again. It downloads and builds the pinned
// glippy release, so it is opt-in.
func TestLintFloorBaselineIntegration(t *testing.T) {
	if os.Getenv("GOLIB_LINT_FLOOR_REPOSITORY_INTEGRATION") != "1" {
		t.Skip("opt-in real lint floor fixture")
	}
	const finding = "\n// First reads a box that may be nil.\nfunc First() int { return find(false).v }\n"
	const header = "// Package probe exercises the floor baseline.\npackage probe\n\ntype box struct{ v int }\n\nfunc find(ok bool) *box {\n\tif ok {\n\t\treturn &box{v: 1}\n\t}\n\treturn nil\n}\n"
	root := t.TempDir()
	writeProbe := func(source string) {
		t.Helper()
		for file, content := range map[string]string{"go.mod": "module example.com/probe\n\ngo 1.27.0\n", "probe.go": header + source} {
			if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var analysis bytes.Buffer
	executor, cleanup, err := NewProcessExecutor(root, &analysis, &analysis)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	module := inventory.Module{Directory: ".", ModulePath: "example.com/probe", Gates: map[string]bool{"lint": true}}
	runner := Runner{Root: root, Executor: executor, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}}
	floor := func() error {
		analysis.Reset()
		return runner.lintFloors(t.Context(), &bytes.Buffer{}, []inventory.Module{module})
	}
	writeProbe(finding)
	if err := runner.LintBaselines(t.Context(), []string{"."}); err != nil {
		t.Fatalf("LintBaselines() error = %v\n%s", err, analysis.String())
	}
	if err := floor(); err != nil {
		t.Fatalf("fresh baseline did not pass: %v\n%s", err, analysis.String())
	}
	writeProbe(finding + "\n// Second reads it again.\nfunc Second() int { return find(false).v }\n")
	if err := floor(); !errors.Is(err, errLintFloorFindings) || !strings.Contains(analysis.String(), "nil-flow") {
		t.Fatalf("new finding did not fail: %v\n%s", err, analysis.String())
	}
	writeProbe("")
	if err := floor(); !errors.Is(err, errLintFloorFindings) || !strings.Contains(analysis.String(), "stale") {
		t.Fatalf("fixed finding did not fail as stale: %v\n%s", err, analysis.String())
	}
	if err := runner.LintBaselines(t.Context(), []string{"."}); err != nil {
		t.Fatal(err)
	}
	if err := floor(); err != nil {
		t.Fatalf("regenerated baseline did not pass: %v\n%s", err, analysis.String())
	}
	// glippy refuses to write a baseline from a module that does not
	// type-check, so the committed one stays as it was.
	committed, err := os.ReadFile(filepath.Join(root, lintBaselineFile))
	if err != nil {
		t.Fatal(err)
	}
	writeProbe("\nfunc Broken() int { return missing }\n")
	if err := runner.LintBaselines(t.Context(), []string{"."}); err == nil {
		t.Fatalf("LintBaselines() accepted a module that does not type-check\n%s", analysis.String())
	}
	if after, err := os.ReadFile(filepath.Join(root, lintBaselineFile)); err != nil || !bytes.Equal(after, committed) {
		t.Fatalf("baseline after a refused generation = %q, error = %v; want it unchanged", after, err)
	}
}

func TestLintFloorWarnRuleIntegration(t *testing.T) {
	if os.Getenv("GOLIB_LINT_FLOOR_REPOSITORY_INTEGRATION") != "1" {
		t.Skip("opt-in real lint floor fixture")
	}
	const header = "// Package probe exercises the warn-level floor rules.\npackage probe\n\nimport \"context\"\n"
	const root1 = "\n// Root starts from a root context.\nfunc Root() context.Context { return context.Background() }\n"
	const approved = "\n// Root starts from a root context.\nfunc Root() context.Context {\n\t//glippy:ignore context/no-background -- probe: an approved lifecycle root\n\treturn context.Background()\n}\n"
	const root2 = "\n// Other starts from another root context.\nfunc Other() context.Context { return context.Background() }\n"
	root := t.TempDir()
	writeProbe := func(source string) {
		t.Helper()
		for file, content := range map[string]string{"go.mod": "module example.com/probe\n\ngo 1.27.0\n", "probe.go": header + source} {
			if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var analysis bytes.Buffer
	executor, cleanup, err := NewProcessExecutor(root, &analysis, &analysis)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	module := inventory.Module{Directory: ".", ModulePath: "example.com/probe", Gates: map[string]bool{"lint": true}}
	runner := Runner{Root: root, Executor: executor, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}}
	floor := func() error {
		analysis.Reset()
		return runner.lintFloors(t.Context(), &bytes.Buffer{}, []inventory.Module{module})
	}
	baseline := func() {
		t.Helper()
		if err := runner.LintBaselines(t.Context(), []string{"."}); err != nil {
			t.Fatalf("LintBaselines() error = %v\n%s", err, analysis.String())
		}
	}
	// An existing warn-level finding is absorbed by the baseline.
	writeProbe(root1)
	baseline()
	if err := floor(); err != nil {
		t.Fatalf("baselined warn finding did not pass: %v\n%s", err, analysis.String())
	}
	// A new warn-level finding fails under the floor's default fail-on.
	writeProbe(root1 + root2)
	if err := floor(); !errors.Is(err, errLintFloorFindings) || !strings.Contains(analysis.String(), "context/no-background") {
		t.Fatalf("new warn finding did not fail: %v\n%s", err, analysis.String())
	}
	// Approving the baselined site leaves its entry stale until regenerated,
	// and the reasoned ignore then owns the finding instead of being unused.
	writeProbe(approved)
	if err := floor(); !errors.Is(err, errLintFloorFindings) || !strings.Contains(analysis.String(), "stale") {
		t.Fatalf("approved site did not fail as stale: %v\n%s", err, analysis.String())
	}
	baseline()
	if err := floor(); err != nil {
		t.Fatalf("approved site with a regenerated baseline did not pass: %v\n%s", err, analysis.String())
	}
	regenerated, err := os.ReadFile(filepath.Join(root, lintBaselineFile))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(regenerated, []byte("context/no-background")) {
		t.Fatalf("regenerated baseline still lists the approved finding; the ignore should own it:\n%s", regenerated)
	}
	if strings.Contains(analysis.String(), "unused") {
		t.Fatalf("reasoned ignore for a warn rule reported as unused\n%s", analysis.String())
	}
}
