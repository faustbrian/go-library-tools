package gates

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The generic-api-key detector does not run on Markdown or test fixtures.
// Provider detectors still scan those files, and generic-api-key still scans
// production source and configuration. Fixture values are assembled at run
// time so this test source does not itself resemble a credential.
func TestGenericAPIKeyScopePinnedScanner(t *testing.T) {
	if os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("opt-in pinned scanner contract")
	}
	githubPAT := strings.Join([]string{"gh", "p_", "A1b2C3d4E5f6", "G7h8I9j0K1l2", "M3n4O5p6Q7r8"}, "")
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("golib generic-api-key scope fixture")))
	assignment := "api_key = \"" + digest + "\"\n"
	decision := "- API-DEC-001 sha256:" + digest + "\n"
	excluded := map[string]string{
		"CHANGELOG.md":                           decision,
		"docs/nested/guide.md":                   assignment,
		"internal/example/example_test.go":       "\t" + assignment,
		"internal/example/testdata/fixture.json": assignment,
		"testdata/root.env":                      assignment,
	}
	scanned := map[string]string{
		"internal/example/example.go":           "\t" + assignment,
		".env":                                  assignment,
		"config/settings.yaml":                  assignment,
		"CHANGELOG.md.bak":                      decision,
		"docs.mdx":                              assignment,
		"internal/example/example_test.go.orig": "\t" + assignment,
		"internal/mytestdata/fixture.json":      assignment,
	}
	provider := map[string]string{
		"docs/token.md":                        githubPAT + "\n",
		"internal/example/token_test.go":       "\t\"" + githubPAT + "\"\n",
		"internal/example/testdata/token.json": "{\"token\": \"" + githubPAT + "\"}\n",
	}
	files := map[string]string{}
	var want []string
	for path, content := range excluded {
		files[path] = content
	}
	for path, content := range scanned {
		files[path] = content
		want = append(want, "generic-api-key:"+path)
	}
	for path, content := range provider {
		files[path] = content
		want = append(want, "github-pat:"+path)
	}
	slices.Sort(want)
	root, policy := gitleaksRepository(t, files)
	defaults := filepath.Join(t.TempDir(), "default.toml")
	if err := os.WriteFile(defaults, []byte("[extend]\nuseDefault = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	identities := func(findings []gitleaksFinding) []string {
		result := make([]string, 0, len(findings))
		for _, finding := range findings {
			result = append(result, finding.RuleID+":"+filepath.ToSlash(finding.File))
		}
		slices.Sort(result)
		return slices.Compact(result)
	}
	for _, mode := range []string{"git", "dir"} {
		t.Run(mode, func(t *testing.T) {
			// The default policy proves every excluded fixture exercises the
			// generic detector, so its absence below is the scope, not a miss.
			findings, _, err := runGitleaksIntegration(t, root, defaults, mode)
			got := identities(findings)
			if err == nil {
				t.Fatal("default policy accepted the fixture corpus")
			}
			for path := range excluded {
				if !slices.Contains(got, "generic-api-key:"+path) {
					t.Fatalf("fixture %s does not exercise generic-api-key under the default policy: %v", path, got)
				}
			}
			findings, _, err = runGitleaksIntegration(t, root, policy, mode)
			got = identities(findings)
			if err == nil {
				t.Fatal("central policy accepted provider tokens and production credentials")
			}
			if !slices.Equal(got, want) {
				t.Fatalf("finding identities differ:\n got  %v\n want %v", got, want)
			}
		})
	}
}
