---
name: using-golib
description: Use when writing, changing or reviewing Go code that imports github.com/faustbrian/go-* (golib) modules. Finds the README and docs shipped with the exact module versions in this application's go.mod, so APIs come from the installed version instead of memory.
---

# Using golib modules

Golib modules are independently versioned Go libraries. Their APIs change
between majors, so never write golib code from memory. Read the documentation
that ships inside the version this application's `go.mod` selects.

## Find the installed documentation

Run the bundled script from the application module, where `go.mod` lives.
`<skill>` is this skill's own directory, such as `.agents/skills/using-golib`:

```sh
<skill>/scripts/golib-docs github.com/faustbrian/go-postgres   # one module, any major
<skill>/scripts/golib-docs --all                               # every golib module in go.mod
```

It prints the selected module path and version, its directory in the Go
module cache, and its `README.md` and `docs/` paths. The script runs
`go list -mod=readonly -m`, which also works in vendored applications, and
downloads a module missing from the cache with `go mod download` outside the
application, so `go.mod`, `go.sum` and `vendor/` never change. It
accepts a module path with or without its `/vN` major suffix. A module that
is not in `go.mod` is an error: add it with `go get` before using it.

Then read, in order:

1. `README.md`: purpose, installation and a quick start.
2. `docs/index.md` or `docs/README.md`: the documentation map.
3. The guide for the task, such as the adoption or integration guide named in
   [references/packages.md](references/packages.md).
4. The package's Go doc comments and `example_test.go` for exact signatures.

## Choose a module

[references/packages.md](references/packages.md) maps tasks to modules and
their starting guides, grouped by family. Prefer the smallest module that
owns the task. A deprecated module names its replacement in its guide.

## Conventions every golib module follows

- Construction is explicit: build values with their constructors or loaders
  and pass dependencies in. There is no global registry, service container or
  hidden initialization.
- The caller owns configuration, resource lifetime and shutdown order. Close
  what you open, in reverse order.
- Every external operation takes a `context.Context`; pass the request or
  worker context through.
- Errors are classified with exported sentinels; use `errors.Is` and
  `errors.As`, never string matching.

A golib module's `AGENTS.md` and `CONTRIBUTING.md` describe how its
maintainers work. They are not usage guidance for application code.
