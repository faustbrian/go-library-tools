# Changelog

All notable changes to this project are documented in this file.

## Unreleased

## 2.15.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.15.0 tag and release.

### Changed

- Remove all but two of the repository-specific exceptions from the
  central secrets policy, which now holds only the `generic-api-key`
  scope, the CI tooling checkout exclusion and the historical apidiff
  tool-version identities. Two of those identities remain as kept
  repository-specific historical exceptions: the Password
  `tools/versions.env` value and the go-library-tools
  `internal/gates/api.go` and rehearsal paths. Repositories carry their
  other reviewed false positives as exact fingerprints in a root
  `.gitleaksignore`; a repository that relied on a removed central
  exception fails the secrets gate until it adds those entries. The
  pinned-scanner tests for the removed exceptions are deleted; the general
  end-to-end cases of the deleted policy-source history test (a credential
  only on a non-HEAD branch, an untracked credential, the exact redacted
  location and unchanged refs) move to the shared secrets owner test. See
  [Security](docs/security.md).

## 2.14.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.14.0 tag and release.

### Fixed

- Bound fuzz smoke package compilation only by the unchanged five-minute
  preparation ceiling instead of a two-minute cap per compile. A cold
  race-instrumented compile of a large package could exceed two minutes on
  a hosted runner and fail the quality job after every other gate passed.
  The worst-case duration doesn't change. See
  [Verification](docs/verification.md).

## 2.13.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.13.0 tag and release.

### Changed

- Pin glippy v1.15.0 for the lint floor. `nil-flow` reports less after a
  positive length check and on a failed decode's error path, and more for
  struct fields, decode wrappers and copies of values `json.Unmarshal` may
  leave nil, so a module's baseline can gain or lose entries; regenerate it
  with `golib lint baseline`. See [Verification](docs/verification.md#lint-floor).

- List go-identity in the consumer inventory, so the `update-consumers`
  rollout upgrades it with the other active consumers.

- The glippy lint floor adds five context and lifecycle rules at `warn`:
  `context/no-background` reports `context.Background`, `context.TODO` and
  `context.WithoutCancel`; `context/no-stored-context` reports struct fields
  that hold a context; `lifecycle/no-process-control` reports the builtin
  `panic`, `os.Exit` and the `log.Fatal` variants; `http/no-default-client`
  reports `http.DefaultClient` and `http.DefaultTransport` (the
  `http.Get`-style helpers stay with `call-without-context`); and
  `http/client-timeout` reports `http.Client` values built without a
  positive `Timeout`. The floor has no entrypoint exemption, so `main` and
  `cmd` packages are checked too. It keeps glippy's default `fail-on`, so
  these findings fail like the other floor rules: a module that pins this
  release must regenerate its baseline with `golib lint baseline`, which
  takes in the existing findings, and new findings of these rules then fail
  `golib check`. Approve each deliberate site in place, including a
  documented `Must...` panic, with `//glippy:ignore <rule> -- <reason>` and
  regenerate the baseline in the same change. See
  [Verification](docs/verification.md#lint-floor).

## 2.12.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.12.0 tag and release.

### Added

- Accept a repository-root `.gitleaksignore` in security-enabled checks
  when every entry is an exact gitleaks fingerprint. A
  `<path>:<rule-id>:<line>` entry suppresses any finding of that rule at
  that path and line, whatever its content, in every commit and the
  current tree, so it survives squash merges; a
  `<commit>:<path>:<rule-id>:<line>` entry is bound to one commit's
  history finding. A repository can then clear a reviewed false positive
  without a Tools change or release. Symlinks, oversized files, wildcards,
  path-only or rule-only lines and any other content still fail the gate,
  with a diagnostic that names only the line number. The entries apply in
  full and changed-range runs, and inline `gitleaks:allow` stays ignored.
  See [Security](docs/security.md).
- Add `golib secrets check --print-fingerprints`, which prints the exact
  fingerprint of every remaining secret finding for a `.gitleaksignore`
  entry, never match or secret text. Fingerprints that cannot be entries
  are only counted. It refuses to run in CI.

### Changed

- Build the pinned gitleaks scanner once with the caller's environment and
  run it isolated from the caller's Git setup: inherited `GIT_*` variables
  are dropped, `HOME` and `XDG_CONFIG_HOME` point at an empty directory,
  and personal, system and command-scope configuration, system and XDG
  default attributes, `GIT_DIFF_OPTS` and init templates are disabled. The
  history snapshot is created from an empty template, and its own init,
  fetch and object checks run with the same configuration isolation; the
  history inventory and bundle that read the caller's repository keep the
  caller's Git environment and report an untrusted-ownership refusal with
  a fixed message. A local scan therefore ignores personal and system Git
  configuration, attributes, templates and command-scope configuration
  that could drop findings, the root commit or commit attribution, while
  the scanner's module download keeps the caller's proxy and certificate
  configuration. Only the scanner's typed exit status 42 classifies
  findings. Explicit log options for the patch format remain as defence in
  depth.

## 2.11.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.11.0 tag and release.

### Changed

- Shard library-ci's `Quality / selected modules` job. It now runs one
  matrix job per group of at most eight selected modules, so each job's
  share of a repository with many modules is bounded. A selection of
  eight or fewer modules keeps the single job and its
  `evidence-selected-modules` artifact; larger selections name each job and
  artifact by shard. Required still fails when any shard fails, is cancelled
  or is missing, and the release rehearsal runs once, in the first shard. The
  local-test budget and the fuzz smoke candidate and target limits now apply
  per shard. On metadata-only changes the skipped quality check shows the
  unexpanded name `${{ matrix.shard.name }}`, so branch protection should
  keep requiring only `Required`. See
  [Workflows](docs/workflows.md#consumer-workflows).

## 2.10.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.10.0 tag and release.

### Added

- Add a `valkey-tls` service fixture: a TLS-only, password-protected Valkey
  primary and one replica that follows it over TLS, trusting a CA generated
  for each lease. The certificate names only `localhost`, so consumers can
  prove server-name verification, and the primary allows `DEBUG RESTART` for
  in-place restart tests. See [Service Fixtures](docs/services.md#tls-valkey).

## 2.9.1 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.9.1 tag and release.

### Changed

- Pin glippy v1.14.0 for the lint floor. `nil-flow` now reports a map or
  pointer that `json.Unmarshal` or `(*json.Decoder).Decode` may leave nil for
  a JSON `null` when it is written or dereferenced, so a module that decodes
  into a map and then writes to it can gain findings; regenerate its baseline
  with `golib lint baseline`. glippy v1.14.0 also refuses to write a
  baseline when a package does not load or type-check, so `golib lint
  baseline` fails for such a module without writing its baseline. See
  [Verification](docs/verification.md#lint-floor).

- Stop running gitleaks' `generic-api-key` detector on Markdown files and test
  fixtures (`*_test.go` and anything under `testdata/`). It caused most
  secrets-gate false positives on checksums, digests and public examples.
  Provider-specific detectors such as `github-pat`, AWS and Stripe still scan
  those files, and `generic-api-key` still scans source and configuration.
  This replaces the unreleased structural `CHANGELOG.md` decision-digest
  rule, which is removed together with the 16 exact allowlist entries the
  new scope made redundant. See [Security](docs/security.md).

- Fail a pull-request run of the reusable `library-ci.yml` workflow or
  `make local-ci` before any secret scan when its base is missing or not a
  full commit SHA. A pull request takes its base only from the pull
  request, never from the push `before` commit, so a missing base fails
  instead of narrowing the scan. Pull requests and main pushes keep
  scanning only the base-to-head commits and changed paths; for
  security-enabled modules, full-history secret scans run in scheduled,
  manual and release dry-run checks. See [Security](docs/security.md).

### Fixed

- Require a `lint-floor` scanner row, for the glippy lint floor, in place of
  `staticcheck` in the security matrix schema and `golib security validate`.
  No gate runs standalone Staticcheck since 2.9.0. The existing
  `staticcheck` row stays valid as the retired name for the lint-floor row,
  only at the revision it was recorded for; a module record that carries
  both names is rejected. See the
  [ecosystem security contract](docs/ecosystem/security/README.md).

- New decision-digest changelog lines no longer need a secrets-policy edit or
  a tools release; `generic-api-key` no longer runs on Markdown.

## 2.9.0 - 2026-12-16

Recorded as a prepared release candidate on this date; public availability
requires the v2.9.0 tag and release.

### Changed

- Run glippy as the lint floor in place of golangci-lint, NilAway and
  standalone Staticcheck. `golib check` builds a pinned glippy and runs it in
  every lint-enabled module with one canonical embedded configuration that
  keeps every check of the earlier floor. Each module commits a shrink-only
  `.glippy-baseline.json`: new findings fail, and fixed findings fail as stale
  until the baseline is regenerated. A module's own `.golangci.yml` is no
  longer run. See [Verification](docs/verification.md#lint-floor).

### Added

- Add `golib lint baseline [--all|--module <directory>]`, which writes each
  selected lint-enabled module's baseline and checks the floor passes with it.
- `golib upgrade apply` now switches on every module's `lint` gate and writes
  every lint baseline, and refuses to run from a released binary other than the
  target release. The consumer rollout workflow commits the manifest and the
  baselines with the pins.
- Add `golib skill generate` and `golib skill check`, which render the
  `using-golib` agent skill for applications that consume golib modules from
  the consumer catalog, and check in the generated skill under
  `skills/using-golib`. Its `golib-docs` script resolves the README and
  `docs/` of the exact module versions an application's `go.mod` selects.
  See [the skill guide](docs/using-golib-skill.md).
- Add a current consumer catalog under `docs/ecosystem/current`, generated by
  `tools/catalog/current.py generate` from the latest published release tag
  of every module across `/vN` majors, and a scheduled freshness check that
  fails when a listed major is older than the latest tag. The milestone
  catalog stays frozen as the compatibility cohort catalog, and the ecosystem
  guides now point consumers at the current one.

### Fixed

- `golib source-docs check` no longer reads generic type arguments in
  doc-comment code blocks, such as `CompileTags[Signup](limits)` in an
  example, as comment links. It now checks links only in the text that
  `go/doc/comment` treats as prose: headings, paragraphs, list items and link
  definitions. Broken links in that text are still reported, a list item
  such as `- [Client]: sends requests.` is not read as a link definition, and
  URLs with embedded credentials are still reported anywhere, code blocks
  included.

## 2.8.0 - 2026-12-15

Recorded as a prepared release candidate on this date; public availability
requires the v2.8.0 tag and release.

### Changed

- Add strict `gochecksumtype` to the lint floor: a type switch over an
  interface declared with `//sumtype:decl` must name every variant, and a
  `default` branch does not count. Modules without `//sumtype:decl`
  declarations get no new findings. See
  [Verification](docs/verification.md#lint-floor).

### Fixed

- Build and attribute releases with Go 1.27.5 to address GO-2026-7038 in
  `encoding/json` and GO-2026-7049, GO-2026-7051 and GO-2026-7052 in
  `net/http`. The module language minimum is unchanged.

## 2.7.0 - 2026-12-02

Recorded as a prepared release candidate on this date; public availability
requires the v2.7.0 tag and release.

### Changed

- Run one canonical lint floor for every module with the `lint` gate, in
  addition to its own `.golangci.yml`: the application fleet golangci-lint floor,
  strict `exhaustive` and NilAway as a golangci-lint module plugin scoped to
  the module. Each `//nolint` directive must name its linters and give a
  reason; a reasoned `//nolint:nilaway` is not reported as unused. The floor
  runs after every other gate of every selected module and reports
  `[module] lint-floor passed`, `findings` or `failed` per module; only
  golangci-lint exit status 1 counts as findings. Findings now fail
  `golib check` and `golib check --local`; NilAway is no longer advisory.
  Modules adopt the floor by upgrading their pinned tool version. See
  [Verification](docs/verification.md#lint-floor).
- Record the lint floor result per module in parity rehearsal summaries
  (schema version 2) instead of comparing legacy NilAway advisories, and
  record the repository check status separately. Floor findings on pinned
  pre-floor revisions no longer fail the rehearsal. Schema version 1 artifacts
  cannot be reused.

### Added

- Add the weekly `dependencies.yml` workflow, which replaces Dependabot in the
  libraries with one auto-merging dependency update pull request per library;
  this repository keeps its own Dependabot configuration.

### Fixed

- Keep immutable specification validation in Required CI without depending on
  publisher availability or the passage of time. A separate scheduled monitor
  still fails on overdue reviews, changed content and publisher errors. Explicit
  `specification check` and `specification check --online` retain their
  strict review-age checks.

## 2.6.0 - 2026-11-26

Recorded as a prepared release candidate on this date; public availability
requires the v2.6.0 tag and release.

### Added

- Name the advisories behind a failed vulnerability gate. The error now lists
  each govulncheck advisory ID with its found and fixed module versions, taken
  only from govulncheck's fixed heading and version lines, so traces and
  other scanner text stay out of the output.
- Add the scheduled `go-toolchain.yml` workflow, which proposes and
  squash-merges pull requests that move each library's pinned Go toolchain to
  the newest stable patch of its minor release once the library's own
  `Required` check passes.

### Fixed

- Admit the independently recomputed OPENAPI-DEC-011 decision digest in the
  central secret policy, so go-openapi can record it in its changelog.
- The Go toolchain patch workflow now ignores `automation/go-` pull requests
  from forks or other authors instead of failing that library's bump; they are
  listed in the run summary and never merged.
- Build and attribute releases with Go 1.27.4 to address GO-2026-6859 in
  `net/http`. The module language minimum is unchanged.

## 2.5.3 - 2026-11-01

### Fixed

- Admit exact nonsecret Identity source fixtures, prose, operation identifiers
  and historical API catalog digest matches in the central secret policy.
  Changed values, other paths and credentials beside catalog digests remain
  findings in history and current-tree scans.

### Changed

- Clarify the ecosystem HTTP recommendation around the supported `net/http`
  transport, link Service-owned comparison evidence and keep Fiber/fasthttp
  in a separate architecture track requiring its own compatibility and
  maintenance commitment before adapter support.

## 2.5.2 - 2026-10-22

### Fixed

- Bind binary runtime attribution to the verified Go 1.27.3 license and
  patent files while retaining exact runtime and source-digest admission.
- Admit only exact public synthetic Authentication JWT verification-vector
  lines in the central secret policy; changed tokens, other paths and
  unrelated credential detectors remain findings.

### Changed

- Publish the current source and documentation with a fresh immutable tag.
- Build with Go 1.27.3 to address GO-2026-6809 in `crypto/x509`.
  Consumers should use Go 1.27.3 or newer.

## 2.5.1 - 2026-10-14

### Fixed

- Separate release dry-run security and candidate packaging from runtime
  qualification. Dry-runs no longer start services or rerun full tests, race,
  coverage, mutation, lint and documentation campaigns. Required ordinary CI,
  security scans, SBOMs, tag collision checks and module-proxy resolution remain;
  affected-contract qualification and clean public consumption stay separate.
- Keep ordinary module contracts in reusable release CI and bound hosted
  rehearsal jobs to 30 minutes instead of six hours.
- Route cold mutation-verifier construction to selected hosted integration
  checks for verifier, dependency or toolchain changes, not every ordinary
  test run. Preserve the finite-execution assertions and fatal failures.

## 2.5.0 - 2026-10-13

Recorded as a prepared release candidate on this date; public availability
requires the v2.5.0 tag and release.

### Added

- Add a task-oriented ecosystem documentation portal with selection, protocol,
  composition, migration, operations, contribution and limitations routes,
  preserving the frozen compatibility cohort and package-owned boundaries.
- Add optional local Markdown navigation validation for heading fragments,
  declared-module reachability, bounded input and private machine paths without
  changing existing documentation commands or executing examples.
  ([b28eeab4a6](https://github.com/faustbrian/go-library-tools/commit/b28eeab4a65297300f2b5b664932cd441d93b3c8))
- Admit optional per-mutant `goarchs` restrictions in equivalent inventories.
  Native campaign, report and reuse admission enforce the observed target;
  absent restrictions preserve existing global reviews without migration.

### Fixed

- Classify authenticated literal public identity-evidence records without
  excluding their paths, history, scanners or different credential values.

- Bound Go scheduling in hosted release and CLI diagnostic jobs, and retain
  argument-free process roles and best-effort cgroup memory observations.
  Diagnostic results remain separate from complete release qualification.

- Select mutation source files from the native package build context rather
  than mutating inactive OS or build-tag variants. Shared selected sources and
  existing efficacy/coverage thresholds remain mandatory. Reuse binds the
  selected filenames, exclusions and runtime; ambiguous platform checkpoints
  or legacy checkpoints with inactive source variants require current execution.
  ([7f1ca47e47](https://github.com/faustbrian/go-library-tools/commit/7f1ca47e470b4a1ebfc0679344ba2d115450c296))

## 2.4.1 - 2026-10-13

### Fixed

- Recognize contained tracked Go command-package directories in generated
  headers without executing producers. Unsafe or missing targets still fail;
  unsupported regeneration commands retain explicit manual review.
  ([8267b828fb](https://github.com/faustbrian/go-library-tools/commit/8267b828fb))

### Changed

- Require the audited source-documentation contract in Tools' own local
  and required CI routes while retaining its stable release bootstrap.
  ([8267b828fb](https://github.com/faustbrian/go-library-tools/commit/8267b828fb))

## 2.4.0 - 2026-10-12

### Added

- Add bounded tracked-source inventories and explicit strict documentation
  checks through `golib source-docs`, including inactive build variants, public
  members, markers, deprecations, generator ownership and local links.
  Reusable CI adoption is opt-in and does not certify prose meaning.
  ([9ad66ccb88](https://github.com/faustbrian/go-library-tools/commit/9ad66ccb88))
- Identify the real owner in generated compatibility imports and provide
  guarded source-only regeneration. Frozen selections and requirements stay
  unchanged; owners upgrading the helper must regenerate their import source.
  ([a2da4e9984](https://github.com/faustbrian/go-library-tools/commit/a2da4e9984))

### Fixed

- Support source audits in plain Git repositories and nested modules, while
  inspecting consumer-reachable members and actual local generator inputs.
  ([c0c540d9e4](https://github.com/faustbrian/go-library-tools/commit/c0c540d9e4))
- Constrain Git inventory to literal queries in the checked repository root.
  ([006a307b1f](https://github.com/faustbrian/go-library-tools/commit/006a307b1f))
- Align source-audit implementation with the pinned native lint rules.
  ([e65c749c34](https://github.com/faustbrian/go-library-tools/commit/e65c749c34))

## 2.3.0 - 2026-10-12

### Added

- Expose license-aware binary packaging and archive verification through
  `golib release package` and `golib release archive-check`.
- Allow the reusable compatibility-consumer selector and runner to use a
  validated owner directory while preserving existing callers and defaults.
  ([aad911ea18](https://github.com/faustbrian/go-library-tools/commit/aad911ea18))

### Changed

- Move editable current composition scenarios and selection to
  `go-library-assurance`. Retain the historical published-set import fixture,
  generator defaults, immutable catalogs and reusable execution in Tools.
  ([7dff3e3767](https://github.com/faustbrian/go-library-tools/commit/7dff3e3767))
- Document module-owned updater scopes, upstream provenance and compromise
  response, and the approved expiring CI action-response retention.
  ([85ca428d0a](https://github.com/faustbrian/go-library-tools/commit/85ca428d0a)) ([d75702f7b5](https://github.com/faustbrian/go-library-tools/commit/d75702f7b5))
- Standardize development policy and correct published installation guidance.
  ([75aeb45cf4](https://github.com/faustbrian/go-library-tools/commit/75aeb45cf4)) ([9d91f9dfa1](https://github.com/faustbrian/go-library-tools/commit/9d91f9dfa1))

### Fixed

- Keep owned Gosec analysis read-only by clearing inherited AI provider,
  credential and endpoint configuration only in its child environment.
  ([1aad1c7756](https://github.com/faustbrian/go-library-tools/commit/1aad1c7756))

- Generate CycloneDX 1.6 SBOMs with upstream `cyclonedx-gomod` v1.12.0,
  incorporating its fixed Git dependencies without local graph overrides.
- Include source-bound dependency licenses, notices, attribution and Go runtime
  license material in binary archives. Reject unsupported compiled identities
  or changed license mappings before packaging; verify the exact notice payload
  when accepting release candidates. Existing published archives stay immutable.
  ([a80b309195](https://github.com/faustbrian/go-library-tools/commit/a80b309195))

- Create staged binary archives with owner-only access in the caller-selected
  directory without replacing existing files or following output symlinks.
  ([ac3a8e881e](https://github.com/faustbrian/go-library-tools/commit/ac3a8e881e))

- Acquire the release SBOM generator through its checked executable archive
  digest rather than executing an unverified mutable upstream installer.
  ([eb83339c79](https://github.com/faustbrian/go-library-tools/commit/eb83339c79))

- Select the qualified CodeQL 2.27.2 Linux bundle explicitly in native and
  reusable CI instead of allowing the action to select a mutable CLI baseline.
  ([03f4902ba0](https://github.com/faustbrian/go-library-tools/commit/03f4902ba0))

- Avoid rebuilding the public compatibility consumer for unrelated Tools-root
  module or checksum changes. Retain Tools' own checks and qualification for
  changed scenarios, consumer dependencies, toolchain and publication inputs.
  ([47a291bfa9](https://github.com/faustbrian/go-library-tools/commit/47a291bfa9))

- Use maintained Node 24.21.0 and its bundled npm 11.19.0 in owned workflow
  paths, preserving package locks, engines and fixture inputs.
- Retain qualified indirect floors in the frozen public consumer graph.
  ([c519121565](https://github.com/faustbrian/go-library-tools/commit/c519121565)) ([c810e49225](https://github.com/faustbrian/go-library-tools/commit/c810e49225))

## 2.2.0 - 2026-10-11

### Fixed

- Identify selected fuzz assurance by its declared package and anchored target,
  retaining unique bare diagnostics and explicit package-qualified selection.
  Admit owned test-only fuzz packages without manufacturing production records;
  preserve duplicate, discovery and ownership refusals.
  ([7f26524ee5](https://github.com/faustbrian/go-library-tools/commit/7f26524ee5))
- Prepare instrumented fuzz binaries once per selected package context within
  a separate five-minute ceiling, without running tests. Retain three-minute
  active execution, earlier caller deadlines and bounded cleanup; report both
  phase durations so cold compilation does not consume the active budget.
  ([684e9af062](https://github.com/faustbrian/go-library-tools/commit/684e9af062),
  [432172b7a7](https://github.com/faustbrian/go-library-tools/commit/432172b7a7))
- Isolate pinned verifier compilation from repository-controlled caches in
  ordinary and borrowed sessions. Preserve bounded native repository cache
  reuse and remove owned invocation resources on success and failure.
  ([8dd36b0043](https://github.com/faustbrian/go-library-tools/commit/8dd36b0043),
  [70a5d7da35](https://github.com/faustbrian/go-library-tools/commit/70a5d7da35))
- Protect configuration size, whole-expression selectors, cumulative deadlines
  and race admission with focused regressions; classify only two exact
  parser-domain equivalents without relabelling native failures.
  ([fe0ad708aa](https://github.com/faustbrian/go-library-tools/commit/fe0ad708aa),
  [f47c25459b](https://github.com/faustbrian/go-library-tools/commit/f47c25459b))
- Keep command-specific fixture environments independent and publish complete
  cancellation readiness atomically, retaining real child-stop and cleanup
  assertions.
  ([65e0061f31](https://github.com/faustbrian/go-library-tools/commit/65e0061f31),
  [82a2d51873](https://github.com/faustbrian/go-library-tools/commit/82a2d51873))

### Changed

- Reuse trusted verifier compilation across adjacent local commands through
  optional private session compartments. Keep native and unknown commands,
  lint results and output binaries separate, preserve legacy sessions, and
  remove the caller-owned session on every exit.
  ([d19f417e9f](https://github.com/faustbrian/go-library-tools/commit/d19f417e9f))
- Qualify pinned-verifier cold/warm reuse and cancellation cleanup once at the
  read-only CLI release boundary; require both named test results and refuse
  failed or incomplete qualification without widening ordinary PR checks.
  ([0b33e6c676](https://github.com/faustbrian/go-library-tools/commit/0b33e6c676))
- Add a separate bounded weekly fuzz-risk rotation and explicit main-only
  diagnostics using current repository declarations; retain ordinary fast CI
  and explicit full assurance without forcing a new CLI or library release.
  Bound escaped native diagnostic capture and admit mapped in-process owners
  without replacing their constrained or full assurance contracts.
  ([df42d70bd9](https://github.com/faustbrian/go-library-tools/commit/df42d70bd9),
  [03747a891a](https://github.com/faustbrian/go-library-tools/commit/03747a891a))
- Reuse unchanged scheduled mutation attempts without converting prior failures
  to passing assurance. Keep explicit retry and fresh-diagnostic attribution.
  ([5d8de02c82](https://github.com/faustbrian/go-library-tools/commit/5d8de02c82))
- Qualify changed compatibility-consumer scenarios independently while shared
  dependency, toolchain and publication changes retain full consumer coverage.
  ([bf409692b0](https://github.com/faustbrian/go-library-tools/commit/bf409692b0))

## 2.1.3 - 2026-10-11

### Fixed

- Select active fuzz smoke from material declaration and causal source changes,
  rather than every policy edit. Keep changed targets and runtime authorities
  conservative, and reject missing or invalid immutable policy inputs.

## 2.1.2 - 2026-10-11

### Fixed

- Allow cold instrumented fuzz builds within a two-minute target deadline,
  retaining the three-minute shared budget and two-second active exploration.

### Changed

- Accept exact native CI and dependency-review evidence for reviewed releases
  without a scanner-record-only commit. Preserve historical risk decisions,
  full release secret scanning, source identity and publication integrity.

## 2.1.1 - 2026-10-11

### Fixed

- Follow Go's resolved test-binary dependency identities for affected fuzz
  selection, including external-test dependencies rebuilt for the target.
  Preserve missing-dependency refusals and ignore dependencies' own tests.

## 2.1.0 - 2026-10-11

### Added

- Add typed bounded `local-test` risk regressions with optional race builds,
  shared discovery/execution deadlines and failure on empty test selection.

- Run one owner-selected mutation package weekly or by explicit main dispatch,
  outside PR/push checks. Bound execution, native output and artifact retention;
  reuse trusted-main checkpoints without replacing committed evidence.

- Add an explicit one-package mutation command with one worker and a 20-minute
  execution bound, retaining reusable evidence and visible failures without
  importing entire legacy archives or claiming full-module qualification.

- Include owning-repository checks for changed shared fixture modules even
  when script consumers have no Go import edge.

- Add committed-range secret scanning with `golib secrets check --base-sha`.
  Ordinary local and metadata CI checks scan new history and changed files;
  explicit full integrity scans retain all-history and all-tree coverage.

- Add bounded changed-input active fuzz smoke to local PR/main checks using
  configured typed targets and actual Go production/test/embed dependencies.
  Preserve explicit full campaigns and existing local command syntax.

- Add committed-change module selection through `golib inventory --json
  --base-sha <commit>` and repeated local module selectors. Shared CI selects
  changed module owners and their repository-local consumers in one check
  session, widening unknown/shared changes to all modules.

- Add network-free `golib docs check --local` using the bounded Markdown checker,
  and require it on metadata CI before secret scanning. Existing full
  documentation checks remain available.

### Changed

- Admit cold instrumented builds within bounded fuzz smoke without extending
  the active campaign, test timeout or total smoke deadline.

- Keep GolangCI-Lint result caches private to each verifier invocation and
  remove them with owned scratch, including when borrowing session Go caches.
  Disable inherited external lint-cache backends that bypass this ownership.

- Keep Tools' quick-fix and non-default checks in GolangCI-Lint while
  standalone Staticcheck owns the overlapping analysis once.

- Apply Tools' documentation fast path to PRs and main pushes, preserving local
  structure and changed-secret checks without unrelated runtime or query builds.
  Keep executable/symlinked prose and legal-filename source collisions on the
  runtime route in both Tools and reusable CI.

- Limit reusable PR CodeQL compilation to the prepared affected module set,
  retaining canonical build tags, failure propagation and full main/scheduled
  analysis. Bound PR analysis to 30 minutes and ignore ambient Go workspaces.

- Allow omitted module package mirrors to expand from canonical package data,
  retaining complete inventory output and strict explicit-mirror checks.

- Keep reviewed secret-scanner metadata policy in one embedded data asset,
  preserving exact finding scope and scanning the asset itself.

- Keep Tools manifest/version preparation out of unrelated sibling-library
  consumer qualification; retain actual consumer-input and publication triggers.

- Build explicit source bootstrap once per reusable CI run and share the bounded,
  checksum-bound binary only with that run's dependent jobs.

- Reuse explicit parent-owned temporary compilation caches in local Makefile
  sessions, retaining private executor scratch and verifying metadata/workflows
  before the final runtime check.

- Reuse pinned analyzer builds within a selected multi-module security pass,
  keeping every module scan fresh and removing builds before runtime tests.

- Limit ordinary reusable runtime quality to 30 minutes while retaining the
  existing longer ceiling only for explicitly selected release rehearsals.

- Keep exact specification decision identities in changelogs without requiring
  duplicate current digests in prose. Canonical decision-history integrity and
  supported historical scanner policy remain unchanged.

- Align release guidance with affected-contract qualification and reusable
  immutable evidence, not mandatory fresh full campaigns or rehearsals for
  every tag. Bound identity/metadata verification to 30 minutes without
  changing selected campaign or artifact-integrity requirements.

- Verify release-tag ancestry on immutable fetched main instead of requiring
  main's tip to stay frozen, retaining exact-source CI and security evidence.

- Document standalone contributor commands and Tools' locally unsafe test
  boundaries without making aggregate milestones a prerequisite for every fix.
  Align the CLI and workflow references with affected-module local checks.

- Select Tools aggregate milestones for new or changed published compatibility
  sets and explicit manual runs. Keep offline catalog validation and require
  success from applicable jobs rather than accepting skipped mandatory checks.

- Skip throwaway SBOM generation in ordinary local and pull-request checks
  without removing security/license validation, explicit full generator checks,
  or retained release SBOMs.

- Reuse one disposable Makefile cache session for adjacent package tests and
  vet, and build the CLI once per local check or CI session. Preserve failure
  propagation, cleanup, and executor-owned isolation.

- Require bounded module checks in ordinary shared CI without a legacy
  full-campaign fallback. Apply documentation and matched-pin routing to main
  and source bootstrap, reject PR release rehearsals, and fail closed on
  missing comparison commits, classifications, and mandatory job results.

### Fixed

- Recognize Go's cgo pseudo-import during affected fuzz target discovery while
  retaining refusal of genuine missing production and test dependencies.

- Keep verifier fixtures and Go-list metadata compatible with the pinned
  Go 1.27 analyzer stack without weakening checks or assertions.

## 2.0.1 - 2026-10-11

### Changed

- Revalidate source-bound Gates and mutation equivalence reviews and replace
  the obsolete coverage-mode loop coordinate, retaining fail-closed identity
  checks, raw survivor statuses and fresh native qualification.

- Apply Go 1.26.9 and x/net v0.60.0 equally to frozen copied/shared rehearsal
  execution profiles, without rewriting representative source or weakening
  security checks. Original vulnerable profiles remain unqualified.

- Measure mutation deadline calibration with the same single-CPU test runtime
  used by native mutant phases, retaining strict status admission and the
  existing timeout margin.

- Classify exact documented GitHub REST API example lines as public without
  exempting imported specifications or altered credential findings.

- Verify public policy-source provenance and retain changed-record, path,
  framing and neighboring-credential findings in history and current-tree
  scans, including foreign-ref and untracked inputs through the shared gate.

- Recognize exact independently reproduced public Webhook v1 records and
  pinned Verkle source checksums without accepting changed values, other
  paths or neighboring credentials.

- Recognize exact public Password decision records, its historical APIDIFF
  tool identity and pinned GitHub OpenAPI examples without accepting altered
  values, other paths or neighboring credential assignments.

- Keep ordinary source-bootstrap CI on the same bounded security and package
  checks as installed tooling, rather than implicitly selecting aggregate
  evidence gates. Explicit release rehearsals retain their full checks.

- Recognize only the exact public API Query v1 baseline assertion and
  deterministic Capability interoperability token in centrally owned secret
  scanning. Retain exact detector, path and complete-line constraints;
  changed bytes, other paths and adjacent credentials remain findings.

- Recognize 14 independently verified public OpenAPI decision checksum lines
  without suppressing other paths, altered records or credential findings.

- Build isolated compiler-dependent analyzers with the patched tooling Go
  compiler without changing the consumer analysis toolchain.

- Preserve detached Git-history and current-tree targets when rehearsal
  dependency isolation launches secret scanners, while retaining isolated
  consumer snapshots for module analyzers.

## 2.0.0 - 2026-10-01

### Security

- Select root-only coverage evidence acceptance while retaining instrumented
  package execution and every other release gate. Strengthen finite scanner
  metadata refusal, relative-path projection, sticky invalidation and template
  creation failure tests; counts alone do not certify security or readiness.

- Increase the bounded sanitized Gosec location projection from 32 to 64,
  retaining complete finding counts and validation of every issue beyond the
  projection cap. Output still contains only hashed module-relative identities,
  validated rules and coordinates, never source, details or raw paths.

- Classify pinned Gosec failures from bounded private JSON as completed findings,
  package-loading failures, or unusable tool/report failures. Report only fixed
  counts, validated rule identities, coordinates and hashed module-relative file
  identities; retain strict suppressions, package selection and native failure.

- Admit Markdown as regular, size-bounded repository files before reading,
  retaining the inclusive 4 MiB and 4096-document limits. Documentation walks
  now use bounded batches and reject more than 100,000 enumerated entries or
  depth 128, including non-Markdown entries. Local and full documentation checks
  carry caller cancellation through traversal, reads and validation while
  preserving local-link rules and requiring a trusted, stable filesystem.

### Added

- Add an optional `mutation.max_workers` ceiling for process-heavy native
  campaigns. Existing configurations retain automatic admission; the Tools
  repository selects one worker without relaxing mutation acceptance.

- Add an explicitly selected hosted CLI mutation diagnostic that observes the
  retained native execution coordinate, phase deadlines and exact rollback.
  Diagnostic results do not replace campaign or release qualification.

- Adopt published Queue Control Plane v3 and Authentication v2 alongside
  historical majors in the maintained compatibility consumer, selecting its
  required Queue v1.1.3 dependency. Cover typed
  static-key administrative access, anonymous and rejected credentials,
  principal identity, cross-tenant denial and actor mismatch.

- Cover exhausted history-write budgets when the destination has failed.
  Bound hosted process helpers independently of the termination path, and
  distinguish real cancellation from their natural exit.

- Record an unsupported-platform termination predicate as unreachable for
  admitted production callers, preserving source/tool binding and native
  status accounting without accepting active Unix termination mutations.

- Refuse malformed statistic value types in report-projection regression
  coverage, including partial decoding that leaves populated numeric pointers.

- Record six source/verifier-bound gate mutants as equivalent only for
  concrete JSON decoder invariants and admitted production callers. Preserve
  native statuses, fail-closed source/tool binding and every other mutation
  requirement; these records do not certify release qualification.

- Adopt published Localized v5 with International v4, HTTP Client v2 and
  Wire v3 in the maintained compatibility consumer. Preserve historical
  Localized selections and cover canonical/retained nominal composition,
  exact empty/missing locales and immutable request/payload ownership.

- Cover inclusive documentation batch limits, finite non-progress refusal,
  later Markdown selection and exact-parent confinement. Record one
  source/verifier-bound empty-component mutant as equivalent only for cleaned
  relative paths admitted by the production link checker; retain native statuses
  and all documentation admission controls.

- Record one source/verifier-bound coverage insertion-tie mutant as equivalent
  only for identities deduplicated by the public parser and admitted canonical
  filenames. Preserve native statuses and all diagnostic output allowances.
  Add inclusive location, escaped label and byte-boundary assertions with
  complete capped selection and omission accounting.

- Record one source/verifier-bound CLI compressed-limit mutant as equivalent
  only for admitted ordinary stable regular files. Retain production streaming
  enforcement and native mutant statuses; exclude changing files and general
  archive readers from this disposition.

- Retain earlier selected majors while adding published Wire v3,
  International v4, Measurement v3 and Opening Hours v4 to the maintained
  consumer, including ordinary successor adapter composition coverage.

- Add optional per-module coverage evidence collection while preserving exact
  enforcement by default. Collection retains production instrumentation and
  rejects missing, wholly unexecuted, or invalid package evidence; counts alone
  do not certify behavioral adequacy or release readiness.


- Added a versioned ecosystem threat model, vulnerability process, validated
  risk register and per-module scanner/release-verdict contract.
- Added bounded bootstrap archive validation and owned GitHub Actions security
  analysis to the public CLI contract.
- Added an independent Draft 2020-12 differential check for security-record
  validation decisions.
- Allow exact source- and verifier-bound equivalent-mutant reviews in native
  mutation campaigns while retaining raw `LIVED` reports, strict default kills,
  and separate bounded failure diagnostics.
- Recorded verified root-module scanner results with a blocked release verdict
  and retained the open fleet-enforcement risk under the v2 module identity.

### Changed

- Withdraw an obsolete Gates equivalent-mutant allowance now covered by
  native tests, retaining exact survivor accounting and strict refusal gates.

- Record bounded, argument-free runner and owned-process observations during
  release rehearsals without changing release verdicts or required gates.

- Refresh the exact Gates equivalent-mutant binding after compiler-tool
  changes, including the moved coverage-loop coordinate. Retain its narrow
  reviewed domains and historical reports; require fresh native qualification.

- Preserve bounded, fixture-credential-redacted Docker startup diagnostics
  for generic required services without changing failure or cleanup behavior.

- Align released and source-bootstrap setup actions on one immutable revision,
  preserving installation before archive validation in shared CI jobs.

- Adopt the bootstrap-proxy action source with bounded zero-record tar-padding
  support for legacy installed tooling, retaining installed-validator authority.

- Build and verify tooling with Go 1.27.2 and golangci-lint v2.14.0 to apply
  standard-library security fixes and preserve analyzer compatibility, without
  raising the module language minimum or rewriting historical cohort evidence.

- Build Staticcheck v0.8.1, Gosec v2.29.0, and owned security analysis v1.0.0
  through one isolated tool-build owner with the compatible x/tools v0.50.0
  importer, preserving analyzer policies and application dependency graphs.
  Keep build diagnostics private and bounded, classify direct Gosec failures
  from typed exit status and validated reports.

- Update release SBOM generation to Anchore v0.24.3 and its default Syft
  v1.54.0 scanner, retaining SPDX output names and attested asset publication.

- Advance the maintained consumer's Excelize revision to include the upstream
  pivot-cache field-index fix, preserving the existing Tabular XLSX cohort.

- Select upstream Excelize's patched public revision in the maintained
  compatibility consumer and exercise ordinary XLSX decoding through both
  retained Tabular major versions without changing the frozen cohort.

- Use a separate package build cache in the selected hosted CLI diagnostic,
  matching campaign baseline/cache separation without claiming identical
  campaign history or changing native deadlines and release qualification.

- Exercise public Outbox v2, Event Sourcing Outbox adapter v3 and Webhook v3
  alongside historical consumer selections, including nominal envelope
  composition, copied delivery ownership and bounded encoding refusal.

- Exercise published OpenAPI v2 alongside the historical v1 cohort, covering
  semantic round trips, bounded parsing, authorization label refusal and
  public JSON Schema v2 Unicode/type composition.

- Exercise published WSDL v2 alongside the historical v1 consumer cohort,
  covering bounded parsing, semantic round trips, default-error privacy,
  cancellation and compiler reuse with public Wire v3.

- Recognize anchored public APIDIFF_VERSION assignments in the retired
  verification Makefile during history scanning. Retain exact path, rule,
  assignment and immutable pseudo-version constraints for this allowance.

- Admit digest-pinned service and container images selected by a same-job,
  finite include-only matrix with explicit image fields. Refuse dynamic
  expressions, incomplete entries and recursive merge lookup; retain strict
  image pinning, traversal limits and checkout credential controls.

- Select published State Machine v2 in the maintained compatibility consumer,
  exercising finite runner admission, cancellation, compilation allowances,
  redacted diagnostics and caller-owned persistence requirements. Preserve
  the immutable historical cohort.

- Select published PostgreSQL v2 in the maintained compatibility consumer and
  exercise explicit configuration resolution, private errors and borrowed
  service-adapter lifecycle ownership. Preserve the published v1 cohort.

- Preserve bounded failed mutation diagnostics outside disposable campaign
  workspaces. Retain admitted coordinates and native numeric counters, omit
  optional metadata, and keep failed attempts separate from passing evidence.

- Keep verifier-owned Go module caches writable from creation so an
  interrupted child cannot leave read-only directories that prevent task
  cleanup. Preserve checksum-pinned downloads and scoped cache ownership.

- Rebind the ten independently reviewed equivalent-mutant records to the
  current unit-first verifier and actual package sources. Retain their narrow
  caller domains, historical attribution and native statuses; fresh release
  qualification is still required.

- Select only unit tests in the integration-mode mutation preflight, so a
  detected regression returns before a later example can hide it behind a
  timeout. Ordinary baselines and the full follow-up retain examples and fuzz
  seeds. The embedded verifier identity changes; prior reports retain their
  original identities and equivalent-mutant records require a fresh binding.

- Verify finite workflow alias-depth, merged-setting lookup and empty-owner
  action refusal regressions before recursive fixtures, with bounded hosted
  sensitivity checks. Production traversal and release thresholds are unchanged.

- Admit empty regular files at a zero bounded-read allowance, retaining path,
  identity and one-byte look-ahead checks. Mutation source reads now delegate
  zero-byte enforcement to that owner: zero per-file refusals remain size
  errors, while zero aggregate refusals with a positive per-file allowance are
  consistently aggregate errors, replacing growth-timing-dependent diagnostics.
  Positive-limit errors and positive-only streaming-open contracts are unchanged.
- Adopt published Idempotency v2.0.1 in the maintained compatibility consumer
  and exercise a finite in-memory acquire, complete, and replay composition,
  preserving its v1 selection, frozen cohorts, and unrelated versions.
- Adopt published OpenRPC v2.0.0 in the maintained compatibility consumer,
  with a finite builder, bounded semantic-validation, and exact canonical
  output assertion, preserving frozen cohorts and unrelated selections.
- Adopt published Log v2.0.0 in the maintained compatibility consumer and
  exercise ordinary default message replacement, attribute omission, and
  explicit trusted event composition, without changing frozen cohorts or
  unrelated selections.
- Adopt Money v2.0.0 and canonical Knapsack money objective v3.0.0 in the
  maintained compatibility consumer, preserving frozen cohorts and unrelated
  selections. Its existing hosted consumer job also runs a finite exact-total
  and copied-input composition assertion; this is not security certification.
- Adopt Event Sourcing, Postgres, and the Outbox, Kafka, OTel, and Queue
  adapters at v2.0.0 in the maintained compatibility consumer through their
  official `/v2` entrypoints, preserving published cohorts and unrelated pins.
- Adopt API Query, International, Validation, and Localized v2.0.0 in the
  maintained compatibility consumer through their official `/v2` entrypoints,
  preserving published compatibility cohorts and unrelated selections.
- Keep gitleaks ignore-directory creation failures categorical by default,
  preserving original filesystem causes for explicit inspection without printing
  private paths. Existing bundle-open cause discard and joined cleanup errors
  remain unchanged; custom cleanup diagnostics remain caller-owned.
- Refuse symbolic and other nonregular Go sources during security suppression
  preflight before opening them, retaining bounded reads for regular sources.
- Run API snapshot and compatibility commands with the repository's target
  Go toolchain rather than each module's declared compatibility minimum.
  Modules retain their independent minimum-version declarations.
- Add Schema Registry v2.0.0 and both provider v2.0.0 modules to the
  maintained compatibility consumer alongside their v1 selections,
  preserving published compatibility cohorts.
- Resolve mutation package import paths from module-relative source directories,
  including adapters whose declared package names differ from their directories.
  The corrected verifier has a new identity; historical evidence remains bound
  to its original verifier rather than being relabeled as corrected execution.
  Approved historical imports remain reusable only when all selected production
  declarations prove identical package resolution against the exact source.
- Refresh the bootstrap action's immutable source pin while preserving
  validation before extraction and the independently pinned setup action.
- Refresh the setup action's immutable source pin while preserving the
  manifest-selected CLI and setup-before-bootstrap validation order.
- Expand exact-coverage failure diagnostics to at most 512 sanitized source
  coordinates so ordinary release gaps remain visible without publishing raw
  profiles or changing coverage thresholds.
- Show bounded uncovered source blocks when exact coverage fails, preserving
  the failing-package error, coverage thresholds, and task-profile cleanup.
- Added Opening Hours v2.0.1 and all fifteen public packages to the maintained
  compatibility consumer alongside v1.1.0, preserving published cohorts.
- Adopted Queue v1.1.2 and Queue Control Plane v2.0.1 in the maintained
  compatibility consumer while preserving published compatibility cohorts
  and retained legacy adapter selections.
- Adopted Service v1.1.2 and all five public packages in the maintained
  compatibility consumer while preserving published compatibility cohorts.
- Adopted Prompts v1.1.2 and both supported terminal imports in the maintained
  compatibility consumer without changing published compatibility cohorts.


- Changed the Go module and command import path to
  `github.com/faustbrian/go-library-tools/v2` for the breaking v2 release;
  repository and reusable-workflow coordinates remain unchanged.
- Made release validation reject a stable version whose semantic major does
  not match the module path major.
- Bound release tags to the unique root-manifest version and the exact current
  `main` commit, and kept publication blocked until revision-specific security
  evidence and the fleet risk disposition are present.
- Made security-record validation enforce the published JSON schemas and reject
  ambiguous duplicate object keys while accepting equivalent numeric schema
  version representations.
- Made security-enabled ordinary checks run pinned govulncheck, standalone
  gosec, centrally governed go-analysis rules, full-history secret scanning,
  license checks, and SBOM generation while keeping NilAway advisory.
- Suppressed scanner-controlled output, enforced independent bounded streams,
  terminated overflowing scanners' original process groups, and replaced
  archive and SBOM payloads with stable repository-owned diagnostic classes.
- Made bounded scanner execution fail before process start on platforms where
  original-process-group termination is unavailable. Detached processes remain
  outside that boundary; scanner controls are not hostile-executable isolation.
- Dereferenced bounded YAML aliases before applying workflow permission,
  action, checkout, and container-image security rules.
- Required canonical lowercase module directories and import paths, with root
  modules bound to the declared repository namespace, before manifests can
  reach schema validation or downstream consumers.
- Prevented repository-owned gitleaks configuration, ignore files, and inline
  allowances from widening the shared secret-scanning policy.

### Fixed

- Recognize historical default-assignment `APIDIFF_VERSION` metadata in
  exact legacy Makefiles as public tool identities. Retain rule, key, path,
  pseudo-version and whole-line constraints for secret scanning.

- Allow maintained compatibility consumers to add a published module major
  alongside an already-selected replacement without dropping that replacement
  or relaxing family, duplicate, remote-tag or public-proxy validation.

- Apply metadata assurance to documentation/license-only source-bootstrap pull
  requests without relaxing runtime checks for development tooling-pin changes,
  source changes, pushes, scheduled runs or release rehearsals.
  Preserve repository history/current-tree secret scanning with the standalone
  `golib secrets check` route to the existing bounded scanner owner.

- Accept ordinary zero tar-record padding during archive validation, charging
  the entire stream to expansion limits while retaining compressed limits,
  gzip integrity checks and rejection of nonzero trailing content.


- Restore a stable temporary directory before deleting source-bootstrap
  resources so CodeQL post-job actions retain valid temporary storage.

- Add an explicit public dependency route to reusable CI, retaining public
  checksum verification and refusing file or direct fallback. The default
  historical bootstrap route and all required gates remain unchanged.

- Allow reusable CI to opt into immutable development tooling while retaining
  verified release installation by default. Source bootstrap runs the full
  ordinary contract, forces runtime assurance and removes each job's owned
  installation without changing release selectors or required gates.

- Support explicitly selected immutable development source in the setup action,
  retaining verified released binaries by default. Source builds require the
  fixed pristine tooling checkout without hidden index entries and an honest
  `dev` identity, remove build caches and expose the owned installation for
  caller cleanup without changing reusable
  workflow routing or consumer gate selection.

- Recognize only exact public Authentication decision checksum records and the
  verified JWT specification test-reference row as metadata during secret
  scanning, retaining findings for other detectors, paths, changed content and
  adjacent credential assignments.

- Add published Opening v3 alongside retained Opening v1 and v2 in the
  maintained public consumer, preserving Calendar v2 civil-date and Temporal
  v2 half-open range composition through canonical and retained adapters.

- Add published Temporal v2 alongside retained Temporal v1 in the maintained
  public consumer, exercising Calendar, Config and Validation v2 composition
  and typed admission refusal without changing historical cohorts.

- Select published Tenancy v2 in the maintained public compatibility consumer
  and exercise nominal tenant scope composition without changing the frozen
  base cohort or unrelated module selections.

- Recognize exact historical `APIDIFF_VERSION :=` public pseudo-version
  assignments in root `Makefile` and `.golib/package.mk` during secret scanning.
  Match the complete assignment line and generic rule as well as the path;
  unrelated assignment keys and surrounding content remain findings.

- Discover security scan packages using ordinary Go selection and pass explicit
  directories to pinned gosec, retaining new and test-support packages without
  recursively selecting ignored fixture trees or nested modules. Discovery
  errors, malformed output and resource limits fail closed.

- Select Config v2 and its AWS Secrets Manager v2 adapter in the maintained
  public compatibility consumer without changing the frozen base cohort or
  unrelated module selections.

- Select the published Secret Envelope v2 module in the maintained public
  compatibility consumer without changing the frozen base compatibility set.

- Recognize only the exact public JSONAPI specification decision checksum
  records as metadata during secret scanning, retaining findings for changed
  checksums, identifiers, paths and credential assignments.

- Include bounded, validated file/rule hashes and positions for completed
  secret findings using an owned report template. Suppress invalid metadata and
  never render filenames, finding values or reporter data.

- Distinguish completed secret findings from other Gitleaks failures with a
  fixed diagnostic, without retaining or publishing scanner output. History and
  current-tree failures remain fail-closed; canceled or overflowing commands
  cannot be classified as completed findings.

- Resolve embedded security schemas under an absolute in-memory resource
  identity, so validating an absolute document directory does not depend on
  unrelated ambient working-directory availability. Published schemas,
  document admission and cancellation behavior remain unchanged.

- Report incomplete coverage across all expected production packages from the
  same profile, with deterministic globally bounded diagnostics and unchanged
  exact-coverage failure policy and first failing-package error.

- Adopt published Calendar v2.0.0 alongside the retained v1 maintained consumer.
  Exercise nominal civil-date values, text and JSON roundtrips, and immutable
  leap-day arithmetic without changing frozen cohorts or sibling module majors.

- Adopt the published CloudEvents Workflow v2.0.0 adapter alongside its retained
  v1 consumer. Exercise nominal Workflow v2 history conversion, copied payload
  ownership, retained state and occurrence time, and explicit source loss
  without changing frozen compatibility cohorts or claiming security qualification.

- Adopt published Workflow v2.0.0 root and PostgreSQL entrypoints in the
  maintained compatibility consumer alongside Workflow v1, preserving frozen
  cohorts and unrelated selections. Exercise a finite definition, registry,
  and synchronous activity composition with copied input and outcome ownership;
  no database, runtime service, or full security qualification is implied.

- Reject bare-parent mutation paths through shared relative-path validation,
  preventing source digests and relative command targets from selecting parent
  directories. Dot and ordinary nested paths remain admitted. This lexical
  correction does not add ancestor-component validation or atomic traversal.
- Validate mutation source directory ancestors below the trusted caller root
  before enumeration, rejecting symlink and non-directory components without
  a digest. Ordinary source identities and metadata error causes are preserved;
  this requires a stable filesystem and does not add atomic traversal.
- Admit mutation source-directory entries incrementally and bound source bytes
  before reading for current digests and historical package-path proofs, using
  the existing entry, per-file and aggregate limits. Admitted digest identities,
  filtering and historical per-file-first refusal remain unchanged.
- Preserve observed caller cancellation or deadline expiry in bounded scanner
  terminal errors alongside child failures, regardless of cancellation-monitor
  scheduling, and join that monitor before returning.
- Keep evidence read, decode and trailing-data failure diagnostics categorical
  instead of rendering reader or parser text, and omit record module values
  from unknown-module inventory failures. Invalid evidence remains rejected
  with the same classification, bounded strict parsing and zero failure result.
- Keep rejected mutation bootstrap/report payloads and reader/parser causes out
  of default diagnostics, including archive names, duplicate identities and
  report filenames. Strict rejection and complete accepted accounting remain
  unchanged; admitted mutation-coordinate diagnostics remain available.
- Keep zero/equivalent review-inventory reader failures categorical instead of
  rendering reader causes, preserving `ErrInvalid` and zero failure inventories.
- Validate every evidence-root path component before treating a missing root
  as empty, rejecting symlink and non-directory components categorically.
  Bound OpenSearch readiness requests to five seconds through the shared
  fixture HTTP client, retaining earlier caller deadlines and RabbitMQ's
  existing timeout.

- Admit archive and security-document inputs as size-bounded regular files before
  opening, then recheck opened descriptors and preserve existing confinement and
  allowed symlink behavior. Security validation now carries caller cancellation
  through owned reads and phase checkpoints; canceled CLI calls do not publish
  success. These checks require a trusted, stable caller filesystem: stat/open is
  not atomic, and in-flight filesystem operations are not forcibly interrupted.


- Point the deprecated Outbox Kafka adapter's adoption guidance to its immutable
  migration guide and describe the catalogued Migrations v1 ledger accurately,
  without changing historical release assets or compatibility cohorts.
- Add published Queue Control Plane v2 public packages to the maintained
  compatibility consumer alongside its historical v1 import, retaining the
  frozen published cohort.
- Keep CodeQL initialization and analysis on the same immutable action release
  so both owned and shared CI can load the generated analysis configuration.
- Refresh release SBOM generation to SBOM Action v0.24.2 and Syft v1.51.1,
  retaining SPDX JSON assets and pinning installer retrieval to the scanner tag.
- Update CI and release artifact uploads to v7.0.1 while preserving zipped
  archives, artifact names, and explicit hidden-file evidence inclusion.
- Select published Math v1.1.2 and Measurement v2.0.1 in the maintained
  compatibility consumer without changing the frozen published cohort.
- Add published Audit, Cache and Identifier v2 modules to the maintained
  compatibility consumer alongside their historical v1 imports, retaining
  immutable release sources and the frozen published compatibility cohort.
- Select published Correlation v1.1.1 in that consumer while preserving the
  frozen historical compatibility cohort.
- Select published Service v1.1.1 in the maintained consumer so default
  correlation construction uses the redacted Identifier v2 chain, without
  changing the frozen historical compatibility cohort.
- Select published Adaptive Throttle v1.0.1 in the maintained consumer while
  preserving the frozen v1.0.0 compatibility cohort.
- Add published Authorization v3.0.0 public packages to the maintained consumer
  beside the historical v1 core import without changing the frozen cohort.
- Select published Analysis v1.2.0 in the maintained compatibility consumer
  without changing the frozen cohort or the separately pinned scanner command.
- Add published Migrations v2.0.0 public packages to the maintained consumer
  alongside the historical v1 import without changing the frozen cohort.
- Resolve the clean public consumer over HTTPS without HTTP/2 stream failures,
  retaining public-proxy selection, SumDB verification and normal test transport.
- Inspect bounded repository-local action chains and reject mutable Docker action
  images, traversal, symlinks, cycles, and excessive descriptor graphs.
- Bound Git history and every filesystem entry before source snapshots, cap
  bundle writes, and scan repository secrets once before module execution.
- Keep module security and release selection attributable in one reusable CI
  invocation, with an explicit 64-module cardinality bound.
- Limit scanner termination claims to the original Darwin/Linux process group;
  explicitly require external isolation for arbitrary untrusted repository code.

- Separate the maintained current-release compatibility consumer selection from
  immutable published compatibility cohorts, including explicit middleware and
  feature-flags v2 migrations and consumer CI selection for generator inputs.
- Allow the maintained compatibility consumer to import a released v2 module
  alongside its v1 predecessor without changing published v1 coverage.
- Add published Idempotency v2 to that consumer alongside its supported v1
  import, bound to the immutable release source.
- Add published Rate Limit v2 to the maintained compatibility consumer alongside
  its historical v1 import without changing the published compatibility set.
- Add published Barcode v2 to the maintained compatibility consumer alongside
  its historical v1 import without changing the published compatibility set.
- Select published Localized v1.1.2 in the maintained compatibility consumer
  without changing the frozen published compatibility set.
- Select published Geo v1.1.2 in the maintained compatibility consumer while
  preserving the frozen published compatibility set.
- Select published Hedge v1.0.2 and its immutable release source in the
  maintained compatibility consumer, preserving the frozen v1.0.0 cohort.

### Migration

- Review declared module paths, directories and counts before adopting v2.
  Manifest admission is limited to 64 modules. Both module paths and relative
  module directories accept only lowercase ASCII letters, digits, hyphens,
  periods and slashes. Previously accepted directories such as `adapters/HTTP`
  and `adapters/http_client` are refused even with a lowercase module path;
  affected repositories cannot adopt v2 unchanged.
- The former portable-Go platform expectation no longer applies to bounded
  security scans. The supported release targets are Darwin and Linux on
  amd64 or arm64. Bounded scanner processes refuse operating systems other
  than Darwin or Linux, including Windows, before process start.
- Install v2 with
  `go install github.com/faustbrian/go-library-tools/v2/cmd/golib@v2.0.0`.
  Keep GitHub Actions checkout and reusable-workflow references on
  `faustbrian/go-library-tools`; no version branch is used.
- Remove repository `.gitleaksignore` files and inline `gitleaks:allow`
  directives before enabling the v2 security gate. Intentionally public
  fixtures require a centrally reviewed exception constrained by exact rule,
  path, and value.

## 1.8.5 - 2026-09-13

### Fixed

- Accepted the exact tidy-expanded clean-consumer module closure and preserved
  module-scoped release checks.
- Updated pinned dependencies and GitHub Actions without changing the v1
  public contract.

## 1.8.4 - 2026-09-12

### Fixed

- Published the Go 1.27 queue compatibility set and mirrored its catalog
  assets.

## 1.8.3 - 2026-09-12

### Fixed

- Bound the generated catalogs and publication assets to the v1.8.3 tooling
  release.

## 1.8.2 - 2026-09-12

### Fixed

- Regenerated Go 1.27 catalog metadata and refreshed the associated
  compatibility receipts.

## 1.8.1 - 2026-09-12

### Fixed

- Published refreshed Go 1.27 compatibility receipts.

## 1.8.0 - 2026-09-10

### Added

- Added deterministic active-roster compatibility-set generation, central
  reverse-dependency projection, and a public clean-consumer contract.
- Added native Darwin and Linux compatibility-consumer verification for
  ecosystem milestone publication.

### Changed

- Published consumer and engineering catalogs now expose compatibility-set
  membership, lifecycle state, and navigable adoption routes.
- Replaced the superseded ceremony-heavy cohesion contract with proportional
  assurance, receipt reuse, and centralized residual tracking.

## 1.7.2 - 2026-09-09

### Fixed

- Kept reusable release rehearsals compatible and proportional with supported
  older tool manifests by running their whole-repository fallback only once.
- Kept policy-only workflow-pin updates lightweight when an older canonical
  pin comment includes a descriptive suffix.

## 1.7.1 - 2026-09-09

### Fixed

- Kept the reusable module-quality workflow compatible with supported older
  tool manifests by using the local-check mode only when the installed binary
  advertises it.
- Kept policy and documentation pull requests lightweight when their only
  workflow change updates the canonical reusable-workflow pin, while retaining
  runtime checks for substantive workflow changes.

## 1.7.0 - 2026-09-09

### Added

- Added backward-compatible structured compatibility-set fields for recipes,
  external versions, upgrade and rollback guidance, and exclusions.

### Fixed

- Resolved nested compatibility modules through their owning repositories and
  tag prefixes, and enforced immutable draft and published-set identities.
- Required published sets to remain installable and verified against exact
  remote tags plus the public Go proxy without weakening drafts or depending
  on unrelated sibling checkouts.
- Kept risk-selected coverage, race, and mutation optional during release
  validation instead of forcing every releasable module to enable them.
- Kept documentation-only pull requests on structural validation without
  launching module quality, release rehearsal, or CodeQL work.
- Limited durable evidence binding to reused expensive results and Tier D
  trust boundaries instead of imposing recursive evidence on routine work.
- Limited aggregate catalog and source-lock publication wording to ecosystem
  milestones rather than every tooling release.

## 1.6.2 - 2026-09-09

### Fixed

- Restored task-owned service fixtures and their environment for modules that
  declare required services when the bounded local or pull-request check runs.
- Allowed nested-module documentation to link to files owned by its containing
  repository while retaining repository-boundary enforcement.

## 1.6.1 - 2026-09-09

### Fixed

- Decoupled routine tooling releases from catalog and source-lock publication,
  which now runs only for an explicitly selected ecosystem milestone tag.
- Kept lean release verification, attestation, and publication reachable after
  the intentionally skipped catalog jobs while keeping milestone failures
  closed.
- Preserved imports from the published v1 mutation verifier after compatible
  verifier timing changes, without requiring repository ledger rewrites.
- Kept mutable upstream specification monitoring out of pull-request and
  release feedback while retaining offline validation and scheduled monitoring.

## 1.6.0 - 2026-09-09

### Added

- Added an optional repository-owned schema-v3 module manifest accepted
  alongside the unchanged schema-v1 and schema-v2 contracts.
- Added the initial non-installable compatibility-set draft, deterministic
  rendering, and structural module identity checks.
- Added fast local and pull-request checks plus separate consumer and
  compatibility milestone checks, leaving expensive gates risk-selected.

### Fixed

- Gave mutation unit and integration phases independent 60-second budgets so
  cold integration compilation cannot consume the unit phase's deadline.
- Normalized a successful mutation run with no viable mutants into a canonical
  empty report without requiring a separate review record.
- Added exact module selection to local and hosted release checks and rehearsals
  so independently versioned modules are not blocked by an already released
  sibling tag.

### Removed

- Removed unpublished recursive authorization, review, freeze, control-schema,
  forward-oracle, provenance, and resolved-reference-graph machinery.
- Removed the unused schema-v3 fleet migrator and Linux capability probe.

## 1.5.5 - 2026-09-06

### Fixed

- Replaced circular authorization-record receipt bindings with stable forward
  references and independently pinned final verification.

## 1.5.4 - 2026-09-05

### Added

- Defined the pre-freeze `golib-cohesion-v1` consumer contract for the six-phase
  outcome, delivery evidence, completion, release reporting, residual
  exceptions, and future schema handoff.
- Defined non-self-referential authorization-registry revisions and distinct
  delivery and integration-role authorization subjects.
- Mirrored the immutable v1.5.3 consumer and engineering catalogs into the
  versioned ecosystem documentation tree.

### Fixed

- Excluded the byte-identical generated catalog Markdown from repository-level
  spelling checks while retaining spelling validation in every source
  repository.

## 1.5.3 - 2026-09-05

### Fixed

- Bound GitHub release creation to the workflow repository so the static
  publication job does not depend on an unavailable Git checkout.

## 1.5.2 - 2026-09-05

### Fixed

- Allowed non-releasable fixture and engineering modules to retain synthetic
  module paths in aggregate catalogs while preserving repository ownership and
  namespace enforcement for releasable modules.

## 1.5.1 - 2026-09-04

### Added

- Added a closed, count-bound 92-repository source lock and typed CLI checks for
  immutable source revisions and each consumer's adopted tooling identity.
- Added read-only release projection, deterministic catalog assembly, and
  independent per-source projection and catalog byte-verification jobs that
  publish the source lock, digest-bound inputs, projection bundle, and consumer
  and engineering catalogs as attested release assets.

### Fixed

- Allowed released catalog publication commands to use the executing generator
  identity across repositories pinned to earlier compatible tooling releases,
  while retaining exact-version enforcement for ordinary repository commands.
- Moved release-manifest and checksum assembly ahead of independent publication
  verification so the write-capable publisher receives only attested static
  assets and verifies every attestation before release creation.

## 1.5.0 - 2026-09-04

### Added

- Added conditional source-authority monitoring that verifies public metadata
  content when available while accepting only one explicitly reviewed denial
  status when a publisher edge intermittently blocks automated retrieval.

### Fixed

- Enforced workflow validation in the reusable repository-contract CI job so
  hosted checks cover the same workflow contract as local repository gates.

## 1.4.0 - 2026-09-01

### Added

- Added digest-bound ecosystem catalog aggregation from explicit repository
  engineering projections, with deterministic consumer and engineering JSON
  and Markdown outputs, root-confined projection reads, identity-bound atomic
  publication, bounded total work and artifacts, plus a byte-for-byte freshness
  check.

### Fixed

- Enforced cohesion metadata validation in the reusable repository-contract CI
  job so schema-v2 drift fails the authoritative CI result.
- Identified specification-monitor requests with a stable project user agent so
  authoritative sites can distinguish them from anonymous Go HTTP traffic.
- Resolved published modules from the public Go proxy before using the immutable
  bootstrap archive as a fallback, preventing bootstrap content from shadowing
  an existing public version with different bytes.

## 1.3.0 - 2026-09-01

### Added

- Added the versioned Golib ecosystem entry point and consumer-facing design
  language for explicit construction, ownership, lifecycle, failure,
  observability, adapter naming, compatibility, and application composition.
- Added schema-v2 cohesion metadata, strict machine-readable validation,
  deterministic consumer and engineering repository catalogs, and a local/CI
  `make cohesion` gate.

## 1.2.0 - 2026-08-31

### Added

- Added truthful restricted-source monitoring for licensed normative
  publications whose exact edition can be identified but whose content cannot
  be publicly retrieved or hashed, while retaining bounded denial-status probes
  and content-pinned public change monitoring.
- Separated official-fixture and provider interoperability evidence from
  maintained-peer differential results so each claim retains its actual proof
  boundary.
- Added a shared specification-decision contract that discovers
  specification-backed modules; validates strict decision, conformance,
  provenance, documentation, and change-control records; blocks unresolved
  release policy; and detects changed authoritative errata or release feeds in
  reusable CI. Conformance records distinguish authoritative sources from
  optional evidence lanes, record unassessed differential work honestly, and
  preserve superseded evidence without requiring retired artifacts to remain.

### Fixed

- Canonicalized repository roots before source discovery and derived current
  and legacy mutation identities from one captured snapshot so macOS `/tmp`
  aliases and other repository-root symlinks cannot retarget evidence between
  validation passes.
- Reused an existing legacy mutation report digest only when it matches the
  uniquely approved checkpoint, preserving immutable content-addressed records
  while continuing to reject every other evidence conflict.
- Accepted the complete BCP 14 requirement vocabulary in specification
  decisions and enforced normative scope for `REQUIRED` decisions.

## 1.1.0 - 2026-08-31

### Added

- Added content-identical legacy performance rehearsals with raw startup,
  inventory, checkpoint-reuse, module-scaling, peak-RSS, artifact-size, cache,
  and service-lifecycle measurements.
- Added a bounded `golib services cycle` command for fixture readiness and
  immediate cleanup without detached lifecycle state.

### Fixed

- Accepted non-decreasing, fully killed mutation inventories as strengthened
  compatibility while continuing to reject missing packages or weaker counts.
- Allowed explicit reuse of successful compatibility artifacts so comparison
  fixes do not rerun completed mutation campaigns.

## 1.0.14 - 2026-08-30

### Fixed

- Preserved production-specific exact-coverage denominators while allowing the
  complete module test set to contribute coverage in one run when integration
  or external tests exercise a package.

## 1.0.13 - 2026-08-29

### Fixed

- Exposed task-owned RabbitMQ Streams network and volume identities so
  package-owned rolling-upgrade tests can recreate generated services.

## 1.0.12 - 2026-08-29

### Fixed

- Ran RabbitMQ Streams healthchecks as the broker account so diagnostics
  cannot create an Erlang cookie that the broker cannot read.

## 1.0.11 - 2026-08-29

### Fixed

- Prevented RabbitMQ image data from being copied into task-owned broker
  volumes so generated Erlang cookies retain readable ownership.

## 1.0.10 - 2026-08-29

### Fixed

- Included bounded, credential-redacted logs from the failed RabbitMQ Streams
  container when Docker Compose cannot start the topology.

## 1.0.9 - 2026-08-29

### Fixed

- Retained the bounded tail of Docker Compose diagnostics so image-pull
  progress cannot hide the final service startup error.

## 1.0.8 - 2026-08-29

### Fixed

- Included bounded, credential-redacted Docker Compose diagnostics when a
  RabbitMQ Streams topology cannot start, while retaining exact cleanup of all
  task-owned resources.

## 1.0.7 - 2026-08-29

### Fixed

- Scoped each exact-coverage run to one production package and its tests so
  unrelated test binaries cannot pollute its profile or denominator.
- Excluded only the immutable `.golib-tooling` CI checkout from repository
  secret scans while retaining checks of all other tracked and untracked files.
- Prevented fenced and inline code examples from being interpreted as local
  Markdown links by the documentation checker.

## 1.0.6 - 2026-08-29

### Fixed

- Ignored nested fixture symlink entries when deriving mutation input identity,
  without following their targets or allowing symlinked data roots.

## 1.0.5 - 2026-08-29

### Fixed

- Allowed fixture modules that are not released to use non-repository module
  paths while retaining namespace enforcement for published modules.
- Excluded Go `testdata`, hidden, underscore-prefixed, vendored, and nested
  module directories from production formatting and safety scans.

## 1.0.4 - 2026-08-29

### Fixed

- Preserved the original checkpoint runtime metadata when importing mutation
  evidence so content-identical proof is reusable across CI platforms.
- Applied the checksum-verified bootstrap module proxy to both quality and
  CodeQL builds in consumer repositories.

## 1.0.3 - 2026-08-28

### Fixed

- Delegated formatting checks to the active repository Go toolchain so the
  released CLI cannot impose formatting rules from the Go version used to
  build the CLI itself.
- Applied approved mutation checkpoint imports consistently through both
  `golib mutation` and the full `golib check` contract.

## 1.0.2 - 2026-08-28

### Fixed

- Removed an unnecessary package-read permission from the reusable CodeQL job
  so least-privileged consumer workflows can start successfully.

## 1.0.1 - 2026-08-28

### Changed

- Scoped mutation identities to sibling modules actually observed by each
  package and added deterministic migration of previously approved v1 input
  identities, so unrelated module inventory changes do not trigger campaigns.
- Added repository-declared mutation checkpoint imports that materialize
  approved source-specific evidence before verification, including in
  service-backed CI where local imports are intentionally avoided.
- Kept release verification bootstrapped by the previously published tooling
  pin instead of requiring an unpublished release to verify itself.
- Required a successful full CI run for the exact tagged commit instead of
  repeating the repository contract and mutation campaigns during publishing.

## 1.0.0 - 2026-08-28

### Changed

- Ran RabbitMQ Streams readiness checks with the broker's task-owned Erlang
  cookie identity and kept nested-module license audits scoped to the owning
  repository namespace.
- Generated each rehearsal module's exact tidy checksum set so transitive
  owned-module checksums are present without retaining stale graph entries,
  while preserving module-file drift for the strict tidy gate and resolving
  nested module dependencies from their own source directories.
- Added an opt-in CI release rehearsal that executes the complete pre-tag
  dry-run after ordinary quality checks and feeds its outcome into the stable
  required job.
- Advanced the Knapsack and OpenAPI compatibility rehearsals to their finalized
  standalone tooling repairs.
- Kept the isolated-module environment aligned with task-owned execution module
  files across nested legacy-tool invocations.
- Updated the central `golangci-lint` pin to `v2.13.1` so Linux Go 1.27 checks
  use its compatible Staticcheck tool graph without disabling analyzers.
- Isolated intentionally replaced internal module checksums in task-owned
  rehearsal module files and propagated those identities through nested and
  legacy child Go processes without changing representative repository content,
  while deferring locally proxied modules to their task-owned archive identity.
- Isolated checksum-pinned verifier construction from consumer module flags so
  external tooling always resolves against its own module graph.
- Injected refreshed standalone dependency checksums into per-process execution
  module-file copies, leaving source-comparable sums unchanged under overlapping
  commands.
- Routed copied legacy tooling's explicit Go entrypoint through the rehearsal
  wrapper and exported that wrapper through the GitHub Actions path channel so
  checksum isolation applies consistently.
- Materialized task-local proxy checksums in per-process rehearsal sums before
  readonly nested-module commands, without changing tracked dependency sums.
- Anchored every configured rehearsal fuzz target so one target cannot
  accidentally select another target with the same prefix.
- Ran versioned analyzer binaries against task-owned source snapshots carrying
  refreshed module sums, so analyzer subprocesses cannot bypass rehearsal
  dependency isolation.
- Enforced module mode in the rehearsal Go wrapper so analyzer subprocesses
  cannot disable module-aware package discovery for nested modules.
- Kept repository-wide Markdown, spelling, and link validation on the root
  module while nested documentation gates run bounded example checks.
- Scoped mutation verifier builds and campaign artifacts by module identity to
  prevent independently verified modules from sharing mutable workspace paths.
- Published the tooling repository's verification tree after every CI outcome
  so newly generated content-addressed evidence is retained immediately.
- Kept shared compatibility gates on each representative repository's declared
  Go version while allowing the source CLI build to select its required toolchain.
- Serialized package tests inside mutation campaigns so deadline behavior is
  not determined by parallel test scheduling.
- Canonicalized local task workspace paths so macOS temporary-directory
  symlinks cannot change repository path identity during verification.

### Added

- Strict, bounded `.golib.yaml`, module-manifest, and package-manifest loading.
- Deterministic `config validate`, `inventory`, and initial `check` commands.
- Task-owned Go build, module, binary, and temporary caches for gate execution.
- Formatting, module-tidiness, unsafe-code, vet, test, and race gates.
- Strict typed operations for repository-specific conformance, documentation,
  API, fuzz, interoperability, and benchmark behavior without shell parsing.
- Exact production-package coverage enforcement and pinned analyzer, nil-safety,
  vulnerability, secret, and license tooling.
- Versioned content-addressed evidence records with history-independent identity,
  symlink rejection, atomic publication, and semantic concurrent reuse.
- Built-in exported API compatibility checks and atomic baseline updates using
  the pinned `apidiff` verifier and task-owned snapshots.
- Standalone repository validation for module identity, Go versions, workspace
  membership, committed replacements, and complete legacy-tool removal.
- Deterministic evidence inspection that validates attribution, content paths,
  duplicate identities, bounded records, and symlink-free evidence trees.
- Standalone exact-coverage execution with deterministic module selection and
  explicit not-applicable reporting.
- Strict legacy mutation-checkpoint and zero-mutant review validation with
  bounded archive expansion, duplicate rejection, and complete-kill proofs.
- Strict semantic-migration ledger validation that preserves approved mutation
  evidence without making new records depend on mutable Git history.
- Embedded, checksum-pinned Gremlins verifier assets whose derived identity
  exactly reproduces the verifier used by approved legacy campaigns.
- A canonical repository-owned mutation evidence root in `.golib.yaml`, with
  strict path validation and a published schema default.
- Package-granular mutation input identities derived from the observed Go
  dependency graph, exact source and fixtures, semantic policy, and verifier.
- Standalone strict Gremlins report validation for runtime campaigns and
  imported checkpoints, including bounded input and aggregate reconciliation.
- Native standalone mutation gate execution with isolated local-module
  replacements, exact evidence reuse, and immediate package-level persistence.
- Parallel-safe generic service leases for PostgreSQL, Valkey, Redis, NATS,
  NSQ, and RabbitMQ with exact cleanup and runtime image identities.
- Module-scoped fixture environments across standard, coverage, and mutation
  gates, including cleanup on failure and service-bound mutation evidence.
- Digest-pinned OpenSearch fixtures loaded from strict module-owned image
  policies without evaluating repository content as shell input.
- Parallel-safe RabbitMQ Streams standalone fixtures with dynamic loopback
  ports, task-owned credentials and networks, and pinned Toxiproxy control.
- Parallel-safe RabbitMQ Streams cluster, rolling-upgrade, authorization, and
  mutual-TLS topology with task-owned Compose files, volumes, and certificates.
- The executable entry point is covered through an injectable, side-effect-free
  boundary so the tooling repository can enforce coverage uniformly.
- Standalone repository, contributor, security, support, architecture,
  configuration, verification, fixture, workflow, migration, and release
  documentation for the shared tooling contract.
- Exact released-binary compatibility checks with an explicit source-build
  identity for non-circular tooling development.
- Canonical self-hosted repository configuration, module and package
  manifests, analyzer policy, secret scanning, and dependency notices.
- Exact coverage now merges duplicate source blocks emitted by multiple Go
  test binaries before evaluating each production package.
- Inventory validation now rejects duplicated or divergent package and module
  identities across the two canonical manifests.
- Native bounded Markdown validation with deterministic local-link checks and
  a dedicated `golib docs check` command.
- Stable release metadata validation and full releasable-module dry runs through
  the `golib release` command family.
- A reusable consumer CI workflow with immutable tooling identity, module
  matrices, attributable evidence, CodeQL, and one stable required check.
- A checksum- and provenance-verifying setup action plus attested Linux and
  macOS amd64/arm64 release automation with SPDX SBOMs.
- Strict Deno and zsh runtime policy consumed by package-neutral reusable CI.
- Task-owned documentation spelling with an embedded, exact CSpell dependency
  graph and repository-owned dictionaries.
- Checksum-pinned external-link verification with bounded hostile-archive
  handling and no consumer-owned installation scripts.
- Bounded self-hosted fuzz campaigns for every untrusted tooling input family.
- Self-hosted exact mutation verification with durable content-addressed
  package reports and a repository-owned zero-mutant inventory.
- A strict maintained consumer inventory with schema validation, CLI reporting,
  and bounded dry-run-first pull-request automation for coordinated immutable
  tooling upgrades.
- CI-only compatibility rehearsals for pinned representative libraries,
  including content, module, gate, service lifecycle, cleanup, coverage,
  mutation, advisory, and release-decision parity.
- Release dry-runs now reject tag collisions and verify task-owned module proxy
  archives through clean module resolution before executing release gates.

### Fixed

- Compatibility rehearsals now preserve consumer source byte-for-byte and use
  separate Go toolchains for building the CLI and exercising each consumer.
- Module manifests now accept the structured goal-evidence records emitted by
  current standalone repositories while retaining strict unknown-field checks.
- Rejected mutation checkpoint migrations now report the exact replacement
  input digest required for a reviewed approval ledger.
- Mutation input identity now excludes the synthetic test executable emitted
  by `go list`, which otherwise attributed generated cache source to a package.
- Embedded zero-context verifier patches are applied explicitly as
  zero-context diffs instead of depending on Git's default patch context.
