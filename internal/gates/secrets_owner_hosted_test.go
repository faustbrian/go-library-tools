package gates

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The shared secrets owner runs the pinned scanner through the bounded process
// executor: a clean tree passes; a provider token in the current tree, only on
// a branch other than HEAD, or in an untracked file fails with the fixed
// diagnostic and its exact redacted secret-location identity; the token never
// reaches gate output; and the scan leaves refs and the worktree unchanged.
func TestSharedSecretsOwnerHosted(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("shared bounded executor integration is hosted-only")
	}
	token := strings.Join([]string{"gh", "p_", "A1b2C3d4E5f6", "G7h8I9j0K1l2", "M3n4O5p6Q7r8"}, "")
	for _, variant := range []string{"public", "current credential", "foreign history credential", "untracked credential"} {
		t.Run(variant, func(t *testing.T) {
			files := map[string]string{"docs/notes.txt": "public documentation\n"}
			switch variant {
			case "current credential":
				files["docs/notes.txt"] += token + "\n"
			case "foreign history credential":
				files["credential.txt"] = token + "\n"
			}
			root, _ := gitleaksRepository(t, files)
			git := func(arguments ...string) string {
				t.Helper()
				// #nosec G204 -- fixed Git fixture operations and task-owned paths.
				command := exec.CommandContext(t.Context(), "git", arguments...)
				command.Dir = root
				output, err := command.Output()
				if err != nil {
					t.Fatal("owned Git fixture operation failed")
				}
				return strings.TrimSpace(string(output))
			}
			original := git("rev-parse", "HEAD")
			if variant == "foreign history credential" {
				// The credential stays only on a branch HEAD no longer reaches.
				git("branch", "foreign-history")
				git("symbolic-ref", "HEAD", "refs/heads/clean-head")
				if err := os.Remove(filepath.Join(root, "credential.txt")); err != nil {
					t.Fatal(err)
				}
				git("add", "credential.txt")
				git("-c", "user.name=golib-test", "-c", "user.email=golib-test@example.invalid", "commit", "-qm", "test: create clean independent fixture head")
			}
			if variant == "untracked credential" {
				if err := os.WriteFile(filepath.Join(root, "credential.txt"), []byte(token+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := git("show-ref") + git("status", "--porcelain")
			var output bytes.Buffer
			executor, cleanup, err := NewProcessExecutor(root, io.Discard, io.Discard)
			if err != nil {
				t.Fatal("owned executor setup failed")
			}
			defer func() {
				if err := cleanup(); err != nil {
					t.Fatal("owned executor cleanup failed")
				}
			}()
			err = (Runner{Root: root, Executor: executor, Output: &output}).Secrets(t.Context())
			if (err != nil) != (variant != "public") {
				t.Fatal("shared secret gate returned incorrect success status")
			}
			diagnostic := output.String()
			if err != nil {
				if !strings.Contains(err.Error(), "secret-findings") {
					t.Fatal("shared secret gate did not classify completed findings")
				}
				diagnostic += err.Error()
				path, line, commit := "credential.txt", 1, "-"
				switch variant {
				case "current credential":
					path, line, commit = "docs/notes.txt", 2, original
				case "foreign history credential":
					commit = original
				}
				location := fmt.Sprintf("secret-location %x %x %d %s", sha256.Sum256([]byte(path)), sha256.Sum256([]byte("github-pat")), line, commit)
				if !strings.Contains(diagnostic, location) {
					t.Fatal("shared secret gate lost the exact redacted credential location")
				}
			}
			if strings.Contains(diagnostic, token) {
				t.Fatal("shared secret gate leaked fixture credential")
			}
			if before != git("show-ref")+git("status", "--porcelain") {
				t.Fatal("shared secret gate mutated its source repository")
			}
		})
	}
}
