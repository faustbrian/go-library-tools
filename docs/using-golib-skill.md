# The using-golib skill for consuming applications

[Documentation](README.md) · [CLI reference](cli.md)

Applications that import golib modules can give their coding tools the
`using-golib` skill. It points the tools at the README and `docs/` shipped
inside the exact module versions the application's `go.mod` selects, so they
read the installed API instead of guessing it from memory or from a different
major version.

The generated skill lives in [`skills/using-golib`](../skills/using-golib):

- `SKILL.md`: when to use the skill, how to find the installed documentation,
  and the conventions every golib module follows.
- `references/packages.md`: a task to module to starting-guide table, grouped
  by family. Module paths omit the major suffix and guide paths are relative
  to the installed module directory, so the table stays valid across majors.
- `scripts/golib-docs`: a POSIX shell script that runs `go list -m` in the
  application module and prints each selected golib module's path, version,
  module-cache directory, `README.md` and `docs/`. It accepts a module path
  with or without its `/vN` suffix, takes `--all` for every golib module in the
  module graph, and downloads a module that the graph selects but the cache
  lacks.

## Install it in an application

Copy the directory from the go-library-tools release you trust into the skill
directory your coding tool reads, for example:

```sh
git clone --depth 1 --branch v2.9.0 https://github.com/faustbrian/go-library-tools /tmp/golib-tools
mkdir -p .agents/skills
cp -R /tmp/golib-tools/skills/using-golib .agents/skills/
.agents/skills/using-golib/scripts/golib-docs github.com/faustbrian/go-postgres
```

The script needs only a Go toolchain and the application's `go.mod`. It reads
the module graph with `-mod=readonly`, so it also works in vendored
applications, and it downloads a module missing from the cache outside the
application with `GOWORK=off`, so it never changes `go.mod`, `go.sum` or
`vendor/`. Re-copy the skill after a go-library-tools release to
pick up new modules in the task table. Version matching does not depend on
re-copying, because the script always resolves the versions in `go.mod`.

## Regenerate it

`golib skill generate --catalog docs/ecosystem/current/catalog-consumer.json --output skills/using-golib`
renders the skill from the [current consumer catalog](ecosystem/current/catalog-consumer.md),
which lists every module at its latest published major. Regenerate it after
`tools/catalog/current.py generate` refreshes that catalog. `golib skill check` with the same
arguments fails when the checked-in files differ, and runs in the metadata
contract with the other repository checks.

## Where consumer guidance lives

Each golib module keeps consumer guidance in its `README.md` and `docs/`
directory, which ship inside the module and therefore match its version.
`AGENTS.md` and `CONTRIBUTING.md` stay maintainer-only. The skill reads the
README and `docs/` directly, so modules need no separate agent-facing usage
file, and adopting the skill requires no module release.
