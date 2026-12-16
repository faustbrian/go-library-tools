package gates

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// syntheticDecisionDigest returns a fresh SHA-256 hex digest that no policy
// entry names, so the test proves the structural rule rather than a listed
// value. Computing it keeps credential-shaped literals out of this source.
func syntheticDecisionDigest(label string) string {
	sum := sha256.Sum256([]byte("golib decision digest fixture " + label))
	return hex.EncodeToString(sum[:])
}

// newDecisionDigestRecords are decision digest lines in the shapes golib
// changelogs use, with decision IDs whose names contain generic-api-key
// keywords (API, SECRET, TOKEN, PASSWORD, AUTH) and digests no policy lists.
func newDecisionDigestRecords() []string {
	return []string{
		"- JSONAPI-DEC-099 sha256:" + syntheticDecisionDigest("jsonapi"),
		"  - SECRETS-DEC-011 sha256:" + syntheticDecisionDigest("secrets"),
		"  `TOKEN-DEC-002 sha256:" + syntheticDecisionDigest("token") + "`,",
		"  PASSWORD-DEC-099 sha256:" + syntheticDecisionDigest("password") + ";",
		"- Current decision records: `AUTH-DEC-013 sha256:" + syntheticDecisionDigest("auth") + "`;",
		"  `OIDC-AUTH-DEC-001 sha256:" + syntheticDecisionDigest("oidc") + "`, and",
	}
}

func TestDecisionDigestRecordsPassWithoutPerDigestEntries(t *testing.T) {
	if os.Getenv("GOLIB_GITLEAKS_INTEGRATION") != "1" {
		t.Skip("set GOLIB_GITLEAKS_INTEGRATION=1 for pinned scanner verification")
	}
	records := newDecisionDigestRecords()
	for _, fixture := range authenticationPublicMetadataLines() {
		if fixture.path == "CHANGELOG.md" {
			records = append(records, fixture.line)
		}
	}
	records = append(records, openapiPublicDigestLines()...)
	records = append(records, passwordPublicDigestLines()...)
	digest := syntheticDecisionDigest("jsonapi")
	// Deliberately synthetic high-entropy control credential.
	credential := strings.Join([]string{"A1b2C3d4", "E5f6G7h8", "I9j0K1l2", "M3n4O5p6", "Q7r8S9t0", "U1v2W3x4", "Y5z6A7b8", "C9d0E1f2"}, "")
	type location struct {
		path string
		line int
	}
	for _, test := range []struct {
		name     string
		files    map[string]string
		rejected []location
	}{
		{"new and recorded digest lines in root and module changelogs", map[string]string{
			"CHANGELOG.md":                     strings.Join(records, "\n") + "\n",
			"adapters/opensearch/CHANGELOG.md": strings.Join(records[:3], "\n") + "\n",
		}, nil},
		{"key-shaped values beside digest lines", map[string]string{
			"CHANGELOG.md": strings.Join([]string{
				records[0],
				"api_key = \"" + digest + "\"",
				records[1] + " api_key=" + credential,
				"- JSONAPI-DEC-099 sha256:" + digest[:63],
				"- JSONAPI-DEC-099 sha256:" + digest + "Z0",
				"- jsonapi-dec-099 sha256:" + digest,
			}, "\n") + "\n",
		}, []location{{"CHANGELOG.md", 2}, {"CHANGELOG.md", 3}, {"CHANGELOG.md", 4}, {"CHANGELOG.md", 5}, {"CHANGELOG.md", 6}}},
		{"digest lines outside changelogs", map[string]string{
			"docs/decisions.md": records[0] + "\n",
			"CHANGELOG.md.bak":  records[0] + "\n",
			"CHANGELOG.txt":     records[0] + "\n",
		}, []location{{"docs/decisions.md", 1}, {"CHANGELOG.md.bak", 1}, {"CHANGELOG.txt", 1}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, config := gitleaksRepository(t, test.files)
			defaultConfig := filepath.Join(t.TempDir(), "default.toml")
			if err := os.WriteFile(defaultConfig, []byte("[extend]\nuseDefault = true\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"git", "dir"} {
				t.Run(mode, func(t *testing.T) {
					identities := func(config string, wantFindings bool) []string {
						t.Helper()
						findings, _, err := runGitleaksIntegration(t, root, config, mode)
						// A config that fails to load must not pass vacuously: the
						// scanner exits cleanly only when it found nothing.
						if wantFindings != (err != nil) {
							t.Fatalf("scanner error = %v, want error %v", err, wantFindings)
						}
						got := make([]string, 0, len(findings))
						for _, finding := range findings {
							parts := strings.Split(finding.Fingerprint, ":")
							line, err := strconv.Atoi(parts[len(parts)-1])
							if err != nil || finding.RuleID != "generic-api-key" {
								t.Fatalf("unexpected finding %s without line identity", finding.RuleID)
							}
							got = append(got, fmt.Sprintf("%s:%d", filepath.ToSlash(finding.File), line))
						}
						slices.Sort(got)
						return slices.Compact(got)
					}
					// The default policy must flag every fixture line, so each one
					// really exercises generic-api-key.
					if got, want := len(identities(defaultConfig, true)), strings.Count(strings.Join(mapsValues(test.files), ""), "\n"); got != want {
						t.Fatalf("default policy flagged %d fixture lines, want all %d: %v", got, want, identities(defaultConfig, true))
					}
					want := make([]string, 0, len(test.rejected))
					for _, item := range test.rejected {
						want = append(want, fmt.Sprintf("%s:%d", item.path, item.line))
					}
					slices.Sort(want)
					if got := identities(config, len(want) > 0); !slices.Equal(got, want) {
						t.Fatalf("central policy findings = %v, want %v", got, want)
					}
				})
			}
		})
	}
}

func mapsValues(files map[string]string) []string {
	values := make([]string, 0, len(files))
	for _, value := range files {
		values = append(values, value)
	}
	return values
}

// passwordPublicDigestLines are public decision records recomputed at
// Password 481f9392 and 828d9241. Fragment literals so regression data does
// not resemble new credentials.
func passwordPublicDigestLines() []string {
	return []string{
		strings.Join([]string{"  PASSWORD-DEC-0", "06 sha256:2aa164", "80aefc694ed42f78", "109e6347c3fd6610", "5fee868362aef58c", "087368bf83;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "07 sha256:23b884", "6b5751879f08ba17", "02f0fa3625b5d5cb", "b6e9d9fe46536f4b", "bb25270d42."}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "01 sha256:81d693", "f05f84c603efdb62", "9d9249e13e134def", "4e645afffd12e50b", "1e7233823c;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "02 sha256:d0aff4", "5bb407811912bc21", "be738605732adbd6", "04decc339b449bd2", "5fdf125ddf;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "03 sha256:abb7d2", "b09fe08461078fbe", "be88637d317ef52b", "5ffc035fa3072950", "717978f24f;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "04 sha256:35d8b7", "5df3f64f7a8d45e3", "8c763ebc7e110953", "b0542d3c03cd230c", "2d1194e83e;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "05 sha256:ed3cb3", "293b84a79a7cd068", "92599874eaf56b4f", "91071e8537df71fc", "93794a7104;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "06 sha256:d02071", "7a693732de00655a", "0a0c4359626feacc", "6f71d130acbd2180", "0e3979a748;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "07 sha256:e3dcde", "e13b077e6effd51a", "4b6dd9d00c0b3a37", "3826aaa0ee305495", "e4088a5def."}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "01 sha256:ba44cc", "58be46506940728e", "9d6edfcfc165f84c", "201ac01efe709b49", "49a211cd92;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "02 sha256:9d9202", "7d805ca587dcce98", "75bb0af09d2d9913", "ad883bee56e17340", "7d7a6b6362;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "03 sha256:ea20f1", "c77cbbb8f8b5ca43", "a23c217ae77e142e", "ed42ee4db1f636be", "1fc949ab45;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "04 sha256:3526e9", "549c855d048fec5c", "31220d1c3085331e", "ef128437c1d3bc1a", "1e682daf9d;"}, ""),
		strings.Join([]string{"  PASSWORD-DEC-0", "05 sha256:695d18", "94768e03f3a3d599", "4e432d9eac0248b9", "81bc3493c0931ce9", "ba19996d84;"}, ""),
	}
}
