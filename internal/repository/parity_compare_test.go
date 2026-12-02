package repository_test

import (
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParityComparisonAcceptsStrongerMutationInventory(t *testing.T) {
	root := t.TempDir()
	writeParityFixture(t, root, "legacy", []string{".\t./convert\t963"})
	writeParityFixture(t, root, "shared", []string{".\t./convert\t977"})

	command := exec.CommandContext(t.Context(), "bash", filepath.Join(projectRoot(t), "rehearsals", "compare.sh"), filepath.Join(root, "artifacts"), filepath.Join(root, "repositories.json"))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("compare stronger mutation inventory: %v: %s", err, output)
	}
}

func TestParityComparisonRejectsWeakerMutationInventory(t *testing.T) {
	root := t.TempDir()
	writeParityFixture(t, root, "legacy", []string{".\t./convert\t977"})
	writeParityFixture(t, root, "shared", []string{".\t./convert\t963"})

	command := exec.CommandContext(t.Context(), "bash", filepath.Join(projectRoot(t), "rehearsals", "compare.sh"), filepath.Join(root, "artifacts"), filepath.Join(root, "repositories.json"))
	if err := command.Run(); err == nil {
		t.Fatal("compare weaker mutation inventory error = nil")
	}
}

func TestParityComparisonRejectsDuplicateMutationRecords(t *testing.T) {
	root := t.TempDir()
	writeParityFixture(t, root, "legacy", []string{".\t./convert\t963"})
	writeParityFixture(t, root, "shared", []string{
		".\t./convert\t977",
		".\t./convert\t978",
	})

	command := exec.CommandContext(t.Context(), "bash", filepath.Join(projectRoot(t), "rehearsals", "compare.sh"), filepath.Join(root, "artifacts"), filepath.Join(root, "repositories.json"))
	if err := command.Run(); err == nil {
		t.Fatal("compare duplicate mutation records error = nil")
	}
}

func TestParityComparisonRecordsSharedLintFloorWithoutComparingIt(t *testing.T) {
	for name, test := range map[string]struct {
		floor            []string
		gatesStatus      int
		repositoryStatus int
		legacyFloor      []string
		wantAccepted     bool
	}{
		"floor passed":                   {floor: []string{".\tpassed"}, wantAccepted: true},
		"findings on pre-floor revision": {floor: []string{".\tfindings"}, wantAccepted: true},
		"floor did not run":              {floor: []string{".\tnot-run"}},
		"floor result missing":           {floor: []string{}},
		"other gate failed":              {floor: []string{".\tpassed"}, gatesStatus: 1},
		"floor tool failed":              {floor: []string{".\tfailed"}},
		"repository check failed":        {floor: []string{".\tfindings"}, repositoryStatus: 1},
		"legacy claims a floor":          {floor: []string{".\tpassed"}, legacyFloor: []string{".\tpassed"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeParityFixtureWith(t, root, "legacy", []string{".\t./convert\t963"}, func(summary map[string]any) {
				if test.legacyFloor != nil {
					summary["lint_floor"] = test.legacyFloor
				}
			})
			writeParityFixtureWith(t, root, "shared", []string{".\t./convert\t963"}, func(summary map[string]any) {
				summary["lint_floor"] = test.floor
				summary["gates_status"] = test.gatesStatus
				summary["repository_check_status"] = test.repositoryStatus
				if test.gatesStatus == 0 && len(test.floor) == 1 && strings.HasSuffix(test.floor[0], "findings") {
					summary["check_status"] = 1
				}
			})
			command := exec.CommandContext(t.Context(), "bash", filepath.Join(projectRoot(t), "rehearsals", "compare.sh"), filepath.Join(root, "artifacts"), filepath.Join(root, "repositories.json"))
			output, err := command.CombinedOutput()
			if (err == nil) != test.wantAccepted {
				t.Fatalf("compare accepted = %t, want %t: %v: %s", err == nil, test.wantAccepted, err, output)
			}
		})
	}
}

func TestParitySummaryAttributesFailureToLintFloorOnlyWhenItRanEverywhere(t *testing.T) {
	for name, test := range map[string]struct {
		log              string
		status           string
		repositoryStatus string
		wantGates        int
		wantFloor        []string
		wantSuccess      bool
	}{
		"floor findings after all gates": {
			log: "[.] lint-floor\n[.] lint-floor findings\n[nested] lint-floor\n[nested] lint-floor passed\n", status: "1",
			wantGates: 0, wantFloor: []string{".\tfindings", "nested\tpassed"}, wantSuccess: true,
		},
		"clean floor": {
			log: "[.] lint-floor\n[.] lint-floor passed\n[nested] lint-floor\n[nested] lint-floor passed\n", status: "0",
			wantGates: 0, wantFloor: []string{".\tpassed", "nested\tpassed"}, wantSuccess: true,
		},
		"gate failed before floor": {
			log: "[.] test\n", status: "1",
			wantGates: 1, wantFloor: []string{".\tnot-run", "nested\tnot-run"},
		},
		"failure without floor findings": {
			log: "[.] lint-floor\n[.] lint-floor passed\n[nested] lint-floor\n[nested] lint-floor passed\n", status: "1",
			wantGates: 1, wantFloor: []string{".\tpassed", "nested\tpassed"},
		},
		"tool failure after findings": {
			log: "[.] lint-floor\n[.] lint-floor findings\n[nested] lint-floor\n[nested] lint-floor failed\n", status: "1",
			wantGates: 1, wantFloor: []string{".\tfindings", "nested\tfailed"},
		},
		"floor started without a result": {
			log: "[.] lint-floor\n[.] lint-floor findings\n[nested] lint-floor\n", status: "1",
			wantGates: 1, wantFloor: []string{".\tfindings", "nested\tfailed"},
		},
		"repository check failed": {
			log: "[.] lint-floor\n[.] lint-floor findings\n[nested] lint-floor\n[nested] lint-floor passed\n", status: "1", repositoryStatus: "1",
			wantGates: 0, wantFloor: []string{".\tfindings", "nested\tpassed"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			manifest := `{"modules":[` +
				`{"directory":".","module_path":"example","gates":{"lint":true,"mutation":true},"required_services":[],"releasable":true,"tag_prefix":"v"},` +
				`{"directory":"nested","module_path":"example/nested","gates":{"lint":true},"required_services":[],"releasable":false,"tag_prefix":"nested/v"}]}`
			files := map[string]string{
				"modules.json":      manifest,
				"check.log":         "example 1/1 statements\n[.] ./convert killed 3/3 viable mutants\n" + test.log,
				"content":           "digest\n",
				"check.status":      test.status + "\n",
				"release.log":       "release\n",
				"release.status":    "0\n",
				"cleanup.status":    "0\n",
				"repository.status": cmp.Or(test.repositoryStatus, "0") + "\n",
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			output := filepath.Join(root, "out", "shared-summary")
			command := exec.CommandContext(t.Context(), "bash", filepath.Join(projectRoot(t), "rehearsals", "summarize.sh"), "shared",
				"check.log", "content", "check.status", "release.log", "release.status", "cleanup.status", output, "repository.status")
			command.Dir = root
			combined, err := command.CombinedOutput()
			if (err == nil) != test.wantSuccess {
				t.Fatalf("summarize succeeded = %t, want %t: %v: %s", err == nil, test.wantSuccess, err, combined)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatalf("summary was not written: %v: %s", err, combined)
			}
			var summary struct {
				RepositoryStatus int      `json:"repository_check_status"`
				SchemaVersion    int      `json:"schema_version"`
				GatesStatus      int      `json:"gates_status"`
				LintFloor        []string `json:"lint_floor"`
			}
			if err := json.Unmarshal(data, &summary); err != nil {
				t.Fatal(err)
			}
			if summary.RepositoryStatus != len(test.repositoryStatus) || summary.SchemaVersion != 2 || summary.GatesStatus != test.wantGates || strings.Join(summary.LintFloor, "|") != strings.Join(test.wantFloor, "|") {
				t.Fatalf("summary = %+v, want gates %d and floor %q", summary, test.wantGates, test.wantFloor)
			}
		})
	}
}

func writeParityFixture(t *testing.T, root, mode string, mutations []string) {
	t.Helper()
	writeParityFixtureWith(t, root, mode, mutations, func(map[string]any) {})
}

func writeParityFixtureWith(t *testing.T, root, mode string, mutations []string, change func(map[string]any)) {
	t.Helper()
	manifest := []byte(`{"repositories":[{"name":"go-example"}]}`)
	if err := os.WriteFile(filepath.Join(root, "repositories.json"), manifest, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	directory := filepath.Join(root, "artifacts", "parity-"+mode+"-go-example")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatalf("create artifact directory: %v", err)
	}
	summary := map[string]any{
		"schema_version":          2,
		"mode":                    mode,
		"content_digest":          "content",
		"check_status":            0,
		"gates_status":            0,
		"repository_check_status": nil,
		"service_cleanup_status":  0,
		"selected_modules":        []string{".\texample"},
		"effective_gates":         []string{".\tlint", ".\tmutation"},
		"required_services":       []string{},
		"release_units":           []string{".\tv"},
		"coverage":                []string{"example\t1\t1"},
		"mutation":                mutations,
		"lint_floor":              []string{},
		"release_decision":        "tag-collision",
	}
	if mode == "shared" {
		summary["lint_floor"] = []string{".\tpassed"}
		summary["repository_check_status"] = 0
	}
	change(summary)
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, mode+"-summary"), data, 0o600); err != nil {
		t.Fatalf("write summary: %v", err)
	}
}

func TestSharedParityKeepsRepositoryCheckStatusSeparateFromGates(t *testing.T) {
	workflow := readProjectFile(t, ".github/workflows/parity-rehearsal.yml")
	for _, required := range []string{
		`"${RUNNER_TEMP}/golib" repository check || repository_status=$?`,
		`printf '%s\n' "${repository_status}" >"${RUNNER_TEMP}/shared-repository.status"`,
		`"${RUNNER_TEMP}/golib" check --all || status=$?`,
		`"${RUNNER_TEMP}/shared-summary" \` + "\n" + `            "${RUNNER_TEMP}/shared-repository.status"`,
	} {
		if !strings.Contains(workflow, required) {
			t.Errorf("shared parity workflow lacks %q", required)
		}
	}
	if strings.Contains(workflow, `repository check || status=$?`) {
		t.Error("repository check status is still merged into the gate status")
	}
}
