# Compatibility Rehearsals

Compatibility rehearsals compare copied legacy tooling with `golib` against
content-identical package source. A successful new run is not sufficient by
itself: the comparison records selected modules, effective gates, exit states,
coverage denominators, mutation inventories, advisory behavior, and retained
package-specific operations. Service-backed representatives additionally prove
that the same service requirements are selected and that no task-owned
container, network, volume, or fixture lock survives either run.

Preparation hashes tracked consumer content without rewriting module files or
dependency sums and fails if the repository state changes. Both copied and
shared runs install the explicit patched execution compiler from
`rehearsals/.go-version` (Go 1.26.9), not the frozen Go 1.26.6 declaration.
Building `golib` may select the
tooling module's required compiler through Go's automatic toolchain mechanism,
but consumer gates continue under the same patched execution version.

Some internal `v1.0.0` tags were intentionally replaced before public adoption,
leaving historical checksums in the representative repositories. Rehearsals
therefore prepare task-owned alternate module and sum files, refresh only those
internal dependency sums, and select the matching alternate file through a Go
wrapper. Tracked `go.mod`, `go.sum`, package source, fixtures, and evidence stay
unchanged. The wrapper resolves canonical module identities, so disposable
repository snapshots and nested modules select the correct alternate file.
The root alternate module is also exported explicitly for child processes that
resolve the Go executable before applying command-specific environments.
Third-party child modules stop resolution at their own nearest `go.mod`, so an
inherited rehearsal module file cannot replace their dependency graph.

The rehearsal wrapper injects current standalone dependency checksums into a
per-process module-file copy and removes that copy on success, failure, or
cancellation. Versioned external tools run without consumer module flags.
Tracked source, source-comparable sums, and copied legacy tooling remain
unchanged, including when child commands overlap. Legacy tooling's explicit Go
entrypoint is directed through the same wrapper rather than bypassing it, and
GitHub Actions receives the wrapper through its dedicated executable-path
channel. When copied tooling builds a task-local module proxy, the wrapper
materializes that archive's checksum in the per-process sum before a readonly
nested-module command starts. The historical tracked checksum remains intact,
while the command verifies the exact task-local archive it consumes.

Configured fuzz selectors are anchored regular expressions. This matches the
copied contract's exact target discovery and prevents a selector such as
`FuzzDecodeJSON` from also executing `FuzzDecodeJSONBatch`.

Versioned analyzers are compiled without consumer module flags, then executed
against a disposable tracked-source snapshot containing the selected module's
refreshed module and sum files. This is required because Go places
`$GOROOT/bin` ahead of wrapper paths for subprocesses started by `go run`, and
`go/packages` performs module-disabled discovery calls that cannot accept a
`-modfile` flag. The snapshot is task-owned, process-specific, and removed as
soon as the analyzer exits; the representative checkout remains unchanged.

Mutation campaigns use module-identity-scoped workspaces. Verifier source,
coverage profiles, reports, and caches therefore cannot collide when one
repository verifies multiple independently releasable modules.

The same profile also applies to performance runs. `execution-profile.json`
selects `golang.org/x/net v0.60.0` in alternate manifests for modules that
already require it, including the upgrade's transitive graph changes. This
profile leaves the frozen source, declared versions, module roster, and copied
tooling intact. Preparation retains the patched baseline when tidy exposes
unrelated manifest drift, so the tidy gate can still reject that drift.
Gate-owned module-file copies receive the same upgrade without losing their
owned replacements. The consumer wrapper rejects frozen catalog toolchain
selection by explicitly selecting Go 1.26.9 for commands and scanner package loading, even
when the scanner was built with a newer compiler. Analyzer builds retain
their separate tooling compiler.
Results describe the patched execution profile only: they do not qualify the
original Go 1.26.6 / x/net v0.58.0 inputs. Changing this profile invalidates
previous compatibility evidence for those effective inputs. Focused loading
and vulnerability checks do not prove full mutation or performance parity.

Mutation campaigns serialize package tests while retaining parallel mutant
workers. This prevents test-level scheduler contention from deciding short
deadline assertions without reducing the mutant inventory or gate strictness.

Mutation comparison requires the same module and package keys. Shared tooling
MUST discover and kill at least the legacy number of viable mutants for every
key; a lower count fails compatibility. A higher fully killed count is accepted
as strengthened verification because current discovery can expose mutation
points absent from retained legacy evidence. Completed compatibility artifacts
may be reused by explicit workflow run ID after the workflow verifies that all
ten source jobs completed successfully. This permits comparator-only fixes
without repeating content-identical mutation campaigns.

Shared runs temporarily hide copied `.golib` tooling only while validating the
standalone repository contract, then restore it before exercising the package
gate set. Shared fixture files are excluded through task-owned Git metadata.
This keeps production code, tests, evidence inputs, and package behavior
content-identical during parity; each real consumer migration removes copied
tooling and updates tooling-coupled package checks in its own reviewed batch.
Release-decision checks hide copied tooling again so standalone validation sees
the final repository shape; current representative tags then exercise the same
tag-collision decision as the copied release contract without rerunning gates.

Shared lint execution pins `golangci-lint` `v2.14.0`. Its updated importer
reads Go 1.27.2 export data that `v2.13.1` cannot decode, while retaining the
complete configured lint policy. Staticcheck `v0.8.1`, Gosec `v2.29.0`, and
owned security analysis `v1.0.0` retain their released analyzer source while
sharing a task-owned tool-build boundary with `golang.org/x/tools v0.50.0`.
Analysis still uses the selected application module and its configuration;
tool-build flags and dependencies never alter application manifests. Build
diagnostics are bounded and private. Gosec finding and loading classifications
require a completed typed exit status and a validated bounded report, not
Go-wrapper stderr text. Empty Go-selected source fails before scanner execution.
Build and analysis failures remain mandatory.

The shared run also executes the [lint floor](verification.md#lint-floor),
which copied legacy tooling never had. `golib check` runs the floor for every
lint-enabled module only after every other gate of every selected module
passed. Every floor run ends with one `[module] lint-floor passed`, `findings`
or `failed` line; only golangci-lint's issues exit status 1 is findings, and
any other floor failure is `failed` and stops the pass. A source build of golib
skips the tool-version pin check and always runs the current floor, so the
pinned pre-floor representative revisions can report findings.

The shared summary records each module's floor result as `passed`,
`findings`, `failed` or `not-run`, and derives `gates_status` from the
`golib check --all` status alone: a failed check counts as passing only when
every lint-enabled module reported `passed` or `findings` and at least one
reported `findings`. `golib repository check` has its own status file and
`repository_check_status` field, which is never reset. The shared check step
defers its job result to the summary. Comparison requires a passing
repository check, a passing `gates_status` and a floor result for every
lint-enabled module, but does not compare findings. Copied legacy tooling's
advisory NilAway output is no longer compared. Summaries now use schema
version 2, so artifacts from runs before this change (schema version 1)
cannot be reused through `compatibility_source_run_id`.

Other pinned analyzers retain their existing invocation when real patched-Go
loading controls establish compatibility; an older declared importer alone
does not justify changing a tool that does not consume incompatible exports.

## `go-clock`

`go-clock` is the root-only, pure-library rehearsal. The migrated copy retained
the same production and test source while replacing copied `.golib` tooling
with `.golib.yaml`, a thin Makefile, and the reusable workflow caller.

The legacy aggregate command could not complete under Go 1.27 because its
copied Staticcheck 0.7.0 binary could not decode the compiler export data. This
is a legacy toolchain incompatibility rather than a package failure. The shared
tooling used its centrally pinned compatible Staticcheck version and passed.

The rehearsal also established that the package-specific stress and leak tests
were not part of the legacy aggregate command. They are represented as typed
test operations in `.golib.yaml`, so the migrated aggregate contract is
strictly stronger without changing package behavior.

Legacy mutation checkpoints were not imported because their content identity
was not approved for migration. No approval was fabricated. Fresh campaigns
killed 39 of 39 root-package mutants and 155 of 155 `manual` package mutants.
The migrated repository then passed its complete shared contract, including
exact coverage, race, mutation, fuzz, documentation, API, benchmark, static
analysis, security, license, and SBOM gates.

The rehearsal changed no Go source or public API and left no dependency on the
archived monorepo or copied `.golib` implementation.

## Representative Coverage

The current five-repository matrix covers large package trees, genuine
multi-module layouts, PostgreSQL and Valkey fixtures, broker-backed adapters,
specification conformance, external interoperability runtimes, nested release
units, and both large and zero-mutant inventories. `go-authorization` and
`go-transactional-outbox` provide service-backed coverage; `go-knapsack`
provides nested modules and reference interoperability; `go-cloudevents` and
`go-openapi` provide specification-heavy conformance. Each run retains both
implementation summaries and rejects unresolved contract differences.

Performance is evaluated separately with the same immutable representatives and
source-identity rule. See [Performance Rehearsals](performance.md).
