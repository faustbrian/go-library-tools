package gates

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
	"golang.org/x/mod/module"
)

// lintFloorPolicy is the canonical Golib static-analysis floor. It is centrally
// reviewed data rather than consumer configuration: every module runs the same
// embedded copy, so no module-owned file can weaken it or drift from it.
//
//go:embed policy/golangci-floor.yml
var lintFloorPolicy string

const (
	lintFloorModulePlaceholder = "__GOLIB_MODULE_PATH__"
	// nilAwayPluginVersion matches the NilAway golangci-lint plugin pinned by
	// the Mono applications, so both fleets report the same nil flows.
	nilAwayPluginVersion = "v0.0.0-20260918162853-acb8859b9031"
)

// lintFloorCompilerTool builds the pinned golangci-lint release together with
// the pinned NilAway module plugin. It replaces `golangci-lint custom`, which
// clones golangci-lint by mutable tag, with a checksum-verified module build.
var lintFloorCompilerTool = compilerTool{
	name: "golangci-lint-floor", module: "github.com/golangci/golangci-lint/v2", version: golangCILintVersion,
	command: ".", plugin: "go.uber.org/nilaway " + nilAwayPluginVersion,
	pluginImport: "go.uber.org/nilaway/cmd/gclplugin",
}

func pluginMain(tool compilerTool) string {
	version := strconv.Quote(strings.TrimPrefix(tool.version, "v"))
	return `package main

import (
	"fmt"
	"os"

	"github.com/golangci/golangci-lint/v2/pkg/commands"
	"github.com/golangci/golangci-lint/v2/pkg/exitcodes"
	_ ` + strconv.Quote(tool.pluginImport) + `
)

func main() {
	info := commands.BuildInfo{Version: ` + version + `, Commit: "golib", Date: "(pinned)", GoVersion: "go1.27.4"}
	if err := commands.Execute(info); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "The command is terminated due to an error: %v\n", err)
		os.Exit(exitcodes.Failure)
	}
}
`
}

// lintFloorConfiguration renders the canonical floor with NilAway scoped to
// one module import path.
func lintFloorConfiguration(modulePath string) (string, error) {
	if err := module.CheckImportPath(modulePath); err != nil {
		return "", fmt.Errorf("lint floor module path: %w", err)
	}
	if strings.ContainsAny(modulePath, "\"\\") {
		return "", fmt.Errorf("lint floor module path contains a quote or backslash: %q", modulePath)
	}
	scope := `include-pkgs: "` + lintFloorModulePlaceholder + `"`
	if strings.Count(lintFloorPolicy, lintFloorModulePlaceholder) != 1 || strings.Count(lintFloorPolicy, scope) != 1 {
		return "", errors.New("lint floor policy must scope NilAway with exactly one include-pkgs placeholder")
	}
	return strings.Replace(lintFloorPolicy, scope, `include-pkgs: "`+modulePath+`"`, 1), nil
}

// errLintFloorFindings marks a completed floor analysis that reported issues:
// golangci-lint exit status 1. Every other analysis failure, such as a rejected
// configuration, a plugin failure (3) or a timeout (4), is a
// tool failure that stops the pass.
var (
	errLintFloorFindings    = errors.New("findings")
	errLintFloorToolFailure = errors.New("tool failure")
)

// golangCILintIssuesExitCode is golangci-lint's exit status for reported issues.
const golangCILintIssuesExitCode = 1

// lintFloors runs the floor for every selected lint-enabled module after all of
// their other gates passed. Findings in one module do not hide another module's
// result. Each run ends with exactly one "[module] lint-floor passed",
// "[module] lint-floor findings" or "[module] lint-floor failed" line, and
// findings are joined. A build, configuration, tool or cancellation failure is
// reported as failed, never as findings, and stops the pass immediately.
func (runner Runner) lintFloors(ctx context.Context, output io.Writer, modules []inventory.Module) (result error) {
	// Build the floor tool once for this pass and remove it afterwards.
	runner.compilerToolBinaries = make(map[compilerTool]string)
	defer func() {
		for _, binary := range runner.compilerToolBinaries {
			if err := os.RemoveAll(filepath.Dir(binary)); err != nil {
				result = errors.Join(result, fmt.Errorf("compiler tool cleanup: %w", err))
			}
		}
	}()
	var findings []error
	for _, selected := range modules {
		if !selected.Gates["lint"] {
			continue
		}
		err := runner.lintFloor(ctx, output, selected, filepath.Join(runner.Root, selected.Directory))
		if err == nil {
			_, _ = fmt.Fprintf(output, "[%s] lint-floor passed\n", selected.Directory)
			continue
		}
		if ctx.Err() != nil || !errors.Is(err, errLintFloorFindings) {
			_, _ = fmt.Fprintf(output, "[%s] lint-floor failed\n", selected.Directory)
			return errors.Join(append(findings, err)...)
		}
		_, _ = fmt.Fprintf(output, "[%s] lint-floor findings\n", selected.Directory)
		findings = append(findings, err)
	}
	return errors.Join(findings...)
}

func (runner Runner) lintFloor(ctx context.Context, output io.Writer, selected inventory.Module, directory string) (result error) {
	if !selected.Gates["lint"] {
		return nil
	}
	return announce(output, selected.Directory, "lint-floor", func() error {
		configuration, err := lintFloorConfiguration(selected.ModulePath)
		if err != nil {
			return fmt.Errorf("%s lint-floor: %w", selected.Directory, err)
		}
		path, cleanup, err := runner.createOwnedPolicy("lint floor", "golangci-floor-*.yml", configuration)
		if err != nil {
			return fmt.Errorf("%s lint-floor: %w", selected.Directory, err)
		}
		defer func() { result = errors.Join(result, cleanup()) }()
		err = runner.withCompilerTool(ctx, lintFloorCompilerTool, func(binary string) error {
			if err := runner.Executor.Run(ctx, Command{
				cacheClass: verifierCache, Name: binary, Dir: directory, Env: map[string]string{"GOWORK": "off"},
				Args: []string{"run", "--config", path, "--allow-parallel-runners", "--timeout=10m", "./..."},
			}); err != nil {
				var status interface{ ExitCode() int }
				if ctx.Err() == nil && errors.As(err, &status) && status.ExitCode() == golangCILintIssuesExitCode {
					return fmt.Errorf("%w: %w", errLintFloorFindings, err)
				}
				return fmt.Errorf("%w: %w", errLintFloorToolFailure, err)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("%s lint-floor: %w", selected.Directory, err)
		}
		return nil
	})
}
