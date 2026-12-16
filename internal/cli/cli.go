// Package cli implements golib command dispatch, exit codes and output routing.
// ExecuteContext is the cancellable entry; Execute uses a background context.
// Streams and arguments remain caller-owned. Commands select their own policy,
// resource and publication boundaries; source-docs alone needs only a Git root.
// The package owns invocation cleanup, not server or ecosystem completion.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/faustbrian/go-library-tools/v2/internal/archivecheck"
	"github.com/faustbrian/go-library-tools/v2/internal/buildinfo"
	"github.com/faustbrian/go-library-tools/v2/internal/cohesion"
	"github.com/faustbrian/go-library-tools/v2/internal/config"
	"github.com/faustbrian/go-library-tools/v2/internal/consumers"
	"github.com/faustbrian/go-library-tools/v2/internal/docscheck"
	"github.com/faustbrian/go-library-tools/v2/internal/evidence"
	"github.com/faustbrian/go-library-tools/v2/internal/gates"
	"github.com/faustbrian/go-library-tools/v2/internal/inventory"
	"github.com/faustbrian/go-library-tools/v2/internal/releasecheck"
	"github.com/faustbrian/go-library-tools/v2/internal/repository"
	"github.com/faustbrian/go-library-tools/v2/internal/repositoryfile"
	"github.com/faustbrian/go-library-tools/v2/internal/securitydocs"
	"github.com/faustbrian/go-library-tools/v2/internal/sourcedocs"
	"github.com/faustbrian/go-library-tools/v2/internal/specification"
	"github.com/faustbrian/go-library-tools/v2/internal/upgrade"
)

const help = `golib validates and executes the Go library repository contract.

Usage:
  golib --version
  golib archive validate --file <path>
  golib security validate --directory <path>
  golib secrets check [--base-sha <commit>]
  golib secrets check --print-fingerprints
  golib check [--local] [--all|--module <directory>]
  golib check --local --module <directory> [--module <directory> ...]
  golib check --local --base-sha <commit> [--all|--module <directory> ...]
  golib cohesion check [--json]
  golib cohesion catalog <consumer|engineering> [--json]
  golib cohesion aggregate <generate|check> --inputs <file> --output <directory>
  golib cohesion sources <check --inputs <file>|verify --inputs <file> --repository <identity>>
  golib config validate
	golib config show --json
  golib inventory [--json]
  golib inventory --json --base-sha <commit>
	golib consumers validate [--json]
  golib repository check [--offline]
  golib specification check [--online]
  golib workflows check
  golib coverage [--module <directory>]
  golib mutation [--module <directory>]
  golib mutation --module <directory> --package <directory>
	golib mutation import --module <directory> --archive <path> --ledger <path>
  golib api check
  golib api update
  golib lint baseline [--all|--module <directory>]
  golib docs check [--module <directory>]
  golib docs check --local
  golib docs check --navigation
  golib source-docs <inventory|check> [--json]
  golib skill <generate|check> --catalog <file> --output <directory>
	golib services cycle [--module <directory>]
  golib release check [--all|--module <directory>]
  golib release dry-run [--all|--module <directory>]
  golib release package --binary <path> --license <path> --output <path>
  golib release archive-check --file <path>
  golib evidence inspect
  golib upgrade <plan|apply> --version <version> --workflow-sha <sha> --checksums-sha256 <digest> [--json]
`

// Execute runs one command and returns a stable process exit code.
func Execute(args []string, workingDirectory string, stdout, stderr io.Writer) int {
	return ExecuteContext(context.Background(), args, workingDirectory, stdout, stderr)
}

// ExecuteContext runs one command with caller-owned non-nil context and output
// writers. It returns 0 for success, 2 for usage refusal and 1 for operation or
// cleanup failure. Arguments/streams remain borrowed and must not be mutated
// concurrently. Cancellation is cooperative around command-specific boundaries;
// it does not contain callback panics or forcibly interrupt arbitrary output I/O.
func ExecuteContext(ctx context.Context, args []string, workingDirectory string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		_, _ = fmt.Fprintln(stdout, buildinfo.Version)
		return 0
	}
	createExecutor := gates.NewProcessExecutor
	if cacheRoot := os.Getenv("GOLIB_TASK_CACHE_ROOT"); cacheRoot != "" {
		createExecutor = func(root string, stdout, stderr io.Writer) (gates.Executor, func() error, error) {
			return gates.NewProcessExecutorWithTaskCache(root, cacheRoot, stdout, stderr)
		}
	}
	return executeContext(ctx, args, workingDirectory, stdout, stderr, createExecutor)
}

type executorFactory func(string, io.Writer, io.Writer) (gates.Executor, func() error, error)

var renderCohesionCatalog = cohesion.RenderMarkdown

func execute(args []string, workingDirectory string, stdout, stderr io.Writer, createExecutor executorFactory) int {
	return executeContext(context.Background(), args, workingDirectory, stdout, stderr, createExecutor)
}

func executeContext(ctx context.Context, args []string, workingDirectory string, stdout, stderr io.Writer, createExecutor executorFactory) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, _ = io.WriteString(stdout, help)
		return 0
	}
	if len(args) == 0 {
		return usage(stderr, "command is required")
	}
	if args[0] == "upgrade" {
		status := executeUpgrade(args[1:], workingDirectory, stdout, stderr)
		if status != 0 || args[1] != "apply" {
			return status
		}
		// The applied release's lint floor starts every module from a fresh
		// baseline. Progress goes to stderr when stdout carries the JSON result.
		progress := stdout
		if slices.Contains(args, "--json") {
			progress = stderr
		}
		return enableLintFloor(ctx, workingDirectory, progress, stderr, createExecutor)
	}
	if len(args) >= 2 && args[0] == "release" && (args[1] == "package" || args[1] == "archive-check") {
		return executeBinaryRelease(ctx, args[1:], stdout, stderr)
	}
	if args[0] == "skill" {
		// The consumer skill renders only from its explicit catalog input.
		return executeSkill(args[1:], workingDirectory, stdout, stderr)
	}
	if args[0] == "source-docs" {
		// Comment inspection consumes Git-tracked source, not framework policy.
		// Test-only and ordinary Go repositories need no synthetic catalog.
		return executeSourceDocumentation(ctx, args[1:], workingDirectory, stdout, stderr)
	}

	root, err := findRoot(workingDirectory)
	if err != nil {
		return failure(stderr, err)
	}
	policy, err := config.Load(root)
	if err != nil {
		return failure(stderr, err)
	}
	if !usesCohesionGeneratorIdentity(args) {
		if err := buildinfo.ValidateRequired(policy.ToolVersion); err != nil {
			return failure(stderr, err)
		}
	}
	if args[0] == "cohesion" {
		return executeCohesion(args[1:], root, policy, stdout, stderr)
	}
	catalog, err := inventory.Load(root, policy)
	if err != nil {
		return failure(stderr, err)
	}

	switch args[0] {
	case "security":
		if len(args) != 4 || args[1] != "validate" || args[2] != "--directory" || args[3] == "" {
			return usage(stderr, "usage: golib security validate --directory <path>")
		}
		if err := securitydocs.ValidateContext(ctx, args[3]); err != nil {
			return failure(stderr, err)
		}
		return publishValidationSuccess(ctx, stdout, stderr, "ecosystem security records valid\n")
	case "archive":
		if len(args) != 4 || args[1] != "validate" || args[2] != "--file" || args[3] == "" {
			return usage(stderr, "usage: golib archive validate --file <path>")
		}
		archive, openErr := repositoryfile.OpenContext(ctx, args[3], 256<<20)
		if openErr != nil {
			return failure(stderr, fmt.Errorf("open archive: %w", openErr))
		}
		validateErr := archivecheck.Validate(archive, archivecheck.Limits{
			Entries:         100_000,
			Bytes:           1 << 30,
			CompressedBytes: 256 << 20,
		})
		closeErr := archive.Close()
		if validateErr != nil || closeErr != nil {
			return failure(stderr, errors.Join(validateErr, closeErr))
		}
		return publishValidationSuccess(ctx, stdout, stderr, "bootstrap archive valid\n")
	case "secrets":
		changed := len(args) == 4 && args[1] == "check" && args[2] == "--base-sha" && args[3] != ""
		fingerprints := len(args) == 3 && args[1] == "check" && args[2] == "--print-fingerprints"
		if !changed && !fingerprints && (len(args) != 2 || args[1] != "check") {
			return usage(stderr, "usage: golib secrets check")
		}
		if fingerprints && continuousIntegration() {
			return failure(stderr, errors.New("golib secrets check --print-fingerprints is local-only and refuses to run in CI"))
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			runner := gates.Runner{Root: root, Executor: executor, Output: stdout}
			if changed {
				return runner.SecretsChanges(ctx, args[3])
			}
			if fingerprints {
				return runner.SecretFingerprints(ctx)
			}
			return runner.Secrets(ctx)
		})
	case "check":
		local := len(args) > 1 && args[1] == "--local"
		selectionArguments := args[1:]
		if local {
			selectionArguments = args[2:]
		}
		base := ""
		if local && len(selectionArguments) > 0 && selectionArguments[0] == "--base-sha" {
			if len(selectionArguments) < 2 || selectionArguments[1] == "" {
				return usage(stderr, "changed local checks require --base-sha <commit>")
			}
			base, selectionArguments = selectionArguments[1], selectionArguments[2:]
		}
		selection, usageError := moduleSelection(selectionArguments, catalog.Modules)
		if local && len(selectionArguments) > 2 {
			selection, usageError = repeatedModuleSelection(selectionArguments)
		}
		if usageError != nil {
			return usage(stderr, "usage: golib check [--local] [--all|--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			runner := gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}
			if local {
				if base != "" {
					return runner.LocalChanges(ctx, selection, base)
				}
				return runner.Local(ctx, selection)
			}
			return runner.Check(ctx, selection)
		})
	case "config":
		if len(args) == 2 && args[1] == "validate" {
			_, _ = fmt.Fprintf(stdout, "configuration valid: %s\n", catalog.Repository)
			return 0
		}
		if len(args) == 3 && args[1] == "show" && args[2] == "--json" {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(policy); err != nil {
				return failure(stderr, fmt.Errorf("write configuration: %w", err))
			}
			return 0
		}
		return usage(stderr, "usage: golib config <validate|show --json>")
	case "repository":
		if len(args) < 2 || len(args) > 3 || args[1] != "check" || (len(args) == 3 && args[2] != "--offline") {
			return usage(stderr, "usage: golib repository check [--offline]")
		}
		checkRepository := repository.Check
		if len(args) == 3 {
			checkRepository = repository.CheckOffline
		}
		if err := checkRepository(root, catalog); err != nil {
			return failure(stderr, err)
		}
		_, _ = io.WriteString(stdout, "standalone repository contract passed\n")
		return 0
	case "specification":
		if len(args) < 2 || len(args) > 3 || args[1] != "check" || (len(args) == 3 && args[2] != "--online") {
			return usage(stderr, "usage: golib specification check [--online]")
		}
		var report specification.Report
		var checkError error
		if len(args) == 3 {
			report, checkError = specification.CheckOnline(ctx, root, catalog, &http.Client{})
		} else {
			report, checkError = specification.Check(root, catalog)
		}
		if checkError != nil {
			return failure(stderr, checkError)
		}
		_, _ = fmt.Fprintf(stdout, "specification decisions valid: %d module(s), %d decision(s)\n", report.Modules, report.Decisions)
		return 0
	case "workflows":
		if len(args) != 2 || args[1] != "check" {
			return usage(stderr, "usage: golib workflows check")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Executor: executor, Output: stdout}).Workflows(ctx)
		})
	case "inventory":
		if len(args) == 4 && args[1] == "--json" && args[2] == "--base-sha" {
			return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
				modules, err := (gates.Runner{Root: root, Catalog: catalog, Executor: executor}).ChangedModules(ctx, args[3])
				if err != nil {
					return err
				}
				catalog.Modules = modules
				return json.NewEncoder(stdout).Encode(catalog)
			})
		}
		if len(args) == 1 {
			_, _ = fmt.Fprintf(stdout, "%s: %d module(s)\n", catalog.Repository, len(catalog.Modules))
			return 0
		}
		if len(args) != 2 || args[1] != "--json" {
			return usage(stderr, "usage: golib inventory [--json]")
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(catalog); err != nil {
			return failure(stderr, fmt.Errorf("write inventory: %w", err))
		}
		return 0
	case "consumers":
		if len(args) < 2 || args[1] != "validate" || (len(args) == 3 && args[2] != "--json") || len(args) > 3 {
			return usage(stderr, "usage: golib consumers validate [--json]")
		}
		manifest, err := consumers.Load(root, "consumers.json")
		if err != nil {
			return failure(stderr, err)
		}
		summary := manifest.Summary()
		if len(args) == 3 {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(summary); err != nil {
				return failure(stderr, fmt.Errorf("write consumer inventory: %w", err))
			}
			return 0
		}
		_, err = fmt.Fprintf(stdout, "consumer inventory valid: %d total, %d active, %d deferred, %d tooling\n", summary.Total, summary.Active, summary.Deferred, summary.Tooling)
		if err != nil {
			return failure(stderr, fmt.Errorf("write consumer inventory: %w", err))
		}
		return 0
	case "lint":
		if len(args) < 2 || args[1] != "baseline" {
			return usage(stderr, "usage: golib lint baseline [--all|--module <directory>]")
		}
		selection, usageError := moduleSelection(args[2:], catalog.Modules)
		if usageError != nil {
			return usage(stderr, "usage: golib lint baseline [--all|--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).LintBaselines(ctx, selection)
		})
	case "api":
		if len(args) < 2 || (args[1] != "check" && args[1] != "update") {
			return usage(stderr, "usage: golib api <check|update> [--module <directory>]")
		}
		selection, usageError := moduleSelection(args[2:], catalog.Modules)
		if usageError != nil {
			return usage(stderr, "usage: golib api <check|update> [--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).API(ctx, selection, args[1] == "update")
		})
	case "coverage":
		selection, usageError := moduleSelection(args[1:], catalog.Modules)
		if usageError != nil {
			return usage(stderr, "usage: golib coverage [--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).Coverage(ctx, selection)
		})
	case "mutation":
		if len(args) > 1 && args[1] == "import" {
			options, usageError := mutationImportArguments(args[2:])
			if usageError != nil {
				return usage(stderr, "usage: golib mutation import --module <directory> --archive <path> --ledger <path>")
			}
			return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
				return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).MutationImport(
					ctx, options.module, options.archive, options.ledger,
				)
			})
		}
		if slices.Contains(args[1:], "--package") {
			options, usageError := mutationPackageArguments(args[1:])
			if usageError != nil {
				return usage(stderr, "usage: golib mutation --module <directory> --package <directory>")
			}
			return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
				return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).MutationPackage(
					ctx, options.module, options.directory,
				)
			})
		}
		selection, usageError := moduleSelection(args[1:], catalog.Modules)
		if usageError != nil {
			return usage(stderr, "usage: golib mutation [--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).Mutation(ctx, selection)
		})
	case "docs":
		if len(args) == 3 && args[1] == "check" && args[2] == "--navigation" {
			modules := make([]string, 0, len(catalog.Modules))
			for _, module := range catalog.Modules {
				if module.Directory == "." || module.Gates["documentation"] {
					modules = append(modules, module.Directory)
				}
			}
			if err := docscheck.CheckNavigationContext(ctx, root, modules); err != nil {
				if ctx.Err() != nil {
					return failure(stderr, ctx.Err())
				}
				return failure(stderr, errors.New("documentation navigation failed; inspect fragments, reachability and public paths"))
			}
			return publishValidationSuccess(ctx, stdout, stderr, "documentation navigation valid\n")
		}
		if len(args) == 3 && args[1] == "check" && args[2] == "--local" {
			if err := docscheck.CheckContext(ctx, root); err != nil {
				if ctx.Err() != nil {
					return failure(stderr, ctx.Err())
				}
				// Link destinations and wrapped filesystem errors may contain private
				// content. Keep the CI diagnostic independent of repository input.
				return failure(stderr, errors.New("local documentation validation failed; inspect local Markdown links"))
			}
			return publishValidationSuccess(ctx, stdout, stderr, "local documentation valid\n")
		}
		if len(args) < 2 || args[1] != "check" {
			return usage(stderr, "usage: golib docs check [--module <directory>]")
		}
		selection, usageError := moduleSelection(args[2:], catalog.Modules)
		if usageError != nil {
			return usage(stderr, "usage: golib docs check [--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).Docs(ctx, selection)
		})
	case "services":
		if len(args) < 2 || args[1] != "cycle" {
			return usage(stderr, "usage: golib services cycle [--module <directory>]")
		}
		selection, usageError := moduleSelection(args[2:], catalog.Modules)
		if usageError != nil {
			return usage(stderr, "usage: golib services cycle [--module <directory>]")
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).ServiceCycle(ctx, selection)
		})
	case "release":
		if len(args) < 2 || (args[1] != "check" && args[1] != "dry-run") {
			return usage(stderr, "usage: golib release <check|dry-run> [--all|--module <directory>]")
		}
		directory, usageError := releaseModuleSelection(args[2:])
		if usageError != nil {
			return usage(stderr, usageError.Error())
		}
		var selection []string
		var validationError error
		if directory == "" {
			selection, validationError = releasecheck.Validate(catalog, policy)
		} else {
			selection, validationError = releasecheck.Validate(catalog, policy, directory)
		}
		if validationError != nil {
			return failure(stderr, validationError)
		}
		if validationError := repository.Check(root, catalog); validationError != nil {
			return failure(stderr, validationError)
		}
		if args[1] == "check" {
			_, _ = fmt.Fprintf(stdout, "release contract passed for %d module(s)\n", len(selection))
			return 0
		}
		return withExecutor(root, stdout, stderr, createExecutor, func(executor gates.Executor) error {
			return (gates.Runner{Root: root, Catalog: catalog, Policy: policy, Executor: executor, Output: stdout}).ReleaseDryRun(ctx, selection)
		})
	case "evidence":
		if len(args) < 2 || args[1] != "inspect" || (len(args) == 3 && args[2] != "--json") || len(args) > 3 {
			return usage(stderr, "usage: golib evidence inspect [--json]")
		}
		modules := make([]string, 0, len(catalog.Modules))
		for _, module := range catalog.Modules {
			modules = append(modules, module.Directory)
		}
		records, inspectError := evidence.Inspect(root, policy.Evidence.Root, catalog.Repository, modules)
		if inspectError != nil {
			return failure(stderr, inspectError)
		}
		if len(args) == 3 {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(records); err != nil {
				return failure(stderr, fmt.Errorf("write evidence inventory: %w", err))
			}
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "%d valid evidence record(s)\n", len(records))
		return 0
	default:
		return usage(stderr, "unknown command: "+args[0])
	}
}

func usesCohesionGeneratorIdentity(args []string) bool {
	return len(args) >= 2 && args[0] == "cohesion" && (args[1] == "catalog" || args[1] == "aggregate" || args[1] == "sources")
}

func executeCohesion(args []string, root string, policy config.Config, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "sources" {
		usageMessage := "usage: golib cohesion sources <check --inputs <file>|verify --inputs <file> --repository <identity>>"
		if len(args) != 4 && len(args) != 6 {
			return usage(stderr, usageMessage)
		}
		if args[2] != "--inputs" || args[3] == "" {
			return usage(stderr, usageMessage)
		}
		lock, err := cohesion.LoadSourceLock(resolveCohesionPath(root, args[3]))
		if err != nil {
			return failure(stderr, err)
		}
		switch {
		case len(args) == 4 && args[1] == "check":
			_, _ = fmt.Fprintf(stdout, "cohesion sources check passed: %d repositories\n", len(lock.Repositories))
			return 0
		case len(args) == 6 && args[1] == "verify" && args[4] == "--repository" && args[5] != "":
			catalog, err := inventory.Load(root, policy)
			if err != nil {
				return failure(stderr, err)
			}
			if catalog.Repository != args[5] {
				return failure(stderr, fmt.Errorf("current repository identity %s does not match requested source identity %s", catalog.Repository, args[5]))
			}
			if err := lock.VerifyPolicy(args[5], policy.ToolVersion, policy.ToolChecksumsSHA256); err != nil {
				return failure(stderr, err)
			}
			_, _ = fmt.Fprintf(stdout, "cohesion source policy verified: %s\n", args[5])
			return 0
		default:
			return usage(stderr, usageMessage)
		}
	}
	if len(args) >= 1 && args[0] == "aggregate" {
		action, inputs, output, err := cohesionAggregateArguments(args[1:])
		if err != nil {
			return usage(stderr, "usage: golib cohesion aggregate <generate|check> --inputs <file> --output <directory>")
		}
		inputs = resolveCohesionPath(root, inputs)
		output = resolveCohesionPath(root, output)
		generateAggregate := cohesion.GenerateAggregate
		if action == "generate" && buildinfo.Version == "dev" {
			publicOutput, pathError := sameCohesionPath(output, filepath.Join(root, "docs", "ecosystem"))
			if pathError != nil {
				return failure(stderr, fmt.Errorf("resolve cohesion publication path: %w", pathError))
			}
			if publicOutput {
				return failure(stderr, errors.New("source build cannot publish cohesion catalogs; use a released checksummed binary"))
			}
			generateAggregate = func(inputsPath, outputDirectory string, identity cohesion.Identity) error {
				return cohesion.GenerateAggregateProtected(inputsPath, outputDirectory, filepath.Join(root, "docs", "ecosystem"), identity)
			}
		}
		identity := currentCohesionIdentity()
		if action == "generate" {
			err = generateAggregate(inputs, output, identity)
		} else {
			err = cohesion.CheckAggregate(inputs, output, identity)
		}
		if err != nil {
			return failure(stderr, err)
		}
		_, _ = fmt.Fprintf(stdout, "cohesion aggregate %s passed\n", action)
		return 0
	}
	if len(args) >= 1 && args[0] == "catalog" {
		if len(args) < 2 || len(args) > 3 || (args[1] != "consumer" && args[1] != "engineering") || (len(args) == 3 && args[2] != "--json") {
			return usage(stderr, "usage: golib cohesion catalog <consumer|engineering> [--json]")
		}
		catalog, report := cohesion.LoadAndCheck(root, policy)
		if !report.Valid {
			return failure(stderr, errors.New("cohesion metadata is invalid"))
		}
		envelope, err := cohesion.Project(catalog, args[1], currentCohesionIdentity())
		if err != nil {
			return failure(stderr, err)
		}
		if len(args) == 3 {
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(envelope); err != nil {
				return failure(stderr, fmt.Errorf("write cohesion catalog: %w", err))
			}
			return 0
		}
		markdown, err := renderCohesionCatalog(envelope)
		if err != nil {
			return failure(stderr, err)
		}
		if _, err := stdout.Write(markdown); err != nil {
			return failure(stderr, fmt.Errorf("write cohesion catalog: %w", err))
		}
		return 0
	}
	if len(args) < 1 || args[0] != "check" || len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
		return usage(stderr, "usage: golib cohesion <check [--json]|catalog <consumer|engineering> [--json]|aggregate <generate|check> --inputs <file> --output <directory>|sources <check --inputs <file>|verify --inputs <file> --repository <identity>>>")
	}
	report := cohesion.Check(root, policy)
	if len(args) == 2 {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return failure(stderr, fmt.Errorf("write cohesion report: %w", err))
		}
		if report.Valid {
			return 0
		}
		return 1
	}
	if report.Valid {
		_, _ = fmt.Fprintf(stdout, "cohesion metadata valid: %d module(s)\n", *report.Summary.TotalModules)
		return 0
	}
	for _, diagnostic := range report.Diagnostics {
		_, _ = fmt.Fprintf(stdout, "%s: %s: %s\n", diagnostic.Code, diagnostic.Path, diagnostic.Message)
	}
	return 1
}

func cohesionAggregateArguments(args []string) (string, string, string, error) {
	if len(args) != 5 || (args[0] != "generate" && args[0] != "check") {
		return "", "", "", errors.New("invalid cohesion aggregate arguments")
	}
	values := map[string]string{}
	for pair := range slices.Chunk(args[1:], 2) {
		flag, value := pair[0], pair[len(pair)-1]
		if (flag != "--inputs" && flag != "--output") || value == "" {
			return "", "", "", errors.New("invalid cohesion aggregate arguments")
		}
		if _, exists := values[flag]; exists {
			return "", "", "", errors.New("duplicate cohesion aggregate argument")
		}
		values[flag] = value
	}
	return args[0], values["--inputs"], values["--output"], nil
}

func resolveCohesionPath(root, value string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Join(root, value)
}

func sameCohesionPath(left, right string) (bool, error) {
	return sameCohesionPathWithCanonicalizer(left, right, canonicalCohesionPath)
}

func sameCohesionPathWithCanonicalizer(left, right string, canonicalize func(string) (string, error)) (bool, error) {
	leftCanonical, err := canonicalize(left)
	if err != nil {
		return false, err
	}
	rightCanonical, err := canonicalize(right)
	if err != nil {
		return false, err
	}
	return leftCanonical == rightCanonical, nil
}

func canonicalCohesionPath(value string) (string, error) {
	return canonicalCohesionPathWithFunctions(value, filepath.Abs, filepath.EvalSymlinks)
}

func canonicalCohesionPathWithFunctions(value string, absolutePath func(string) (string, error), evaluateSymlinks func(string) (string, error)) (string, error) {
	absolute, err := absolutePath(value)
	if err != nil {
		return "", err
	}
	current := filepath.Clean(absolute)
	missing := make([]string, 0)
	for {
		resolved, err := evaluateSymlinks(current)
		if err == nil {
			for _, component := range slices.Backward(missing) {
				resolved = filepath.Join(resolved, component)
			}
			return filepath.Clean(resolved), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}

func currentCohesionIdentity() cohesion.Identity {
	publicationStatus := "unpublished"
	if buildinfo.Version != "dev" {
		publicationStatus = "published"
	}
	return cohesion.Identity{
		DesignLanguageVersion: buildinfo.DesignLanguageVersion,
		DesignLanguageSHA256:  buildinfo.DesignLanguageSHA256,
		SourceIdentity:        buildinfo.DesignLanguageSourceIdentity,
		ToolingVersion:        buildinfo.Version,
		PublicationStatus:     publicationStatus,
	}
}

type upgradeOptions struct {
	action  string
	request upgrade.Request
	json    bool
}

func executeUpgrade(args []string, workingDirectory string, stdout, stderr io.Writer) int {
	options, err := parseUpgradeArguments(args)
	if err != nil {
		return usage(stderr, err.Error()+"\nusage: golib upgrade <plan|apply> --version <version> --workflow-sha <sha> --checksums-sha256 <digest> [--json]")
	}
	root, err := findRoot(workingDirectory)
	if err != nil {
		return failure(stderr, err)
	}
	var result upgrade.Result
	if options.action == "apply" {
		// Apply then writes lint baselines with this binary, which must be the
		// release being pinned, or a source build.
		if err := buildinfo.ValidateRequired(options.request.Version); err != nil {
			return failure(stderr, err)
		}
		result, err = upgrade.Apply(root, options.request)
	} else {
		result, err = upgrade.Plan(root, options.request)
	}
	if err != nil {
		return failure(stderr, err)
	}
	if options.json {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			return failure(stderr, fmt.Errorf("write upgrade result: %w", err))
		}
		return 0
	}
	if _, err := io.WriteString(stdout, result.Human(options.action == "apply")); err != nil {
		return failure(stderr, fmt.Errorf("write upgrade result: %w", err))
	}
	return 0
}

// enableLintFloor switches on every module's lint gate and writes each module's
// glippy baseline with the release that is now pinned.
func enableLintFloor(ctx context.Context, workingDirectory string, stdout, stderr io.Writer, createExecutor executorFactory) int {
	root, err := findRoot(workingDirectory)
	if err != nil {
		return failure(stderr, err)
	}
	policy, err := config.Load(root)
	if err != nil {
		return failure(stderr, err)
	}
	changed, err := upgrade.EnableLint(root, policy.Manifests.Modules)
	if err != nil {
		return failure(stderr, err)
	}
	if changed {
		_, _ = fmt.Fprintf(stdout, "lint gate enabled: %s\n", policy.Manifests.Modules)
	}
	return executeContext(ctx, []string{"lint", "baseline", "--all"}, workingDirectory, stdout, stderr, createExecutor)
}

func parseUpgradeArguments(args []string) (upgradeOptions, error) {
	if len(args) == 0 {
		return upgradeOptions{}, errors.New("upgrade action is required")
	}
	if args[0] != "plan" && args[0] != "apply" {
		return upgradeOptions{}, errors.New("upgrade action must be plan or apply")
	}
	options := upgradeOptions{action: args[0]}
	values := make(map[string]string, 3)
	for index := 1; index < len(args); {
		if args[index] == "--json" {
			if options.json {
				return upgradeOptions{}, errors.New("upgrade JSON flag is duplicated")
			}
			options.json = true
			index++
		} else {
			if index+1 >= len(args) {
				return upgradeOptions{}, errors.New("upgrade flag has no value")
			}
			flag, value := args[index], args[index+1]
			if value == "" || (flag != "--version" && flag != "--workflow-sha" && flag != "--checksums-sha256") {
				return upgradeOptions{}, errors.New("upgrade arguments are malformed")
			}
			if _, duplicate := values[flag]; duplicate {
				return upgradeOptions{}, errors.New("upgrade argument is duplicated")
			}
			values[flag] = value
			index += 2
		}
	}
	if len(values) != 3 {
		return upgradeOptions{}, errors.New("upgrade release identity is incomplete")
	}
	options.request = upgrade.Request{
		Version: values["--version"], WorkflowSHA: values["--workflow-sha"], ChecksumsSHA256: values["--checksums-sha256"],
	}
	return options, nil
}

type mutationImportOptions struct {
	module  string
	archive string
	ledger  string
}

type mutationPackageOptions struct {
	module    string
	directory string
}

func mutationPackageArguments(args []string) (mutationPackageOptions, error) {
	if len(args) != 4 {
		return mutationPackageOptions{}, errors.New("mutation package selection requires module and package directories")
	}
	values := make(map[string]string, 2)
	for index := 0; index < len(args); index += 2 {
		flag, value := args[index], args[index+1]
		if value == "" || (flag != "--module" && flag != "--package") {
			return mutationPackageOptions{}, errors.New("mutation package arguments are malformed")
		}
		if _, duplicate := values[flag]; duplicate {
			return mutationPackageOptions{}, errors.New("mutation package arguments are duplicated")
		}
		values[flag] = value
	}
	return mutationPackageOptions{module: values["--module"], directory: values["--package"]}, nil
}

func mutationImportArguments(args []string) (mutationImportOptions, error) {
	if len(args) != 6 {
		return mutationImportOptions{}, errors.New("mutation import requires module, archive, and ledger paths")
	}
	values := make(map[string]string, 3)
	for pair := range slices.Chunk(args, 2) {
		flag, value := pair[0], pair[len(pair)-1]
		if value == "" || (flag != "--module" && flag != "--archive" && flag != "--ledger") {
			return mutationImportOptions{}, errors.New("mutation import arguments are malformed")
		}
		if _, duplicate := values[flag]; duplicate {
			return mutationImportOptions{}, errors.New("mutation import arguments are duplicated")
		}
		values[flag] = value
	}
	return mutationImportOptions{module: values["--module"], archive: values["--archive"], ledger: values["--ledger"]}, nil
}

func withExecutor(root string, stdout, stderr io.Writer, create executorFactory, run func(gates.Executor) error) int {
	executor, cleanup, err := create(root, stdout, stderr)
	if err != nil {
		return failure(stderr, err)
	}
	runError := run(executor)
	cleanupError := cleanup()
	if err := errors.Join(runError, cleanupError); err != nil {
		return failure(stderr, err)
	}
	return 0
}

func moduleSelection(args []string, modules []inventory.Module) ([]string, error) {
	if len(args) == 0 || (len(args) == 1 && args[0] == "--all") {
		selection := make([]string, 0, len(modules))
		for _, module := range modules {
			selection = append(selection, module.Directory)
		}
		return selection, nil
	}
	if len(args) == 2 && args[0] == "--module" && args[1] != "" {
		return []string{args[1]}, nil
	}
	return nil, errors.New("usage: golib check [--all|--module <directory>]")
}

func repeatedModuleSelection(args []string) ([]string, error) {
	if len(args)%2 != 0 || len(args) > inventory.MaximumModules*2 {
		return nil, errors.New("invalid module selection")
	}
	selection := make([]string, 0, len(args)/2)
	for index := 0; index < len(args); index += 2 {
		if args[index] != "--module" || args[index+1] == "" {
			return nil, errors.New("invalid module selection")
		}
		selection = append(selection, args[index+1])
	}
	return selection, nil
}

func releaseModuleSelection(args []string) (string, error) {
	if len(args) == 0 || (len(args) == 1 && args[0] == "--all") {
		return "", nil
	}
	if len(args) == 2 && args[0] == "--module" && args[1] != "" {
		return args[1], nil
	}
	return "", errors.New("usage: golib release <check|dry-run> [--all|--module <directory>]")
}

func findRoot(start string) (string, error) {
	if !filepath.IsAbs(start) {
		return "", errors.New("locate repository root: working directory must be absolute")
	}
	current := filepath.Clean(start)
	for {
		info, statErr := os.Stat(filepath.Join(current, ".golib.yaml"))
		if statErr == nil && !info.IsDir() {
			return current, nil
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("locate repository root: %w", statErr)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", errors.New("locate repository root: .golib.yaml not found")
		}
		current = parent
	}
}

// publishValidationSuccess owns the terminal context observation after validation
// and resource cleanup, before either validation command announces success.
func publishValidationSuccess(ctx context.Context, stdout, stderr io.Writer, message string) int {
	if err := ctx.Err(); err != nil {
		return failure(stderr, err)
	}
	_, _ = io.WriteString(stdout, message)
	return 0
}

func usage(stderr io.Writer, message string) int {
	_, _ = fmt.Fprintln(stderr, message)
	return 2
}

func failure(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintln(stderr, err)
	return 1
}

func executeSourceDocumentation(ctx context.Context, args []string, root string, stdout, stderr io.Writer) int {
	if len(args) < 1 || len(args) > 2 || (args[0] != "inventory" && args[0] != "check") || (len(args) == 2 && args[1] != "--json") {
		return usage(stderr, "usage: golib source-docs <inventory|check> [--json]")
	}
	gitRoot, err := sourcedocs.Root(ctx, root)
	if err != nil {
		return failure(stderr, err)
	}
	report, err := sourcedocs.Audit(ctx, gitRoot)
	if err != nil {
		return failure(stderr, err)
	}
	if len(args) == 2 {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return failure(stderr, errors.New("write source documentation inventory failed"))
		}
	} else {
		for _, finding := range report.Findings {
			if _, err := fmt.Fprintf(stdout, "%q:%d: %s: %s (%s)\n", finding.Path, finding.Line, finding.Code, finding.Message, finding.Severity); err != nil {
				return failure(stderr, errors.New("write source documentation inventory failed"))
			}
		}
		if _, err := fmt.Fprintf(stdout, "source documentation inventory: %d module boundaries, %d Go files, %d vendor files excluded\n", len(report.Modules), len(report.Files), report.ExcludedVendorFiles); err != nil {
			return failure(stderr, errors.New("write source documentation inventory failed"))
		}
	}
	if err := ctx.Err(); err != nil {
		return failure(stderr, err)
	}
	if args[0] == "check" && report.HasErrors() {
		return 1
	}
	return 0
}

// continuousIntegration reports a CI runner, where printing fingerprints of
// findings into shared logs is refused. CI and GITHUB_ACTIONS count unless
// empty, false or 0; the other markers count whenever they are non-empty.
func continuousIntegration() bool {
	for _, name := range []string{"CI", "GITHUB_ACTIONS"} {
		value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
		if value != "" && value != "false" && value != "0" {
			return true
		}
	}
	for _, name := range []string{"JENKINS_URL", "TF_BUILD", "TEAMCITY_VERSION", "CODEBUILD_BUILD_ID"} {
		if os.Getenv(name) != "" {
			return true
		}
	}
	return false
}
