# Go Library Tools

> [!IMPORTANT]
> This repository is retired and archived. Every go-* library now runs its own
> CI with standard tools pinned in its own `tools/go.mod` (`scripts/check.sh`,
> glippy, govulncheck, gosec, gitleaks and apidiff), so no library depends on
> `golib`, its manifests or its shared workflows any more. Releases and
> workflow references published here stay available for history only.

`golib` provides a versioned repository contract for independently released Go
libraries. It validates canonical manifests, runs proportional quality gates
in task-owned environments, and owns generic service fixtures without copying
automation into every repository.

The qualified published release is
[`v2.2.0`](https://github.com/faustbrian/go-library-tools/releases/tag/v2.2.0).
Consumer repositories must use checksum-verified release binaries and immutable
workflow references; compatible existing pins do not need an immediate update.

The supported v2 release targets are Darwin and Linux on amd64 and arm64.
Its bounded security scanners terminate their original process group; on
operating systems other than Darwin and Linux, they fail before process
start. This is not a hostile executable sandbox.

Manifest admission allows at most 64 modules. Both declared module paths
and relative module directories accept only lowercase ASCII letters, digits,
hyphens, periods and slashes; uppercase names and underscores are not
accepted in either field. Repositories outside these bounds cannot adopt v2
unchanged.

The v2 Go module and command path is
`github.com/faustbrian/go-library-tools/v2`. For a source installation of the
published command:

```bash
go install github.com/faustbrian/go-library-tools/v2/cmd/golib@v2.2.0
```

## Quick Start

```bash
go build -o ./bin/golib ./cmd/golib
./bin/golib config validate
./bin/golib repository check
make local-ci
```

A consumer keeps policy in `.golib.yaml`, module facts in `modules.json`,
package facts in `packages.json`, and source-specific evidence under
`.verification/`. Shared scripts and tool versions remain here.

## Guarantees

- fast repository-local feedback with expensive checks selected by material
  risk;
- task-owned Go caches, temporary files, credentials, and service resources;
- no shell evaluation of repository configuration;
- strict schemas, deterministic ordering, bounded input, and fail-closed gates;
- central consumer catalogs and known-good compatibility selections without a
  fleet-wide dependency bundle; and
- immutable release and GitHub Actions consumption.

Start with the [documentation index](docs/README.md). See
[CONTRIBUTING.md](CONTRIBUTING.md) for development, [SECURITY.md](SECURITY.md)
for private reports, and [SUPPORT.md](SUPPORT.md) for support channels.

Consumers composing independently released Golib modules should start at the
[Golib ecosystem index](docs/ecosystem/README.md).

## Compatibility

Tooling builds and CI use Go 1.27.2, recorded in [`.go-version`](.go-version),
while the module language minimum remains Go 1.27.0. Rebuild existing binaries
with the patched toolchain to receive its standard-library security fixes.
Released minor versions preserve documented CLI, configuration, workflow, and
evidence contracts according to [DEPRECATION.md](DEPRECATION.md).

## License

Go Library Tools is available under the [MIT License](LICENSE).
