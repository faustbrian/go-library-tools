package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/buildinfo"
	"github.com/faustbrian/go-library-tools/v2/internal/gates"
)

func TestUpgradeApplyEnablesLintAndWritesEveryBaseline(t *testing.T) {
	root := t.TempDir()
	oldSHA, newSHA, digest := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("a", 64)
	for name, content := range map[string]string{
		".golib.yaml":              "schema_version: 1\ntool_version: v1.0.0\n",
		".go-version":              "1.27.0\n",
		".github/workflows/ci.yml": "jobs:\n  ci:\n    uses: faustbrian/go-library-tools/.github/workflows/library-ci.yml@" + oldSHA + " # v1.0.0\n    with:\n      tooling_sha: " + oldSHA + "\n",
		"modules.json":             `{"schema_version":1,"repository":"example","go_version":"1.27.0","modules":[{"directory":".","module_path":"example","go_version":"1.27.0","kind":"public","releasable":true,"gates":{"lint":false,"tests":true},"packages":[]}]}`,
		"packages.json":            `{"schema_version":1,"repository":"example","packages":[]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recorder := &glippyRecorder{task: t.TempDir()}
	factory := func(string, io.Writer, io.Writer) (gates.Executor, func() error, error) {
		return recorder, func() error { return nil }, nil
	}
	var stdout, stderr bytes.Buffer
	code := execute([]string{"upgrade", "apply", "--version", "v1.1.0", "--workflow-sha", newSHA, "--checksums-sha256", digest, "--json"}, root, &stdout, &stderr, factory)
	if code != 0 {
		t.Fatalf("upgrade apply = %d, %q, %q", code, stdout.String(), stderr.String())
	}
	if !json.Valid(stdout.Bytes()) || !strings.Contains(stderr.String(), "lint gate enabled: modules.json") || !strings.Contains(stderr.String(), "[.] lint-baseline") {
		t.Fatalf("JSON stdout or stderr progress is wrong: %q, %q", stdout.String(), stderr.String())
	}
	manifest, err := os.ReadFile(filepath.Join(root, "modules.json"))
	if err != nil || !bytes.Contains(manifest, []byte(`"gates":{"lint":true,"tests":true}`)) {
		t.Fatalf("lint gate was not enabled: %s, %v", manifest, err)
	}
	want := [][]string{{root, "--generate-baseline=.glippy-baseline.json", "./..."}, {root, "--reporter=text", "--color=never", "./..."}}
	if !slices.EqualFunc(recorder.baseline, want, slices.Equal) {
		t.Fatalf("baseline commands = %q", recorder.baseline)
	}
}

func TestUpgradeApplyRefusesAReleaseThatIsNotTheTarget(t *testing.T) {
	original := buildinfo.Version
	buildinfo.Version = "v1.0.0"
	t.Cleanup(func() { buildinfo.Version = original })
	root := t.TempDir()
	configuration := "schema_version: 1\ntool_version: v1.0.0\n"
	if err := os.WriteFile(filepath.Join(root, ".golib.yaml"), []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	factory := func(string, io.Writer, io.Writer) (gates.Executor, func() error, error) {
		t.Fatal("refused apply created an executor")
		return nil, nil, nil
	}
	var stdout, stderr bytes.Buffer
	code := execute([]string{"upgrade", "apply", "--version", "v1.1.0", "--workflow-sha", strings.Repeat("2", 40), "--checksums-sha256", strings.Repeat("a", 64)}, root, &stdout, &stderr, factory)
	if code != 1 || !strings.Contains(stderr.String(), "golib binary version v1.0.0 does not match required v1.1.0") {
		t.Fatalf("upgrade apply = %d, %q, %q", code, stdout.String(), stderr.String())
	}
	if got, err := os.ReadFile(filepath.Join(root, ".golib.yaml")); err != nil || string(got) != configuration {
		t.Fatalf("refused apply changed .golib.yaml: %q, %v", got, err)
	}
}
