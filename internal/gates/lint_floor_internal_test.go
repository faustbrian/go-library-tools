package gates

import (
	"bytes"
	"context"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
	"go.yaml.in/yaml/v3"
)

type lintFloorDocument struct {
	Version string `yaml:"version"`
	Run     struct {
		Timeout string `yaml:"timeout"`
		Tests   bool   `yaml:"tests"`
	} `yaml:"run"`
	Linters struct {
		Default  string   `yaml:"default"`
		Enable   []string `yaml:"enable"`
		Disable  []string `yaml:"disable"`
		Settings struct {
			Exhaustive struct {
				Check                      []string `yaml:"check"`
				DefaultSignifiesExhaustive *bool    `yaml:"default-signifies-exhaustive"`
			} `yaml:"exhaustive"`
			Gochecksumtype struct {
				DefaultSignifiesExhaustive *bool `yaml:"default-signifies-exhaustive"`
			} `yaml:"gochecksumtype"`
			Nolintlint struct {
				RequireSpecific    bool `yaml:"require-specific"`
				RequireExplanation bool `yaml:"require-explanation"`
			} `yaml:"nolintlint"`
			Govet struct {
				EnableAll bool     `yaml:"enable-all"`
				Disable   []string `yaml:"disable"`
			} `yaml:"govet"`
			Custom map[string]struct {
				Type        string            `yaml:"type"`
				Description string            `yaml:"description"`
				Settings    map[string]string `yaml:"settings"`
			} `yaml:"custom"`
		} `yaml:"settings"`
		Exclusions struct {
			Generated string   `yaml:"generated"`
			Presets   []string `yaml:"presets"`
			Rules     []struct {
				Path    string   `yaml:"path"`
				Text    string   `yaml:"text"`
				Linters []string `yaml:"linters"`
			} `yaml:"rules"`
			Paths []string `yaml:"paths"`
		} `yaml:"exclusions"`
	} `yaml:"linters"`
	Issues struct {
		MaxIssuesPerLinter *int   `yaml:"max-issues-per-linter"`
		MaxSameIssues      *int   `yaml:"max-same-issues"`
		NewFromRev         string `yaml:"new-from-rev"`
	} `yaml:"issues"`
}

func decodeLintFloor(t *testing.T, modulePath string) lintFloorDocument {
	t.Helper()
	rendered, err := lintFloorConfiguration(modulePath)
	if err != nil {
		t.Fatalf("lintFloorConfiguration() error = %v", err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(rendered))
	decoder.KnownFields(true)
	var document lintFloorDocument
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("decode floor: %v", err)
	}
	return document
}

func TestLintFloorContainsMonoFloorStrictExhaustiveSumTypesAndNilAway(t *testing.T) {
	document := decodeLintFloor(t, "github.com/faustbrian/go-clock")
	if document.Version != "2" || document.Linters.Default != "none" || len(document.Linters.Disable) != 0 {
		t.Fatalf("floor must be an explicit v2 linter list: %+v", document.Linters)
	}
	// The Mono fleet floor in shipitfi/mono tools/go/golangci.yml.
	mono := []string{"bodyclose", "contextcheck", "errcheck", "errorlint", "gosec", "govet", "ineffassign", "noctx", "nolintlint", "staticcheck", "unused"}
	for _, linter := range append(mono, "exhaustive", "gochecksumtype", "nilaway") {
		if !slices.Contains(document.Linters.Enable, linter) {
			t.Errorf("floor does not enable %s", linter)
		}
	}
	exhaustive := document.Linters.Settings.Exhaustive
	if exhaustive.DefaultSignifiesExhaustive == nil || *exhaustive.DefaultSignifiesExhaustive || !slices.Equal(exhaustive.Check, []string{"switch", "map"}) {
		t.Errorf("exhaustive is not strict: %+v", exhaustive)
	}
	if sumType := document.Linters.Settings.Gochecksumtype; sumType.DefaultSignifiesExhaustive == nil || *sumType.DefaultSignifiesExhaustive {
		t.Errorf("gochecksumtype is not strict: %+v", sumType)
	}
	govet := document.Linters.Settings.Govet
	if !govet.EnableAll || !slices.Equal(govet.Disable, []string{"fieldalignment", "shadow"}) {
		t.Errorf("govet must enable all analyzers except fieldalignment and shadow: %+v", govet)
	}
	// A bare or unexplained //nolint would otherwise silence every floor linter.
	if nolint := document.Linters.Settings.Nolintlint; !nolint.RequireSpecific || !nolint.RequireExplanation {
		t.Errorf("nolintlint must require named linters and an explanation: %+v", nolint)
	}
	nilaway, exists := document.Linters.Settings.Custom["nilaway"]
	if !exists || nilaway.Type != "module" || nilaway.Settings["include-pkgs"] != "github.com/faustbrian/go-clock" || len(nilaway.Settings) != 1 {
		t.Errorf("NilAway must be the module plugin scoped to the checked module: %+v", nilaway)
	}
	// No baseline, path exclusion or truncation may hide findings.
	if len(document.Linters.Exclusions.Paths) != 0 || document.Issues.NewFromRev != "" {
		t.Error("floor must not exclude paths or report only new issues")
	}
	if document.Issues.MaxIssuesPerLinter == nil || *document.Issues.MaxIssuesPerLinter != 0 || document.Issues.MaxSameIssues == nil || *document.Issues.MaxSameIssues != 0 {
		t.Error("floor must report every issue")
	}
	monoTestRule, nilawayDirectiveRule := false, false
	for _, rule := range document.Linters.Exclusions.Rules {
		switch {
		case rule.Path == `_test\.go` && rule.Text == "" && slices.Equal(rule.Linters, []string{"bodyclose", "errcheck", "gosec"}):
			monoTestRule = true
		case rule.Path == "" && rule.Text == `is unused for linter "nilaway"$` && slices.Equal(rule.Linters, []string{"nolintlint"}):
			nilawayDirectiveRule = true
		default:
			t.Errorf("unexpected exclusion beyond the Mono test-file rule and the NilAway directive rule: %+v", rule)
		}
	}
	if !monoTestRule || !nilawayDirectiveRule || len(document.Linters.Exclusions.Rules) != 2 {
		t.Errorf("floor exclusions = %+v", document.Linters.Exclusions.Rules)
	}
}

func TestLintFloorConfigurationRejectsUnsafeModulePaths(t *testing.T) {
	for _, path := range []string{"", "example.com/a\"b", "example.com/a\\b", "example.com/a\nb", "../escape", "example.com/a b"} {
		if _, err := lintFloorConfiguration(path); err == nil {
			t.Errorf("lintFloorConfiguration(%q) accepted an unsafe module path", path)
		}
	}
}

func TestLintFloorBuildsPinnedGolangCILintWithNilAwayPlugin(t *testing.T) {
	root, task := t.TempDir(), t.TempDir()
	var manifest, source []byte
	var analyzed bool
	executor := workspaceExecutor{directory: task, run: func(ctx context.Context, command Command) error {
		if len(command.Args) > 0 && command.Args[0] == "build" {
			if !strings.HasPrefix(command.Dir, task+string(filepath.Separator)) || command.Env["GOWORK"] != "off" || command.Env["GOFLAGS"] != "" {
				t.Fatal("floor tool build escaped its owned workspace")
			}
			if !slices.Equal(command.Args[:2], []string{"build", "-mod=mod"}) || command.Args[len(command.Args)-1] != "." {
				t.Fatalf("floor build arguments = %q", command.Args)
			}
			var err error
			if manifest, err = os.ReadFile(filepath.Join(command.Dir, "go.mod")); err != nil {
				return err
			}
			if source, err = os.ReadFile(filepath.Join(command.Dir, "main.go")); err != nil {
				return err
			}
			return nil
		}
		if filepath.Base(command.Name) == lintFloorCompilerTool.name {
			analyzed = true
			if command.Dir != root || command.Env["GOWORK"] != "off" || ctx != t.Context() {
				t.Fatal("floor analysis lost module scope, workspace isolation or context")
			}
		}
		return nil
	}}
	runner := Runner{Root: root, Executor: executor}
	module := inventory.Module{Directory: ".", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}}
	if err := runner.lintFloor(t.Context(), &bytes.Buffer{}, module, root); err != nil {
		t.Fatalf("lintFloor() error = %v", err)
	}
	for _, requirement := range []string{"github.com/golangci/golangci-lint/v2 " + golangCILintVersion, "go.uber.org/nilaway " + nilAwayPluginVersion, "golang.org/x/tools v0.50.0"} {
		if !bytes.Contains(manifest, []byte(requirement)) {
			t.Errorf("floor build manifest lacks pinned %q:\n%s", requirement, manifest)
		}
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), "main.go", source, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("generated main does not parse: %v", err)
	}
	imports := make([]string, 0, len(parsed.Imports))
	for _, spec := range parsed.Imports {
		imports = append(imports, strings.Trim(spec.Path.Value, `"`))
	}
	if parsed.Name.Name != "main" || !slices.Contains(imports, "go.uber.org/nilaway/cmd/gclplugin") || !slices.Contains(imports, "github.com/golangci/golangci-lint/v2/pkg/commands") {
		t.Fatalf("generated main does not register NilAway with golangci-lint: %s", source)
	}
	if !analyzed {
		t.Fatal("floor analysis did not run")
	}
	if entries, err := os.ReadDir(task); err != nil || len(entries) != 0 {
		t.Fatalf("floor tool or configuration remained after analysis: %v", entries)
	}
}

func TestLintFloorPropagatesBuildFailureAndCleansUp(t *testing.T) {
	task := t.TempDir()
	executor := workspaceExecutor{directory: task, run: func(context.Context, Command) error {
		return errors.New("module download refused")
	}}
	runner := Runner{Root: t.TempDir(), Executor: executor}
	module := inventory.Module{Directory: "nested", ModulePath: "example.com/target", Gates: map[string]bool{"lint": true}}
	err := runner.lintFloor(t.Context(), &bytes.Buffer{}, module, runner.Root)
	if err == nil || !strings.Contains(err.Error(), "nested lint-floor: compiler tool build") {
		t.Fatalf("lintFloor() error = %v", err)
	}
	if entries, err := os.ReadDir(task); err != nil || len(entries) != 0 {
		t.Fatalf("floor artifacts remained after failure: %v", entries)
	}
}

// The real floor over this repository, through the production executor. It
// downloads and builds the pinned floor tool, so it is opt-in.
func TestLintFloorRepositoryIntegration(t *testing.T) {
	if os.Getenv("GOLIB_LINT_FLOOR_REPOSITORY_INTEGRATION") != "1" {
		t.Skip("opt-in current repository lint floor")
	}
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Clean(filepath.Join(directory, "..", ".."))
	executor, cleanup, err := NewProcessExecutor(root, os.Stdout, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	runner := Runner{Root: root, Executor: executor}
	module := inventory.Module{Directory: ".", ModulePath: "github.com/faustbrian/go-library-tools/v2", Gates: map[string]bool{"lint": true}}
	if err := runner.lintFloors(t.Context(), os.Stdout, []inventory.Module{module}); err != nil {
		t.Fatalf("current repository lint floor: %v", err)
	}
}

// sumTypeFixture declares a sealed interface with two variants and uses the
// shared header's find, so only the switch under test can report findings.
const sumTypeFixture = "\n// Value uses find.\nfunc Value() int {\n\tif found := find(true); found != nil {\n\t\treturn found.v\n\t}\n\treturn 0\n}\n\n// Shape is a sealed interface.\n//\n//sumtype:decl\ntype Shape interface{ isShape() }\n\n// Circle is a shape.\ntype Circle struct{ R int }\n\n// Square is a shape.\ntype Square struct{ S int }\n\nfunc (Circle) isShape() {}\nfunc (Square) isShape() {}\n"

// Real floor runs over small modules prove how //nolint directives interact
// with the NilAway plugin. They download and build the pinned floor tool, so
// they are opt-in.
func TestLintFloorNolintDirectivesIntegration(t *testing.T) {
	if os.Getenv("GOLIB_LINT_FLOOR_REPOSITORY_INTEGRATION") != "1" {
		t.Skip("opt-in real lint floor fixtures")
	}
	const header = "// Package probe exercises floor suppressions.\npackage probe\n\nimport \"os\"\n\ntype box struct{ v int }\n\nfunc find(ok bool) *box {\n\tif ok {\n\t\treturn &box{v: 1}\n\t}\n\treturn nil\n}\n\n// Remove keeps os imported.\nfunc Remove() error { return os.Remove(\"x\") }\n"
	for name, test := range map[string]struct {
		source string
		want   string
	}{
		"reasoned nilaway directive on a real finding passes": {
			source: "\n// Value suppresses a real finding.\nfunc Value() int {\n\treturn find(false).v //nolint:nilaway // fixture: deliberate nil flow\n}\n",
		},
		"nilaway directive without a reason fails": {
			source: "\n// Value suppresses a real finding without a reason.\nfunc Value() int {\n\treturn find(false).v //nolint:nilaway\n}\n",
			want:   "directive `//nolint:nilaway` should provide explanation",
		},
		"sealed-interface switch naming every variant passes": {
			source: sumTypeFixture + "\n// Area measures a shape.\nfunc Area(shape Shape) int {\n\tswitch shape := shape.(type) {\n\tcase Circle:\n\t\treturn 3 * shape.R * shape.R\n\tcase Square:\n\t\treturn shape.S * shape.S\n\t}\n\treturn 0\n}\n",
		},
		"sealed-interface switch missing a variant behind a default fails": {
			source: sumTypeFixture + "\n// Area measures a shape.\nfunc Area(shape Shape) int {\n\tswitch shape := shape.(type) {\n\tcase Circle:\n\t\treturn 3 * shape.R * shape.R\n\tdefault:\n\t\treturn 0\n\t}\n}\n",
			want:   "missing cases for Square (gochecksumtype)",
		},
		"unused errcheck directive fails": {
			source: "\n// Value has nothing for errcheck to suppress.\nfunc Value() error {\n\treturn os.Remove(\"y\") //nolint:errcheck // fixture: nothing to suppress\n}\n",
			want:   "is unused for linter \"errcheck\"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for file, content := range map[string]string{"go.mod": "module example.com/probe\n\ngo 1.27.0\n", "probe.go": header + test.source} {
				if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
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
			var output bytes.Buffer
			err = Runner{Root: root, Executor: executor}.lintFloors(t.Context(), &output, []inventory.Module{module})
			if test.want == "" {
				if err != nil || !strings.Contains(output.String(), "[.] lint-floor passed") {
					t.Fatalf("floor rejected a passing fixture: %v\n%s", err, analysis.String())
				}
				return
			}
			if !errors.Is(err, errLintFloorFindings) || !strings.Contains(analysis.String(), test.want) {
				t.Fatalf("floor error = %v, want findings containing %q:\n%s", err, test.want, analysis.String())
			}
		})
	}
}
