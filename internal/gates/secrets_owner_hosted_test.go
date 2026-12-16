package gates

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// The shared secrets owner runs the pinned scanner through the bounded process
// executor: a clean tree passes, a provider token fails with the fixed
// diagnostic, and the token never reaches gate output.
func TestSharedSecretsOwnerHosted(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("shared bounded executor integration is hosted-only")
	}
	token := strings.Join([]string{"gh", "p_", "A1b2C3d4E5f6", "G7h8I9j0K1l2", "M3n4O5p6Q7r8"}, "")
	for _, hostile := range []bool{false, true} {
		t.Run(fmt.Sprintf("hostile=%v", hostile), func(t *testing.T) {
			content := "public documentation\n"
			if hostile {
				content += token + "\n"
			}
			root, _ := gitleaksRepository(t, map[string]string{"docs/notes.txt": content})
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
			runner := Runner{Root: root, Executor: executor, Output: &output}
			err = runner.Secrets(t.Context())
			if (err != nil) != hostile {
				t.Fatal("shared secret gate returned incorrect success status")
			}
			diagnostic := output.String()
			if err != nil {
				if !strings.Contains(err.Error(), "secret-findings") {
					t.Fatal("shared secret gate did not classify completed findings")
				}
				diagnostic += err.Error()
			}
			if strings.Contains(diagnostic, token) {
				t.Fatal("shared secret gate leaked fixture credential")
			}
		})
	}
}
