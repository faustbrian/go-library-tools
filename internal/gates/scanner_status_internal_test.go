package gates

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestSecretScannerFailureClassificationWithoutOutput(t *testing.T) {
	for _, test := range []struct {
		name           string
		chunks         []string
		status         int
		tool           string
		cancel         bool
		overflow       bool
		stderrOverflow bool
		succeeded      bool
		findings       bool
	}{
		{name: "history findings", chunks: []string{"private-payload\n"}, status: 42, findings: true},
		{name: "findings without output", status: 42, findings: true},
		{name: "exit 1 with marker text", chunks: []string{"private-payload\nexit status 42\n"}, status: 1},
		{name: "marker text without status", chunks: []string{"exit status 42\n"}},
		{name: "ordinary failure", chunks: []string{"private-payload\nexit status 1\n"}, status: 1},
		{name: "other scanner", tool: "example.invalid/scanner@v1", status: 42},
		{name: "canceled findings", cancel: true, status: 42},
		{name: "overflowed findings", overflow: true, status: 42},
		{name: "stderr overflowed findings", stderrOverflow: true, status: 42},
		{name: "successful command", succeeded: true, chunks: []string{"exit status 42\n"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tool := test.tool
			if tool == "" {
				tool = "github.com/zricethezav/gitleaks/v8@" + gitleaksVersion
			}
			failure := errors.New("process failure")
			var announced strings.Builder
			runner := Runner{Executor: workspaceExecutor{directory: t.TempDir(), run: func(_ context.Context, command Command) error {
				if isGitleaksBuild(command) {
					return nil
				}
				if test.tool == "" && !slices.Contains(command.Args, "--exit-code=42") {
					t.Fatal("Gitleaks findings still share the scanner failure status")
				}
				for _, chunk := range test.chunks {
					_, _ = io.WriteString(command.Stderr, chunk)
				}
				if test.overflow {
					output, ok := command.Stdout.(*boundedProcessOutput)
					if !ok {
						t.Fatal("stdout is not the bounded scanner output")
					}
					output.limit = 0
					_, _ = io.WriteString(output, "x")
				}
				if test.stderrOverflow {
					output, ok := command.Stderr.(*boundedProcessOutput)
					if !ok {
						t.Fatal("stderr is not the bounded scanner output")
					}
					output.limit = output.written
					_, _ = io.WriteString(output, "x")
				}
				if test.cancel {
					cancel()
				}
				if test.succeeded {
					return nil
				}
				if test.status != 0 {
					return exitStatusError{code: test.status, cause: failure}
				}
				return failure
			}}}
			err := runner.securityTool(ctx, &announced, ".", "secrets-history", ".", tool, "git", ".")
			if test.succeeded {
				if err != nil {
					t.Fatal("successful command became a failure")
				}
			} else if !errors.Is(err, failure) {
				t.Fatal("scanner failure was discarded")
			}
			text := announced.String()
			if err != nil {
				text += err.Error()
			}
			if strings.Contains(text, "private-payload") || strings.Contains(text, "exit status 42") {
				t.Fatal("scanner-controlled text leaked")
			}
			if strings.Contains(text, "secret-findings") != test.findings {
				t.Fatalf("findings classification = %v, want %v", strings.Contains(text, "secret-findings"), test.findings)
			}
		})
	}
}

// exitStatusError is a typed process exit status, as the process executor
// reports for a scanner that exits with a non-zero code.
type exitStatusError struct {
	code  int
	cause error
}

// Error reports only the cause, so tests can tell scanner-written text apart
// from the process failure.
func (err exitStatusError) Error() string { return err.cause.Error() }
func (err exitStatusError) ExitCode() int { return err.code }
func (err exitStatusError) Unwrap() error { return err.cause }
