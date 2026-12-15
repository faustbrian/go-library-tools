package skill_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/faustbrian/go-library-tools/v2/internal/skill"
)

type testModule struct {
	ModulePath string `json:"module_path"`
	Directory  string `json:"directory"`
	Cohesion   struct {
		Family          string            `json:"family"`
		Responsibility  string            `json:"responsibility"`
		LifecycleStatus string            `json:"lifecycle_status"`
		Documentation   map[string]string `json:"documentation"`
	} `json:"cohesion"`
}

func module(path, directory, family, responsibility, status string, documentation map[string]string) testModule {
	var value testModule
	value.ModulePath, value.Directory = path, directory
	value.Cohesion.Family, value.Cohesion.Responsibility, value.Cohesion.LifecycleStatus = family, responsibility, status
	value.Cohesion.Documentation = documentation
	return value
}

func catalogJSON(t *testing.T, view string, modules ...testModule) []byte {
	t.Helper()
	content, err := json.Marshal(map[string]any{"view": view, "modules": modules})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func validCatalog(t *testing.T) []byte {
	t.Helper()
	return catalogJSON(t, "consumer",
		module("github.com/faustbrian/go-queue/v2", ".", "persistence-and-durability", "Coordinate bounded workers.", "active",
			map[string]string{"readme": "README.md", "adoption": "docs/adoption.md"}),
		module("github.com/faustbrian/go-postgres/v3", ".", "persistence-and-durability", "Configure pgx pools.", "active",
			map[string]string{"readme": "README.md", "adoption": "README.md"}),
		module("github.com/faustbrian/go-postgres", ".", "persistence-and-durability", "Older major.", "active",
			map[string]string{"readme": "README.md"}),
		module("github.com/faustbrian/go-queue/adapters/rabbitmq", "adapters/rabbitmq", "persistence-and-durability", "Adapt RabbitMQ.", "deprecated",
			map[string]string{"readme": "adapters/rabbitmq/README.md", "adoption": "https://github.com/faustbrian/go-queue/blob/abc/docs/migration.md"}),
		module("github.com/faustbrian/go-clock", ".", "foundations", "Provide clocks.", "active", nil),
	)
}

func TestRenderProducesSkillFiles(t *testing.T) {
	t.Parallel()

	files, err := skill.Render(validCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 || files[0].Path != "SKILL.md" || files[1].Path != "references/packages.md" || files[2].Path != "scripts/golib-docs" {
		t.Fatalf("Render() paths = %+v", files)
	}
	if !strings.HasPrefix(string(files[0].Content), "---\nname: using-golib\ndescription: ") || files[0].Mode != 0o644 {
		t.Fatalf("SKILL.md frontmatter = %q, mode %v", string(files[0].Content)[:60], files[0].Mode)
	}
	if files[2].Mode != 0o755 || !strings.HasPrefix(string(files[2].Content), "#!/bin/sh\n") {
		t.Fatalf("script mode %v, start %q", files[2].Mode, string(files[2].Content)[:10])
	}
	table := string(files[1].Content)
	for _, want := range []string{
		"## foundations\n\n| Task | Module | Start with |\n| --- | --- | --- |\n| Provide clocks. | `github.com/faustbrian/go-clock` | `README.md` |\n",
		"| Configure pgx pools. | `github.com/faustbrian/go-postgres` | `README.md` |\n",
		"| Coordinate bounded workers. | `github.com/faustbrian/go-queue` | `README.md`, `docs/adoption.md` |\n",
		"| Deprecated: Adapt RabbitMQ. | `github.com/faustbrian/go-queue/adapters/rabbitmq` | `README.md`, [migration.md](https://github.com/faustbrian/go-queue/blob/abc/docs/migration.md) |\n",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("packages.md lacks %q:\n%s", want, table)
		}
	}
	if strings.Contains(table, "Older major.") || strings.Index(table, "## foundations") > strings.Index(table, "## persistence") {
		t.Fatalf("packages.md kept a duplicate major or misordered families:\n%s", table)
	}

	again, err := skill.Render(validCatalog(t))
	if err != nil || string(again[1].Content) != table {
		t.Fatal("Render() is not deterministic")
	}
}

func TestRenderRejectsInvalidCatalogs(t *testing.T) {
	t.Parallel()

	good := map[string]string{"readme": "README.md"}
	tests := map[string][]byte{
		"not json":         []byte("{"),
		"engineering view": catalogJSON(t, "engineering", module("github.com/faustbrian/go-clock", ".", "f", "r", "active", good)),
		"no modules":       catalogJSON(t, "consumer"),
		"foreign module":   catalogJSON(t, "consumer", module("github.com/other/go-clock", ".", "f", "r", "active", good)),
		"missing family":   catalogJSON(t, "consumer", module("github.com/faustbrian/go-clock", ".", "", "r", "active", good)),
		"table breaking":   catalogJSON(t, "consumer", module("github.com/faustbrian/go-clock", ".", "f", "a | b", "active", good)),
		"escaping guide":   catalogJSON(t, "consumer", module("github.com/faustbrian/go-clock", ".", "f", "r", "active", map[string]string{"readme": "../x.md"})),
		"non-markdown":     catalogJSON(t, "consumer", module("github.com/faustbrian/go-clock", ".", "f", "r", "active", map[string]string{"readme": "README.txt"})),
		"unsafe url":       catalogJSON(t, "consumer", module("github.com/faustbrian/go-clock", ".", "f", "r", "active", map[string]string{"readme": "https://x.example/a b.md"})),
		"oversized":        make([]byte, skill.MaxCatalogBytes+1),
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := skill.Render(content); !errors.Is(err, skill.ErrInvalidCatalog) {
				t.Fatalf("Render() error = %v, want ErrInvalidCatalog", err)
			}
		})
	}
}

func TestRenderKeepsTheHighestMajorWhicheverComesFirst(t *testing.T) {
	t.Parallel()

	readme := map[string]string{"readme": "README.md"}
	files, err := skill.Render(catalogJSON(t, "consumer",
		module("github.com/faustbrian/go-postgres", ".", "persistence", "Version one.", "active", readme),
		module("github.com/faustbrian/go-postgres/v3", ".", "persistence", "Version three.", "active", readme),
		module("github.com/faustbrian/go-postgres/v2", ".", "persistence", "Version two.", "active", readme),
	))
	if err != nil {
		t.Fatal(err)
	}
	table := string(files[1].Content)
	if !strings.Contains(table, "Version three.") || strings.Contains(table, "Version one.") || strings.Contains(table, "Version two.") {
		t.Fatalf("packages.md did not keep the highest major:\n%s", table)
	}
}

func TestBasePath(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"github.com/faustbrian/go-postgres/v3":                 "github.com/faustbrian/go-postgres",
		"github.com/faustbrian/go-postgres":                    "github.com/faustbrian/go-postgres",
		"github.com/faustbrian/go-queue/v2/adapters/rabbitmq":  "github.com/faustbrian/go-queue/adapters/rabbitmq",
		"github.com/faustbrian/go-queue/adapters/rabbitmq/v3":  "github.com/faustbrian/go-queue/adapters/rabbitmq",
		"github.com/faustbrian/go-v2":                          "github.com/faustbrian/go-v2",
		"github.com/faustbrian/go-config/adapters/v2internals": "github.com/faustbrian/go-config/adapters/v2internals",
	} {
		if got := skill.BasePath(input); got != want {
			t.Errorf("BasePath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestWriteAndCheck(t *testing.T) {
	t.Parallel()

	files, err := skill.Render(validCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(t.TempDir(), "using-golib")
	if err := skill.Check(directory, files); !errors.Is(err, skill.ErrStale) {
		t.Fatalf("Check(missing) error = %v, want ErrStale", err)
	}
	if err := skill.Write(directory, files); err != nil {
		t.Fatal(err)
	}
	if err := skill.Check(directory, files); err != nil {
		t.Fatalf("Check(fresh) error = %v", err)
	}
	info, err := os.Stat(filepath.Join(directory, "scripts", "golib-docs"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("script mode = %v, %v", info.Mode(), err)
	}

	if err := os.WriteFile(filepath.Join(directory, "references", "packages.md"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(directory, "scripts", "golib-docs"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = skill.Check(directory, files)
	if err == nil || !errors.Is(err, skill.ErrStale) || !strings.Contains(err.Error(), "references/packages.md, scripts/golib-docs") {
		t.Fatalf("Check(edited) error = %v", err)
	}

	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := skill.Write(filepath.Join(blocked, "skill"), files); err == nil {
		t.Fatal("Write() under a file succeeded")
	}
	occupied := t.TempDir()
	if err := os.MkdirAll(filepath.Join(occupied, "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := skill.Write(occupied, files); err == nil || !strings.Contains(err.Error(), "skill: write") {
		t.Fatalf("Write() over a directory error = %v", err)
	}
}
