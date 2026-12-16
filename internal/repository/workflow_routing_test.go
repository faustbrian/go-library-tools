package repository_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestReusableAffectedModulesUseOneBoundedCheckSession(t *testing.T) {
	step := reusableStep(t, "quality", "", "Run repository module contracts")
	for _, scenario := range []struct {
		name, matrix, capable string
		want                  int
		arguments             string
	}{
		{"selected consumers", `[{"directory":"adapter"},{"directory":"consumer"}]`, "true", 0, "check --local --module adapter --module consumer\n"},
		{"empty selection", `[]`, "true", 1, ""},
		{"invalid JSON", `{`, "true", 1, ""},
		{"invalid directory", `[{"directory":"adapter\nother"}]`, "true", 1, ""},
		{"missing capability", `[{"directory":"adapter"}]`, "false", 1, ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			task := t.TempDir()
			log := filepath.Join(task, "commands")
			writeExecutable(t, filepath.Join(task, "golib"), `#!/usr/bin/env bash
set -euo pipefail
if test "$1" = --help; then
  printf '%s\n' 'golib check [--local] [--all|--module <directory>]'
  if test "$CAPABLE" = true; then printf '%s\n' 'golib check --local --module <directory> [--module <directory> ...]'; fi
else
  printf '%s\n' "$*" >>"$CHECK_LOG"
  exit "${CHECK_STATUS:-0}"
fi
`)
			run := func(status string) (int, string) {
				command := exec.CommandContext(t.Context(), "bash", "-c", step.Run)
				command.Env = append(os.Environ(), "PATH="+task+string(os.PathListSeparator)+os.Getenv("PATH"), "CAPABLE="+scenario.capable, "MODULE_MATRIX="+scenario.matrix, "CHECK_LOG="+log, "CHECK_STATUS="+status)
				output, err := command.CombinedOutput()
				if err == nil {
					return 0, string(output)
				}
				var failure *exec.ExitError
				if !errors.As(err, &failure) {
					t.Fatal(err)
				}
				return failure.ExitCode(), string(output)
			}
			if code, output := run("0"); code != scenario.want {
				t.Fatalf("check code = %d, want %d: %s", code, scenario.want, output)
			}
			data, err := os.ReadFile(log)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if string(data) != scenario.arguments {
				t.Fatalf("check invocations = %q, want %q", data, scenario.arguments)
			}
			if scenario.want == 0 {
				if code, _ := run("23"); code != 23 {
					t.Fatalf("lost check failure: %d", code)
				}
			}
		})
	}
}

func TestReusableModuleMatrixUsesAffectedInventoryForRuntimePushes(t *testing.T) {
	step := reusableStep(t, "prepare", "modules", "")
	task := t.TempDir()
	log, output := filepath.Join(task, "commands"), filepath.Join(task, "output")
	writeExecutable(t, filepath.Join(task, "golib"), `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"$MATRIX_LOG"
case "$*" in
  '--help') printf '%s\n' 'golib inventory --json --base-sha <commit>' 'golib release dry-run [--all|--module <directory>]' ;;
  'inventory --json') printf '%s\n' '{"modules":[{"directory":"."},{"directory":"adapter"},{"directory":"other"}]}' ;;
  "inventory --json --base-sha $BASE_SHA") printf '%s\n' '{"modules":[{"directory":"adapter"}]}' ;;
  'config show --json') printf '%s\n' '{"runtimes":{}}' ;;
  *) exit 64 ;;
esac
`)
	for _, event := range []string{"push", "pull_request"} {
		command := exec.CommandContext(t.Context(), "bash", "-c", step.Run)
		command.Env = append(os.Environ(), "PATH="+task+string(os.PathListSeparator)+os.Getenv("PATH"), "MATRIX_LOG="+log, "GITHUB_OUTPUT="+output, "EVENT_NAME="+event, "RUNTIME=true", "RELEASE_DRY_RUN=false", "RELEASE_MODULE=", "BASE_SHA="+strings.Repeat("a", 40))
		if data, err := command.CombinedOutput(); err != nil {
			t.Fatalf("matrix failed: %v, %s", err, data)
		}
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"directory":"other"`) || !strings.Contains(string(data), `"directory":"adapter"`) {
		t.Fatalf("matrix includes unrelated modules: %s", data)
	}
	data, err = os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "inventory --json --base-sha") != 2 {
		t.Fatalf("push/PR inventory not narrowed: %s", data)
	}
}

func TestReusableModuleMatrixShardsQualityIntoBalancedGroups(t *testing.T) {
	step := reusableStep(t, "prepare", "modules", "")
	task := t.TempDir()
	writeExecutable(t, filepath.Join(task, "golib"), `#!/usr/bin/env bash
set -euo pipefail
case "$*" in
  '--help') printf '%s\n' 'golib release dry-run [--all|--module <directory>]' ;;
  'inventory --json') printf '%s\n' "$INVENTORY" ;;
  'config show --json') printf '%s\n' '{"runtimes":{}}' ;;
  *) exit 64 ;;
esac
`)
	type shard struct {
		Index    int    `json:"index"`
		Name     string `json:"name"`
		Evidence string `json:"evidence"`
		Modules  []struct {
			Directory string `json:"directory"`
		} `json:"modules"`
	}
	for _, scenario := range []struct {
		modules int
		sizes   []int
	}{
		{1, []int{1}},
		{8, []int{8}},
		{9, []int{5, 4}},
		{17, []int{6, 6, 5}},
		{60, []int{8, 8, 8, 8, 7, 7, 7, 7}},
	} {
		t.Run(strconv.Itoa(scenario.modules), func(t *testing.T) {
			modules := make([]string, 0, scenario.modules)
			for index := range scenario.modules {
				modules = append(modules, fmt.Sprintf(`{"directory":"m%02d"}`, index))
			}
			output := filepath.Join(t.TempDir(), "output")
			command := exec.CommandContext(t.Context(), "bash", "-c", step.Run)
			command.Env = append(os.Environ(), "PATH="+task+string(os.PathListSeparator)+os.Getenv("PATH"),
				"INVENTORY="+`{"modules":[`+strings.Join(modules, ",")+`]}`, "GITHUB_OUTPUT="+output,
				"EVENT_NAME=schedule", "RUNTIME=true", "RELEASE_DRY_RUN=false", "RELEASE_MODULE=")
			if data, err := command.CombinedOutput(); err != nil {
				t.Fatalf("matrix failed: %v, %s", err, data)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			var encoded string
			for line := range strings.SplitSeq(string(data), "\n") {
				if value, found := strings.CutPrefix(line, "shards="); found {
					encoded = value
				}
			}
			var shards []shard
			if err := json.Unmarshal([]byte(encoded), &shards); err != nil {
				t.Fatalf("shards output %q: %v", encoded, err)
			}
			if len(shards) != len(scenario.sizes) {
				t.Fatalf("shard count = %d, want %d", len(shards), len(scenario.sizes))
			}
			seen := map[string]bool{}
			names := map[string]bool{}
			evidence := map[string]bool{}
			for index, current := range shards {
				if current.Index != index || len(current.Modules) != scenario.sizes[index] {
					t.Fatalf("shard %d = index %d with %d modules, want %d", index, current.Index, len(current.Modules), scenario.sizes[index])
				}
				names[current.Name], evidence[current.Evidence] = true, true
				for _, module := range current.Modules {
					if seen[module.Directory] {
						t.Fatalf("module %s is in two shards", module.Directory)
					}
					seen[module.Directory] = true
				}
			}
			if len(seen) != scenario.modules || len(names) != len(shards) || len(evidence) != len(shards) {
				t.Fatalf("shards cover %d of %d modules with %d names and %d evidence artifacts", len(seen), scenario.modules, len(names), len(evidence))
			}
			if len(shards) == 1 && (shards[0].Name != "Quality / selected modules" || shards[0].Evidence != "evidence-selected-modules") {
				t.Fatalf("single shard renamed: %+v", shards[0])
			}
		})
	}
}

func TestReusableQualityFansOutOverEveryShard(t *testing.T) {
	var workflow struct {
		Jobs map[string]struct {
			Name     string `yaml:"name"`
			Strategy struct {
				FailFast *bool             `yaml:"fail-fast"`
				Matrix   map[string]string `yaml:"matrix"`
			} `yaml:"strategy"`
			Outputs map[string]string `yaml:"outputs"`
			Steps   []workflowStep    `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(readProjectFile(t, ".github/workflows/library-ci.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	quality := workflow.Jobs["quality"]
	if workflow.Jobs["prepare"].Outputs["shards"] != "${{ steps.modules.outputs.shards }}" {
		t.Fatalf("prepare shards output = %q", workflow.Jobs["prepare"].Outputs["shards"])
	}
	if quality.Name != "${{ matrix.shard.name }}" || quality.Strategy.FailFast == nil || *quality.Strategy.FailFast ||
		quality.Strategy.Matrix["shard"] != "${{ fromJSON(needs.prepare.outputs.shards) }}" {
		t.Fatalf("quality does not fan out over every shard: name=%q strategy=%+v", quality.Name, quality.Strategy)
	}
	wiring := map[string]bool{}
	for _, step := range quality.Steps {
		switch step.Name {
		case "Run repository module contracts":
			wiring["contracts"] = step.Env["MODULE_MATRIX"] == "${{ toJSON(matrix.shard.modules) }}"
		case "Run release rehearsal":
			wiring["rehearsal"] = step.If == "inputs.release_dry_run == true && matrix.shard.index == 0"
		case "Upload attributable evidence":
			wiring["evidence"] = step.With["name"] == "${{ matrix.shard.evidence }}"
		}
	}
	for _, name := range []string{"contracts", "rehearsal", "evidence"} {
		if !wiring[name] {
			t.Errorf("quality %s step is not bound to its shard", name)
		}
	}
}

func reusableStep(t *testing.T, job, id, name string) workflowStep {
	t.Helper()
	var workflow workflowDocument
	if err := yaml.Unmarshal([]byte(readProjectFile(t, ".github/workflows/library-ci.yml")), &workflow); err != nil {
		t.Fatal(err)
	}
	for _, step := range workflow.Jobs[job].Steps {
		if (id != "" && step.ID == id) || (name != "" && step.Name == name) {
			return step
		}
	}
	t.Fatalf("workflow step missing: %s / %s / %s", job, id, name)
	return workflowStep{}
}

func TestReusableMetadataDocumentationFailsClosedWithoutCampaigns(t *testing.T) {
	step := reusableStep(t, "repository-contract", "", "Validate metadata documentation locally")
	if step.If != "needs.prepare.outputs.runtime == 'false'" {
		t.Fatalf("metadata documentation condition = %q", step.If)
	}
	for _, scenario := range []struct {
		name, helpStatus, docsStatus, capable string
		wantCode                              int
	}{
		{"bounded docs", "0", "0", "true", 0},
		{"broken documentation", "0", "19", "true", 19},
		{"help failure", "17", "0", "true", 17},
		{"old verifier", "0", "0", "false", 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			task := t.TempDir()
			log := filepath.Join(task, "commands")
			writeExecutable(t, filepath.Join(task, "golib"), `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >>"$DOCS_LOG"
case "$*" in
  --help)
    if test "$DOCS_CAPABLE" = true; then printf '%s\n' 'golib docs check --local'; fi
    exit "$DOCS_HELP_STATUS" ;;
  'docs check --local') exit "$DOCS_STATUS" ;;
  *) exit 64 ;;
esac
`)
			command := exec.CommandContext(t.Context(), "bash", "-c", step.Run)
			command.Env = append(os.Environ(), "PATH="+task+string(os.PathListSeparator)+os.Getenv("PATH"),
				"DOCS_LOG="+log, "DOCS_CAPABLE="+scenario.capable,
				"DOCS_HELP_STATUS="+scenario.helpStatus, "DOCS_STATUS="+scenario.docsStatus)
			output, err := command.CombinedOutput()
			code := 0
			if err != nil {
				if failure, ok := errors.AsType[*exec.ExitError](err); ok {
					code = failure.ExitCode()
				} else {
					t.Fatal(err)
				}
			}
			if code != scenario.wantCode {
				t.Fatalf("documentation exit = %d, want %d: %s", code, scenario.wantCode, output)
			}
			commands, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			want := "--help\n"
			if scenario.capable == "true" && scenario.helpStatus == "0" {
				want += "docs check --local\n"
			}
			if string(commands) != want {
				t.Fatalf("documentation commands = %q, want %q", commands, want)
			}
		})
	}
}

func TestReusableScopeRefusesMissingGitEvidenceAndPRRehearsal(t *testing.T) {
	script := reusableStep(t, "prepare", "scope", "").Run
	for _, test := range []struct{ name, event, dryRun, base string }{
		{"missing PR base", "pull_request", "false", ""},
		{"missing main base", "push", "false", ""},
		{"unavailable commit", "pull_request", "false", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"PR cannot select mutation through rehearsal", "pull_request", "true", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			task := t.TempDir()
			command := exec.CommandContext(t.Context(), "bash", "-c", script)
			command.Dir = task
			command.Env = append(os.Environ(), "EVENT_NAME="+test.event,
				"RELEASE_DRY_RUN="+test.dryRun, "BASE_SHA="+test.base,
				"GITHUB_OUTPUT="+filepath.Join(task, "output"))
			if output, err := command.CombinedOutput(); err == nil {
				t.Fatalf("unsafe classification passed: %s", output)
			}
		})
	}
}

func TestReusableRequiredGateRejectsMissingAndSkippedMandatoryResults(t *testing.T) {
	script := reusableStep(t, "required", "", "Require every repository result").Run
	for _, test := range []struct {
		name      string
		overrides map[string]string
		pass      bool
	}{
		{"runtime PR", nil, true},
		{"docs PR", map[string]string{"RUNTIME": "false", "QUALITY_RESULT": "skipped", "CODEQL_RESULT": "skipped"}, true},
		{"docs main", map[string]string{"EVENT_NAME": "push", "RUNTIME": "false", "QUALITY_RESULT": "skipped", "CODEQL_RESULT": "skipped", "DEPENDENCY_REVIEW_RESULT": "skipped"}, true},
		{"missing classification", map[string]string{"RUNTIME": "", "QUALITY_RESULT": "skipped", "CODEQL_RESULT": "skipped"}, false},
		{"invalid classification", map[string]string{"RUNTIME": "unknown", "QUALITY_RESULT": "skipped", "CODEQL_RESULT": "skipped"}, false},
		{"skipped PR dependency review", map[string]string{"DEPENDENCY_REVIEW_RESULT": "skipped"}, false},
		{"cancelled classifier", map[string]string{"PREPARE_RESULT": "cancelled"}, false},
		{"skipped contract", map[string]string{"CONTRACT_RESULT": "skipped"}, false},
		{"failed tests", map[string]string{"QUALITY_RESULT": "failure"}, false},
		{"cancelled analysis", map[string]string{"CODEQL_RESULT": "cancelled"}, false},
		{"missing analysis", map[string]string{"CODEQL_RESULT": ""}, false},
		{"applicable quality skipped", map[string]string{"QUALITY_RESULT": "skipped"}, false},
		{"inapplicable quality failed", map[string]string{"RUNTIME": "false", "QUALITY_RESULT": "failure", "CODEQL_RESULT": "skipped"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			environment := map[string]string{
				"EVENT_NAME": "pull_request", "RUNTIME": "true",
				"DEPENDENCY_REVIEW_RESULT": "success", "PREPARE_RESULT": "success",
				"CONTRACT_RESULT": "success", "QUALITY_RESULT": "success", "CODEQL_RESULT": "success",
			}
			maps.Copy(environment, test.overrides)
			command := exec.CommandContext(t.Context(), "bash", "-c", script)
			command.Env = os.Environ()
			for key, value := range environment {
				command.Env = append(command.Env, key+"="+value)
			}
			if output, err := command.CombinedOutput(); (err == nil) != test.pass {
				t.Fatalf("required gate pass = %t, want %t: %s", err == nil, test.pass, output)
			}
		})
	}
}
