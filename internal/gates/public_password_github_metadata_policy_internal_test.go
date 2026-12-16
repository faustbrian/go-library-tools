package gates

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// GitHub descriptions-next 417c4fb (artifact SHA256 9d85f3a842c02157).
// Fragment literals so regression data does not resemble new credentials.
func TestPublicPasswordAndGitHubMetadataPinnedScanner(t *testing.T) {
	if os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("opt-in pinned scanner contract")
	}
	// Deliberately synthetic high-entropy control; the repeated eight-character
	// fixture used elsewhere falls below this detector's entropy threshold.
	credential := strings.Join([]string{"A1b2C3d4", "E5f6G7h8", "I9j0K1l2", "M3n4O5p6", "Q7r8S9t0", "U1v2W3x4", "Y5z6A7b8", "C9d0E1f2"}, "")
	examples := []string{
		strings.Join([]string{"              \"t", "emp_clone_token\"", ": \"ABTLWHOULUVAX", "GTRYU7OC2876QJ2O", "\","}, ""),
		strings.Join([]string{"                ", "\"temp_clone_toke", "n\": \"ABTLWHOULUV", "AXGTRYU7OC2876QJ", "2O\","}, ""),
		strings.Join([]string{"            \"tem", "p_clone_token\": ", "\"ABTLWHOULUVAXGT", "RYU7OC2876QJ2O\","}, ""),
		strings.Join([]string{"          \"temp_", "clone_token\": \"A", "BTLWHOULUVAXGTRY", "U7OC2876QJ2O\","}, ""),
	}
	webhook := []string{
		strings.Join([]string{"      \"key_mater", "ial_base64url\": ", "\"Y3Jvc3MtbGFuZ3V", "hZ2UtdGVzdC1rZXk", "\","}, ""),
		strings.Join([]string{"      \"canonical", "_base64url\": \"d2", "ViaG9vay12MQphbG", "dvcml0aG06c2hhMj", "U2CnRpbWVzdGFtcD", "oxNzAwMDAwMDAwCm", "5vbmNlOmNIbDBhRz", "l1TFdacGVIUjFjbV", "V0Ym05dVkyVQprZX", "ktaWQ6YVc1MFpYSn", "ZjQzFyWlhrCm1ldG", "hvZDpwb3N0CnBhdG", "g6TDJodmIydHpMeV", "V5Um05eVpHVnljdw", "pxdWVyeTpZVDB5Sm", "1FOU1TWmlQWFIzYn", "labGJYQjBlVDAKaG", "9zdDpjbVZqWldsMl", "pYSXVaWGhoYlhCc1", "pUbzBORE0KY29udG", "VudC10eXBlOllYQn", "diR2xqWVhScGIyNH", "Zhbk52YmcKaWRlbX", "BvdGVuY3kta2V5Ol", "pYWmxiblF0YVc1MF", "pYSnZjQzB4CmJvZH", "ktc2hhMjU2OmFrZk", "RHM3Q4TzVvZHZKWU", "dhZlJuVE9DSXlQeW", "Rtazktbjh3X2FvSD", "N1R3cKbWV0YWRhdG", "E6WkVkV2RWbFhOVE", "E5V1ZkT2RGcFJDbV", "JYTlhCWk1qbHJXbE", "U5WXpJMWRtUXlNV2", "hpYVVScGJVbE4K\","}, ""),
		strings.Join([]string{"      \"canonical", "_base64url\": \"d2", "ViaG9vay12MQphbG", "dvcml0aG06c2hhNT", "EyCnRpbWVzdGFtcD", "oxNzAwMDAwMDAwCm", "5vbmNlOmNIbDBhRz", "l1TFdacGVIUjFjbV", "V0Ym05dVkyVQprZX", "ktaWQ6YVc1MFpYSn", "ZjQzFyWlhrCm1ldG", "hvZDpwb3N0CnBhdG", "g6TDJodmIydHpMeV", "V5Um05eVpHVnljdw", "pxdWVyeTpZVDB5Sm", "1FOU1TWmlQWFIzYn", "labGJYQjBlVDAKaG", "9zdDpjbVZqWldsMl", "pYSXVaWGhoYlhCc1", "pUbzBORE0KY29udG", "VudC10eXBlOllYQn", "diR2xqWVhScGIyNH", "Zhbk52YmcKaWRlbX", "BvdGVuY3kta2V5Ol", "pYWmxiblF0YVc1MF", "pYSnZjQzB4CmJvZH", "ktc2hhMjU2OmFrZk", "RHM3Q4TzVvZHZKWU", "dhZlJuVE9DSXlQeW", "Rtazktbjh3X2FvSD", "N1R3cKbWV0YWRhdG", "E6WkVkV2RWbFhOVE", "E5V1ZkT2RGcFJDbV", "JYTlhCWk1qbHJXbE", "U5WXpJMWRtUXlNV2", "hpYVVScGJVbE4K\","}, ""),
	}
	historicalPolicy := []string{
		strings.Join([]string{"  '''^\\n?      \"", "canonical_base64", "url\": \"webhook-v", "1\\nalgorithm:sha", "256\\ntimestamp:1", "700000000\\nnonce", ":cHl0aG9uLWZpeHR", "1cmUtbm9uY2U\\nke", "y-id:aW50ZXJvcC1", "rZXk\\nmethod:pos", "t\\npath:L2hvb2tz", "LyUyRm9yZGVycw\\n", "query:YT0yJmE9MS", "ZiPXR3byZlbXB0eT", "0\\nhost:cmVjZWl2", "ZXIuZXhhbXBsZTo0", "NDM\\ncontent-typ", "e:YXBwbGljYXRpb2", "4vanNvbg\\nidempo", "tency-key:ZXZlbn", "QtaW50ZXJvcC0x\\n", "body-sha256:akfD", "G3t8O5odvJYGafRn", "TOCIyPydmk9-n8w_", "aoH3uGw\\nmetadat", "a:ZEdWdVlXNTA9WV", "dOdFpRCmRXNXBZMj", "lrWlE9YzI1dmQyMW", "hiaURpbUlN\\n\",$'", "'',"}, ""),
		strings.Join([]string{"  '''^\\n?      \"", "canonical_base64", "url\": \"webhook-v", "1\\nalgorithm:sha", "512\\ntimestamp:1", "700000000\\nnonce", ":cHl0aG9uLWZpeHR", "1cmUtbm9uY2U\\nke", "y-id:aW50ZXJvcC1", "rZXk\\nmethod:pos", "t\\npath:L2hvb2tz", "LyUyRm9yZGVycw\\n", "query:YT0yJmE9MS", "ZiPXR3byZlbXB0eT", "0\\nhost:cmVjZWl2", "ZXIuZXhhbXBsZTo0", "NDM\\ncontent-typ", "e:YXBwbGljYXRpb2", "4vanNvbg\\nidempo", "tency-key:ZXZlbn", "QtaW50ZXJvcC0x\\n", "body-sha256:akfD", "G3t8O5odvJYGafRn", "TOCIyPydmk9-n8w_", "aoH3uGw\\nmetadat", "a:ZEdWdVlXNTA9WV", "dOdFpRCmRXNXBZMj", "lrWlE9YzI1dmQyMW", "hiaURpbUlN\\n\",$'", "'',"}, ""),
	}
	verkle := []string{
		strings.Join([]string{"        \"api.go\"", ": \"dac8a950e16df", "2bed91979615b917", "e236b701930b0a76", "44fd72ebf0c38d46", "7b0\","}, ""),
		strings.Join([]string{"        \"api_eip", "7594.go\": \"ba5f2", "a0739cb66f87f095", "ceb150fab1b6e4de", "1cbb3c32200ebd18", "a781fe2360d\","}, ""),
	}
	for _, fixture := range []struct{ name, path, content string }{
		{"public Webhook vectors", "testdata/vectors/v1.json", strings.Join(webhook, "\n")},
		{"historical public policy literals", "internal/gates/runner.go", strings.Join(historicalPolicy, "\n")},
		{"public Verkle source checksums", "specification/sources.json", strings.Join(verkle, "\n")},
		{"public tool version", "tools/versions.env", "APIDIFF_VERSION=" + strings.Join([]string{"v0.0.0", "20260718201538", "764159d718ef"}, "-")},
		{"upstream GitHub examples", "specification/independent/github-rest-api/api.github.com.2022-11-28.json", strings.Join(examples, "\n")},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			changed := regexp.MustCompile(`[A-Za-z0-9_-]{20,}`).ReplaceAllStringFunc(fixture.content, func(value string) string {
				if value == "key_material_base64url" || value == "canonical_base64url" {
					return value
				}
				replacement := byte('a')
				if value[len(value)-1] == replacement {
					replacement = 'b'
				}
				return value[:len(value)-1] + string(replacement)
			})
			if changed == fixture.content {
				t.Fatal("counterfactual did not change public metadata")
			}
			for _, scenario := range []struct {
				name, path, content string
				wantFindings        bool
			}{
				{"exact public records", fixture.path, fixture.content, false},
				{"different path", "other/" + fixture.path, fixture.content, true},
				{"changed bytes", fixture.path, changed, true},
				{"credential control", fixture.path, "api_key=" + credential, true},
				{"adjacent credential", fixture.path, fixture.content + "\napi_key=" + credential, true},
				{"same line credential", fixture.path, fixture.content + " api_key=" + credential, true},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					root, policy := gitleaksRepository(t, map[string]string{scenario.path: scenario.content + "\n"})
					for _, mode := range []string{"git", "dir"} {
						findings, _, err := runGitleaksIntegration(t, root, policy, mode)
						if scenario.wantFindings {
							if err == nil || len(findings) == 0 {
								t.Fatalf("%s lost non-allowlisted findings", mode)
							}
						} else if err != nil || len(findings) != 0 {
							for _, finding := range findings {
								t.Logf("unexpected public-record detector: %s", finding.RuleID)
							}
							t.Fatalf("%s rejected immutable public records (findings=%d)", mode, len(findings))
						}
					}
				})
			}
		})
	}
}
