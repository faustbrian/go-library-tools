// Package gates orchestrates checks for one admitted standalone repository.
// Construct Runner with validated policy/catalog and a caller-owned Executor;
// release selection, applicability and security admission are explicit.
// Runs borrow streams and policy collections and must be externally serialized
// when sharing state/caches. Optional tools and services are pinned/owned by
// their gates; cancellation is cooperative, not a sandbox or public-consumer
// qualification. Executor cleanup follows all completed invocations.
package gates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/faustbrian/go-library-tools/v2/internal/config"
	"github.com/faustbrian/go-library-tools/v2/internal/coverage"
	"github.com/faustbrian/go-library-tools/v2/internal/docscheck"
	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
	"github.com/faustbrian/go-library-tools/v2/internal/repositoryfile"
	"github.com/faustbrian/go-library-tools/v2/internal/services"
	"golang.org/x/mod/module"
)

const maximumMakefileSize = 4 << 20

const (
	maximumSecuritySourceFiles = 100_000
	maximumSecuritySourceSize  = 4 << 20
)

var (
	securityRuleList = regexp.MustCompile(`^G[0-9]{3}(?:\s*,\s*G[0-9]{3})*$`)
)

const (
	analysisSecurityPolicy = `version: 1
rules:
  security/no-unsafe:
    status: blocking
    promotion:
      version: 1.0.0
      evidence: ecosystem security policy prohibits unsafe, cgo, and go:linkname bypasses
`
)

const (
	govulncheckVersion = "v1.6.0"
	gosecVersion       = "v2.29.0"
	goAnalysisVersion  = "v1.0.0"
	gitleaksVersion    = "v8.30.1"
	goLicensesVersion  = "v2.0.1"
	cycloneDXVersion   = "v1.12.0"
)

// Unclassified commands may execute repository code. Only explicit native Go
// producers borrow a caller session; pinned verifier producers remain private.
type commandCacheClass uint8

const (
	repositoryRuntimeCache commandCacheClass = iota
	nativeRepositoryCache
	verifierCache
)

// Command is one external process invocation without shell interpretation.
type Command struct {
	cacheClass commandCacheClass
	// Set only by the owned Gremlins campaign producer, never from command.Env.
	runtimeBuildCache string
	// boundedScanner is only set by owned scanner/source/test command callers.
	// It does not claim containment of arbitrary repository code.
	boundedScanner bool
	// isolatedGit drops every inherited GIT_* variable before Env applies, so
	// an owned scanner cannot read the caller's repository, attribute source or
	// command-scope Git configuration.
	isolatedGit bool
	// Name is the executable name/path; secrets must not be supplied as arguments.
	Name string
	// Args is a borrowed explicit argv slice, without shell interpolation.
	Args []string
	// Dir is the working directory selected by the owning gate.
	Dir string
	// Env is borrowed per-command overrides; executor-owned cache protection takes
	// precedence.
	Env map[string]string
	// Stdin is borrowed input consumed synchronously; the executor does not close
	// it.
	Stdin io.Reader
	// Stdout is borrowed output; nil uses the executor default for ordinary
	// commands.
	Stdout io.Writer
	// Stderr is borrowed diagnostics; nil uses the executor default for ordinary
	// commands.
	Stderr io.Writer
}

const maximumSecurityProcessOutput = 4 << 20

type boundedProcessOutput struct {
	mutex    sync.Mutex
	limit    int
	written  int
	overflow bool
	onLimit  func()
	metadata *secretMetadata
}

func (output *boundedProcessOutput) Write(value []byte) (int, error) {
	output.mutex.Lock()
	if len(value) > output.limit-output.written {
		output.written = output.limit
		first := !output.overflow
		output.overflow = true
		onLimit := output.onLimit
		output.mutex.Unlock()
		if first && onLimit != nil {
			onLimit()
		}
		return len(value), nil
	}
	output.written += len(value)
	if output.metadata != nil {
		output.metadata.write(value)
	}
	output.mutex.Unlock()
	return len(value), nil
}

func (output *boundedProcessOutput) setOverflowCallback(callback func()) {
	output.mutex.Lock()
	output.onLimit = callback
	alreadyOverflowed := output.overflow
	output.mutex.Unlock()
	if alreadyOverflowed && callback != nil {
		callback()
	}
}

func (output *boundedProcessOutput) didOverflow() bool {
	output.mutex.Lock()
	defer output.mutex.Unlock()
	return output.overflow
}

func (output *boundedProcessOutput) findingMetadata() string {
	output.mutex.Lock()
	defer output.mutex.Unlock()
	if output.overflow || output.metadata == nil {
		return ""
	}
	return output.metadata.summary()
}

// Executor runs explicit argument-array commands and owns their completion.
// Honor context and output ownership; describe termination limits rather than
// claiming a sandbox or automatic cancellation of detached descendants.
type Executor interface {
	// Run finishes the admitted command or returns its failure. Borrowed argv,
	// environment and streams must remain stable; raw external errors may contain
	// diagnostics, so scanner callers supply their own bounded privacy boundary.
	Run(context.Context, Command) error
}

type taskWorkspace interface {
	TemporaryDirectory() string
}

// Runner executes gates for modules in one validated repository.
type Runner struct {
	// Root is the validated standalone repository, not the coordination directory.
	Root string
	// Catalog is borrowed canonical inventory; do not mutate its collections during
	// a run.
	Catalog inventory.Inventory
	// Policy is borrowed validated configuration, not arbitrary execution hooks.
	Policy config.Config
	// Executor is the caller-owned command/lifetime boundary; cleanup must wait for
	// all runs.
	Executor Executor
	// Output is borrowed progress/diagnostic output; nil discards it and no close is
	// owned.
	Output            io.Writer
	coverageFiles     coverageFileSystem
	secretConfigFiles secretConfigFileSystem
	apiFiles          apiFileSystem
	apiReadBaseline   func(string, string, int64) ([]byte, error)
	releaseFiles      releaseFileSystem
	releaseArchive    func(io.Writer, module.Version, string) error
	mutationFiles     mutationFileSystem
	mutationCampaign  mutationCampaignRunner
	mutationImport    mutationImportRunner
	startServices     serviceStarter
	serviceHTTPProbe  services.HTTPProbe
	serviceIdentities map[string]string
	// DocumentationSpelling is an isolated test boundary. Production callers
	// leave it nil and use the pinned task-owned implementation.
	DocumentationSpelling func(context.Context, string) error
	// DocumentationLinks is an isolated test boundary. Production callers
	// leave it nil and use the checksum-pinned task-owned implementation.
	DocumentationLinks       func(context.Context, string) error
	documentationRelease     func(string, string) (docscheck.LycheeRelease, error)
	documentationExtract     func(string, docscheck.LycheeRelease) ([]byte, error)
	gitleaksSourceCleanup    func(string) error
	securitySourceLimits     *securitySourceLimits
	secretChanges            *secretChangeRange
	repositorySecretsScanned bool
	compilerToolBinaries     map[compilerTool]string
}

type namedWriteCloser interface {
	io.WriteCloser
	Name() string
}

type coverageFileSystem interface {
	CreateTemp(string) (namedWriteCloser, error)
	Open(string) (io.ReadCloser, error)
	Remove(string) error
}

type operatingCoverageFiles struct{}

func (operatingCoverageFiles) CreateTemp(directory string) (namedWriteCloser, error) {
	return os.CreateTemp(directory, "golib-coverage-*.out")
}

func (operatingCoverageFiles) Open(path string) (io.ReadCloser, error) {
	// #nosec G304 -- callers open the exact task-owned coverage profile path created by this gate
	return os.Open(path)
}

func (operatingCoverageFiles) Remove(path string) error {
	return os.Remove(path)
}

type secretConfigFileSystem interface {
	CreateTemp(string, string) (namedWriteCloser, error)
	Remove(string) error
}

type operatingSecretConfigFiles struct{}

func (operatingSecretConfigFiles) CreateTemp(directory, pattern string) (namedWriteCloser, error) {
	return os.CreateTemp(directory, pattern)
}

func (operatingSecretConfigFiles) Remove(path string) error {
	return os.Remove(path)
}

// Secrets scans repository history and the current tree with the same bounded,
// sanitized policies used by the standard contract, without runtime gates.
func (runner Runner) Secrets(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	return runner.runRepositorySecrets(ctx, output, ".")
}

// Check runs the standard contract for each explicitly selected module.
func (runner Runner) Check(ctx context.Context, selection []string) error {
	modules, err := runner.selectModules(selection)
	if err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	if err := runner.preflightSecurityPolicies(ctx, output, modules); err != nil {
		return err
	}
	if err := runner.scanSelectedSecurity(ctx, output, modules, true); err != nil {
		return err
	}
	return runner.checkModules(ctx, output, modules)
}

func (runner Runner) checkModules(ctx context.Context, output io.Writer, modules []inventory.Module) error {
	for _, module := range modules {
		if err := runner.withModuleServices(ctx, module, func(scoped Runner) error {
			return scoped.checkModule(ctx, output, module)
		}); err != nil {
			return err
		}
	}
	return runner.lintFloors(ctx, output, modules)
}

// Local runs the bounded repository-owned checks used for ordinary pull
// requests. Expensive evidence gates remain explicit Check operations selected
// for a material risk or release milestone.
func (runner Runner) Local(ctx context.Context, selection []string) error {
	modules, err := runner.selectModules(selection)
	if err != nil {
		return err
	}
	if err := runner.preflightLocalTests(modules); err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	if err := runner.preflightSecurityPolicies(ctx, output, modules); err != nil {
		return err
	}
	if err := runner.scanSelectedSecurity(ctx, output, modules, false); err != nil {
		return err
	}
	for _, module := range modules {
		if err := runner.withModuleServices(ctx, module, func(scoped Runner) error {
			return scoped.checkModuleLocal(ctx, output, module)
		}); err != nil {
			return err
		}
	}
	return runner.lintFloors(ctx, output, modules)
}

// Coverage collects production-package coverage using each module's acceptance
// policy. Omission preserves exact enforcement.
func (runner Runner) Coverage(ctx context.Context, selection []string) error {
	modules, err := runner.selectModules(selection)
	if err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	for _, module := range modules {
		if !module.Gates["coverage"] {
			_, _ = fmt.Fprintf(output, "[%s] coverage: not applicable\n", module.Directory)
			continue
		}
		if err := runner.withModuleServices(ctx, module, func(scoped Runner) error {
			directory := filepath.Join(scoped.Root, module.Directory)
			return announce(output, module.Directory, "coverage", func() error {
				return scoped.runCoverage(ctx, output, directory, module)
			})
		}); err != nil {
			return err
		}
	}
	return nil
}

// Docs validates Markdown navigation and any additional typed documentation
// operation for selected modules.
func (runner Runner) Docs(ctx context.Context, selection []string) error {
	modules, err := runner.selectModules(selection)
	if err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	for _, module := range modules {
		if !module.Gates["documentation"] {
			_, _ = fmt.Fprintf(output, "[%s] docs: not applicable\n", module.Directory)
			continue
		}
		directory := filepath.Join(runner.Root, module.Directory)
		if err := announce(output, module.Directory, "docs", func() error {
			return runner.checkDocumentation(ctx, directory, module)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (runner Runner) selectModules(selection []string) ([]inventory.Module, error) {
	if len(runner.Catalog.Modules) > inventory.MaximumModules {
		return nil, errors.New("module cardinality limit exceeded")
	}
	available := make(map[string]inventory.Module, len(runner.Catalog.Modules))
	for _, module := range runner.Catalog.Modules {
		available[module.Directory] = module
	}
	unique := make(map[string]struct{}, len(selection))
	for _, directory := range selection {
		if _, ok := available[directory]; !ok {
			return nil, fmt.Errorf("unknown module: %s", directory)
		}
		unique[directory] = struct{}{}
	}
	directories := make([]string, 0, len(unique))
	for directory := range unique {
		directories = append(directories, directory)
	}
	sort.Strings(directories)
	modules := make([]inventory.Module, 0, len(directories))
	for _, directory := range directories {
		modules = append(modules, available[directory])
	}
	return modules, nil
}

func (runner Runner) checkModule(ctx context.Context, output io.Writer, module inventory.Module) error {
	directory := filepath.Join(runner.Root, module.Directory)
	if err := announce(output, module.Directory, "format-check", func() error {
		return runner.checkFormatting(ctx, directory)
	}); err != nil {
		return err
	}
	if err := runner.command(ctx, output, module.Directory, "tidy-check", directory, "mod", "tidy", "-diff"); err != nil {
		return err
	}
	if err := announce(output, module.Directory, "safety", func() error {
		return checkSafety(directory)
	}); err != nil {
		return err
	}
	if module.Gates["lint"] {
		if err := runner.command(ctx, output, module.Directory, "vet", directory, "vet", "./..."); err != nil {
			return err
		}
	}
	if module.Gates["tests"] {
		args := testArguments(module.TestTags, false)
		if err := runner.command(ctx, output, module.Directory, "test", directory, args...); err != nil {
			return err
		}
		if operation, exists := runner.operation(module.Directory, "test"); exists {
			if err := runner.runOperation(ctx, directory, module, operation); err != nil {
				return err
			}
		}
	}
	if err := runner.runLocalTests(ctx, output, module); err != nil {
		return err
	}
	if module.Gates["race"] {
		args := testArguments(module.TestTags, true)
		if err := runner.command(ctx, output, module.Directory, "race", directory, args...); err != nil {
			return err
		}
	}
	if module.Gates["coverage"] {
		if err := announce(output, module.Directory, "coverage", func() error {
			return runner.runCoverage(ctx, output, directory, module)
		}); err != nil {
			return err
		}
	}
	if module.Gates["mutation"] {
		if err := runner.verifyMutation(ctx, output, module); err != nil {
			return err
		}
	}
	if operation, exists := runner.operation(module.Directory, "fuzz"); exists {
		if err := announce(output, module.Directory, "fuzz", func() error {
			return runner.runOperation(ctx, directory, module, operation)
		}); err != nil {
			return err
		}
	}
	if module.Gates["documentation"] {
		if err := announce(output, module.Directory, "docs", func() error {
			return runner.checkDocumentation(ctx, directory, module)
		}); err != nil {
			return err
		}
	}
	if module.Gates["api_compatibility"] {
		if operation, exists := runner.operation(module.Directory, "api"); exists {
			if err := announce(output, module.Directory, "api", func() error {
				return runner.runOperation(ctx, directory, module, operation)
			}); err != nil {
				return err
			}
		} else if err := announce(output, module.Directory, "api", func() error {
			return runner.apiModule(ctx, output, module, false)
		}); err != nil {
			return err
		}
	}
	for _, gate := range []string{"conformance", "interoperability", "benchmark"} {
		operation, exists := runner.operation(module.Directory, gate)
		if !exists {
			continue
		}
		if err := announce(output, module.Directory, gate, func() error {
			return runner.runOperation(ctx, directory, module, operation)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (runner Runner) checkModuleLocal(ctx context.Context, output io.Writer, module inventory.Module) error {
	directory := filepath.Join(runner.Root, module.Directory)
	if err := announce(output, module.Directory, "format-check", func() error {
		return runner.checkFormatting(ctx, directory)
	}); err != nil {
		return err
	}
	if err := runner.command(ctx, output, module.Directory, "tidy-check", directory, "mod", "tidy", "-diff"); err != nil {
		return err
	}
	if err := announce(output, module.Directory, "safety", func() error {
		return checkSafety(directory)
	}); err != nil {
		return err
	}
	if module.Gates["lint"] {
		if err := runner.command(ctx, output, module.Directory, "vet", directory, "vet", "./..."); err != nil {
			return err
		}
	}
	if module.Gates["tests"] {
		if err := runner.command(ctx, output, module.Directory, "test", directory, testArguments(module.TestTags, false)...); err != nil {
			return err
		}
	}
	if err := runner.runLocalTests(ctx, output, module); err != nil {
		return err
	}
	if module.Gates["documentation"] {
		if err := announce(output, module.Directory, "docs-local", func() error {
			return docscheck.CheckWithinContext(ctx, runner.Root, directory)
		}); err != nil {
			return err
		}
	}
	if module.Gates["api_compatibility"] {
		if err := announce(output, module.Directory, "api", func() error {
			return runner.apiModule(ctx, output, module, false)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (runner Runner) createGitleaksConfig() (string, func() error, error) {
	return runner.createOwnedPolicy("gitleaks", "gitleaks-config-*.toml", gitleaksPolicy)
}

func (runner Runner) createAnalysisConfig() (string, func() error, error) {
	return runner.createOwnedPolicy("analysis", "analysis-security-*.yaml", analysisSecurityPolicy)
}

func (runner Runner) createOwnedPolicy(name, pattern, policy string) (string, func() error, error) {
	workspace, ok := runner.Executor.(taskWorkspace)
	if !ok || !filepath.IsAbs(workspace.TemporaryDirectory()) {
		return "", nil, errors.New("security policy requires an absolute task-owned temporary directory")
	}
	files := runner.secretConfigFiles
	if files == nil {
		files = operatingSecretConfigFiles{}
	}
	temporary, err := files.CreateTemp(workspace.TemporaryDirectory(), pattern)
	if err != nil {
		return "", nil, fmt.Errorf("create temporary %s config: %w", name, err)
	}
	path := temporary.Name()
	cleanup := func() error { return files.Remove(path) }
	if _, err := io.WriteString(temporary, policy); err != nil {
		return "", nil, errors.Join(fmt.Errorf("write temporary %s config: %w", name, err), temporary.Close(), cleanup())
	}
	if err := temporary.Close(); err != nil {
		return "", nil, errors.Join(fmt.Errorf("close temporary %s config: %w", name, err), cleanup())
	}
	return path, cleanup, nil
}

func (runner Runner) checkSecurity(ctx context.Context, output io.Writer, directory string, module inventory.Module) error {
	if err := runner.checkSecurityPolicy(ctx, output, directory, module.Directory); err != nil {
		return err
	}
	return runner.runSecurity(ctx, output, directory, module)
}

func (runner Runner) checkSecurityPolicy(ctx context.Context, output io.Writer, directory, module string) error {
	return announce(output, module, "security-suppressions", func() error {
		return checkSecuritySuppressionsBounded(ctx, directory, runner.sourceLimits().entries)
	})
}

func (runner Runner) preflightSecurityPolicies(ctx context.Context, output io.Writer, modules []inventory.Module) error {
	securityEnabled := slices.ContainsFunc(modules, func(module inventory.Module) bool {
		return module.Gates["security"]
	})
	if securityEnabled {
		if _, err := loadRepositoryGitleaksIgnore(runner.Root); err != nil {
			return err
		}
	}
	for _, module := range modules {
		if !module.Gates["security"] {
			continue
		}
		directory := filepath.Join(runner.Root, module.Directory)
		if err := runner.checkSecurityPolicy(ctx, output, directory, module.Directory); err != nil {
			return err
		}
	}
	return nil
}

func (runner Runner) runSecurity(ctx context.Context, output io.Writer, directory string, module inventory.Module) error {
	if err := runner.runSecurityScans(ctx, output, directory, module); err != nil {
		return err
	}
	return announce(output, module.Directory, "SBOM", func() error { return runner.runSBOM(ctx, directory) })
}

func (runner Runner) runSecurityScans(ctx context.Context, output io.Writer, directory string, module inventory.Module) error {
	if err := runner.securityTool(ctx, output, module.Directory, "vulnerability", directory,
		"golang.org/x/vuln/cmd/govulncheck@"+govulncheckVersion, "./..."); err != nil {
		return err
	}
	packages, err := runner.gosecPackages(ctx, directory)
	if err != nil {
		return err
	}
	gosecArguments := append([]string{"-nosec-require-rules", "-nosec-require-justification"}, packages...)
	if err := runner.securityTool(ctx, output, module.Directory, "gosec", directory,
		"github.com/securego/gosec/v2/cmd/gosec@"+gosecVersion,
		gosecArguments...); err != nil {
		return err
	}
	analysisPath, cleanupAnalysis, err := runner.createAnalysisConfig()
	if err != nil {
		return err
	}
	if err := runner.securityTool(ctx, output, module.Directory, "owned-security-analysis", directory,
		"github.com/faustbrian/go-analysis/cmd/golib-analysis@"+goAnalysisVersion,
		"check", "-config", analysisPath, "-root", directory, "./..."); err != nil {
		return errors.Join(err, cleanupAnalysis())
	}
	if err := cleanupAnalysis(); err != nil {
		return fmt.Errorf("remove temporary analysis config: %w", err)
	}
	if !runner.repositorySecretsScanned {
		if err := runner.runRepositorySecrets(ctx, output, module.Directory); err != nil {
			return err
		}
	}
	licenseOwner := module.ModulePath
	if repository := strings.TrimSuffix(runner.Catalog.Repository, "/"); repository != "" &&
		(module.ModulePath == repository || strings.HasPrefix(module.ModulePath, repository+"/")) {
		licenseOwner = repository
	}
	if err := runner.securityTool(ctx, output, module.Directory, "licenses", directory,
		"github.com/google/go-licenses/v2@"+goLicensesVersion,
		"check", "./...", "--ignore", licenseOwner); err != nil {
		return err
	}
	return nil
}

func (runner *Runner) scanSelectedSecurity(ctx context.Context, output io.Writer, modules []inventory.Module, includeSBOM bool) (result error) {
	// Finish every selected source/graph scan before any repository-controlled
	// test can mutate inputs for another module. Runtime service scopes remain
	// owned by the later per-module execution pass.
	// Reuse only successful pinned compiler builds within this sequential pass,
	// never scanner results or binaries from another invocation or job.
	runner.compilerToolBinaries = make(map[compilerTool]string)
	defer func() {
		for _, binary := range runner.compilerToolBinaries {
			if err := os.RemoveAll(filepath.Dir(binary)); err != nil {
				result = errors.Join(result, fmt.Errorf("compiler tool cleanup: %w", err))
			}
		}
		runner.compilerToolBinaries = nil
	}()
	for _, module := range modules {
		if !runner.repositorySecretsScanned && module.Gates["security"] {
			if err := runner.runRepositorySecrets(ctx, output, module.Directory); err != nil {
				return err
			}
			runner.repositorySecretsScanned = true
			break
		}
	}
	for _, module := range modules {
		if module.Gates["security"] {
			scan := runner.runSecurityScans
			if includeSBOM {
				scan = runner.runSecurity
			}
			if err := scan(ctx, output, filepath.Join(runner.Root, module.Directory), module); err != nil {
				return err
			}
		}
	}
	return nil
}

func (runner Runner) runRepositorySecrets(ctx context.Context, output io.Writer, attribution string) (result error) {
	cleanupTools := runner.ownCompilerTools()
	defer func() { result = errors.Join(result, cleanupTools()) }()
	return runner.withGitleaksScans(ctx, func(stage, directory string, environment map[string]string, args []string) error {
		return runner.securityToolEnvironment(ctx, output, attribution, stage, directory, gitleaksTool, environment, args...)
	})
}

// ownCompilerTools lets one standalone secret scan build its scanner once for
// both scans. A selected security pass already owns the binaries and keeps
// them; the returned cleanup removes only binaries this call owns.
func (runner *Runner) ownCompilerTools() func() error {
	if runner.compilerToolBinaries != nil {
		return func() error { return nil }
	}
	binaries := make(map[compilerTool]string)
	runner.compilerToolBinaries = binaries
	return func() error {
		var result error
		for _, binary := range binaries {
			if err := os.RemoveAll(filepath.Dir(binary)); err != nil {
				result = errors.Join(result, fmt.Errorf("compiler tool cleanup: %w", err))
			}
		}
		return result
	}
}

// withGitleaksScans owns the generated configuration, the validated repository
// ignore entries and the bounded source snapshots for one secret scan, and
// runs the history scan before the current-tree scan.
func (runner Runner) withGitleaksScans(ctx context.Context, scan func(stage, directory string, environment map[string]string, args []string) error) error {
	if runner.secretChanges != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, changedSecretBudget)
		defer cancel()
	}
	configPath, cleanupSecrets, err := runner.createGitleaksConfig()
	if err != nil {
		return err
	}
	ignore, err := loadRepositoryGitleaksIgnore(runner.Root)
	if err != nil {
		return errors.Join(err, cleanupSecrets())
	}
	sources, cleanupSources, err := runner.createGitleaksSources(ctx)
	if err != nil {
		return errors.Join(err, cleanupSecrets())
	}
	if err := writeGitleaksIgnore(sources.ignoreRoot, ignore); err != nil {
		return errors.Join(err, cleanupSources(), cleanupSecrets())
	}
	logOptions := "--all " + gitleaksLogFormatOptions
	if runner.secretChanges != nil {
		logOptions = "--full-history --diff-merges=first-parent --no-renames " + gitleaksLogFormatOptions + " " + runner.secretChanges.base + ".." + runner.secretChanges.head
	}
	environment := gitleaksScannerEnvironment(sources.template, sources.home)
	if err := scan("secrets-history", sources.history, environment, []string{
		"git", ".", "--config", configPath, "--log-opts=" + logOptions, "--ignore-gitleaks-allow",
		"--gitleaks-ignore-path", sources.ignoreRoot, "--no-banner", "--redact"}); err != nil {
		return errors.Join(err, cleanupSources(), cleanupSecrets())
	}
	if err := scan("secrets-current-tree", sources.current, environment, []string{
		"dir", ".", "--config", configPath, "--ignore-gitleaks-allow",
		"--gitleaks-ignore-path", sources.ignoreRoot, "--no-banner", "--redact"}); err != nil {
		return errors.Join(err, cleanupSources(), cleanupSecrets())
	}
	if err := cleanupSources(); err != nil {
		return errors.Join(fmt.Errorf("remove temporary gitleaks sources: %w", err), cleanupSecrets())
	}
	if err := cleanupSecrets(); err != nil {
		return fmt.Errorf("remove temporary gitleaks config: %w", err)
	}
	return nil
}

// gitleaksLogFormatOptions pin the history patch format gitleaks parses. The
// scanner already runs without caller Git configuration (see
// gitleaksScannerEnvironment); the options remain as defence in depth.
const gitleaksLogFormatOptions = "--root --pretty=medium --date=default --no-decorate --no-show-signature --no-abbrev-commit --no-color --src-prefix=a/ --dst-prefix=b/ --no-relative --no-ext-diff --no-textconv --inter-hunk-context=0 --submodule=short"

// gitleaksScannerEnvironment isolates the built scanner from the caller's Git
// configuration and attributes: personal, XDG-default and system config and
// attributes, command-scope config, GIT_DIFF_OPTS and init templates can
// otherwise hide history patches or change their format. HOME and
// XDG_CONFIG_HOME point at an empty task-owned directory; the scanner command
// also drops every inherited GIT_* variable (isolatedGit). The snapshot
// repository is created from the same empty template, so it carries no copied
// config or attributes.
func gitleaksScannerEnvironment(template, home string) map[string]string {
	environment := gitleaksSnapshotEnvironment(home)
	environment["GIT_ATTR_NOSYSTEM"] = "1"
	environment["GIT_DIFF_OPTS"] = ""
	environment["GIT_TEMPLATE_DIR"] = template
	return environment
}

// gitleaksSnapshotEnvironment is the configuration isolation the history
// snapshot's own init, fetch and object checks also use, so caller settings
// such as url.insteadOf or fetch options cannot change the snapshot. The
// bundle that reads the caller's repository keeps the caller's environment.
func gitleaksSnapshotEnvironment(home string) map[string]string {
	return map[string]string{
		"HOME":                  home,
		"XDG_CONFIG_HOME":       home,
		"GIT_CONFIG_GLOBAL":     os.DevNull,
		"GIT_CONFIG_NOSYSTEM":   "1",
		"GIT_CONFIG_COUNT":      "0",
		"GIT_CONFIG_PARAMETERS": "",
	}
}

func checkSecuritySuppressions(root string) error {
	return checkSecuritySuppressionsBounded(context.Background(), root, maximumSecuritySourceFiles)
}

func checkSecuritySuppressionsBounded(ctx context.Context, root string, entryLimit int) error {
	sourceRoot, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer sourceRoot.Close()
	return walkSecuritySource(ctx, root, entryLimit, func(relative string, entry os.DirEntry) error {
		filePath := filepath.Join(root, relative)
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == ".golib-tooling" || entry.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(entry.Name()) != ".go" {
			return nil
		}
		content, err := readSecuritySuppressionSource(sourceRoot, relative, entry, maximumSecuritySourceSize, securitySuppressionSourceFiles{
			info:  os.DirEntry.Info,
			open:  (*os.Root).Open,
			close: (*os.File).Close,
		})
		if err != nil {
			return err
		}
		fileSet := token.NewFileSet()
		parsed, err := parser.ParseFile(fileSet, filePath, content, parser.ParseComments)
		if err != nil {
			return err
		}
		for _, group := range parsed.Comments {
			for _, suppression := range nativeNosecGroupDirectives(group, fileSet) {
				directive, lineNumber := suppression.arguments, suppression.line
				if err := validateNativeSecurityDirective(directive); err != nil {
					return fmt.Errorf("%s:%d: %w", filepath.ToSlash(filePath), lineNumber, err)
				}
			}
			for _, comment := range group.List {
				lineNumber := fileSet.Position(comment.Slash).Line
				if directive, found := gosecDisableDirective(comment.Text); found {
					if err := validateNativeSecurityDirective(directive); err != nil {
						return fmt.Errorf("%s:%d: %w", filepath.ToSlash(filePath), lineNumber, err)
					}
				}
				if reason, found := nolintGosecDirective(comment.Text); found && strings.TrimSpace(reason) == "" {
					return fmt.Errorf("%s:%d: nolint:gosec requires an inline reason", filepath.ToSlash(filePath), lineNumber)
				}
			}
		}
		return nil
	})
}

// Collaborators belong to one source read and retain real confined roots and
// file handles. The production caller supplies the fixed source-size limit.
type securitySuppressionSourceFiles struct {
	info  func(os.DirEntry) (os.FileInfo, error)
	open  func(*os.Root, string) (*os.File, error)
	close func(*os.File) error
}

func readSecuritySuppressionSource(root *os.Root, relative string, entry os.DirEntry, limit int64, files securitySuppressionSourceFiles) ([]byte, error) {
	info, err := files.info(entry)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("security suppression source is not a regular file: %s", entry.Name())
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("security suppression source exceeds size limit: %s", entry.Name())
	}
	file, err := files.open(root, relative)
	if err != nil {
		return nil, err
	}
	content, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := files.close(file)
	if readErr != nil || closeErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("security suppression source exceeds size limit: %s", entry.Name())
	}
	return content, nil
}

func nativeSecurityDirective(line string, allowGosecDisable bool) (string, bool) {
	body := strings.TrimSpace(line)
	if allowGosecDisable {
		if directive, found := gosecDisableDirective(body); found {
			return directive, true
		}
	}
	if trimmed, found := strings.CutPrefix(body, "//"); found {
		body = strings.TrimSpace(trimmed)
	}
	const nosec = "#nosec"
	if trimmed, found := strings.CutPrefix(body, nosec); found {
		return strings.TrimSpace(trimmed), true
	}
	return "", false
}

type nativeSecuritySuppression struct {
	arguments string
	line      int
}

func nativeNosecGroupDirectives(group *ast.CommentGroup, fileSet *token.FileSet) []nativeSecuritySuppression {
	var suppressions []nativeSecuritySuppression
	for _, comment := range group.List {
		body := comment.Text
		baseLine := fileSet.Position(comment.Slash).Line
		if strings.HasPrefix(body, "//") {
			if directive, found := nativeSecurityDirective(body, false); found {
				suppressions = append(suppressions, nativeSecuritySuppression{arguments: directive, line: baseLine})
			}
			continue
		}
		// The caller supplies comments from parser.ParseFile: after line
		// comments above, every remaining scanner token is a block comment.
		body = strings.TrimPrefix(body, "/*")
		body = strings.TrimSuffix(body, "*/")
		for offset, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "//") {
				continue
			}
			if directive, found := nativeSecurityDirective(line, false); found {
				suppressions = append(suppressions, nativeSecuritySuppression{arguments: directive, line: baseLine + offset})
			}
		}
	}
	return suppressions
}

func gosecDisableDirective(comment string) (string, bool) {
	body := strings.TrimSpace(comment)
	const directive = "//gosec:disable"
	if body == directive || strings.HasPrefix(body, directive+" ") {
		return strings.TrimSpace(strings.TrimPrefix(body, directive)), true
	}
	return "", false
}

func nolintGosecDirective(comment string) (string, bool) {
	body := strings.TrimLeft(comment, "/ ")
	if !strings.HasPrefix(body, "nolint:") {
		return "", false
	}
	directive, reason, _ := strings.Cut(body, "//")
	for linter := range strings.SplitSeq(strings.TrimPrefix(directive, "nolint:"), ",") {
		if strings.EqualFold(strings.TrimSpace(linter), "gosec") {
			return reason, true
		}
	}
	return "", false
}

func validateNativeSecurityDirective(arguments string) error {
	rules, reason, found := strings.Cut(arguments, "--")
	rules = strings.TrimSpace(rules)
	if !securityRuleList.MatchString(rules) {
		fields := strings.Fields(arguments)
		if !found && len(fields) > 0 && securityRuleList.MatchString(fields[0]) {
			return errors.New("security suppression requires a reason after --")
		}
		return errors.New("security suppression requires exact rule IDs")
	}
	if !found || strings.TrimSpace(strings.TrimLeft(reason, "-")) == "" {
		return errors.New("security suppression requires a reason after --")
	}
	return nil
}

func (runner Runner) goTool(ctx context.Context, output io.Writer, module, gate, directory, tool string, args ...string) error {
	arguments := append([]string{"run", tool}, args...)
	return runner.command(ctx, output, module, gate, directory, arguments...)
}

func (runner Runner) securityTool(ctx context.Context, output io.Writer, module, gate, directory, tool string, args ...string) error {
	return runner.securityToolEnvironment(ctx, output, module, gate, directory, tool, nil, args...)
}

// securityToolEnvironment adds environment to the scanner process only, never
// to a compiler-tool build.
func (runner Runner) securityToolEnvironment(ctx context.Context, output io.Writer, module, gate, directory, tool string, extra map[string]string, args ...string) (result error) {
	gitleaks := tool == gitleaksTool
	gosec := tool == "github.com/securego/gosec/v2/cmd/gosec@"+gosecVersion
	govulncheck := tool == "golang.org/x/vuln/cmd/govulncheck@"+govulncheckVersion
	if gosec {
		args = append([]string{"-fmt=json"}, args...)
	}
	if gitleaks {
		path, cleanup, err := runner.createOwnedPolicy("gitleaks metadata", "gitleaks-metadata-*.tmpl", secretMetadataTemplate)
		if err != nil {
			return err
		}
		defer func() { result = errors.Join(result, cleanup()) }()
		args = append(slices.Clone(args), "--exit-code=42", "--report-format=template", "--report-path=-", "--report-template", path)
	}
	arguments := append([]string{"run", tool}, args...)
	return announce(output, module, gate, func() error {
		scan := func(binary string) error {
			stdout := &boundedProcessOutput{limit: maximumSecurityProcessOutput}
			stderr := &boundedProcessOutput{limit: maximumSecurityProcessOutput}
			var stdoutWriter io.Writer = stdout
			var report *sourceInventoryOutput
			if gosec || govulncheck {
				report = &sourceInventoryOutput{}
				report.limit = maximumSecurityProcessOutput
				stdout = &report.boundedProcessOutput
				stdoutWriter = report
				defer func() { clear(report.data.Bytes()); report.data.Reset() }()
			}
			if gitleaks {
				// Gitleaks reserves exit status 42 here for completed findings; its
				// setup and scanning errors still use status 1. Only the built
				// scanner's typed exit status classifies findings, never its text.
				stdout.metadata = &secretMetadata{}
			}
			name, scannerArguments := "go", arguments
			if binary != "" {
				name, scannerArguments = binary, args
			}
			environment := map[string]string{"GOWORK": "off"}
			maps.Copy(environment, extra)
			if gosec {
				// The owned source scanner is read-only, not an AI autofix client.
				environment["GOSEC_AI_PROVIDER"] = ""
				environment["GOSEC_AI_API_KEY"] = ""
				environment["GOSEC_AI_BASE_URL"] = ""
			}
			err := runner.Executor.Run(ctx, Command{
				cacheClass: verifierCache,
				Name:       name, Args: scannerArguments, Dir: directory, Env: environment, boundedScanner: true, isolatedGit: gitleaks,
				Stdout: stdoutWriter, Stderr: stderr,
			})
			var overflow error
			if stdout.didOverflow() || stderr.didOverflow() {
				overflow = fmt.Errorf("security scanner output exceeded %d bytes", maximumSecurityProcessOutput)
			}
			if err != nil || overflow != nil {
				var classification error
				var gitleaksStatus interface{ ExitCode() int }
				gitleaksFindings := errors.As(err, &gitleaksStatus) && gitleaksStatus.ExitCode() == 42
				if err != nil && overflow == nil && ctx.Err() == nil && gitleaks && gitleaksFindings {
					classification = errors.New("secret-findings" + stdout.findingMetadata())
				}
				if err != nil && overflow == nil && ctx.Err() == nil && gosec {
					metadata := "gosec-tool-or-report-failure"
					var status interface{ ExitCode() int }
					if errors.As(err, &status) && status.ExitCode() == 1 {
						metadata = gosecFailureMetadata(report.data.Bytes(), directory)
					}
					classification = errors.New(metadata)
				}
				// govulncheck runs through go run, which reports both findings (the
				// child's status 3) and tool errors as status 1; only advisory
				// headings on stdout distinguish findings.
				if err != nil && overflow == nil && ctx.Err() == nil && govulncheck {
					metadata := "govulncheck-tool-or-report-failure"
					var status interface{ ExitCode() int }
					if errors.As(err, &status) && status.ExitCode() == 1 {
						metadata = govulncheckFailureMetadata(report.data.Bytes())
					}
					classification = errors.New(metadata)
				}
				return fmt.Errorf("%s %s: %w", module, gate, errors.Join(overflow, err, classification))
			}
			return nil
		}
		if tool, ok := securityCompilerTool(tool); ok {
			if err := runner.withCompilerTool(ctx, tool, scan); err != nil {
				return fmt.Errorf("%s %s: %w", module, gate, err)
			}
			return nil
		}
		return scan("")
	})
}

func (runner Runner) runCoverage(ctx context.Context, output io.Writer, directory string, module inventory.Module) error {
	targets := make([]string, 0, len(module.Packages))
	for _, packagePolicy := range module.Packages {
		if packagePolicy.CoverageRequired {
			targets = append(targets, packagePolicy.ImportPath)
		}
	}
	slices.Sort(targets)
	if len(targets) == 0 {
		return errors.New("coverage gate has no coverage-required packages")
	}
	files := runner.coverageFiles
	if files == nil {
		files = operatingCoverageFiles{}
	}
	temporaryDirectory := ""
	if workspace, ok := runner.Executor.(taskWorkspace); ok {
		temporaryDirectory = workspace.TemporaryDirectory()
	}
	profile, err := files.CreateTemp(temporaryDirectory)
	if err != nil {
		return fmt.Errorf("create coverage profile: %w", err)
	}
	profilePath := profile.Name()
	if err := profile.Close(); err != nil {
		_ = files.Remove(profilePath)
		return fmt.Errorf("close coverage profile: %w", err)
	}
	defer func() { _ = files.Remove(profilePath) }()
	args := []string{"test"}
	if len(module.TestTags) > 0 {
		args = append(args, "-tags="+strings.Join(module.TestTags, ","))
	}
	args = append(args, "./...", "-count=1", "-timeout=20m", "-covermode=atomic", "-coverpkg="+strings.Join(targets, ","), "-coverprofile="+profilePath)
	if err := runner.Executor.Run(ctx, Command{cacheClass: nativeRepositoryCache, Name: "go", Args: args, Dir: directory, Env: map[string]string{"GOWORK": "off"}}); err != nil {
		return err
	}
	opened, err := files.Open(profilePath)
	if err != nil {
		return fmt.Errorf("open coverage profile: %w", err)
	}
	defer opened.Close()
	mode := "exact"
	for _, acceptance := range runner.Policy.Coverage.Modules {
		if acceptance.Module == module.Directory {
			mode = acceptance.Mode
			break
		}
	}
	report, err := coverage.VerifyWithMode(opened, targets, mode)
	_, _ = io.WriteString(output, report)
	if err != nil {
		return err
	}
	if mode == "evidence" {
		_, _ = io.WriteString(output, "coverage evidence collected; adequacy and release readiness are not certified\n")
	} else {
		_, _ = io.WriteString(output, "all production packages have exact 100% statement coverage\n")
	}
	return nil
}

func (runner Runner) operation(module, gate string) (config.Operation, bool) {
	for _, operation := range runner.Policy.Operations {
		if operation.Module == module && operation.Gate == gate {
			return operation, true
		}
	}
	return config.Operation{}, false
}

func (runner Runner) runOperation(ctx context.Context, directory string, module inventory.Module, operation config.Operation) error {
	for index, step := range operation.Steps {
		timeout, err := time.ParseDuration(step.Timeout)
		if err != nil {
			return fmt.Errorf("%s %s step %d timeout: %w", module.Directory, operation.Gate, index, err)
		}
		stepContext, cancel := context.WithTimeout(ctx, timeout)
		command, err := operationCommand(directory, module, step)
		if err == nil {
			err = runner.Executor.Run(stepContext, command)
		}
		cancel()
		if err != nil {
			return fmt.Errorf("%s %s step %d: %w", module.Directory, operation.Gate, index, err)
		}
	}
	return nil
}

func operationCommand(directory string, module inventory.Module, step config.Step) (Command, error) {
	switch step.Type {
	case "go-test":
		args := []string{"test"}
		if step.Race {
			args = append(args, "-race")
		}
		if len(module.TestTags) > 0 {
			args = append(args, "-tags="+strings.Join(module.TestTags, ","))
		}
		args = append(args, step.Packages...)
		args = append(args, fmt.Sprintf("-count=%d", step.Count), "-timeout="+step.Timeout)
		if step.Run != "" {
			args = append(args, "-run="+step.Run)
		}
		if step.Benchmark != "" {
			args = append(args, "-run=^$", "-bench="+step.Benchmark, "-benchmem", "-benchtime="+step.Budget)
		}
		if step.Fuzz != "" {
			args = append(args, "-run=^$", "-fuzz="+step.Fuzz, "-fuzztime="+step.Budget)
		}
		return Command{cacheClass: nativeRepositoryCache, Name: "go", Args: args, Dir: directory, Env: map[string]string{"GOWORK": "off"}}, nil
	case "make":
		makefile, err := repositoryfile.Read(directory, step.Makefile, maximumMakefileSize)
		if err != nil {
			return Command{}, fmt.Errorf("read makefile: %w", err)
		}
		return Command{
			Name:  "make",
			Args:  []string{"--no-print-directory", "-f", "-", step.Target},
			Dir:   directory,
			Env:   map[string]string{"GOWORK": "off"},
			Stdin: bytes.NewReader(makefile),
		}, nil
	default:
		return Command{}, fmt.Errorf("unsupported operation type: %s", step.Type)
	}
}

func testArguments(tags []string, race bool) []string {
	args := []string{"test"}
	if race {
		args = append(args, "-race")
	}
	if len(tags) > 0 {
		args = append(args, "-tags="+strings.Join(tags, ","))
	}
	return append(args, "./...", "-count=1", "-timeout=20m")
}

func (runner Runner) command(ctx context.Context, output io.Writer, module, gate, directory string, args ...string) error {
	class := repositoryRuntimeCache
	if len(args) > 0 {
		switch args[0] {
		case "test", "mod":
			class = nativeRepositoryCache
		case "run", "vet":
			class = verifierCache
		}
	}
	return announce(output, module, gate, func() error {
		if err := runner.Executor.Run(ctx, Command{cacheClass: class, Name: "go", Args: args, Dir: directory, Env: map[string]string{"GOWORK": "off"}}); err != nil {
			return fmt.Errorf("%s %s: %w", module, gate, err)
		}
		return nil
	})
}

func announce(output io.Writer, module, gate string, operation func() error) error {
	_, _ = fmt.Fprintf(output, "[%s] %s\n", module, gate)
	return operation()
}

func (runner Runner) checkFormatting(ctx context.Context, root string) error {
	files := make([]string, 0)
	if err := walkModuleFiles(root, func(path string, _ fs.DirEntry) error {
		relative := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		if strings.ContainsAny(relative, "\r\n") {
			return fmt.Errorf("go source path contains a line break: %q", relative)
		}
		files = append(files, relative)
		return nil
	}); err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	sort.Strings(files)
	var output boundedBuffer
	if err := runner.Executor.Run(ctx, Command{
		Name: "gofmt", Args: append([]string{"-l", "--"}, files...), Dir: root,
		Stdout: &output,
	}); err != nil {
		return fmt.Errorf("run gofmt: %w", err)
	}
	if output.overflow {
		return errors.New("gofmt output exceeds limit")
	}
	unformatted := strings.TrimSpace(output.String())
	if unformatted == "" {
		return nil
	}
	return fmt.Errorf("unformatted Go file: %s", strings.Split(unformatted, "\n")[0])
}

func checkSafety(root string) error {
	return walkModuleFiles(root, func(path string, _ fs.DirEntry) error {
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		for _, imported := range parsed.Imports {
			if imported.Path.Value == `"unsafe"` || imported.Path.Value == `"C"` {
				return fmt.Errorf("forbidden production import %s in %s", imported.Path.Value, path)
			}
		}
		for _, group := range parsed.Comments {
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "//go:linkname") {
					return fmt.Errorf("forbidden go:linkname directive in %s", path)
				}
			}
		}
		return nil
	})
}

func walkModuleFiles(root string, visit func(string, fs.DirEntry) error) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root {
				name := entry.Name()
				if name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
					return filepath.SkipDir
				}
				if _, statErr := os.Stat(filepath.Join(path, "go.mod")); statErr == nil {
					return filepath.SkipDir
				} else if !os.IsNotExist(statErr) {
					return statErr
				}
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		return visit(path, entry)
	})
}
