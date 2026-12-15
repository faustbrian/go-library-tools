package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/cli"
)

const skillCatalog = `{"view":"consumer","modules":[{"module_path":"github.com/faustbrian/go-clock","directory":".",` +
	`"cohesion":{"family":"foundations","responsibility":"Provide clocks.","lifecycle_status":"active","documentation":{"readme":"README.md"}}}]}`

func TestSkillGenerateAndCheck(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "catalog.json"), []byte(skillCatalog), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := cli.Execute(args, root, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	if code, _, stderr := run("skill", "check", "--catalog", "catalog.json", "--output", "out"); code != 1 || !strings.Contains(stderr, "run golib skill generate") {
		t.Fatalf("check(missing) = %d, %q", code, stderr)
	}
	if code, stdout, stderr := run("skill", "generate", "--catalog", "catalog.json", "--output", "out"); code != 0 || stdout != "using-golib skill written to out\n" {
		t.Fatalf("generate = %d, %q, %q", code, stdout, stderr)
	}
	if code, stdout, _ := run("skill", "check", "--catalog", filepath.Join(root, "catalog.json"), "--output", filepath.Join(root, "out")); code != 0 || stdout != "using-golib skill matches the catalog\n" {
		t.Fatalf("check(fresh) = %d, %q", code, stdout)
	}
	if _, err := os.Stat(filepath.Join(root, "out", "scripts", "golib-docs")); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"skill"},
		{"skill", "render", "--catalog", "c", "--output", "o"},
		{"skill", "generate", "--catalog", "", "--output", "o"},
		{"skill", "generate", "--output", "o", "--catalog", "c"},
	} {
		if code, _, stderr := run(args...); code != 2 || !strings.Contains(stderr, "usage: golib skill") {
			t.Errorf("%v = %d, %q, want usage", args, code, stderr)
		}
	}
	if code, _, stderr := run("skill", "generate", "--catalog", "missing.json", "--output", "o"); code != 1 || !strings.Contains(stderr, "open catalog") {
		t.Fatalf("generate(missing catalog) = %d, %q", code, stderr)
	}
	if err := os.Mkdir(filepath.Join(root, "directory.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run("skill", "generate", "--catalog", "directory.json", "--output", "o"); code != 1 || !strings.Contains(stderr, "read catalog") {
		t.Fatalf("generate(directory catalog) = %d, %q", code, stderr)
	}
	if err := os.WriteFile(filepath.Join(root, "bad.json"), []byte(`{"view":"engineering"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run("skill", "generate", "--catalog", "bad.json", "--output", "o"); code != 1 || !strings.Contains(stderr, "invalid consumer catalog") {
		t.Fatalf("generate(bad catalog) = %d, %q", code, stderr)
	}
	if err := os.WriteFile(filepath.Join(root, "big.json"), bytes.Repeat([]byte(" "), 64<<20+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := run("skill", "generate", "--catalog", "big.json", "--output", "o"); code != 1 || !strings.Contains(stderr, "exceeds") {
		t.Fatalf("generate(oversized) = %d, %q", code, stderr)
	}
	if err := os.WriteFile(filepath.Join(root, "blocker"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("skill", "generate", "--catalog", "catalog.json", "--output", "blocker/out"); code != 1 {
		t.Fatalf("generate(unwritable) = %d, want 1", code)
	}
}
