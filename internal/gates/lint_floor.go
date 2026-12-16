package gates

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
)

// lintFloorPolicy is the canonical Golib glippy configuration. It is centrally
// reviewed data rather than consumer configuration: every module runs the same
// embedded copy, so no module-owned file can weaken it or drift from it.
//
//go:embed policy/glippy-floor.toml
var lintFloorPolicy string

const (
	glippyVersion = "v1.14.0"
	// lintBaselineFile is each module's shrink-only glippy baseline, relative to
	// the module directory. The embedded policy names the same path.
	lintBaselineFile = ".glippy-baseline.json"
)

// lintFloorCompilerTool builds the pinned glippy release once per pass from a
// checksum-verified module graph.
var lintFloorCompilerTool = compilerTool{
	name: "glippy", module: "github.com/faustbrian/glippy", version: glippyVersion,
	command: "github.com/faustbrian/glippy/cmd/glippy",
}

// errLintFloorFindings marks a completed floor analysis that reported findings,
// glippy's exit status 1: diagnostics the baseline does not cover, stale or
// expired baseline entries, or suppression problems. Every other analysis
// failure, such as a rejected configuration, a missing baseline or a package
// that does not load, is a tool failure that stops the pass.
var (
	errLintFloorFindings    = errors.New("findings")
	errLintFloorToolFailure = errors.New("tool failure")
)

// glippyFindingsExitCode is glippy's exit status for reported findings.
const glippyFindingsExitCode = 1

// lintFloors runs the floor for every selected lint-enabled module after all of
// their other gates passed. Findings in one module do not hide another module's
// result. Each run ends with exactly one "[module] lint-floor passed",
// "[module] lint-floor findings" or "[module] lint-floor failed" line, and
// findings are joined. A build, configuration, tool or cancellation failure is
// reported as failed, never as findings, and stops the pass immediately.
func (runner Runner) lintFloors(ctx context.Context, output io.Writer, modules []inventory.Module) (result error) {
	defer runner.retainCompilerTools()(&result)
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

// retainCompilerTools lets one pass reuse its tool builds and removes them when
// the pass ends, joining any cleanup failure into the pass result.
func (runner *Runner) retainCompilerTools() func(*error) {
	runner.compilerToolBinaries = make(map[compilerTool]string)
	return func(result *error) {
		for _, binary := range runner.compilerToolBinaries {
			if err := os.RemoveAll(filepath.Dir(binary)); err != nil {
				*result = errors.Join(*result, fmt.Errorf("compiler tool cleanup: %w", err))
			}
		}
		runner.compilerToolBinaries = nil
	}
}

func (runner Runner) lintFloor(ctx context.Context, output io.Writer, selected inventory.Module, directory string) error {
	if !selected.Gates["lint"] {
		return nil
	}
	return announce(output, selected.Directory, "lint-floor", func() error {
		if err := requireLintBaseline(directory); err != nil {
			return fmt.Errorf("%s lint-floor: %w: %w", selected.Directory, errLintFloorToolFailure, err)
		}
		err := runner.glippy(ctx, directory, "--reporter=text", "--color=never", "./...")
		if err != nil {
			var status interface{ ExitCode() int }
			if ctx.Err() == nil && errors.As(err, &status) && status.ExitCode() == glippyFindingsExitCode {
				return fmt.Errorf("%s lint-floor: %w: %w", selected.Directory, errLintFloorFindings, err)
			}
			return fmt.Errorf("%s lint-floor: %w: %w", selected.Directory, errLintFloorToolFailure, err)
		}
		return nil
	})
}

// LintBaselines writes each selected lint-enabled module's glippy baseline from
// its current findings under the canonical floor, then runs the floor against
// it. A fresh baseline drops entries for findings that were fixed. glippy
// refuses to write a baseline when a package does not load or type-check, but
// a baseline never covers suppression problems, such as a directive without a
// reason or an unused one, so the floor run is what proves the module passes
// with the fresh baseline.
func (runner Runner) LintBaselines(ctx context.Context, selection []string) (result error) {
	modules, err := runner.selectModules(selection)
	if err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	defer runner.retainCompilerTools()(&result)
	for _, selected := range modules {
		if !selected.Gates["lint"] {
			continue
		}
		directory := filepath.Join(runner.Root, selected.Directory)
		if err := announce(output, selected.Directory, "lint-baseline", func() error {
			if err := runner.glippy(ctx, directory, "--generate-baseline="+lintBaselineFile, "./..."); err != nil {
				return err
			}
			if err := runner.glippy(ctx, directory, "--reporter=text", "--color=never", "./..."); err != nil {
				return fmt.Errorf("fresh baseline does not pass the floor: %w", err)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("%s lint-baseline: %w", selected.Directory, err)
		}
	}
	return nil
}

// glippy runs the pinned glippy lint command with the embedded floor policy in
// one module directory. glippy loads packages offline, so the module's
// dependencies are downloaded into the verifier cache first.
func (runner Runner) glippy(ctx context.Context, directory string, args ...string) (result error) {
	if err := runner.Executor.Run(ctx, Command{
		cacheClass: verifierCache, Name: "go", Args: []string{"mod", "download"}, Dir: directory, Env: map[string]string{"GOWORK": "off"},
	}); err != nil {
		return fmt.Errorf("download module dependencies: %w", err)
	}
	path, cleanup, err := runner.createOwnedPolicy("lint floor", "glippy-floor-*.toml", lintFloorPolicy)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, cleanup()) }()
	return runner.withCompilerTool(ctx, lintFloorCompilerTool, func(binary string) error {
		return runner.Executor.Run(ctx, Command{
			cacheClass: verifierCache, Name: binary, Dir: directory, Env: map[string]string{"GOWORK": "off"},
			Args: append([]string{"lint", "--config=" + path}, args...),
		})
	})
}

// requireLintBaseline fails closed when a lint-enabled module has no regular
// baseline file, so a missing file cannot silently mean "no findings allowed"
// or be confused with a glippy configuration failure.
func requireLintBaseline(directory string) error {
	info, err := os.Lstat(filepath.Join(directory, lintBaselineFile))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is missing; run golib lint baseline to create it", lintBaselineFile)
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", lintBaselineFile, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", lintBaselineFile)
	}
	return nil
}
