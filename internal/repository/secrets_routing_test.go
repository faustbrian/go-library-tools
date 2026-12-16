package repository_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Pull requests and pushes scan only base..head; schedules and manual runs keep
// the full-history scan, and a pull request without an immutable base fails.
func TestReusableChangedMetadataSecretsRoutesEventAndRejectsOldTool(t *testing.T) {
	step := reusableStep(t, "repository-contract", "", "Scan metadata-only changes for secrets")
	for _, scenario := range []struct {
		event                string
		capable, wantSuccess bool
		want                 string
	}{
		{"pull_request", true, true, "secrets check --base-sha " + strings.Repeat("a", 40)},
		{"push", true, true, "secrets check --base-sha " + strings.Repeat("a", 40)},
		{"schedule", false, true, "secrets check"},
		{"workflow_dispatch", false, true, "secrets check"},
		{"pull_request", false, false, ""},
		{"pull_request missing base", true, false, ""},
		{"pull_request malformed base", true, false, ""},
	} {
		t.Run(scenario.event+map[bool]string{true: " capable", false: " legacy"}[scenario.capable], func(t *testing.T) {
			task := t.TempDir()
			log := filepath.Join(task, "commands")
			writeExecutable(t, filepath.Join(task, "golib"), `#!/usr/bin/env bash
set -euo pipefail
if test "$1" = --help; then
  if test "$CAPABLE" = true; then printf '%s\n' 'golib secrets check [--base-sha <commit>]'; fi
else
  printf '%s\n' "$*" >>"$CHECK_LOG"
fi
`)
			command := exec.CommandContext(t.Context(), "bash", "-c", step.Run)
			capable := "false"
			if scenario.capable {
				capable = "true"
			}
			event, base := scenario.event, strings.Repeat("a", 40)
			if trimmed, missing := strings.CutSuffix(event, " missing base"); missing {
				event, base = trimmed, ""
			}
			if trimmed, malformed := strings.CutSuffix(event, " malformed base"); malformed {
				event, base = trimmed, "HEAD"
			}
			command.Env = append(os.Environ(), "PATH="+task+string(os.PathListSeparator)+os.Getenv("PATH"), "EVENT_NAME="+event, "BASE_SHA="+base, "CAPABLE="+capable, "CHECK_LOG="+log)
			output, err := command.CombinedOutput()
			if (err == nil) != scenario.wantSuccess {
				t.Fatalf("script success=%v output=%s", err == nil, output)
			}
			data, readErr := os.ReadFile(log)
			if scenario.want == "" {
				if !os.IsNotExist(readErr) {
					t.Fatal("rejected pull request ran a secret scan")
				}
			} else if readErr != nil || strings.TrimSpace(string(data)) != scenario.want {
				t.Fatalf("scan invocation=%q error=%v", data, readErr)
			}
		})
	}
}

// A pull request must take its base only from pull_request.base.sha: falling
// back to event.before would substitute the previous PR head, pass the format
// and ancestor guards, and silently narrow the changed-secret scan.
func TestWorkflowComparisonBaseIsSelectedPerEvent(t *testing.T) {
	const want = "${{ github.event_name == 'pull_request' && github.event.pull_request.base.sha || github.event_name == 'push' && github.event.before || '' }}"
	for _, file := range []string{".github/workflows/library-ci.yml", ".github/workflows/ci.yml"} {
		var workflow workflowDocument
		if err := yaml.Unmarshal([]byte(readProjectFile(t, file)), &workflow); err != nil {
			t.Fatal(err)
		}
		bases := 0
		for jobName, job := range workflow.Jobs {
			for _, step := range job.Steps {
				for _, name := range []string{"BASE_SHA", "GOLIB_BASE_SHA"} {
					value, exists := step.Env[name]
					if !exists {
						continue
					}
					bases++
					if value != want {
						t.Errorf("%s %s / %q %s = %q", file, jobName, step.Name, name, value)
					}
				}
			}
		}
		if bases == 0 {
			t.Fatalf("%s selects no comparison base", file)
		}
	}
}
