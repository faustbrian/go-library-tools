package gates

import (
	"os"
	"strings"
	"testing"
)

// Pinned apidiff pseudo-versions are a public tool identity. The central policy
// keeps the shared APIDIFF_VERSION assignment forms fleet-wide, plus two kept
// repository-specific historical exceptions: the exact Password
// tools/versions.env value, and version-shaped values at the go-library-tools
// gate source and rehearsal Makefile paths.
// Version literals are split so this test source is not a scanner fixture.
func TestHistoricalToolVersionPinnedScanner(t *testing.T) {
	if os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("opt-in pinned scanner contract")
	}
	password := strings.Join([]string{"v0.0.0", "20260718201538", "764159d718ef"}, "-")
	rehearsal := strings.Join([]string{"v0.0.0", "20260713181234", "a1b2c3d4e5f6"}, "-")
	credential := strings.Join([]string{"A1b2C3d4", "E5f6G7h8", "I9j0K1l2", "M3n4O5p6", "Q7r8S9t0", "U1v2W3x4", "Y5z6A7b8", "C9d0E1f2"}, "")
	for _, test := range []struct {
		name, path, content string
		wantFindings        bool
	}{
		{"password tool version", "tools/versions.env", "APIDIFF_VERSION=" + password, false},
		{"password other version", "tools/versions.env", "APIDIFF_VERSION=" + rehearsal, true},
		{"password other path", "other/tools/versions.env", "APIDIFF_VERSION=" + password, true},
		{"authorization rehearsal", "rehearsals/go-authorization/verification/package.mk", "APIDIFF_VERSION := " + rehearsal, false},
		{"openapi rehearsal", "rehearsals/go-openapi/verification/package.mk", "APIDIFF_VERSION ?= " + rehearsal, false},
		{"gate source", "internal/gates/api.go", "\tapidiffVersion = \"" + rehearsal + "\"", false},
		{"gate source other path", "internal/other/api.go", "\tapidiffVersion = \"" + rehearsal + "\"", true},
		{"rehearsal other rehearsal", "rehearsals/go-other/verification/package.mk", "APIDIFF_VERSION := " + rehearsal, true},
		{"rehearsal credential", "rehearsals/go-openapi/verification/package.mk", "ACCESS_TOKEN := " + credential, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, policy := gitleaksRepository(t, map[string]string{test.path: test.content + "\n"})
			for _, mode := range []string{"git", "dir"} {
				findings, _, err := runGitleaksIntegration(t, root, policy, mode)
				if test.wantFindings {
					if err == nil || len(findings) == 0 {
						t.Fatalf("%s lost a finding outside the tool identity", mode)
					}
				} else if err != nil || len(findings) != 0 {
					t.Fatalf("%s rejected the public tool identity (findings=%d)", mode, len(findings))
				}
			}
		})
	}
}
