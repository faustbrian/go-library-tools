package gates

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/faustbrian/go-library-tools/v2/internal/config"
	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
)

func TestFuzzSmokeSelectsRuntimeAndTestDependencyInputs(t *testing.T) {
	root := t.TempDir()
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{
		module, {Directory: "adapter", ModulePath: "example/adapter"},
	}}}
	graph := map[string]fuzzPackage{
		"example/parser": {ImportPath: "example/parser", Dir: filepath.Join(root, "parser"),
			Imports: []string{"example/helper", "example/adapter"}, TestImports: []string{"example/testhelper"},
			XTestImports: []string{"example/externaltesthelper"}, EmbedFiles: []string{"fixture.json"},
			EmbedPatterns: []string{"fixtures/*.json"}},
		"example/helper":             {ImportPath: "example/helper", Dir: filepath.Join(root, "helper"), Imports: []string{"example/parser"}, TestImports: []string{"unused/dependency/tests"}, TestEmbedFiles: []string{"test-only.json"}, TestEmbedPatterns: []string{"testing/*.json"}},
		"example/testhelper":         {ImportPath: "example/testhelper", Dir: filepath.Join(root, "testhelper")},
		"example/externaltesthelper": {ImportPath: "example/externaltesthelper", Dir: filepath.Join(root, "externaltesthelper")},
		"example/adapter": {ImportPath: "example/adapter", Dir: filepath.Join(root, "adapter"), Module: &struct {
			Path string `json:"Path"`
		}{Path: "example/adapter"}},
	}
	for _, scenario := range []struct {
		name, input string
		want        bool
	}{
		{"production dependency", "helper/value.go", true},
		{"internal test dependency", "testhelper/value.go", true},
		{"dependency own tests", "helper/value_test.go", false},
		{"dependency test helper own tests", "testhelper/value_test.go", false},
		{"dependency test-only embed", "helper/test-only.json", false},
		{"deleted dependency test-only embed", "helper/testing/deleted.json", false},
		{"target tests", "parser/parser_test.go", true},
		{"assembly input", "helper/value.s", true},
		{"cgo input", "helper/value.c", true},
		{"header input", "helper/value.h", true},
		{"native object input", "helper/value.syso", true},
		{"external test dependency", "externaltesthelper/value.go", true},
		{"testdata", "helper/testdata/saved-crash", true},
		{"embedded file", "parser/fixture.json", true},
		{"deleted embedded file", "parser/fixtures/deleted.json", true},
		{"newline source", "helper/value\n.go", true},
		{"unrelated source", "other/value.go", false},
		{"unrelated documentation", "README.md", false},
		{"path prefix collision", "helper-other/value.go", false},
		{"changed module dependencies", "go.mod", true},
		{"changed owned dependency module", "adapter/go.mod", true},
		{"policy selection belongs to declaration comparison", ".golib.yaml", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			got, err := runner.fuzzTargetAffected(t.Context(), module, "example/parser", graph, []string{scenario.input})
			if err != nil || got != scenario.want {
				t.Fatalf("affected = %v, error = %v, want %v", got, err, scenario.want)
			}
		})
	}
	delete(graph, "example/helper")
	for _, change := range []string{"README.md", ".golib.yaml"} {
		if _, err := runner.fuzzTargetAffected(t.Context(), module, "example/parser", graph, []string{change}); err == nil {
			t.Fatal("missing dependency was silently omitted")
		}
	}
}

func TestFuzzSmokeCgoPseudoImportAndMissingDependencies(t *testing.T) {
	root := t.TempDir()
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}}
	for _, scenario := range []struct {
		name, change                 string
		cgo, testImport, missingReal bool
		wantAffected, wantError      bool
	}{
		{name: "cgo source", change: "parser/parser.go", cgo: true, wantAffected: true},
		{name: "real dependency after C", change: "helper/value.go", cgo: true, wantAffected: true},
		{name: "unrelated prose", change: "README.md", cgo: true},
		{name: "C without cgo source", change: "README.md", wantError: true},
		{name: "missing real dependency", change: "parser/parser.go", cgo: true, missingReal: true, wantError: true},
		{name: "unsupported test C import", change: "README.md", cgo: true, testImport: true, wantError: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			imports := []string{"C", "example/helper"}
			if scenario.testImport {
				imports = imports[1:]
			}
			if scenario.missingReal {
				imports = append(imports, "example/missing")
			}
			metadata := map[string]any{"ImportPath": "example/parser", "Dir": filepath.Join(root, "parser"), "Imports": imports}
			if scenario.cgo {
				metadata["CgoFiles"] = []string{"parser.go"}
			}
			if scenario.testImport {
				metadata["TestImports"] = []string{"C"}
			}
			data, err := json.Marshal(metadata)
			if err != nil {
				t.Fatal(err)
			}
			var parser fuzzPackage
			if err := json.Unmarshal(data, &parser); err != nil {
				t.Fatal(err)
			}
			graph := map[string]fuzzPackage{
				"example/parser": parser,
				"example/helper": {ImportPath: "example/helper", Dir: filepath.Join(root, "helper")},
			}
			affected, err := runner.fuzzTargetAffected(t.Context(), module, "example/parser", graph, []string{scenario.change})
			if (err != nil) != scenario.wantError || (!scenario.wantError && affected != scenario.wantAffected) {
				t.Fatalf("affected = %v, error = %v; want affected %v, error %v", affected, err, scenario.wantAffected, scenario.wantError)
			}
		})
	}
}

func TestFuzzSmokeNativeCgoGraph(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":    "module example\n\ngo 1.27.0\n",
		"parser.go": "package parser\nimport \"C\"\nfunc Parse() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}},
		Executor: executorFunction(func(ctx context.Context, command Command) error {
			process := exec.CommandContext(ctx, command.Name, command.Args...)
			process.Dir = command.Dir
			// Discovery only: no Linux test binary is built or executed.
			process.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=1", "GOWORK=off")
			process.Stdout, process.Stderr = command.Stdout, command.Stderr
			return process.Run()
		})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	graph, err := runner.fuzzPackageGraph(ctx, module, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(graph["example"].Imports, "C") {
		t.Fatal("native cgo discovery did not exercise the pseudo-import")
	}
	for _, scenario := range []struct {
		change string
		want   bool
	}{{"parser.go", true}, {"README.md", false}} {
		affected, err := runner.fuzzTargetAffected(ctx, module, "example", graph, []string{scenario.change})
		if err != nil || affected != scenario.want {
			t.Fatalf("native cgo selection = %v, error = %v, want %v", affected, err, scenario.want)
		}
	}
}

func TestFuzzSmokeUsesExactResolvedTestContext(t *testing.T) {
	root := t.TempDir()
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}}
	graph := map[string]fuzzPackage{
		"example/parser": {ImportPath: "example/parser", Dir: filepath.Join(root, "parser"),
			XTestImports: []string{"example/helper"}, TestEmbedPatterns: []string{"internal/*.json"}, XTestEmbedPatterns: []string{"external/*.json"}},
		"example/parser.test": {ImportPath: "example/parser.test", Dir: filepath.Join(root, "parser"),
			Imports: []string{"example/parser [example/parser.test]", "example/helper [example/parser.test]"}},
		"example/parser [example/parser.test]": {ImportPath: "example/parser [example/parser.test]", Dir: filepath.Join(root, "parser")},
		"example/helper [example/parser.test]": {ImportPath: "example/helper [example/parser.test]", Dir: filepath.Join(root, "helper"),
			TestImports: []string{"missing/dependency/tests"}, TestEmbedPatterns: []string{"own-tests/*.json"}},
		"example/helper [example/other.test]": {ImportPath: "example/helper [example/other.test]", Dir: filepath.Join(root, "helper"),
			Imports: []string{"example/other-only"}},
		"example/other-only": {ImportPath: "example/other-only", Dir: filepath.Join(root, "other-only")},
	}
	for _, scenario := range []struct {
		change string
		want   bool
	}{
		{"helper/helper.go", true}, {"parser/parser_test.go", true},
		{"parser/internal/deleted.json", true}, {"parser/external/deleted.json", true},
		{"helper/helper_test.go", false}, {"helper/own-tests/deleted.json", false},
		{"other-only/value.go", false}, {"README.md", false},
	} {
		affected, err := runner.fuzzTargetAffected(t.Context(), module, "example/parser", graph, []string{scenario.change})
		if err != nil || affected != scenario.want {
			t.Fatalf("resolved test context for %q = %v, error = %v, want %v", scenario.change, affected, err, scenario.want)
		}
	}
	delete(graph, "example/helper [example/parser.test]")
	for _, change := range []string{"README.md", ".golib.yaml"} {
		if _, err := runner.fuzzTargetAffected(t.Context(), module, "example/parser", graph, []string{change}); err == nil {
			t.Fatal("missing exact dependency was replaced by another test context")
		}
	}
}

func TestFuzzSmokeNativeExternalTestDependencyVariant(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":           "module example\n\ngo 1.27.0\n",
		"parser.go":        "package parser\nfunc Parse() {}\n",
		"parser_test.go":   "package parser\nimport \"testing\"\nfunc TestParse(t *testing.T) { Parse() }\n",
		"external_test.go": "package parser_test\nimport (\"testing\"; \"example/helper\")\nfunc TestExternal(t *testing.T) { helper.Parse() }\n",
		"helper/helper.go": "package helper\nimport \"example\"\nfunc Parse() { parser.Parse() }\n",
	} {
		name := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}},
		Executor: executorFunction(func(ctx context.Context, command Command) error {
			process := exec.CommandContext(ctx, command.Name, command.Args...)
			process.Dir = command.Dir
			process.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=1", "GOWORK=off")
			process.Stdout, process.Stderr = command.Stdout, command.Stderr
			return process.Run()
		})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	graph, err := runner.fuzzPackageGraph(ctx, module, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := graph["example/helper"]; exists {
		t.Fatal("fixture unexpectedly emitted a standalone external-test dependency")
	}
	if _, exists := graph["example/helper [example.test]"]; !exists {
		t.Fatal("fixture did not produce the external-test dependency variant")
	}
	for _, scenario := range []struct {
		change string
		want   bool
	}{{"helper/helper.go", true}, {"helper/helper_test.go", false}, {"external_test.go", true}, {"README.md", false}} {
		affected, err := runner.fuzzTargetAffected(ctx, module, "example", graph, []string{scenario.change})
		if err != nil || affected != scenario.want {
			t.Fatalf("test-variant selection for %q = %v, error = %v, want %v", scenario.change, affected, err, scenario.want)
		}
	}
}

func TestFuzzSmokeCommandBoundsAndFixedDiagnostics(t *testing.T) {
	for _, scenario := range []struct {
		name, output string
		failure      error
		wantError    bool
	}{
		{"exact bound", "12345678", nil, false},
		{"overflow", "123456789", nil, true},
		{"native failure", "private-marker", errors.New("private-marker"), true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			runner := Runner{Executor: executorFunction(func(_ context.Context, command Command) error {
				if !command.boundedScanner || command.Stdout == nil || command.Stderr == nil {
					t.Fatal("command output/process boundary is not bounded")
				}
				_, _ = io.WriteString(command.Stdout, scenario.output)
				return scenario.failure
			})}
			output, err := runner.fuzzCommand(t.Context(), Command{Name: "go"}, 8)
			if (err != nil) != scenario.wantError || (err != nil && strings.Contains(err.Error(), "private-marker")) {
				t.Fatalf("bounded command output = %q, error = %v", output, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	runner := Runner{Executor: executorFunction(func(context.Context, Command) error {
		t.Fatal("cancelled command executed")
		return nil
	})}
	if _, err := runner.fuzzCommand(ctx, Command{}, 8); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestFuzzSmokeRejectsIncompletePackageDiscovery(t *testing.T) {
	root := t.TempDir()
	for _, data := range []string{"", "{}", "{", "[]",
		`{"ImportPath":"example/parser","Dir":".","Error":null}`,
		`{"ImportPath":"example/parser","Dir":"/tmp","Error":{"Err":"private-marker"}}`,
		`{"ImportPath":"example/parser","Dir":"/tmp","DepsErrors":[{}]}`,
		`{"ImportPath":"example/parser","Dir":"/tmp"}{"ImportPath":"example/parser","Dir":"/tmp"}`,
	} {
		runner := Runner{Root: root, Executor: executorFunction(func(_ context.Context, command Command) error {
			_, _ = io.WriteString(command.Stdout, data)
			return nil
		})}
		if _, err := runner.fuzzPackageGraph(t.Context(), inventory.Module{Directory: "."}, []string{"./parser"}); err == nil || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("package graph accepted invalid evidence or exposed native diagnostics: %v", err)
		}
	}
}

func TestFuzzSmokeRefusesMissingAmbiguousAndFailedTargets(t *testing.T) {
	step := config.Step{Type: "go-test", Packages: []string{"./parser"}, Fuzz: "^FuzzParse$", Budget: "10m", Timeout: "20m", Count: 100}
	for _, scenario := range []struct {
		name, listed string
		failure      bool
		wantError    bool
	}{
		{"one target", "FuzzParse\n", false, false},
		{"no target", "ok example/parser\n", false, true},
		{"duplicate targets", "FuzzParse\nFuzzParse\n", false, true},
		{"failure", "FuzzParse\n", true, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			active := 0
			runner := Runner{Root: t.TempDir(), Executor: executorFunction(func(ctx context.Context, command Command) error {
				deadline, exists := ctx.Deadline()
				if !exists || time.Until(deadline) > 2*time.Minute || time.Until(deadline) < 90*time.Second {
					t.Fatal("target wall budget is unbounded or cannot admit the observed cold compilation")
				}
				if slices.Contains(command.Args, "-test.list=^Fuzz") {
					_, _ = io.WriteString(command.Stdout, scenario.listed)
					return nil
				}
				active++
				for _, expected := range []string{"-test.fuzztime=2s", "-test.timeout=15s", "-test.count=1", "-test.parallel=2", "-test.paniconexit0"} {
					if !slices.Contains(command.Args, expected) {
						t.Errorf("missing smoke control %s", expected)
					}
				}
				if scenario.failure {
					return errors.New("private-marker")
				}
				return nil
			})}
			err := runner.fuzzSmokeStep(t.Context(), &preparedFuzzSmoke{binary: "fixture", directory: runner.Root, cache: t.TempDir()}, step)
			if (err != nil) != scenario.wantError || (err != nil && strings.Contains(err.Error(), "private-marker")) {
				t.Fatalf("target outcome = %v", err)
			}
			if (scenario.listed != "FuzzParse\n" && active != 0) || active > 1 {
				t.Fatalf("active target invocations = %d", active)
			}
		})
	}
}

func TestFuzzSmokeBoundsPreparedRuntime(t *testing.T) {
	executions := 0
	runner := Runner{Root: t.TempDir(), Executor: executorFunction(func(ctx context.Context, command Command) error {
		deadline, exists := ctx.Deadline()
		if !exists || time.Until(deadline) > 2*time.Minute {
			t.Fatal("prepared execution has no bounded target deadline")
		}
		if slices.Contains(command.Args, "-test.list=^Fuzz") {
			_, _ = io.WriteString(command.Stdout, "FuzzParse\n")
			return nil
		}
		executions++
		if time.Until(deadline) < 80*time.Second {
			return context.DeadlineExceeded
		}
		for _, expected := range []string{"-test.fuzztime=2s", "-test.timeout=15s", "-test.count=1", "-test.parallel=2"} {
			if !slices.Contains(command.Args, expected) {
				t.Errorf("missing smoke runtime control %s", expected)
			}
		}
		return nil
	})}
	step := config.Step{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzParse$", Budget: "10m", Timeout: "20m", Count: 100}
	if err := runner.fuzzSmokeStep(t.Context(), &preparedFuzzSmoke{binary: "fixture", directory: runner.Root, cache: t.TempDir()}, step); err != nil || executions != 1 {
		t.Fatalf("prepared execution refused: %v, executions = %d", err, executions)
	}
}

func TestFuzzSmokeNeverExtendsEarlierParentDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	parentDeadline, _ := ctx.Deadline()
	executions := 0
	runner := Runner{Root: t.TempDir(), Executor: executorFunction(func(commandContext context.Context, command Command) error {
		deadline, exists := commandContext.Deadline()
		if !exists || !deadline.Equal(parentDeadline) {
			t.Fatal("target extended the total/parent deadline")
		}
		if slices.Contains(command.Args, "-test.list=^Fuzz") {
			_, _ = io.WriteString(command.Stdout, "FuzzParse\n")
			return nil
		}
		executions++
		return context.DeadlineExceeded
	})}
	step := config.Step{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzParse$"}
	prepared := &preparedFuzzSmoke{binary: "fixture", directory: runner.Root, cache: t.TempDir()}
	err := runner.fuzzSmokeStep(ctx, prepared, step)
	if !errors.Is(err, context.DeadlineExceeded) || executions != 1 {
		t.Fatalf("expired target outcome = %v, executions = %d", err, executions)
	}
	cancel()
	if err := runner.fuzzSmokeStep(ctx, prepared, step); !errors.Is(err, context.Canceled) || executions != 1 {
		t.Fatalf("cancelled target outcome = %v, executions = %d", err, executions)
	}
}

func TestFuzzSmokeTotalTargetBudgetFailsBeforeExecution(t *testing.T) {
	root := localCoverageFixture(t, "# Fixture\n")
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	operation := config.Operation{Module: ".", Gate: "fuzz"}
	for i := range fuzzSmokeMaximumTargets + 1 {
		operation.Steps = append(operation.Steps, config.Step{Type: "go-test", Packages: []string{"."}, Fuzz: "Fuzz" + strings.Repeat("X", i+1)})
	}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}},
		Policy: config.Config{Operations: []config.Operation{operation}}, Output: &bytes.Buffer{}}
	runner.Executor = workspaceExecutor{directory: t.TempDir(), run: func(ctx context.Context, command Command) error {
		if command.Name == "git" && slices.Contains(command.Args, "rev-parse") {
			_, _ = io.WriteString(command.Stdout, strings.Repeat("b", 40)+"\n")
		}
		if command.Name == "git" && slices.Contains(command.Args, "diff") {
			_, _ = io.WriteString(command.Stdout, "example.go\x00")
		}
		if command.Name == "go" && slices.Contains(command.Args, "list") {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > fuzzSmokePreparationBudget {
				t.Fatal("missing total smoke budget")
			}
			return json.NewEncoder(command.Stdout).Encode(fuzzPackage{ImportPath: "example", Dir: root})
		}
		for _, argument := range command.Args {
			if strings.HasPrefix(argument, "-fuzz=") {
				t.Fatal("oversized target plan executed partially")
			}
		}
		return nil
	}}
	if err := runner.LocalChanges(t.Context(), []string{"."}, strings.Repeat("a", 40)); err == nil || !strings.Contains(err.Error(), "target limit") {
		t.Fatalf("oversized smoke plan = %v", err)
	}
}

func TestFuzzSmokePreparesSelectedContextsBeforeActiveBudget(t *testing.T) {
	root, scratch := localCoverageFixture(t, "# Fixture\n"), t.TempDir()
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}, Output: &bytes.Buffer{},
		Policy: config.Config{Operations: []config.Operation{{Module: ".", Gate: "fuzz", Steps: []config.Step{
			{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzOne$", Budget: "10m", Timeout: "20m", Count: 100},
			{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzTwo$", Budget: "10m", Timeout: "20m", Count: 100},
			{Type: "go-test", Packages: []string{"./unrelated"}, Fuzz: "^FuzzOther$", Budget: "10m", Timeout: "20m", Count: 100},
		}}}}}
	graphs, compiled, listed, active := 0, 0, 0, 0
	var binary string
	runner.Executor = workspaceExecutor{directory: scratch, run: func(ctx context.Context, command Command) error {
		if command.Name == "git" && slices.Contains(command.Args, "rev-parse") {
			_, _ = io.WriteString(command.Stdout, strings.Repeat("b", 40)+"\n")
		}
		if command.Name == "git" && slices.Contains(command.Args, "diff") {
			_, _ = io.WriteString(command.Stdout, "example.go\x00")
		}
		if command.Name == "go" && slices.Contains(command.Args, "list") {
			graphs++
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) <= 4*time.Minute || time.Until(deadline) > 5*time.Minute {
				t.Error("cold graph discovery consumed the three-minute active budget")
			}
			for _, pkg := range []fuzzPackage{{ImportPath: "example", Dir: root}, {ImportPath: "example/unrelated", Dir: filepath.Join(root, "unrelated")}} {
				if err := json.NewEncoder(command.Stdout).Encode(pkg); err != nil {
					return err
				}
			}
		}
		if command.Name == "go" && slices.Contains(command.Args, "-c") {
			compiled++
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) <= 4*time.Minute || time.Until(deadline) > 5*time.Minute {
				t.Error("compilation must run under the five-minute preparation deadline")
			}
			index := slices.Index(command.Args, "-o")
			if index < 0 || index+1 >= len(command.Args) {
				t.Fatal("compile output is not owned")
			}
			binary = command.Args[index+1]
			if !slices.Contains(command.Args, "-fuzz=^Fuzz") || command.cacheClass != nativeRepositoryCache || !strings.HasPrefix(binary, scratch+string(filepath.Separator)) {
				t.Error("preparation is not owned native instrumented compilation")
			}
			return os.WriteFile(binary, []byte("prepared fixture"), 0o700)
		}
		if command.Name == binary && binary != "" {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > 3*time.Minute {
				t.Error("prepared runtime is not bounded")
			}
			if command.Dir != root || command.cacheClass != nativeRepositoryCache {
				t.Error("native package execution identity changed")
			}
			if slices.Contains(command.Args, "-test.list=^Fuzz") {
				listed++
				_, _ = io.WriteString(command.Stdout, "FuzzOne\nFuzzTwo\n")
				return nil
			}
			active++
			for _, flag := range []string{"-test.fuzztime=2s", "-test.timeout=15s", "-test.count=1", "-test.parallel=2", "-test.run=^$", "-test.paniconexit0"} {
				if !slices.Contains(command.Args, flag) {
					t.Errorf("runtime lost %s", flag)
				}
			}
			if !slices.ContainsFunc(command.Args, func(flag string) bool {
				return strings.HasPrefix(flag, "-test.fuzzcachedir="+scratch+string(filepath.Separator))
			}) {
				t.Error("fuzz cache is not owned")
			}
		}
		// Allow the old producer to finish, so RED identifies the absent cold
		// phase rather than a fixture error or an invented native failure.
		if slices.ContainsFunc(command.Args, func(flag string) bool { return strings.HasPrefix(flag, "-list=") }) {
			_, _ = io.WriteString(command.Stdout, "FuzzOne\nFuzzTwo\n")
		}
		return nil
	}}
	if err := runner.LocalChanges(t.Context(), []string{"."}, strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	if graphs != 1 || compiled != 1 || listed != 1 || active != 2 {
		t.Fatalf("actual selected preparation/execution: graphs=%d compiled=%d listed=%d active=%d", graphs, compiled, listed, active)
	}
	if _, err := os.Stat(filepath.Dir(binary)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("prepared binary or corpus scratch survived")
	}
}

func TestFuzzSmokeNativePreparationDoesNotRunTestsAndPreservesPackageContext(t *testing.T) {
	root, scratch := t.TempDir(), t.TempDir()
	for name, content := range map[string]string{
		"go.mod":      "module example\n\ngo 1.27.0\n",
		"fixture.txt": "owned fixture",
		"fixture_test.go": `package fixture
import ("os"; "testing")
func TestMain(m *testing.M) {
 if err := os.WriteFile("main-ran", []byte("executed"), 0600); err != nil { panic(err) }
 os.Exit(m.Run())
}
func FuzzPackageContext(f *testing.F) {
 f.Add("seed")
 f.Fuzz(func(t *testing.T, value string) {
  cwd, err := os.Getwd(); if err != nil || os.Getenv("PWD") != cwd { t.Fatal("lost package PWD") }
  data, err := os.ReadFile("fixture.txt"); if err != nil || string(data) != "owned fixture" { t.Fatal("lost package cwd") }
  if err := os.WriteFile("fuzz-ran", []byte("executed"), 0600); err != nil { t.Fatal(err) }
 })
}
`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runner := Runner{Root: root, Executor: workspaceExecutor{directory: scratch, run: func(ctx context.Context, command Command) error {
		if command.cacheClass != nativeRepositoryCache {
			t.Fatal("native compilation or execution lost its runtime cache class")
		}
		process := exec.CommandContext(ctx, command.Name, command.Args...)
		process.Dir, process.Stdout, process.Stderr = command.Dir, command.Stdout, command.Stderr
		var diagnostics bytes.Buffer
		process.Stderr = io.MultiWriter(command.Stderr, &diagnostics)
		process.Env = os.Environ()
		for key, value := range command.Env {
			process.Env = append(process.Env, key+"="+value)
		}
		if err := process.Run(); err != nil {
			t.Logf("trusted native fixture %v: %s", command.Args, diagnostics.String())
			return err
		}
		return nil
	}}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	graph, err := runner.fuzzPackageGraph(ctx, module, []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	step := config.Step{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzPackageContext$"}
	prepared, err := runner.prepareFuzzSmoke(ctx, fuzzSmokeTarget{module: module, step: step, packageDirectory: graph["example"].Dir, compilerBin: filepath.Join(filepath.Dir(filepath.Dir(graph["runtime"].Dir)), "bin")}, scratch)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"main-ran", "fuzz-ran"} {
		if _, err := os.Stat(filepath.Join(root, marker)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("compile-only preparation executed repository tests")
		}
	}
	if err := runner.fuzzSmokeStep(ctx, prepared, step); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"main-ran", "fuzz-ran"} {
		if _, err := os.Stat(filepath.Join(root, marker)); err != nil {
			t.Fatalf("native prepared execution did not exercise %s: %v", marker, err)
		}
	}
}

func TestFuzzSmokePreparationFailureCancellationAndServiceCleanup(t *testing.T) {
	for _, scenario := range []string{"compile failure", "missing binary", "symlink binary", "cancel preparation", "cancel execution", "runtime failure", "success"} {
		t.Run(scenario, func(t *testing.T) {
			root, scratch := localCoverageFixture(t, "# Fixture\n"), t.TempDir()
			module := inventory.Module{Directory: ".", ModulePath: "example", TestTags: []string{"integration"}, RequiredServices: []string{"postgresql"}}
			runner := Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}, Output: &bytes.Buffer{},
				Policy: config.Config{Operations: []config.Operation{{Module: ".", Gate: "fuzz", Steps: []config.Step{
					{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzOne$"},
					{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzTwo$", Race: true},
				}}}}}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			parentDeadline, _ := ctx.Deadline()
			var leases []*fakeServiceLease
			runner.startServices = func(commandContext context.Context, _ []string) (serviceLease, error) {
				deadline, _ := commandContext.Deadline()
				if !deadline.Equal(parentDeadline) {
					t.Fatal("service phase extended caller deadline")
				}
				lease := &fakeServiceLease{environment: map[string]string{"POSTGRES_URL": "postgres://fixture"}}
				leases = append(leases, lease)
				return lease, nil
			}
			compiled, active := 0, 0
			runner.Executor = workspaceExecutor{directory: scratch, run: func(commandContext context.Context, command Command) error {
				if command.Name == "git" && slices.Contains(command.Args, "rev-parse") {
					_, _ = io.WriteString(command.Stdout, strings.Repeat("b", 40)+"\n")
				}
				if command.Name == "git" && slices.Contains(command.Args, "diff") {
					_, _ = io.WriteString(command.Stdout, "example.go\x00")
				}
				if command.Name == "go" && slices.Contains(command.Args, "list") {
					return json.NewEncoder(command.Stdout).Encode(fuzzPackage{ImportPath: "example", Dir: root})
				}
				if command.Name == "go" && slices.Contains(command.Args, "-c") {
					compiled++
					deadline, _ := commandContext.Deadline()
					if !deadline.Equal(parentDeadline) || command.Env["POSTGRES_URL"] != "" || !slices.Contains(command.Args, "-tags=integration") || (compiled == 2) != slices.Contains(command.Args, "-race") {
						t.Fatal("compilation changed deadline, services, tags or race identity")
					}
					binary := command.Args[slices.Index(command.Args, "-o")+1]
					switch scenario {
					case "compile failure":
						return errors.New("private-marker")
					case "missing binary":
						return nil
					case "symlink binary":
						return os.Symlink(filepath.Join(root, "example.go"), binary)
					case "cancel preparation":
						cancel()
						return commandContext.Err()
					}
					return os.WriteFile(binary, []byte("fixture"), 0o700)
				}
				if strings.HasPrefix(command.Name, scratch+string(filepath.Separator)) && filepath.Base(command.Name) != gitleaksCompilerTool.name {
					deadline, _ := commandContext.Deadline()
					if !deadline.Equal(parentDeadline) || command.Env["POSTGRES_URL"] != "postgres://fixture" {
						t.Fatal("prepared execution lost service scope or extended caller deadline")
					}
					if scenario == "cancel execution" {
						cancel()
						return commandContext.Err()
					}
					if slices.Contains(command.Args, "-test.list=^Fuzz") {
						_, _ = io.WriteString(command.Stdout, "FuzzOne\nFuzzTwo\n")
						return nil
					}
					active++
					if scenario == "runtime failure" {
						return errors.New("private-marker")
					}
				}
				return nil
			}}
			err := runner.LocalChanges(ctx, []string{"."}, strings.Repeat("a", 40))
			if (err == nil) != (scenario == "success") || (err != nil && strings.Contains(err.Error(), "private-marker")) {
				t.Fatalf("phase outcome = %v", err)
			}
			if strings.HasPrefix(scenario, "cancel") && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost its identity: %v", err)
			}
			if scenario == "success" && (compiled != 2 || active != 2) {
				t.Fatalf("race-specific binary contexts merged: compiled=%d active=%d", compiled, active)
			}
			for _, lease := range leases {
				if lease.closes != 1 {
					t.Fatal("service lease survived a phase outcome")
				}
			}
			entries, err := os.ReadDir(scratch)
			if err != nil || len(entries) != 0 {
				t.Fatal("preparation binary or corpus scratch survived a phase outcome")
			}
		})
	}
}

func TestFuzzSmokeCompilationUsesThePreparationDeadline(t *testing.T) {
	root := t.TempDir()
	var compileDeadline time.Time
	runner := Runner{Root: root, Output: &bytes.Buffer{}}
	runner.Executor = workspaceExecutor{directory: t.TempDir(), run: func(ctx context.Context, command Command) error {
		if command.Name != "go" || !slices.Contains(command.Args, "-c") {
			t.Fatal("preparation ran something other than compilation", command.Args)
		}
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("compilation has no deadline")
		}
		compileDeadline = deadline
		output := command.Args[slices.Index(command.Args, "-o")+1]
		return os.WriteFile(output, []byte("binary"), 0o700)
	}}
	preparation, cancel := context.WithTimeout(t.Context(), fuzzSmokePreparationBudget)
	defer cancel()
	want, _ := preparation.Deadline()
	module := inventory.Module{Directory: ".", ModulePath: "example"}
	step := config.Step{Type: "go-test", Packages: []string{"."}, Fuzz: "^FuzzExample$"}
	if _, err := runner.prepareFuzzSmoke(preparation, fuzzSmokeTarget{module: module, step: step, packageDirectory: root}, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	// A large race-instrumented package may need more than one step budget;
	// only the shared preparation ceiling bounds its compilation.
	if !compileDeadline.Equal(want) {
		t.Fatalf("compilation deadline = %s, want the preparation deadline %s", compileDeadline, want)
	}
}
