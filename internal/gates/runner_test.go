package gates_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/config"
	"github.com/faustbrian/go-library-tools/v2/internal/gates"
	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
)

func TestCheckRunsStandardGatesInDeterministicOrder(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, "README.md"), "# Example\n")
	executor := &recordingExecutor{task: t.TempDir()}
	var output bytes.Buffer
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".", ModulePath: "example",
		Gates: map[string]bool{
			"lint": true, "tests": true, "race": true, "documentation": true,
		},
	}}}, Executor: executor, Output: &output, DocumentationSpelling: successfulSpelling, DocumentationLinks: successfulLinks}

	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	want := []string{
		"gofmt -l -- example.go",
		"go mod tidy -diff",
		"go vet ./...",
		"go test ./... -count=1 -timeout=20m",
		"go test -race ./... -count=1 -timeout=20m",
		"go mod download",
		"go build -mod=mod -o <glippy> github.com/faustbrian/glippy/cmd/glippy",
		"<glippy> lint --config=<generated-lint-floor-config> --reporter=text --color=never ./...",
	}
	if !reflect.DeepEqual(executor.commands, want) {
		t.Fatalf("commands = %#v, want %#v", executor.commands, want)
	}
	for _, gate := range []string{"format-check", "tidy-check", "safety", "vet", "test", "race", "docs"} {
		if !strings.Contains(output.String(), "[.] "+gate+"\n") {
			t.Errorf("output does not include gate %q: %s", gate, output.String())
		}
	}
	for _, gate := range []string{"api", "benchmark", "conformance", "interoperability"} {
		if strings.Contains(output.String(), "[.] "+gate+"\n") {
			t.Errorf("output includes unconfigured gate %q: %s", gate, output.String())
		}
	}
}

func TestLocalRunsBoundedPullRequestContract(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, "README.md"), "# Example\n")
	executor := &recordingExecutor{task: t.TempDir()}
	var output bytes.Buffer
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".", ModulePath: "example",
		Gates: map[string]bool{
			"api_compatibility": false, "coverage": true, "documentation": true,
			"fuzz": true, "lint": true, "mutation": true, "race": true,
			"security": true, "tests": true,
		},
	}}}, Executor: executor, Output: &output}

	if err := runner.Local(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Local() error = %v", err)
	}
	// Security preflight snapshots and scans the selected source before any
	// repository-controlled test or formatter can change that evidence.
	want := []string{
		"git -C <repository-root> for-each-ref --format=%(refname)",
		"git -C <repository-root> cat-file --batch-all-objects --batch-check=%(objectsize)",
		"git -C <repository-root> bundle create - --all",
		"git init --quiet --template=<gitleaks-template> -- <gitleaks-history>",
		"git -C <gitleaks-history> fetch --quiet --force --no-recurse-submodules <gitleaks-history-bundle> +refs/*:refs/golib-source/*",
		"go build -mod=mod -o <gitleaks> github.com/zricethezav/gitleaks/v8",
		"<gitleaks> git . --config <generated-gitleaks-config> --log-opts=--all --root --pretty=medium --date=default --no-decorate --no-show-signature --no-abbrev-commit --no-color --src-prefix=a/ --dst-prefix=b/ --no-relative --no-ext-diff --no-textconv --inter-hunk-context=0 --submodule=short --ignore-gitleaks-allow --gitleaks-ignore-path <gitleaks-ignore-root> --no-banner --redact --exit-code=42 --report-format=template --report-path=- --report-template <generated-gitleaks-metadata-template>",
		"<gitleaks> dir . --config <generated-gitleaks-config> --ignore-gitleaks-allow --gitleaks-ignore-path <gitleaks-ignore-root> --no-banner --redact --exit-code=42 --report-format=template --report-path=- --report-template <generated-gitleaks-metadata-template>",
		"go run golang.org/x/vuln/cmd/govulncheck@v1.6.0 ./...",
		"go list -json=Dir ./...",
		"go build -mod=mod -o <gosec> github.com/securego/gosec/v2/cmd/gosec",
		"<gosec> -fmt=json -nosec-require-rules -nosec-require-justification ./",
		"go build -mod=mod -o <golib-analysis> github.com/faustbrian/go-analysis/cmd/golib-analysis",
		"<golib-analysis> check -config <generated-analysis-config> -root " + filepath.Clean(root) + " ./...",
		"go run github.com/google/go-licenses/v2@v2.0.1 check ./... --ignore example",
		"gofmt -l -- example.go",
		"go mod tidy -diff",
		"go vet ./...",
		"go test ./... -count=1 -timeout=20m",
		"go mod download",
		"go build -mod=mod -o <glippy> github.com/faustbrian/glippy/cmd/glippy",
		"<glippy> lint --config=<generated-lint-floor-config> --reporter=text --color=never ./...",
	}
	if !reflect.DeepEqual(executor.commands, want) {
		t.Fatalf("commands = %#v, want %#v", executor.commands, want)
	}
	for _, gate := range []string{"format-check", "tidy-check", "safety", "vet", "test", "lint-floor", "docs-local"} {
		if !strings.Contains(output.String(), "[.] "+gate+"\n") {
			t.Errorf("output does not include gate %q: %s", gate, output.String())
		}
	}
	for _, gate := range []string{"coverage", "mutation", "race", "fuzz", "SBOM"} {
		if strings.Contains(output.String(), "[.] "+gate+"\n") {
			t.Errorf("bounded local output includes risk-selected gate %q: %s", gate, output.String())
		}
	}
}

func TestLocalNestedDocumentationCanLinkToRepositoryPolicy(t *testing.T) {
	root := fixture(t)
	moduleRoot := filepath.Join(root, "adapters", "example")
	if err := os.MkdirAll(moduleRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "SECURITY.md"), "# Security\n")
	write(t, filepath.Join(moduleRoot, "go.mod"), "module example/adapters/example\n\ngo 1.27.0\n")
	write(t, filepath.Join(moduleRoot, "example.go"), "package example\n")
	write(t, filepath.Join(moduleRoot, "README.md"), "[security](../../SECURITY.md)\n")
	runner := gates.Runner{
		Root: root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{{
			Directory: "adapters/example",
			Gates:     map[string]bool{"documentation": true},
		}}},
		Executor: &recordingExecutor{},
	}
	if err := runner.Local(context.Background(), []string{"adapters/example"}); err != nil {
		t.Fatalf("Local() error = %v", err)
	}
}

func TestCheckRunsTypedOperationsWithoutShellInterpretation(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, "README.md"), "# Example\n")
	executor := &recordingExecutor{}
	runner := gates.Runner{
		Root:    root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: ".", TestTags: []string{"integration"}, Gates: map[string]bool{"api_compatibility": true, "documentation": true, "tests": true}}}},
		Policy: config.Config{Operations: []config.Operation{
			{Module: ".", Gate: "test", Steps: []config.Step{
				{Type: "go-test", Packages: []string{"./manual"}, Run: "Stress|Leak", Count: 20, Timeout: "2m"},
			}},
			{Module: ".", Gate: "api", Steps: []config.Step{
				{Type: "go-test", Packages: []string{"./..."}, Run: "^TestAPI$", Count: 1, Timeout: "1m"},
			}},
			{Module: ".", Gate: "fuzz", Steps: []config.Step{
				{Type: "go-test", Packages: []string{"./..."}, Fuzz: "FuzzSpec", Budget: "100x", Count: 1, Timeout: "1m"},
			}},
			{Module: ".", Gate: "conformance", Steps: []config.Step{
				{Type: "go-test", Packages: []string{"./..."}, Run: "^TestSpec$", Count: 1, Timeout: "1m"},
			}},
			{Module: ".", Gate: "docs", Steps: []config.Step{
				{Type: "go-test", Packages: []string{"./..."}, Run: "^TestDocs$", Count: 1, Timeout: "1m"},
			}},
		}},
		Executor:              executor,
		DocumentationSpelling: successfulSpelling,
		DocumentationLinks:    successfulLinks,
	}
	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if got := executor.commands[3]; got != "go test -tags=integration ./manual -count=20 -timeout=2m -run=Stress|Leak" {
		t.Fatalf("test operation command = %q", got)
	}
	wantSuffix := "go test -tags=integration ./... -count=1 -timeout=1m -run=^TestSpec$"
	if executor.commands[len(executor.commands)-1] != wantSuffix {
		t.Fatalf("operation commands = %#v", executor.commands)
	}
}

func TestCheckRunsLaterTypedOperationWhenEarlierGateIsAbsent(t *testing.T) {
	executor := &recordingExecutor{}
	runner := gates.Runner{
		Root:    fixture(t),
		Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: "."}}},
		Policy: config.Config{Operations: []config.Operation{{
			Module: ".", Gate: "benchmark", Steps: []config.Step{{
				Type: "go-test", Packages: []string{"."}, Benchmark: ".", Budget: "1x", Count: 1, Timeout: "1m",
			}},
		}}},
		Executor: executor,
	}
	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !strings.Contains(strings.Join(executor.commands, "\n"), "-bench=.") {
		t.Fatalf("Check() commands = %#v", executor.commands)
	}
}

func TestCheckRequiresExactProductionCoverage(t *testing.T) {
	root := fixture(t)
	executor := &recordingExecutor{coverageProfiles: map[string]string{
		"github.com/acme/example,github.com/acme/example/memory": "mode: atomic\n" +
			"github.com/acme/example/file.go:1.1,2.1 1 1\n" +
			"github.com/acme/example/memory/file.go:1.1,2.1 1 1\n",
	}}
	var output bytes.Buffer
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".",
		TestTags:  []string{"integration"},
		Gates:     map[string]bool{"coverage": true},
		Packages: []inventory.Package{
			{Directory: "memory", ImportPath: "github.com/acme/example/memory", CoverageRequired: true},
			{Directory: ".", ImportPath: "github.com/acme/example", CoverageRequired: true},
		},
	}}}, Executor: executor, Output: &output}
	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	coverageCommands := make([]string, 0, 2)
	for _, command := range executor.commands {
		if strings.Contains(command, " -coverprofile=") {
			coverageCommands = append(coverageCommands, command)
		}
	}
	if len(coverageCommands) != 1 ||
		!strings.Contains(coverageCommands[0], " -tags=integration ./... -count=1") ||
		!strings.Contains(coverageCommands[0], "-coverpkg=github.com/acme/example,github.com/acme/example/memory ") {
		t.Fatalf("coverage commands = %#v", coverageCommands)
	}
	if !strings.Contains(output.String(), "all production packages have exact 100% statement coverage") {
		t.Fatalf("coverage output = %q", output.String())
	}

	output.Reset()
	executor.coverageProfiles["github.com/acme/example,github.com/acme/example/memory"] = "mode: atomic\n" +
		"github.com/acme/example/file.go:1.1,2.1 1 0\n" +
		"github.com/acme/example/memory/file.go:1.1,2.1 1 1\n"
	if err := runner.Check(context.Background(), []string{"."}); err == nil {
		t.Fatal("Check() uncovered error = nil")
	}
	if !strings.Contains(output.String(), "file.go:1.1,2.1") || strings.Contains(output.String(), "all production packages have exact") {
		t.Fatalf("failure diagnostics = %q", output.String())
	}
	for _, profile := range executor.coveragePaths {
		if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("coverage profile remains after success/failure: %v", err)
		}
	}
}

func TestCoverageRunsStandaloneAndReportsSkippedModules(t *testing.T) {
	root := fixture(t)
	executor := &recordingExecutor{coverageProfile: "mode: atomic\nexample/file.go:1.1,2.1 1 1\n"}
	var output bytes.Buffer
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{
		{Directory: ".", Gates: map[string]bool{"coverage": true}, Packages: []inventory.Package{{ImportPath: "example", CoverageRequired: true}}},
		{Directory: "nested", Gates: map[string]bool{}},
	}}, Executor: executor, Output: &output}
	if err := runner.Coverage(context.Background(), []string{"nested", "."}); err != nil {
		t.Fatalf("Coverage() error = %v", err)
	}
	if !strings.Contains(output.String(), "exact 100%") || !strings.Contains(output.String(), "not applicable") {
		t.Fatalf("Coverage() output = %q", output.String())
	}
	if err := runner.Coverage(context.Background(), []string{"missing"}); err == nil {
		t.Fatal("Coverage() unknown module error = nil")
	}
	runner.Output = nil
	if err := runner.Coverage(context.Background(), []string{"nested"}); err != nil {
		t.Fatalf("Coverage() discarded output error = %v", err)
	}
	executor.failure = errors.New("failed")
	executor.failureAt = len(executor.commands)
	if err := runner.Coverage(context.Background(), []string{"."}); !errors.Is(err, executor.failure) {
		t.Fatalf("Coverage() execution error = %v", err)
	}
}

func TestDocsRunsNativeAndTypedChecks(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, "README.md"), "# Root\n")
	executor := &recordingExecutor{}
	var output bytes.Buffer
	runner := gates.Runner{
		Root: root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{
			{Directory: ".", Gates: map[string]bool{"documentation": true}},
			{Directory: "nested", Gates: map[string]bool{}},
		}},
		Policy:                config.Config{Operations: []config.Operation{{Module: ".", Gate: "docs", Steps: []config.Step{{Type: "go-test", Packages: []string{"."}, Run: "^TestDocs$", Count: 1, Timeout: "1m"}}}}},
		Executor:              executor,
		Output:                &output,
		DocumentationSpelling: successfulSpelling,
		DocumentationLinks:    successfulLinks,
	}
	if err := runner.Docs(context.Background(), []string{"nested", "."}); err != nil {
		t.Fatalf("Docs() error = %v", err)
	}
	if !strings.Contains(output.String(), "[.] docs\n") || !strings.Contains(output.String(), "[nested] docs: not applicable") ||
		!strings.Contains(strings.Join(executor.commands, "\n"), "-run=^TestDocs$") {
		t.Fatalf("Docs() output = %q, commands = %#v", output.String(), executor.commands)
	}
	runner.Policy.Operations = nil
	if err := runner.Docs(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Docs(native only) error = %v", err)
	}
	runner.Output = nil
	if err := runner.Docs(context.Background(), []string{"nested"}); err != nil {
		t.Fatalf("Docs(discarded output) error = %v", err)
	}
	if err := runner.Docs(context.Background(), []string{"missing"}); err == nil {
		t.Fatal("Docs(unknown module) error = nil")
	}
}

func TestDocsAndCheckReportNativeDocumentationFailure(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, "README.md"), "[missing](missing.md)\n")
	module := inventory.Module{Directory: ".", Gates: map[string]bool{"documentation": true}}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}, Executor: &recordingExecutor{}}
	if err := runner.Docs(context.Background(), []string{"."}); err == nil || !strings.Contains(err.Error(), "broken local link") {
		t.Fatalf("Docs() error = %v", err)
	}
	if err := runner.Check(context.Background(), []string{"."}); err == nil || !strings.Contains(err.Error(), "broken local link") {
		t.Fatalf("Check() error = %v", err)
	}
}

func TestAPICheckAndUpdateUsePinnedTool(t *testing.T) {
	root := fixture(t)
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "api", "baseline.txt"), "old baseline")
	executor := &recordingExecutor{apiSnapshot: "new baseline"}
	var output bytes.Buffer
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".", ModulePath: "example", Gates: map[string]bool{"api_compatibility": true},
	}}}, Executor: executor, Output: &output}
	if err := runner.API(context.Background(), []string{"."}, false); err != nil {
		t.Fatalf("API(check) error = %v", err)
	}
	if !strings.Contains(output.String(), "API compatibility passed") ||
		!strings.Contains(strings.Join(executor.commands, "\n"), "apidiff@v0.0.0-20260718201538-764159d718ef") {
		t.Fatalf("API check output/commands = %q, %#v", output.String(), executor.commands)
	}
	output.Reset()
	if err := os.RemoveAll(filepath.Join(root, "api")); err != nil {
		t.Fatal(err)
	}
	if err := runner.API(context.Background(), []string{"."}, true); err != nil {
		t.Fatalf("API(update) error = %v", err)
	}
	updated, err := os.ReadFile(filepath.Join(root, "api", "baseline.txt"))
	if err != nil || string(updated) != "new baseline" {
		t.Fatalf("updated baseline = %q, %v", updated, err)
	}
}

func TestAPICheckAndUpdateUseConfiguredGoDocBaseline(t *testing.T) {
	root := fixture(t)
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "api", "v1.txt"), "documented API\n\ndocumented API\n")
	executor := &recordingExecutor{apiSnapshot: "documented API\n\n"}
	policy := config.Config{API: config.API{Baselines: []config.APIBaseline{{
		Module: ".", Mode: "go-doc", Path: "api/v1.txt", Packages: []string{".", "./manual"},
	}}}}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".", ModulePath: "example", Gates: map[string]bool{"api_compatibility": true},
	}}}, Policy: policy, Executor: executor}
	if err := runner.API(context.Background(), []string{"."}, false); err != nil {
		t.Fatalf("API(check) error = %v", err)
	}
	commands := strings.Join(executor.commands, "\n")
	if !strings.Contains(commands, "go doc -all .") || !strings.Contains(commands, "go doc -all ./manual") {
		t.Fatalf("API go-doc commands = %q", commands)
	}

	executor.apiSnapshot = "updated API\n"
	if err := runner.API(context.Background(), []string{"."}, true); err != nil {
		t.Fatalf("API(update) error = %v", err)
	}
	updated, err := os.ReadFile(filepath.Join(root, "api", "v1.txt"))
	if err != nil || string(updated) != "updated API\nupdated API\n" {
		t.Fatalf("updated baseline = %q, %v", updated, err)
	}
}

func TestAPIUpdateRejectsSymlinkedBaselineAncestor(t *testing.T) {
	root := fixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "api")); err != nil {
		t.Fatal(err)
	}
	policy := config.Config{API: config.API{Baselines: []config.APIBaseline{{
		Module: ".", Mode: "go-doc", Path: "api/contracts/v1.txt", Packages: []string{"."},
	}}}}
	runner := gates.Runner{
		Root: root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{{
			Directory: ".", ModulePath: "example", Gates: map[string]bool{"api_compatibility": true},
		}}},
		Policy: policy, Executor: &recordingExecutor{apiSnapshot: "documented API\n"},
	}
	if err := runner.API(context.Background(), []string{"."}, true); err == nil || !strings.Contains(err.Error(), "real directory") {
		t.Fatalf("API(update) error = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "contracts", "v1.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside baseline exists: %v", err)
	}
}

func TestCheckRunsEnabledNativeAPICompatibility(t *testing.T) {
	root := fixture(t)
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "api", "baseline.txt"), "snapshot")
	executor := &recordingExecutor{apiSnapshot: "snapshot"}
	var output bytes.Buffer
	runner := gates.Runner{
		Root: root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{{
			Directory: ".", ModulePath: "example", Gates: map[string]bool{"api_compatibility": true},
		}}},
		Executor: executor,
		Output:   &output,
	}
	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !strings.Contains(output.String(), "API compatibility passed") {
		t.Fatalf("Check() output = %q", output.String())
	}
	if err := os.Remove(filepath.Join(root, "api", "baseline.txt")); err != nil {
		t.Fatal(err)
	}
	if err := runner.Check(context.Background(), []string{"."}); err == nil || !strings.Contains(err.Error(), "missing API baseline") {
		t.Fatalf("Check(missing API baseline) error = %v", err)
	}
}

func TestAPIRejectsMissingEmptyIncompatibleAndFailedSnapshots(t *testing.T) {
	root := fixture(t)
	module := inventory.Module{Directory: ".", ModulePath: "example", Gates: map[string]bool{"api_compatibility": true}}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}, Executor: &recordingExecutor{apiSnapshot: "snapshot"}}
	if err := runner.API(context.Background(), []string{"."}, false); err == nil || !strings.Contains(err.Error(), "missing API baseline") {
		t.Fatalf("API() missing baseline error = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "api", "baseline.txt"), strings.Repeat("x", 4<<20+1))
	if err := runner.API(context.Background(), []string{"."}, false); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("API() oversized baseline error = %v", err)
	}
	write(t, filepath.Join(root, "api", "baseline.txt"), strings.Repeat("x", 4<<20))
	runner.Executor = &recordingExecutor{apiSnapshot: "snapshot"}
	if err := runner.API(context.Background(), []string{"."}, false); err != nil {
		t.Fatalf("API() exact-size baseline error = %v", err)
	}
	write(t, filepath.Join(root, "api", "baseline.txt"), "baseline")
	runner.Executor = &recordingExecutor{}
	if err := runner.API(context.Background(), []string{"."}, false); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("API() empty snapshot error = %v", err)
	}
	failure := errors.New("tool failed")
	runner.Executor = &recordingExecutor{apiSnapshot: "snapshot", apiReport: "breaking change", failureAt: 1, failure: failure}
	if err := runner.API(context.Background(), []string{"."}, false); err == nil || !strings.Contains(err.Error(), "breaking change") {
		t.Fatalf("API() incompatible error = %v", err)
	}
	runner.Executor = &recordingExecutor{apiSnapshot: "snapshot", failureAt: 1, failure: failure}
	if err := runner.API(context.Background(), []string{"."}, false); !errors.Is(err, failure) {
		t.Fatalf("API() tool error = %v", err)
	}
	runner.Executor = &recordingExecutor{failureAt: 0, failure: failure}
	if err := runner.API(context.Background(), []string{"."}, false); !errors.Is(err, failure) {
		t.Fatalf("API() snapshot error = %v", err)
	}
}

func TestAPIRejectsSymlinkBaselineAndDirectory(t *testing.T) {
	root := fixture(t)
	target := filepath.Join(root, "target")
	write(t, target, "outside")
	if err := os.Mkdir(filepath.Join(root, "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "api", "baseline.txt")); err != nil {
		t.Fatal(err)
	}
	module := inventory.Module{Directory: ".", ModulePath: "example", Gates: map[string]bool{"api_compatibility": true}}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{module}}, Executor: &recordingExecutor{apiSnapshot: "snapshot"}}
	if err := runner.API(context.Background(), []string{"."}, false); err == nil {
		t.Fatal("API() symlink baseline error = nil")
	}
	second := fixture(t)
	targetDirectory := filepath.Join(second, "target")
	if err := os.Mkdir(targetDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetDirectory, filepath.Join(second, "api")); err != nil {
		t.Fatal(err)
	}
	runner.Root = second
	if err := runner.API(context.Background(), []string{"."}, true); err == nil {
		t.Fatal("API() symlink directory error = nil")
	}
}

func TestAPISkipsDisabledModulesAndRejectsUnknownSelection(t *testing.T) {
	executor := &recordingExecutor{}
	var output bytes.Buffer
	runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: "."}}}, Executor: executor, Output: &output}
	if err := runner.API(context.Background(), []string{"."}, false); err != nil || len(executor.commands) != 0 {
		t.Fatalf("API() skip = %#v, %v", executor.commands, err)
	}
	if !strings.Contains(output.String(), "not applicable") {
		t.Fatalf("API() skip output = %q", output.String())
	}
	if err := runner.API(context.Background(), []string{"missing"}, false); err == nil {
		t.Fatal("API() unknown module error = nil")
	}
}

func TestCheckRunsSecurityTools(t *testing.T) {
	root := fixture(t)
	task := t.TempDir()
	executor := &recordingExecutor{task: task}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".", ModulePath: "github.com/acme/example", Gates: map[string]bool{"security": true},
	}}}, Executor: executor}
	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	want := []string{
		"git -C <repository-root> for-each-ref --format=%(refname)",
		"git -C <repository-root> cat-file --batch-all-objects --batch-check=%(objectsize)",
		"git -C <repository-root> bundle create - --all",
		"git init --quiet --template=<gitleaks-template> -- <gitleaks-history>",
		"git -C <gitleaks-history> fetch --quiet --force --no-recurse-submodules <gitleaks-history-bundle> +refs/*:refs/golib-source/*",
		"go build -mod=mod -o <gitleaks> github.com/zricethezav/gitleaks/v8",
		"<gitleaks> git . --config <generated-gitleaks-config> --log-opts=--all --root --pretty=medium --date=default --no-decorate --no-show-signature --no-abbrev-commit --no-color --src-prefix=a/ --dst-prefix=b/ --no-relative --no-ext-diff --no-textconv --inter-hunk-context=0 --submodule=short --ignore-gitleaks-allow --gitleaks-ignore-path <gitleaks-ignore-root> --no-banner --redact --exit-code=42 --report-format=template --report-path=- --report-template <generated-gitleaks-metadata-template>",
		"<gitleaks> dir . --config <generated-gitleaks-config> --ignore-gitleaks-allow --gitleaks-ignore-path <gitleaks-ignore-root> --no-banner --redact --exit-code=42 --report-format=template --report-path=- --report-template <generated-gitleaks-metadata-template>",
		"go run golang.org/x/vuln/cmd/govulncheck@v1.6.0 ./...",
		"go list -json=Dir ./...",
		"go build -mod=mod -o <gosec> github.com/securego/gosec/v2/cmd/gosec",
		"<gosec> -fmt=json -nosec-require-rules -nosec-require-justification ./",
		"go build -mod=mod -o <golib-analysis> github.com/faustbrian/go-analysis/cmd/golib-analysis",
		"<golib-analysis> check -config <generated-analysis-config> -root " + filepath.Clean(root) + " ./...",
		"go run github.com/google/go-licenses/v2@v2.0.1 check ./... --ignore github.com/acme/example",
		"go run github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@v1.12.0 mod -json -licenses -type library -noserial -notimestamp -output - .",
		"gofmt -l -- example.go",
		"go mod tidy -diff",
	}
	if !reflect.DeepEqual(executor.commands, want) {
		t.Fatalf("commands = %#v, want %#v", executor.commands, want)
	}
	if strings.Contains(executor.secretConfig, `title = "fixture"`) ||
		!strings.Contains(executor.secretConfig, `paths = ['''^\.golib-tooling(?:/|$)''']`) ||
		!strings.Contains(executor.secretConfig, `targetRules = ["generic-api-key"]`) ||
		!strings.Contains(executor.secretConfig, `regexes = ['''^v0\.0\.0-[0-9]{14}-[0-9a-f]{12}$''']`) ||
		!strings.Contains(executor.secretConfig, `'''^internal/gates/api\.go$'''`) ||
		!strings.Contains(executor.secretConfig, `paths = ['''^\.golib/versions\.env$''']`) ||
		!strings.Contains(executor.secretConfig, `regexTarget = "line"`) ||
		!strings.Contains(executor.secretConfig, `paths = ['''^(?:\.golib/package\.mk|verification/package\.mk|Makefile)$''']`) ||
		!strings.Contains(executor.secretConfig, `regexes = ['''^\n?APIDIFF_VERSION[ \t]*[?:]=[ \t]*v0\.0\.0-[0-9]{14}-[0-9a-f]{12}[ \t]*$''']`) ||
		!strings.Contains(executor.secretConfig, `targetRules = ["stripe-access-token"]`) ||
		!strings.Contains(executor.secretConfig, `regexTarget = "secret"`) ||
		!strings.Contains(executor.secretConfig, `regexes = ['''^sk_test_0123456789abcdefghijklmnopqrstuv$''']`) ||
		!strings.Contains(executor.secretConfig, `paths = ['''^internal/inventory/inventory_test\.go$''']`) {
		t.Fatalf("gitleaks config = %q", executor.secretConfig)
	}
	if !strings.Contains(executor.analysisConfig, "security/no-unsafe") ||
		!strings.Contains(executor.analysisConfig, "status: blocking") ||
		!strings.Contains(executor.analysisConfig, "promotion:") {
		t.Fatalf("analysis config = %q", executor.analysisConfig)
	}
	if executor.secretConfigPath == filepath.Join(root, ".gitleaks.toml") ||
		!strings.HasPrefix(executor.secretConfigPath, task+string(filepath.Separator)) {
		t.Fatalf("gitleaks config path = %q", executor.secretConfigPath)
	}
	if _, err := os.Stat(executor.secretConfigPath); !os.IsNotExist(err) {
		t.Fatalf("temporary gitleaks config remains: %v", err)
	}
}

func TestCheckAndLocalRejectInvalidSecuritySuppressionsBeforeScanners(t *testing.T) {
	for _, caller := range []string{"check", "local"} {
		for _, test := range []struct {
			comment string
			want    string
		}{
			{"//#nosec", "exact rule IDs"},
			{"//gosec:disable G304", "reason after --"},
			{"//#nosecG304", "reason after --"},
			{"//#nosec G304 ---", "reason after --"},
			{"//nolint:govet, gosec", "inline reason"},
			{"//nolint: gosec", "inline reason"},
			{"//nolint: GOSEC", "inline reason"},
		} {
			t.Run(caller+" "+test.comment, func(t *testing.T) {
				root := fixture(t)
				write(t, filepath.Join(root, "example.go"), "package example\n"+test.comment+"\nfunc Value() int { return 1 }\n")
				executor := &recordingExecutor{task: t.TempDir()}
				var output bytes.Buffer
				runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
					Directory: ".", ModulePath: "example", Gates: map[string]bool{"lint": true, "security": true},
				}}}, Executor: executor, Output: &output}
				var err error
				if caller == "check" {
					err = runner.Check(context.Background(), []string{"."})
				} else {
					err = runner.Local(context.Background(), []string{"."})
				}
				if err == nil || !strings.Contains(err.Error(), "example.go:2:") || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("%s error = %v", caller, err)
				}
				if len(executor.commands) != 0 {
					t.Fatalf("%s commands after suppression failure = %#v, want none", caller, executor.commands)
				}
				if got := output.String(); !strings.HasSuffix(got, "[.] security-suppressions\n") {
					t.Fatalf("%s security output = %q", caller, got)
				}
			})
		}
	}
}

func TestCheckIgnoresRepositoryOwnedPackagesDuringNestedModuleLicenseAudit(t *testing.T) {
	root := fixture(t)
	executor := &recordingExecutor{task: t.TempDir()}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{
		Repository: "github.com/acme/example",
		Modules: []inventory.Module{
			{Directory: ".", ModulePath: "github.com/acme/example"},
			{Directory: "nested", ModulePath: "github.com/acme/example/nested", Gates: map[string]bool{"security": true}},
		},
	}, Executor: executor}
	if err := runner.Check(context.Background(), []string{"nested"}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	want := "go run github.com/google/go-licenses/v2@v2.0.1 check ./... --ignore github.com/acme/example"
	if !slices.Contains(executor.commands, want) {
		t.Fatalf("commands = %#v, want %q", executor.commands, want)
	}
}

func TestCheckDoesNotWidenLicenseIgnoreBeyondRepositoryOwnership(t *testing.T) {
	for _, test := range []struct {
		name       string
		repository string
		module     string
	}{
		{"empty repository", "", "github.com/acme/example/nested"},
		{"unrelated repository", "github.com/acme/other", "github.com/acme/example/nested"},
		{"lookalike repository", "github.com/acme/example", "github.com/acme/example-other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			executor := &recordingExecutor{task: t.TempDir()}
			runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{
				Repository: test.repository,
				Modules: []inventory.Module{{
					Directory: "nested", ModulePath: test.module, Gates: map[string]bool{"security": true},
				}},
			}, Executor: executor}
			if err := runner.Check(context.Background(), []string{"nested"}); err != nil {
				t.Fatalf("Check() error = %v", err)
			}
			want := "go run github.com/google/go-licenses/v2@v2.0.1 check ./... --ignore " + test.module
			if !slices.Contains(executor.commands, want) {
				t.Fatalf("commands = %#v, want %q", executor.commands, want)
			}
		})
	}
}

func TestLintFloorFindingsBlockCheckAndLocal(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(map[bool]string{false: "check", true: "local"}[local], func(t *testing.T) {
			executor := &floorFailingExecutor{task: t.TempDir()}
			var output bytes.Buffer
			runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{Modules: []inventory.Module{{
				Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true},
			}}}, Executor: executor, Output: &output}
			var err error
			if local {
				err = runner.Local(context.Background(), []string{"."})
			} else {
				err = runner.Check(context.Background(), []string{"."})
			}
			if err == nil || !strings.Contains(err.Error(), ". lint-floor: findings: nil flow") {
				t.Fatalf("error = %v, want blocking lint-floor failure", err)
			}
			if !strings.Contains(output.String(), "[.] lint-floor\n[.] lint-floor findings\n") || strings.Contains(output.String(), "advisory") {
				t.Fatalf("output = %q", output.String())
			}
			if !strings.Contains(executor.lintFloorConfig, `nil-flow = "error"`) || !strings.Contains(executor.lintFloorConfig, `path = ".glippy-baseline.json"`) {
				t.Fatalf("floor configuration is not the canonical policy: %s", executor.lintFloorConfig)
			}
		})
	}
}

func TestLintFloorRunsAfterEveryModuleAndReportsEachResult(t *testing.T) {
	root := fixture(t)
	write(t, filepath.Join(root, "nested", "go.mod"), "module example.com/nested\n\ngo 1.27.0\n")
	write(t, filepath.Join(root, "nested", "nested.go"), "package nested\n")
	executor := &floorFailingExecutor{task: t.TempDir(), failDirectory: root}
	var output bytes.Buffer
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{
		{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}},
		{Directory: "nested", ModulePath: "example.com/nested", Gates: map[string]bool{"lint": true}},
	}}, Executor: executor, Output: &output}
	err := runner.Check(context.Background(), []string{".", "nested"})
	if err == nil || !strings.Contains(err.Error(), ". lint-floor: findings: nil flow") || strings.Contains(err.Error(), "nested lint-floor") {
		t.Fatalf("error = %v, want only the root module's floor findings", err)
	}
	log := output.String()
	floor := strings.Index(log, "[.] lint-floor\n")
	if floor < 0 || floor < strings.LastIndex(log, "[nested] vet\n") {
		t.Fatalf("floor did not run after every module's other gates:\n%s", log)
	}
	if !strings.Contains(log, "[.] lint-floor findings\n") || !strings.Contains(log, "[nested] lint-floor\n[nested] lint-floor passed\n") || strings.Contains(log, "[nested] lint-floor findings") {
		t.Fatalf("floor results were not reported per module:\n%s", log)
	}
	builds := 0
	for _, command := range executor.commands {
		if strings.HasPrefix(command, "go build -mod=mod -o <glippy>") {
			builds++
		}
	}
	if builds != 1 {
		t.Fatalf("floor tool built %d times, want once per pass", builds)
	}
}

func TestLintFloorToolFailuresStopThePassWithoutReportingFindings(t *testing.T) {
	for name, code := range map[string]int{"type errors": 2, "invalid configuration": 3, "internal failure": 6, "interrupted": 130} {
		t.Run(name, func(t *testing.T) {
			root := fixture(t)
			write(t, filepath.Join(root, "nested", "go.mod"), "module example.com/nested\n\ngo 1.27.0\n")
			write(t, filepath.Join(root, "nested", "nested.go"), "package nested\n")
			executor := &floorFailingExecutor{task: t.TempDir(), failDirectory: root, code: code}
			var output bytes.Buffer
			runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{
				{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}},
				{Directory: "nested", ModulePath: "example.com/nested", Gates: map[string]bool{"lint": true}},
			}}, Executor: executor, Output: &output}
			err := runner.Local(context.Background(), []string{".", "nested"})
			if err == nil || !strings.Contains(err.Error(), ". lint-floor: tool failure: nil flow") || strings.Contains(err.Error(), "findings") {
				t.Fatalf("error = %v, want a tool failure", err)
			}
			if !strings.Contains(output.String(), "[.] lint-floor failed\n") || strings.Contains(output.String(), "lint-floor findings") || strings.Contains(output.String(), "[nested] lint-floor\n") {
				t.Fatalf("tool failure was reported as findings or did not stop the pass:\n%s", output.String())
			}
		})
	}
}

func TestLintFloorFollowsLintGate(t *testing.T) {
	executor := &recordingExecutor{task: t.TempDir()}
	runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": false},
	}}}, Executor: executor, Output: io.Discard}
	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	for _, command := range executor.commands {
		if strings.Contains(command, "glippy") {
			t.Fatalf("disabled lint gate ran %q", command)
		}
	}
}

// floorFailingExecutor reports a finding only from the floor analysis, so the
// test proves that floor findings, and not an earlier gate, stop the run.
type floorFailingExecutor struct {
	recordingExecutor
	// failDirectory limits findings to one module; empty fails every module.
	failDirectory string
	// code is the floor exit status; zero means glippy's findings status 1.
	code int
}

func (executor *floorFailingExecutor) exitCode() int {
	if executor.code == 0 {
		return 1
	}
	return executor.code
}

type floorExit struct {
	error
	code int
}

func (exit floorExit) ExitCode() int { return exit.code }

func (executor *floorFailingExecutor) Run(ctx context.Context, command gates.Command) error {
	if err := executor.recordingExecutor.Run(ctx, command); err != nil {
		return err
	}
	if filepath.Base(command.Name) == "glippy" && (executor.failDirectory == "" || command.Dir == executor.failDirectory) {
		return floorExit{error: errors.New("nil flow"), code: executor.exitCode()}
	}
	return nil
}

func TestCheckStopsAtAnalyzerAndSecurityFailures(t *testing.T) {
	tests := []struct {
		name      string
		gates     map[string]bool
		failureAt int
	}{
		{"vet", map[string]bool{"lint": true}, 2},
		{"lint-floor download", map[string]bool{"lint": true}, 3},
		{"lint-floor build", map[string]bool{"lint": true}, 4},
		{"lint-floor analysis", map[string]bool{"lint": true}, 5},
		{"vulnerability", map[string]bool{"security": true}, 7},
		{"package discovery", map[string]bool{"security": true}, 8},
		{"gosec build", map[string]bool{"security": true}, 9},
		{"gosec analysis", map[string]bool{"security": true}, 10},
		{"owned analysis build", map[string]bool{"security": true}, 11},
		{"owned analysis execution", map[string]bool{"security": true}, 12},
		{"secrets history", map[string]bool{"security": true}, 5},
		{"secrets tree", map[string]bool{"security": true}, 6},
		{"licenses", map[string]bool{"security": true}, 13},
		{"SBOM", map[string]bool{"security": true}, 14},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			failure := errors.New("failed")
			executor := &recordingExecutor{failureAt: test.failureAt, failure: failure, task: t.TempDir()}
			runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: ".", Gates: test.gates}}}, Executor: executor}
			if err := runner.Check(context.Background(), []string{"."}); !errors.Is(err, failure) {
				t.Fatalf("Check() error = %v", err)
			}
		})
	}
}

func TestCheckStopsAtCoverageAndTypedOperationFailures(t *testing.T) {
	failure := errors.New("failed")
	tests := []struct {
		name      string
		module    inventory.Module
		policy    config.Config
		failureAt int
	}{
		{"coverage", inventory.Module{Directory: ".", Gates: map[string]bool{"coverage": true}, Packages: []inventory.Package{{ImportPath: "example", CoverageRequired: true}}}, config.Config{}, 2},
		{"test operation", inventory.Module{Directory: ".", Gates: map[string]bool{"tests": true}}, config.Config{Operations: []config.Operation{{Module: ".", Gate: "test", Steps: []config.Step{{Type: "go-test", Packages: []string{"."}, Count: 1, Timeout: "1m"}}}}}, 3},
		{"fuzz operation", inventory.Module{Directory: "."}, config.Config{Operations: []config.Operation{{Module: ".", Gate: "fuzz", Steps: []config.Step{{Type: "go-test", Packages: []string{"."}, Count: 1, Timeout: "1m"}}}}}, 2},
		{"api operation", inventory.Module{Directory: ".", Gates: map[string]bool{"api_compatibility": true}}, config.Config{Operations: []config.Operation{{Module: ".", Gate: "api", Steps: []config.Step{{Type: "go-test", Packages: []string{"."}, Count: 1, Timeout: "1m"}}}}}, 2},
		{"operation", inventory.Module{Directory: "."}, config.Config{Operations: []config.Operation{{Module: ".", Gate: "conformance", Steps: []config.Step{{Type: "go-test", Packages: []string{"."}, Count: 1, Timeout: "1m"}}}}}, 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			executor := &recordingExecutor{failureAt: test.failureAt, failure: failure}
			runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{Modules: []inventory.Module{test.module}}, Policy: test.policy, Executor: executor}
			if err := runner.Check(context.Background(), []string{"."}); !errors.Is(err, failure) {
				t.Fatalf("Check() error = %v", err)
			}
		})
	}
}

func TestCheckAppliesModuleTestTagsAndSkipsDisabledGates(t *testing.T) {
	root := fixture(t)
	executor := &recordingExecutor{}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{
		Directory: "nested", TestTags: []string{"integration", "postgres"},
		Gates: map[string]bool{"tests": true},
	}}}, Executor: executor}

	if err := runner.Check(context.Background(), []string{"nested"}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	want := []string{
		"gofmt -l -- example.go",
		"go mod tidy -diff",
		"go test -tags=integration,postgres ./... -count=1 -timeout=20m",
	}
	if !reflect.DeepEqual(executor.commands, want) {
		t.Fatalf("commands = %#v, want %#v", executor.commands, want)
	}
}

func TestCheckRejectsUnknownSelectionAndStopsAtFailure(t *testing.T) {
	root := fixture(t)
	failure := errors.New("failed")
	executor := &recordingExecutor{failureAt: 2, failure: failure}
	runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: ".", Gates: map[string]bool{"tests": true}}}}, Executor: executor}

	if err := runner.Check(context.Background(), []string{"missing"}); err == nil || !strings.Contains(err.Error(), "unknown module") {
		t.Fatalf("Check() unknown error = %v", err)
	}
	if err := runner.Check(context.Background(), []string{"."}); !errors.Is(err, failure) {
		t.Fatalf("Check() failure = %v", err)
	}
	if len(executor.commands) != 3 {
		t.Fatalf("executed %d commands after failure", len(executor.commands))
	}
}

func TestCheckStopsAtExternalGateFailures(t *testing.T) {
	tests := []struct {
		name      string
		gates     map[string]bool
		failureAt int
	}{
		{"format", map[string]bool{}, 0},
		{"tidy", map[string]bool{}, 1},
		{"vet", map[string]bool{"lint": true}, 2},
		{"race", map[string]bool{"tests": true, "race": true}, 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			failure := errors.New("failed")
			executor := &recordingExecutor{failureAt: test.failureAt, failure: failure}
			runner := gates.Runner{Root: fixture(t), Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: ".", Gates: test.gates}}}, Executor: executor}
			if err := runner.Check(context.Background(), []string{"."}); !errors.Is(err, failure) {
				t.Fatalf("Check() error = %v", err)
			}
		})
	}
}

func TestCheckRejectsUnformattedAndUnsafeSources(t *testing.T) {
	tests := map[string]string{
		"unformatted":   "package example\nfunc Value( )int{return 1}\n",
		"unsafe import": "package example\n\nimport \"unsafe\"\n\nvar _ = unsafe.Sizeof(0)\n",
		"cgo":           "package example\n\nimport \"C\"\n",
		"linkname":      "package example\n\n//go:linkname local target\nfunc local()\n",
	}
	for name, source := range tests {
		t.Run(name, func(t *testing.T) {
			root := fixture(t)
			write(t, filepath.Join(root, "unsafe.go"), source)
			formatOutput := ""
			if name == "unformatted" {
				formatOutput = "unsafe.go\n"
			}
			runner := gates.Runner{Root: root, Catalog: inventory.Inventory{Modules: []inventory.Module{{Directory: "."}}}, Executor: &recordingExecutor{formatOutput: formatOutput}}
			if err := runner.Check(context.Background(), []string{"."}); err == nil {
				t.Fatal("Check() error = nil")
			}
		})
	}
}

func TestCheckIgnoresNonPackageGoSources(t *testing.T) {
	root := fixture(t)
	for _, directory := range []string{"testdata", ".golib-tooling", ".verification", "_scratch"} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, directory, "fixture.go"), "package fixture\n\nimport \"unsafe\"\n\nvar _=unsafe.Sizeof(0)\n")
	}
	executor := &recordingExecutor{}
	runner := gates.Runner{
		Root:     root,
		Catalog:  inventory.Inventory{Modules: []inventory.Module{{Directory: "."}}},
		Executor: executor,
	}

	if err := runner.Check(context.Background(), []string{"."}); err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if len(executor.commands) == 0 || strings.Contains(executor.commands[0], "fixture.go") {
		t.Fatalf("format command includes non-package Go source: %#v", executor.commands)
	}
}

func TestCheckDelegatesFormattingToActiveToolchain(t *testing.T) {
	root := fixture(t)
	executor := &recordingExecutor{formatOutput: "example.go\n"}
	runner := gates.Runner{
		Root: root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{{
			Directory: ".",
		}}},
		Executor: executor,
	}

	if err := runner.Check(context.Background(), []string{"."}); err == nil || !strings.Contains(err.Error(), "unformatted Go file: example.go") {
		t.Fatalf("Check() error = %v", err)
	}
	if len(executor.commands) != 1 || !strings.HasPrefix(executor.commands[0], "gofmt -l ") {
		t.Fatalf("format commands = %#v", executor.commands)
	}
}

func TestCheckRejectsExcessiveFormatterOutput(t *testing.T) {
	root := fixture(t)
	executor := &recordingExecutor{formatOutput: strings.Repeat("x", (4<<20)+1)}
	runner := gates.Runner{
		Root: root,
		Catalog: inventory.Inventory{Modules: []inventory.Module{{
			Directory: ".",
		}}},
		Executor: executor,
	}

	if err := runner.Check(context.Background(), []string{"."}); err == nil || !strings.Contains(err.Error(), "gofmt output exceeds limit") {
		t.Fatalf("Check() error = %v", err)
	}
}

type recordingExecutor struct {
	commands           []string
	failureAt          int
	failure            error
	coverageProfile    string
	coverageProfiles   map[string]string
	coveragePaths      []string
	apiSnapshot        string
	apiReport          string
	formatOutput       string
	secretConfig       string
	secretConfigPath   string
	analysisConfig     string
	analysisConfigPath string
	lintFloorConfig    string
	task               string
}

const validCycloneDX = `{"bomFormat":"CycloneDX","specVersion":"1.6"}`

func successfulSpelling(context.Context, string) error { return nil }
func successfulLinks(context.Context, string) error    { return nil }

func (executor *recordingExecutor) Run(_ context.Context, command gates.Command) error {
	arguments := slices.Clone(command.Args)
	name := command.Name
	switch filepath.Base(name) {
	case "gosec", "golib-analysis", "glippy", "gitleaks":
		name = "<" + filepath.Base(name) + ">"
	}
	if name == "<glippy>" {
		for index, argument := range arguments {
			path, found := strings.CutPrefix(argument, "--config=")
			if !found {
				continue
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			executor.lintFloorConfig = string(content)
			arguments[index] = "--config=<generated-lint-floor-config>"
		}
	}
	if name == "go" && len(arguments) == 5 && arguments[0] == "build" {
		arguments[3] = "<" + filepath.Base(arguments[3]) + ">"
	}
	if command.Name == "git" && len(arguments) >= 3 && (arguments[2] == "for-each-ref" || arguments[2] == "cat-file") {
		arguments[1] = "<repository-root>"
		value := "refs/heads/main\n"
		if arguments[2] == "cat-file" {
			value = "1\n"
		}
		_, _ = io.WriteString(command.Stdout, value)
	}
	if command.Name == "git" && len(arguments) == 6 && arguments[0] == "-C" && arguments[2] == "bundle" {
		arguments[1] = "<repository-root>"
	}
	if command.Name == "git" && len(arguments) == 5 && slices.Equal(arguments[:2], []string{"init", "--quiet"}) && strings.HasPrefix(arguments[2], "--template=") && arguments[3] == "--" {
		arguments[2] = "--template=<gitleaks-template>"
		arguments[4] = "<gitleaks-history>"
	}
	if command.Name == "git" && len(arguments) == 8 && arguments[0] == "-C" && arguments[2] == "fetch" {
		arguments[1] = "<gitleaks-history>"
		arguments[6] = "<gitleaks-history-bundle>"
	}
	if name == "<gitleaks>" {
		for index, argument := range arguments {
			if argument == "--report-template" && index+1 < len(arguments) {
				arguments[index+1] = "<generated-gitleaks-metadata-template>"
			}
			switch filepath.Base(argument) {
			case "history":
				arguments[index] = "<gitleaks-history>"
			case "current":
				arguments[index] = "<gitleaks-tree>"
			case "ignore":
				arguments[index] = "<gitleaks-ignore-root>"
			}
			if argument != "--config" || index+1 >= len(arguments) {
				continue
			}
			executor.secretConfigPath = arguments[index+1]
			content, err := os.ReadFile(executor.secretConfigPath)
			if err != nil {
				return err
			}
			executor.secretConfig = string(content)
			arguments[index+1] = "<generated-gitleaks-config>"
		}
	}
	if name == "<golib-analysis>" {
		for index, argument := range arguments {
			if argument != "-config" || index+1 >= len(arguments) {
				continue
			}
			executor.analysisConfigPath = arguments[index+1]
			content, err := os.ReadFile(executor.analysisConfigPath)
			if err != nil {
				return err
			}
			executor.analysisConfig = string(content)
			arguments[index+1] = "<generated-analysis-config>"
		}
	}
	executor.commands = append(executor.commands, strings.Join(append([]string{name}, arguments...), " "))
	if command.Name == "go" && slices.Equal(command.Args, []string{"list", "-json=Dir", "./..."}) {
		encoded, err := json.Marshal(map[string]string{"Dir": command.Dir})
		if err != nil {
			return err
		}
		if _, err := command.Stdout.Write(encoded); err != nil {
			return err
		}
	}
	if command.Name == "gofmt" && command.Stdout != nil {
		_, _ = command.Stdout.Write([]byte(executor.formatOutput))
	}
	if strings.Contains(strings.Join(command.Args, " "), "cyclonedx-gomod") && command.Stdout != nil {
		_, _ = io.WriteString(command.Stdout, validCycloneDX)
	}
	coverageProfile := executor.coverageProfile
	for _, argument := range command.Args {
		if target, found := strings.CutPrefix(argument, "-coverpkg="); found {
			if profile, exists := executor.coverageProfiles[target]; exists {
				coverageProfile = profile
			}
		}
	}
	for _, argument := range command.Args {
		if profile, found := strings.CutPrefix(argument, "-coverprofile="); found {
			executor.coveragePaths = append(executor.coveragePaths, profile)
			if err := os.WriteFile(profile, []byte(coverageProfile), 0o600); err != nil {
				return err
			}
		}
	}
	for index, argument := range command.Args {
		if argument == "-w" && index+1 < len(command.Args) {
			if err := os.WriteFile(command.Args[index+1], []byte(executor.apiSnapshot), 0o600); err != nil {
				return err
			}
		}
		if argument == "-incompatible" && command.Stdout != nil {
			_, _ = io.WriteString(command.Stdout, executor.apiReport)
		}
	}
	if len(command.Args) >= 2 && command.Args[0] == "doc" && command.Stdout != nil {
		_, _ = io.WriteString(command.Stdout, executor.apiSnapshot)
	}
	if executor.failure != nil && len(executor.commands)-1 == executor.failureAt {
		return executor.failure
	}
	return nil
}

func (executor *recordingExecutor) TemporaryDirectory() string { return executor.task }

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "go.mod"), "module example\n\ngo 1.27.0\n")
	write(t, filepath.Join(root, "example.go"), "package example\n\nfunc Value() int { return 1 }\n")
	write(t, filepath.Join(root, ".gitleaks.toml"), "title = \"fixture\"\n[extend]\nuseDefault = true\n")
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "nested", "go.mod"), "module example/nested\n\ngo 1.27.0\n")
	write(t, filepath.Join(root, "nested", "example.go"), "package nested\n\nfunc Value() int { return 1 }\n")
	write(t, filepath.Join(root, ".glippy-baseline.json"), "{}\n")
	write(t, filepath.Join(root, "nested", ".glippy-baseline.json"), "{}\n")
	return root
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
