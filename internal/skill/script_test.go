package skill_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/skill"
)

// fakeGo answers the two go commands the script runs from a fixed module
// graph, so the script is tested without a network or module cache.
const fakeGo = `#!/bin/sh
# Like a vendored application, refuse module-graph queries without -mod=readonly.
if [ "$1" = list ]; then
	[ "$2" = -mod=readonly ] || { echo "go: inconsistent vendoring" >&2; exit 1; }
	shift 2
	if [ "$4" = all ]; then
		[ -f go.mod ] || { echo "go: no go.mod" >&2; exit 1; }
		printf '%s\n' "github.com/faustbrian/go-postgres/v3 v3.2.1" "github.com/faustbrian/go-queue/v2 v2.1.0" "github.com/faustbrian/go-cold v1.0.0" "golang.org/x/sync v0.1.0"
		exit 0
	fi
	case "$4" in
	github.com/faustbrian/go-cold) echo ""; exit 0 ;;
	*) echo "$CACHE/$4"; exit 0 ;;
	esac
fi
if [ "$1 $2" = "mod download" ]; then
	# Record where the download ran and with which GOWORK and GOFLAGS.
	echo "$(pwd -P) GOWORK=$GOWORK GOFLAGS=$GOFLAGS" >>"$CACHE/downloads.log"
	[ -f go.mod ] && { echo "go: download inside a module rewrites go.sum" >&2; exit 4; }
	printf '{\n\t"Path": "x",\n\t"Dir": "%s",\n\t"Sum": "h1:x"\n}\n' "$CACHE/downloaded/${4%@*}"
	exit 0
fi
echo "unexpected go $*" >&2
exit 3
`

func runScript(t *testing.T, workdir string, args ...string) (string, string, int) {
	t.Helper()
	files, err := skill.Render(validCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := skill.Write(filepath.Join(root, "skill"), files); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), filepath.Join(root, "skill", "scripts", "golib-docs"), args...)
	command.Dir = workdir
	command.Env = []string{
		"PATH=" + bin + ":/usr/bin:/bin", "CACHE=" + workdir + "/cache",
		"TMPDIR=" + t.TempDir(), "GOFLAGS=-mod=vendor", "GOWORK=" + workdir + "/go.work",
	}
	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr
	err = command.Run()
	code := 0
	if exitError, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exitError.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return stdout.String(), stderr.String(), code
}

func consumerModule(t *testing.T) string {
	t.Helper()
	workdir := t.TempDir()
	for _, directory := range []string{
		"cache/github.com/faustbrian/go-postgres/v3/docs",
		"cache/github.com/faustbrian/go-queue/v2",
		"cache/downloaded/github.com/faustbrian/go-cold/docs",
	} {
		if err := os.MkdirAll(filepath.Join(workdir, directory), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"go.mod", "cache/github.com/faustbrian/go-postgres/v3/README.md"} {
		if err := os.WriteFile(filepath.Join(workdir, file), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return workdir
}

func TestDocsScriptResolvesAnyMajor(t *testing.T) {
	t.Parallel()

	workdir := consumerModule(t)
	stdout, stderr, code := runScript(t, workdir, "github.com/faustbrian/go-postgres", "github.com/faustbrian/go-queue/v2")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	cache := workdir + "/cache/github.com/faustbrian"
	for _, want := range []string{
		"module  github.com/faustbrian/go-postgres/v3\nversion v3.2.1\ndir     " + cache + "/go-postgres/v3\nreadme  " + cache + "/go-postgres/v3/README.md\ndocs    " + cache + "/go-postgres/v3/docs\n",
		"module  github.com/faustbrian/go-queue/v2\nversion v2.1.0\ndir     " + cache + "/go-queue/v2\n\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

func TestDocsScriptAllDownloadsMissingModules(t *testing.T) {
	t.Parallel()

	workdir := consumerModule(t)
	stdout, stderr, code := runScript(t, workdir, "--all")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if strings.Count(stdout, "module  ") != 3 || strings.Contains(stdout, "golang.org") {
		t.Fatalf("--all listed the wrong modules:\n%s", stdout)
	}
	if !strings.Contains(stdout, "dir     "+workdir+"/cache/downloaded/github.com/faustbrian/go-cold\n") {
		t.Fatalf("--all did not download the missing module:\n%s", stdout)
	}
	log, err := os.ReadFile(filepath.Join(workdir, "cache", "downloads.log"))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(workdir)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(log)), "\n"); len(lines) != 1 ||
		strings.HasPrefix(lines[0], resolved+" ") || !strings.HasSuffix(lines[0], " GOWORK=off GOFLAGS=") {
		t.Fatalf("download ran as %q, want outside %s with GOWORK=off and no GOFLAGS", log, resolved)
	}
}

func TestDocsScriptFailures(t *testing.T) {
	t.Parallel()

	workdir := consumerModule(t)
	tests := map[string]struct {
		dir  string
		args []string
		code int
		want string
	}{
		"no arguments":        {dir: workdir, code: 2, want: "usage: golib-docs"},
		"unknown flag":        {dir: workdir, args: []string{"--json"}, code: 2, want: "usage: golib-docs"},
		"all with extra":      {dir: workdir, args: []string{"--all", "x"}, code: 2, want: "usage: golib-docs"},
		"module not required": {dir: workdir, args: []string{"github.com/faustbrian/go-clock"}, code: 1, want: "go-clock is not required by go.mod"},
		"outside a module":    {dir: t.TempDir(), args: []string{"--all"}, code: 1, want: "run this from a Go module"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, stderr, code := runScript(t, test.dir, test.args...)
			if code != test.code || !strings.Contains(stderr, test.want) {
				t.Fatalf("exit %d, stderr %q, want %d containing %q", code, stderr, test.code, test.want)
			}
		})
	}
}
