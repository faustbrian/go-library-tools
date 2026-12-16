# CLI Reference

## Security records and bootstrap archives

`golib secrets check --base-sha <commit>` scans committed additions throughout
the ancestor base-to-HEAD range, including intermediate and merge commits, and
the current contents of changed files. This is the ordinary CI path, not
certification of uncommitted/untracked work. Missing or non-ancestor bases fail;
no full-scan fallback is used. A three-minute deadline bounds the changed scan,
including snapshot construction and scanner compilation. Snapshot preparation
still inventories bounded Git objects and bundles HEAD history, but does not
copy unrelated current files.

`golib secrets check` scans repository history and the current tree using the
same bounded sources, pinned scanner and sanitized reporting as the standard
security gate, without compiling modules or running runtime assurance. Scan
failures and unsupported inputs fail closed. A repository-root
`.gitleaksignore` is accepted only when every entry is an exact gitleaks
fingerprint; any other ignore file fails closed (see
[Security](security.md)).

`golib secrets check --print-fingerprints` runs the same full scan locally and
prints the exact fingerprint of every finding that remains after the current
ignore entries, one per line and never match or secret text, ready to review
and add to `.gitleaksignore`. Findings whose fingerprints cannot be entries
are only counted in a closing `#` comment. It refuses to run in CI and cannot
be combined with `--base-sha`.

`golib security validate --directory <path>` validates the v1 risk register,
scanner results, residual-risk references, and per-module release verdicts.
`golib archive validate --file <path>` validates a gzip tar archive with fixed
compressed, entry, and expansion bounds before a caller extracts it.
Zero padding after the tar terminator is accepted within the full expansion
bound; nonzero trailing content and invalid gzip trailers remain rejected.

`golib --help` lists the stable command surface. Policy commands locate the
repository by walking upward to `.golib.yaml`; failure to find it exits with
status 1. Source-only `source-docs` commands instead discover the containing Git
worktree, including from a nested module, without framework configuration.
Invalid command syntax exits with status 2. Failed validation or gates exit
with status 1. Success exits with status 0.

Adjacent commands may opt into one caller-owned bounded cache session through
`GOLIB_TASK_CACHE_ROOT`. The canonical private temporary directory must be named
`golib-cache-session.*` and contain mode-0700 `cache` and `mod` directories for
explicit native repository compilation. Adding all three mode-0700 siblings
`verifier-cache`, `verifier-mod` and `verifier-tmp` separately reuses trusted
verifier compilation across invocations. Partial, symlinked or non-private
compartments fail closed; legacy sessions without those siblings retain fresh
invocation-private verifier caches. Unknown repository commands cannot borrow
either compartment. Cache identities, external cache backends and nested session
opt-ins are sealed after command overrides; lint results, output binaries and
reports remain invocation/pass-owned. The caller must remove the complete
session on success, failure and cancellation. This separates cooperative command
producers, not arbitrary processes through an OS sandbox, and never substitutes
cached results for current-source checks. Tools' `local-check`, `local-ci` and
`metadata-ci` Make routes create and clean this session automatically.

Core commands:

- `golib source-docs inventory|check [--json]` inventories all Git-tracked Go
  variants without compiling or running generators. Inventory findings are
  nonblocking; explicit check mode fails objective error findings. See the
  [source documentation contract](source-documentation.md) for bounds,
  fixture/generated accounting, security, manual-review limits and CI adoption.

- `golib --version` prints `dev` for source builds or the immutable release.
- `golib config validate` validates configuration and both manifests.
- `golib config show --json` emits normalized policy for workflow orchestration.
- `golib inventory [--json]` prints the canonical module inventory.
- `golib inventory --json --base-sha COMMIT` selects committed-change module
  owners and owned reverse consumers. Unknown/shared inputs select all modules;
  invalid Git evidence fails. This does not certify dirty or untracked work.
- `golib consumers validate [--json]` validates the maintained consumer
  inventory and reports active, deferred, and tooling repository counts.
- `golib cohesion check [--json]` validates schema-v2 or optional schema-v3
  family, ownership, lifecycle, environment, dependency, and documentation
  metadata. Schema-v1 repositories receive an explicit adoption-required
  result.
- `golib cohesion catalog consumer|engineering [--json]` renders the validated
  repository projection. The consumer view contains only installable libraries
  and adapters; the engineering view retains every manifest module.
- `golib cohesion aggregate generate --inputs FILE --output DIRECTORY` validates
  a closed, digest-bound repository projection manifest and publishes the four
  deterministic ecosystem catalog files as one failure-atomic set. Projection
  reads are confined to the manifest directory. Writes remain bound to the
  opened output-directory identity, and a source build cannot publish to
  `docs/ecosystem`, including through a symlink or path replacement.
- `golib cohesion aggregate check --inputs FILE --output DIRECTORY` renders the
  same four artifacts in memory and fails when any checked-in byte differs. It
  never rewrites the output directory.
  Aggregation is bounded to 256 repositories, 256 MiB of projection input,
  4,096 modules, and 512 MiB per rendered artifact.
- `golib cohesion sources check --inputs FILE` validates the closed,
  count-bound release source lock. `golib cohesion sources verify --inputs FILE
  --repository IDENTITY` additionally confirms that the current repository's
  strict `.golib.yaml` tool version and checksum-set digest match its locked
  consumer identity. The single typed release-source entry has no prior-release
  pin because its exact commit is resolved from the release tag.
- `golib skill generate --catalog FILE --output DIRECTORY` renders the
  [using-golib skill](using-golib-skill.md) for consuming applications from a
  consumer catalog: `SKILL.md`, a task to module table and the `golib-docs`
  module-cache lookup script. It writes only those three files.
  `golib skill check` with the same arguments renders in memory and fails when
  any checked-in file differs or the script is not executable. The catalog is
  bounded to 64 MiB.
- `golib repository check` validates standalone repository structure.
- `golib specification check [--online]` discovers specification-backed
  modules, validates each module's decision register, conformance matrix,
  module-owned source pins and executable evidence, and optionally verifies
  monitored errata and release feeds against their reviewed digests.
- `golib workflows check` validates GitHub Actions workflows with the centrally
  pinned Actionlint release.
- `golib check --local [--all|--module DIR]` runs the bounded pull-request contract with any
  module-declared service fixtures: formatting,
  module tidiness, unsafe-import checks, tests, vet, configured lint/static
  analysis, the complete security scanner contract, local documentation links,
  and applicable API compatibility. Repeat `--module DIR` to check several
  modules with one executor session; duplicates are checked only once.
  `golib check [--all|--module DIR]` runs the complete enabled contract. Formatting is
  checked by the active `gofmt` executable, keeping it aligned with the Go
  toolchain selected for the repository rather than the CLI build toolchain.
  Configured mutation imports are materialized before mutation verification,
  using the same fail-closed behavior as `golib mutation`.
- `golib check --local --base-sha COMMIT [--all|--module DIR ...]` selects changed
  secret history/files regardless of module security flags, before any
  repository-controlled execution, and adds active
  fuzz smoke after deterministic local checks. The base must be a full lowercase
  ancestor commit SHA available locally. Broader security scanners still follow
  module security flags. It selects configured single-package typed Go
  fuzz targets through actual production/test imports, testdata, and embed
  inputs; module dependency or target configuration changes widen selection.
  Preparation and execution share the native repository cache session, never
  verifier caches. A separate five-minute preparation ceiling covers the causal
  graph and compile-only instrumented binaries, once per selected package/tags/race
  context; preparation runs no test or fuzz functions. Then a three-minute total
  ceiling covers service readiness, binary target discovery and active execution.
  Smoke uses two workers, two seconds of fuzzing per target, a two-minute wall
  deadline per target, and a 15-second native test timeout. Compilation is
  bounded only by the five-minute preparation ceiling.
  Preparation and execution durations are reported separately; together they may
  consume up to eight minutes after ordinary local checks, excluding the existing
  separately bounded service cleanup, with at most 32 selected
  targets from 128 configured candidates. Missing, ambiguous, invalid or
  oversized evidence and failed targets fail the check. Earlier caller deadlines
  remain in effect. This is not a campaign,
  dirty-work certification or proof that published reverse consumers use
  unreleased dependency source. Ordinary local syntax remains unchanged.
- `golib coverage [--module DIR]` collects production-package coverage with exact
  enforcement by default. An explicit `coverage.modules` evidence policy retains
  instrumentation and counts without claiming exact coverage or release readiness;
  see [Verification](verification.md).
- `golib mutation [--module DIR]` verifies or executes mutation evidence.
  Native `LIVED` statuses remain visible when an exact repository-owned
  equivalence review applies; diagnostics report killed and reviewed-equivalent
  counts separately. Survivors lacking review and other incomplete statuses fail.
- `golib mutation --module DIR --package DIR` runs or reuses exactly one
  catalogued mutation-enabled production package, with one worker and a
  20-minute setup/execution deadline. Package directories are relative to the
  selected module; use `.` for its root package. Required service cleanup retains
  its separate 30-second bound. Unknown, disabled or excluded selections and
  exhausted budgets fail. This command does not import a whole legacy archive
  or certify other packages; existing matching package checkpoints remain reusable.
  Native module baselines and integration tests still execute when evidence is
  missing, so a selected campaign can remain expensive. Use it deliberately for
  local or owner-selected scheduled assurance, not ordinary PR feedback.
- `golib mutation import --module DIR --archive PATH --ledger PATH` validates
  an approved legacy checkpoint archive and persists current content-addressed
  evidence without retaining Git identity.
- `golib api check|update [--module DIR]` checks or deliberately updates API
  baselines.
- `golib evidence inspect [--json]` validates attributable evidence records.
- `golib docs check [--module DIR]` validates bounded Markdown navigation and
  optional typed documentation tests.
- `golib docs check --local` checks repository-local Markdown structure and
  links without network access or runtime commands; executable examples still
  require their affected compile/tests.
- `golib docs check --navigation` checks local Markdown heading fragments,
  module documentation reachability from the root README, and personal machine
  paths with a 32 MiB aggregate input limit. It is optional, local-only and
  incompatible with `--local` or `--module`; no process executor is created.
- `golib services cycle [--module DIR]` starts each selected module's declared
  fixtures, waits for readiness, and closes the exact task-owned lease. It does
  not expose detached service state.
- `golib release check [--all|--module DIR]` validates stable versions, tag
  prefixes, module-path major versions, mandatory gates, and repository
  structure. Before a tag exists,
  `golib release dry-run [--all|--module DIR]` also rejects tag collisions,
  retains security scans and SBOM generation, builds task-owned module-proxy
  archives and proves candidate module resolution. It does not start runtime
  services or execute tests, race, coverage or mutation campaigns. Neither
  release command certifies
  runtime qualification or published public consumption. See the
  [release policy](release.md). Omitting the selector or using `--all`
  preserves all-module release validation; `--module` confines release
  metadata, security, tag collision and proxy-consumption work to exactly
  one independently releasable module. Repository structure and specification
  integrity remain repository-wide prerequisites.
- `golib lint baseline [--all|--module DIR]` writes each selected lint-enabled
  module's `.glippy-baseline.json` from its current findings under the
  [lint floor](verification.md#lint-floor).
- `golib upgrade plan|apply --version VERSION --workflow-sha SHA
  --checksums-sha256 DIGEST [--json]` validates and updates the tool version,
  release checksum-set digest, reusable-workflow reference, and workflow input
  as one coordinated change. `plan` never writes files. `apply` refuses a
  released binary other than the target release, then switches on every
  module's `lint` gate and writes every module's lint baseline with that
  release.

Selection and output ordering are deterministic. Required gates fail closed,
including the [lint floor](verification.md#lint-floor) and its findings beyond
each module's baseline.

The process converts interrupts and termination requests into command-context
cancellation. Long-running tools and service leases receive that context;
service cleanup then runs with its own bounded cleanup context.

Released binaries must exactly match `.golib.yaml` for ordinary repository
commands. Catalog projection, aggregation, and source-lock verification use the
executing release identity so one newer released generator can read consumers
that remain correctly pinned to earlier compatible releases. The explicit
`dev` identity is accepted only for deliberate source builds and prevents
circular bootstrap while developing this repository.

The v2 command is installed from
`github.com/faustbrian/go-library-tools/v2/cmd/golib@v2.0.0`. The GitHub
repository and reusable-workflow coordinates remain
`github.com/faustbrian/go-library-tools`; `/v2` is the Go module major-version
suffix, not a branch or repository rename.
