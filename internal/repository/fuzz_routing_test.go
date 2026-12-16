package repository_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReusableChangedLocalFuzzUsesPRAndPushBase(t *testing.T) {
	step := reusableStep(t, "quality", "", "Run repository module contracts")
	for _, scenario := range []struct {
		event          string
		changedSecrets bool
		base           string
	}{
		{"pull_request", true, strings.Repeat("a", 40)}, {"push", true, strings.Repeat("a", 40)},
		{"pull_request", false, strings.Repeat("a", 40)}, {"push", false, strings.Repeat("a", 40)},
		{"pull_request", true, ""}, {"pull_request", true, "HEAD"},
	} {
		t.Run(scenario.event+map[bool]string{true: " capable", false: " missing secrets"}[scenario.changedSecrets]+" base "+scenario.base, func(t *testing.T) {
			task := t.TempDir()
			log := filepath.Join(task, "commands")
			writeExecutable(t, filepath.Join(task, "golib"), `#!/usr/bin/env bash
set -euo pipefail
if test "$1" = --help; then
  printf '%s\n' 'golib check [--local] [--all|--module <directory>]' \
    'golib check --local --module <directory> [--module <directory> ...]' \
    'golib check --local --base-sha <commit> [--all|--module <directory> ...]'
  if test "$CHANGED_SECRETS" = true; then
    printf '%s\n' 'golib secrets check [--base-sha <commit>]'
  fi
else
  printf '%s\n' "$*" >>"$CHECK_LOG"
fi
`)
			base := scenario.base
			command := exec.CommandContext(t.Context(), "bash", "-c", step.Run)
			capable := "false"
			if scenario.changedSecrets {
				capable = "true"
			}
			command.Env = append(os.Environ(), "PATH="+task+string(os.PathListSeparator)+os.Getenv("PATH"), "EVENT_NAME="+scenario.event, "BASE_SHA="+base, "MODULE_MATRIX=[{\"directory\":\".\"}]", "CHECK_LOG="+log, "CHANGED_SECRETS="+capable)
			output, err := command.CombinedOutput()
			if !scenario.changedSecrets || len(base) != 40 {
				if err == nil {
					t.Fatal("incapable tooling or an invalid pull request base was accepted")
				}
				if _, err := os.Stat(log); !os.IsNotExist(err) {
					t.Fatal("incapable tooling dispatched runtime checks")
				}
				return
			}
			if err != nil {
				t.Fatalf("quality script failed: %v: %s", err, output)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			want := "check --local --base-sha " + base + " --module .\n"
			if scenario.event == "push" {
				// Main pushes keep full-history coverage before the changed run.
				want = "secrets check\n" + want
			}
			if string(data) != want {
				t.Fatalf("changed quality invocation = %q", data)
			}
		})
	}
}
