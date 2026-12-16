package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/gates"
)

// glippyRecorder is an inert executor with a task workspace that records the
// floor commands instead of building or running glippy.
type glippyRecorder struct {
	task     string
	baseline [][]string
}

func (recorder *glippyRecorder) TemporaryDirectory() string { return recorder.task }

func (recorder *glippyRecorder) Run(_ context.Context, command gates.Command) error {
	if filepath.Base(command.Name) == "glippy" {
		recorder.baseline = append(recorder.baseline, append([]string{command.Dir}, command.Args[2:]...))
	}
	return nil
}

func TestLintBaselineWritesAndVerifiesTheSelectedModule(t *testing.T) {
	root := internalFixture(t)
	manifest := `{"schema_version":1,"repository":"example","go_version":"1.27.0","modules":[{"directory":".","module_path":"example","go_version":"1.27.0","kind":"public","releasable":true,"gates":{"lint":true},"packages":[]}]}`
	if err := os.WriteFile(filepath.Join(root, "modules.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	recorder := &glippyRecorder{task: t.TempDir()}
	factory := func(string, io.Writer, io.Writer) (gates.Executor, func() error, error) {
		return recorder, func() error { return nil }, nil
	}
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"lint", "baseline", "--module", "."}, root, &stdout, &stderr, factory); code != 0 {
		t.Fatalf("lint baseline = %d, %q, %q", code, stdout.String(), stderr.String())
	}
	want := [][]string{{root, "--generate-baseline=.glippy-baseline.json", "./..."}, {root, "--reporter=text", "--color=never", "./..."}}
	if !slices.EqualFunc(recorder.baseline, want, slices.Equal) {
		t.Fatalf("baseline commands = %q", recorder.baseline)
	}
	stderr.Reset()
	if code := execute([]string{"lint", "refresh"}, root, &stdout, &stderr, factory); code != 2 || !strings.Contains(stderr.String(), "usage: golib lint baseline") {
		t.Fatalf("lint refresh = %d, %q", code, stderr.String())
	}
}
