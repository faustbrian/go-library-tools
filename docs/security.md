# Security Model

Threats include path traversal and symlinks, malicious YAML or JSON, command
injection, environment poisoning, unbounded process output, forged evidence,
cache contamination, service cleanup races, secret disclosure, mutable action
references, compromised release archives, and privileged pull-request code.

Controls include bounded strict decoders, repository-contained path reads,
argument-array execution, disposable task workspaces, content-addressed
evidence, digest-pinned images, exact resource ownership, redacted diagnostics,
least-privileged workflows, immutable action pins, checksum verification,
SBOMs, and provenance.

Owned Markdown validation admits only regular files, at most 4 MiB each and
4096 documents per selected documentation tree, before reading or parsing.
Directory enumeration uses batches of at most 128 entries, a shared allowance
of 100,000 entries (including ignored files and directories), and maximum
directory depth 128 from the tree root at depth zero. Excluded directories are
counted but not descended into; admitted documents retain deterministic order.
Document reads reuse the repository-file admission owner, recheck opened-file
identity and type, and retain a one-byte bounded lookahead. Caller cancellation
is checked during enumeration, reads, line/link validation and around bounded
Markdown parsing. Repository/documentation roots retain their existing
canonicalization policy, and below-root symlinks remain refused. The caller
must supply a trusted, stable filesystem: these checks are not an atomic
snapshot and cannot preempt an in-flight filesystem operation or parser call.

For every module with the `security` gate enabled, `golib check` generates a
deterministic CycloneDX 1.6 library SBOM with the pinned `cyclonedx-gomod`
version, currently v1.12.0 at upstream commit
`07257d5b9cbd2a3d4338a880c0ca50081e1ac445`. Its authenticated module graph
includes go-git v5.19.2 and go-billy v5.9.0 without local overrides.
The CLI captures output in memory with a hard size limit, rejects
empty or malformed output, and verifies the CycloneDX format and specification
version. SBOM stdout and stderr have independent 16 MiB limits and are never
rendered in diagnostics. This gate proves that the current module graph can
produce a valid SBOM; release workflows separately publish attestable SBOM
artifacts.

Ordinary `golib check --local` skips this throwaway generator validation while
retaining all vulnerability, source, secret, and license scans. SBOM generation
and publication stay at the relevant release boundary; the explicit full check
still exercises the bounded generator.

The versioned [ecosystem security contract](ecosystem/security/README.md)
defines the shared threat model, vulnerability-management process, risk
ownership, scanner-result matrix, and per-revision release verdict.
Resolved risks that permit a passing verdict bind the exact raw matrix bytes as
`sha256:<digest>:security-matrix.json`. The security validator continues to
enforce ownership, severity, expiry and unresolved-risk refusal for release.
Existing valid historical records remain policy inputs; their scanner results
are not copied or relabeled as observations of a new tagged source.

For native source releases, the workflow verifies the latest exact-tagged-source
main push CI, including successful Required and executed Quality, CodeQL runtime
build and the pinned analyze action. It also authenticates the merged PR for
that tag. A distinct squash-merge PR head must have the same Git tree as the tag.
One pinned dependency-review action at release compares the authenticated PR's
base SHA against the exact tagged SHA, rejecting low-or-higher vulnerabilities
and disallowed licenses without posting comments. Historical PR run associations
may disappear after merge and are not used as proof of reviewed release inputs.
The release runs one full secret scan, reusing its private validation cache.
Successful CodeQL execution does not establish absence of findings: reviewed
risk policy remains mandatory. No fresh eleven-scanner transcription or
records-only commit is required for this route.

The supported legacy route remains narrower: a tag whose sole parent is the
matrix's scanned revision may change only the risk and matrix records. That
route retains its original parent-bound evidence rather than rebinding it to
new executable, dependency, manifest or workflow content.

Security-enabled modules run pinned govulncheck, standalone gosec, a centrally
owned go-analysis security policy, gitleaks with a centrally owned
configuration over Git history and the current tree (including existing
generated artifacts), and license checks during ordinary local/PR checks as
well as the full gate. Pull-request and main-push runs (`--base-sha
<commit>`) scan every commit between the immutable base and HEAD, so a
credential added in any of those commits fails even when a later commit
removes it, plus the current contents of the changed paths; findings older
than the base do not block an unrelated change. Full history and the full
current tree are scanned by `golib secrets check` without `--base-sha`, and,
for security-enabled modules, by release dry-runs, the full `golib check`
gate, and scheduled or manual runs. A pull-request run with a missing or
malformed base fails before scanning, and an unknown or non-ancestor base
fails instead of narrowing the scan. Only the full
gate adds SBOM generator validation. Inline `gitleaks:allow` directives are
ignored by both scans. Source-level native gosec suppressions must name exact
rules and include a reason, while `nolint:gosec` explanations must appear on
the same comment line.

A repository owns its own secret-scan false positives through a repository-root
`.gitleaksignore`. Its trust boundary is that repository's own review of the
file, and the shared policy and rules stay unchanged. The file must be a
regular file (not a symlink) of at most 1 MiB and 10,000 entries. Apart from
blank lines and lines starting with `#`, every line must be an exact gitleaks
v8 fingerprint. Paths must be clean, relative, slash-separated, printable,
must not start with `#` and must be free of glob characters; wildcards, path-only or rule-only lines, duplicates, surrounding
whitespace and any other content fail the gate before scanning, with a
diagnostic that names only the line number. Both scans read the same validated
entries with gitleaks' own matching:

- `<path>:<rule-id>:<line>` suppresses any present or future finding of that
  rule at that path and line, whatever its content, in every commit and in the
  current tree. Because it does not name a commit, it still matches after a
  squash merge rewrites the commit that introduced the finding; reviewers
  should treat it as covering that location, not one value.
- `<40-hex commit>:<path>:<rule-id>:<line>` is bound to one commit and
  suppresses only that commit's history finding. Because gitleaks compares
  fingerprints as text, it also matches a current-tree file literally named
  `<commit>:<path>`.

The validated entries are written to a task-owned ignore file; the scanner
never reads the repository's file directly. The same entries apply to
changed-range scans. A directory named `.gitleaksignore` is not an ignore file
and suppresses nothing.

Gate output names a finding only by hashed path and rule, its line and commit.
To write an entry, run `golib secrets check --print-fingerprints` locally. It
runs the same snapshots, generated policy and current ignore entries as
`golib secrets check` and prints one fingerprint per line for every finding
that remains, never match or secret text. Scanner output is quoted and
decoded, so a newline in a path cannot forge an entry, and every printed line
is validated in the accepted format. A finding whose fingerprint cannot be an
entry, such as a path containing `:`, a path starting with `#` or containing
a non-printing character, a SHA-256 commit, or a fingerprint whose shape does
not match its scan (a commit for a history finding, none for a current-tree
finding), is skipped and only counted in a closing `#` comment. It refuses to run in CI: when `CI` or
`GITHUB_ACTIONS` is set to anything but empty, `false` or `0`, or when
`JENKINS_URL`, `TF_BUILD`, `TEAMCITY_VERSION` or `CODEBUILD_BUILD_ID` is
non-empty, so fingerprints do not enter shared logs.

The history scan, in this mode and in the gate, pins the patch format it
parses with explicit log options (root commit patch, pretty format, date
format, no decoration, signatures, abbreviation, color, path prefixes,
relative paths, external diff or text conversion, no inter-hunk context and
short submodule entries) and clears `GIT_DIFF_OPTS` in the scanner's
environment. Those personal or system Git settings therefore cannot drop
commit attribution, skip the root commit, shift line numbers or hide findings,
while the scanner's own module download keeps the caller's Git configuration.
One residual remains: a personal `core.attributesFile` that marks paths
`binary` or `-diff` still hides their history patches, because pinning
attributes would break archive handling. Hosted CI has no such file. glippy's `nil-flow` rule runs as a
blocking part of the [lint floor](verification.md#lint-floor).
Owned Gosec execution clears `GOSEC_AI_PROVIDER`, `GOSEC_AI_API_KEY` and
`GOSEC_AI_BASE_URL` in its child environment so inherited optional AI settings
cannot activate a client or source autofix. Other child environment inputs,
other scanners and the caller's environment remain unchanged.
The reviewed scanner policy data lives in `internal/gates/policy/secrets.toml`
and is embedded in the verifier. Updating a public-metadata tuple no longer
requires editing runner code; it retains the same detector/path/content review
and finding-retention fixtures. The asset itself is scanned, including an
adjacent-credential regression, rather than relying on the inherited exclusion
for filenames containing `gitleaks.toml`. Empty noncapturing groups fragment
public literal matcher payloads without expanding their accepted content.
Historical `runner.go` source allowances remain because moving current data
does not erase old Git source. Installed verifiers still carry compiled policy:
data updates require a qualified Tools binary release, not a consumer override
or automatic fleet migration.
Identity source exceptions require `generic-api-key`, the exact owning path
and enumerated public content: a cursor fixture ID, deterministic delivery
retry inputs, operation/event identifiers, or complete prose lines. The six
historical `http/catalog.json` API digests are exact match-target exceptions,
not whole-line exceptions: unrelated credentials on the same catalog line
remain scanned. Identity's historical
[`scripts/generate-http-catalog.rb`](https://github.com/faustbrian/go-identity/blob/dfb0e2cb2efc284865d8269506a602d465f36e16/scripts/generate-http-catalog.rb#L36)
assigns these metadata fields from `Digest::SHA256.file(api).hexdigest`;
the unavailable historical API preimages were not regenerated. The source
regression covers both history and current-tree scans, changed values,
same-line credentials and identical content at different paths. Owner:
library maintainer; review when these source facts or pinned scanner framing
changes. No detector, path or commit is excluded wholesale.
The historical public-tool-identity exception for root `Makefile` and exact
`.golib/package.mk` is restricted to `generic-api-key` findings on complete
`APIDIFF_VERSION` assignments using `:=` or `?=` with the public version form
`v0.0.0-<14 digits>-<12 lowercase hex>` on complete lines.
Only spaces/tabs around the operator and after the version, plus the scanner's
optional single leading newline, are admitted. The line target binds the
assignment identity, not merely the version-shaped value: other keys, paths,
rules, operators or surrounding content remain scanned. No file or commit is
allowlisted wholesale, and the existing `.golib/versions.env` exception is
unchanged. Owner: library maintainer; review when historical tool identity or
pinned scanner line-framing semantics changes. Full-history and current-tree
scanning, private finding metadata and suppression accounting are unchanged.
Gosec receives explicit directories from `go list -json=Dir ./...` with
`GOWORK=off`, not the scanner's recursive filesystem pattern or a production
package manifest. This includes newly added and test-support packages selected
by Go; ignored fixture trees and nested modules are not selected. Intentional
fixture qualification remains a separate, dependency-complete check owned by
the relevant repository. Discovery uses private, independently bounded 4 MiB
streams and the same cancellation owner as scanners. Empty, failed, malformed,
duplicate or out-of-module selections fail closed. At most 4096 directories,
4096 bytes per argument and 128 KiB of package arguments are admitted. No
scanner rules or source suppression requirements change.
Decision digest records in changelogs are recognized by shape, not by an
enumerated list. A decision ID that contains a generic-api-key keyword, such
as API, AUTH, PASSWORD, SECRET or TOKEN, makes the detector flag a record like
`JSONAPI-DEC-012 sha256:<digest>`. The central exception requires the
generic-api-key detector, a file named `CHANGELOG.md` at any depth of any
consumer repository, and a detector match that is exactly one record: an
uppercase decision ID, `-DEC-`, three digits, `sha256:`, 64 lowercase hex
digits, an optional sentence period and the detector's terminator. It applies
the same way to git-history and current-tree (dir) scans. The digest is a
public content hash, not key material, so new decisions need no policy edit
or release. Still reported: any other detector, a key-shaped value on the
same line (a separate match), a credential assignment elsewhere in the file,
a digest of another length or case, characters attached to the digest (other
text on the line is scanned as separate matches), a lowercase ID, and a
record in any file not named `CHANGELOG.md`.
`TestDecisionDigestRecordsPassWithoutPerDigestEntries` runs both modes
against the pinned scanner in CI. Owner: library maintainer; review when the
scanner's matching semantics or the record format changes.

The Authentication metadata exception for the single JWT-DEC-004 table row
requires the generic-api-key detector, the exact
`jwt/specification/README.md` path and the exact row. The row, at
Authentication commit `0062d0a8c92135e6020522db36d361f7ca9e3b5d`, names public
RFC authorities and real executable tests; its comma-separated test names are
not a credential assignment. Only the scanner's optional single leading
newline is accepted. Other detectors, paths, changed metadata and adjacent
assignments remain eligible for scanning. Owner: library maintainer; review
when the public source facts or pinned scanner framing changes. This exception
does not waive any historical gate failure or claim a completed
Authentication qualification.

The imported GitHub REST API specification exception is limited to 27 exact
public source-line/detector tuples at
`specification/independent/github-rest-api/api.github.com.2022-11-28.json`.
The authoritative source is `github/rest-api-description` commit
`417c4fb368fc6a7162ce5f3eeeddce1a9a217747`, Git blob
`ab010b7fadb028153e1e36583c6c50f5608ccc46`, independently matched to the
supplier import and classified as documented example values. Seven detector
identities account for 75 primary findings in the complete public document.
Two already verified app-token lines also need exact generic-key tuples,
which become visible only after their primary detector classifies them public.
Admission requires the exact detector, path and complete source line, with
only the scanner's optional leading newline; it is not a whole-file or
commit exemption. Altered fields, values, framing, other paths and adjacent
credentials remain scanned. Identical known public bytes remain public
across commits; semantic JSON-pointer parsing is not a runtime condition.
Owner: library maintainer; review on changed source provenance, scanner
matching semantics or exception scope. Other supplier-history findings and
vulnerability checks are not waived by this classification.

Scanner-controlled stdout and stderr are suppressed and independently limited
to 4 MiB. A failed vulnerability scan surfaces only up to 32 shape-checked
`vulnerability GO-… found=… fixed=…` lines; traces and other govulncheck text
are discarded. Gitleaks uses a distinct findings exit status; only the exact final
Go-wrapper status line is recognized, without retaining scanner text. Completed
findings produce the fixed `secret-findings` diagnostic and still fail the gate.
An owned report template emits only SHA-256 file and rule identities, positive
line numbers and Git commit identities. At most 32 validated, 256-byte locations
are included as `secret-location <file-sha256> <rule-sha256> <line> <commit>`;
current-tree findings use `-` for the commit. Additional locations are explicitly
omitted. Filenames, rule text, finding payloads and reporter metadata are never
rendered. Invalid or incomplete location metadata is suppressed in full.
Other failures remain unclassified; cancellation or overflow cannot qualify as
completed findings. Exceeding either limit terminates the scanner's original process group
and returns only an owned overflow class while preserving the process failure.
Original-process-group bounded execution is supported on Darwin and Linux. On other
platforms, bounded scanner commands fail before process start; ordinary
unbounded command execution remains portable.

After a bounded scanner's wait completes, its cancellation monitor is joined
before the executor returns. Caller cancellation or deadline expiry observed by
the terminal result policy is preserved alongside any child failure; classification
does not depend on which monitor branch ran. This does not expand the original
process-group termination boundary or promise interruption of arbitrary IO.

Pinned scanners and Git are trusted executable collaborators processing hostile
data. A process which detaches from its original group is outside that group's
termination boundary. Repository tests do not use the scanner group mechanism.
Golib is not a sandbox for hostile executables: arbitrary untrusted PR code
requires disposable OS, VM, container, or ephemeral hosted-runner isolation,
without secrets or write-capable credentials.

History and current-source snapshots are acquired and scanned once per check
invocation, before any repository tests or release consumer builds execute.
The reusable workflow uses one invocation across selected modules, retaining
module-attributed analyzers and licenses. Full checks also validate SBOM
generation. Standalone `--module` checks
still perform both repository scans. Missing or failed source scans fail closed.
All selected modules' vulnerability, gosec, owned-analysis, and license scans,
plus SBOM validation when selected, finish before repository execution; runtime
service scopes remain module-owned and start afterward. Repository manifests
are capped at 64 modules.
Before creating a snapshot, history is bounded to 10,000 refs, 100,000 objects
(including unreachable objects),
and 4 GiB of total uncompressed object bytes. Bundle output has an independent
4 GiB hard write cap. Current-tree preflight and copying count all entries,
including directories and links, up to 100,000 entries and 4 GiB; symlinks are
not followed or copied. Directory enumeration is incremental and traversal depth
is capped at 128. Cancellation is checked during traversal and copying.

Module manifests reject identity fields before schema diagnostics can expose
their values. Directories must be canonical relative paths using lowercase
ASCII letters, digits, dots, hyphens, and slashes. Module paths use the same
bounded character set and root modules must match the repository identity or
its semantic-major suffix. Rejected identities never enter inventory snapshots
or cohesion output.

GitHub Actions workflows are checked with a pinned Actionlint release plus
owned checks for privileged triggers, broad permissions, persisted checkout
credentials, mutable remote action references, and non-digest container images.
Repository-contained local actions are recursively inspected, including nested
composites and Docker action image references, with cycle, depth (32), descriptor
count (512), per-file (4 MiB), and combined-byte (32 MiB) limits. Traversal and
symlink paths fail closed. Docker action images must be immutable digests;
local Dockerfile builds are not accepted by this immutability gate. In addition,
pull requests run GitHub's dependency review action from an immutable commit.
The final required job accepts dependency review as skipped only for events
that are not pull requests.

The tool executes repository tests and approved external analyzers. A repository
maintainer must therefore treat gate execution as code execution and must not
run untrusted pull-request code with secrets or write-capable credentials.

### Immutable public Password and GitHub metadata

The same exact-detector/path/line policy recognizes the independently generated
Webhook v1 test-key and canonical-message records, including the scanner's
decoded canonical-message lines, at
`testdata/vectors/v1.json`. Its Python standard-library generator at
`525998a52d79a0ddc8827719a9f759e418f98674` matches the current generator, and
the checked fixture reproduces exactly. These are public test inputs, not
application signing credentials. The allowance does not cover other keys or
future vector versions.

The scanner also recognizes the two complete historical public decoded-pattern
source lines at `internal/gates/runner.go` under the same detector restriction.
This preserves immutable Git history without exempting other policy source,
changed lines or neighboring credential assignments. New source literals are
fragmented while the generated scanner patterns retain their exact bytes.

Two exact Verkle source-checksum records in `specification/sources.json`
were recomputed from public `crate-crypto/go-eth-kzg` revision
`01d14404df5f295f5afb3cf6ca8839382a7243b7`: `api.go` and
`api_eip7594.go`. Only those complete immutable lines are recognized, not
arbitrary hashes, manifests or source directories. This scanner disposition
does not approve the candidate cryptographic backend or remove its documented
experimental production blockers.

Except for the changelog decision digest rule above, the central policy
recognizes only complete public lines at their exact paths and the
`generic-api-key` detector. Password decision records are covered by that
rule. Its historical
`tools/versions.env` allowance covers one exact APIDIFF module identity from
`c79001812c419c28b2445cc23ae1bd3985b7b6c7`, not arbitrary version-shaped
assignments or that entire file.

The GitHub `temp_clone_token` example comes from the public `descriptions-next`
artifact at `417c4fb368fc6a7162ce5f3eeeddce1a9a217747`. The independently
downloaded artifact matches the historical OpenAPI fixture and source manifest
SHA-256 `9d85f3a842c0215768f30f83ac7d1595430236fc51ce9c84e344b991a9f6b3da`.
Only its exact example lines under
`specification/independent/github-rest-api/api.github.com.2022-11-28.json`
are recognized; no token class or upstream directory is exempted.

Pinned scanner regressions exercise both Git history and the current tree.
Altered values, different paths, and adjacent or same-line credential
assignments must remain findings. The central policy owner must review any
new immutable record before extending these allowances; public provenance
does not automatically make a future token or changed artifact acceptable.

Bootstrap proxy archives are size-bounded during download and validated for
entry count, expanded bytes, path confinement, entry type, and unsafe modes
after digest verification and before extraction. Rejections expose only stable
error classes and never include archive-controlled entry names.

Evidence `Parse` read, decode and trailing-data failures expose only static
categories, never reader causes, field names or parser-controlled value text.
`ErrInvalid`, strict unknown-field/trailing validation and zero failure records
are retained. `Load` and `evidence inspect` propagate these categorical parse
errors; unknown-module failures omit the rejected record's module value.
Successful explicit inventories still contain record fields and must be handled
according to their data sensitivity. This control does not
claim all filesystem path diagnostics or explicitly inspected records are
automatically redacted.

The mutation bootstrap/report strict parser and archive-admission owners also
return static rejection categories without reader/parser causes, JSON keys,
archive entry names, rejected report filenames or semantic identities. This
includes strict JSON consumers and reader-error categories for zero/equivalent
inventories. These changes
retain rejection, sentinel classification and accepted complete accounting;
they do not mask the separate admitted mutation-coordinate diagnostics or
successful checkpoint/report fields. Caller filesystem paths and other parser
owners outside this scope are not covered by this default-text guarantee.

Mutation source digests and historical package-path proofs enumerate directory
entries in fixed batches, capped at 100,000 entries before retaining excess
metadata. They admit regular source files against the existing 16 MiB per-file
and 256 MiB aggregate bounds before bounded reads; per-file admission precedes
aggregate admission. Admitted entries are sorted and digest bytes are unchanged.
Regularity, confinement and opened-file identity checks remain fail closed.
`SourceDigest` validates every module and package directory component below the
trusted caller-selected root before enumeration, rejecting symlink and
non-directory ancestors with no digest. Metadata failures retain their causes.
These operations assume a trusted, stable caller filesystem, not an atomic or
race-resistant snapshot. `SourceDigest` remains non-context-aware; this resource
control does not add cancellation or arbitrary filesystem-operation deadlines.

Public evidence inspection validates every existing component below the caller's
repository root before walking or returning an empty missing-root result.
Symlink and non-directory components are rejected with a categorical
`ErrInvalid`; a genuinely missing directory still produces an empty inventory.
This assumes a trusted, stable repository root and filesystem: component
validation and subsequent walking are not atomic or race-resistant traversal.

The shared OpenSearch readiness and RabbitMQ fixture-control HTTP client imposes
a five-second request deadline, preserving earlier caller deadlines and caller
cancellation. Its isolated transport disables keep-alive reuse and rejects
redirects. This bounds cooperative HTTP operations, not arbitrary injected
transports or process/container lifecycle work.
