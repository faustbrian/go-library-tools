package securitydocs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRiskJSONDecodeReplacesOnlyAfterSuccessfulAdmission(t *testing.T) {
	full := `{"id":"SEC-1","module":"github.com/acme/example","severity":"low","status":"open","owner":"maintainers","rationale":"ordinary rationale","mitigation":"bounded","review_condition":"on change","evidence":"artifact://review","expires_at":"2099-10-01T00:00:00Z"}`
	want := risk{ID: "SEC-1", Module: "github.com/acme/example", Severity: "low", Status: "open", Owner: "maintainers", Rationale: "ordinary rationale", Mitigation: "bounded", ReviewCondition: "on change", Evidence: "artifact://review", ExpiresAt: "2099-10-01T00:00:00Z"}
	var value risk
	if err := json.Unmarshal([]byte(full), &value); err != nil || value != want {
		t.Fatalf("full record = %#v, %v", value, err)
	}
	for _, test := range []struct{ name, document string }{
		{"wrong known type", strings.Replace(strings.Replace(full, `"id":"SEC-1"`, `"id":"SEC-2"`, 1), `"expires_at":"2099-10-01T00:00:00Z"`, `"expires_at":7`, 1)},
		{"unknown field", strings.Replace(strings.TrimSuffix(full, "}"), `"id":"SEC-1"`, `"id":"SEC-2"`, 1) + `,"ordinary_unknown":"private application marker"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			decoded := want
			if err := json.Unmarshal([]byte(test.document), &decoded); err == nil {
				t.Fatal("invalid typed record was accepted")
			}
			if decoded != want {
				t.Fatal("failed decode changed the previously admitted record")
			}
		})
	}
	replacement := `{"id":"SEC-2","module":"github.com/acme/other","severity":"medium","status":"mitigated","owner":"other maintainers","rationale":"replacement","mitigation":"reviewed","review_condition":"on release"}`
	wantReplacement := risk{ID: "SEC-2", Module: "github.com/acme/other", Severity: "medium", Status: "mitigated", Owner: "other maintainers", Rationale: "replacement", Mitigation: "reviewed", ReviewCondition: "on release"}
	if err := json.Unmarshal([]byte(replacement), &value); err != nil || value != wantReplacement {
		t.Fatalf("replacement = %#v, %v", value, err)
	}
}

func TestAdmitRisksRejectsInvalidPolicyWithoutPartialRegistry(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	valid := risk{ID: "SEC-1", Module: "github.com/acme/example", Severity: "low", Status: "open", Owner: "maintainers", Rationale: "risk", Mitigation: "bounded", ReviewCondition: "on change"}
	for _, test := range []struct {
		name, category string
		change         func(*risk)
	}{
		{"severity", "risk record has invalid severity or status", func(value *risk) { value.Severity = "urgent" }},
		{"status", "risk record has invalid severity or status", func(value *risk) { value.Status = "pending" }},
		{"owner", "risk record requires owner", func(value *risk) { value.Owner = "\u00a0" }},
		{"accepted evidence", "accepted risk requires evidence and expires_at", func(value *risk) {
			value.Status = "accepted"
			value.ExpiresAt = now.Add(time.Hour).Format(time.RFC3339)
		}},
		{"accepted expiry", "accepted risk requires evidence and expires_at", func(value *risk) { value.Status = "accepted"; value.Evidence = "review" }},
		{"invalid expiry", "accepted risk has invalid expires_at", func(value *risk) { value.Status = "accepted"; value.Evidence = "review"; value.ExpiresAt = "tomorrow" }},
		{"expiry equality", "accepted risk has expired", func(value *risk) {
			value.Status = "accepted"
			value.Evidence = "review"
			value.ExpiresAt = now.Format(time.RFC3339)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := valid
			invalid.ID = "SEC-2"
			test.change(&invalid)
			registry, err := admitRisks([]risk{valid, invalid}, now)
			if registry != nil || err == nil || err.Error() != test.category {
				t.Fatalf("admitRisks() = %#v, %v, want no registry and %q", registry, err, test.category)
			}
		})
	}
	if registry, err := admitRisks([]risk{valid, valid}, now); registry != nil || err == nil || err.Error() != "duplicate risk id" {
		t.Fatalf("duplicate admission = %#v, %v", registry, err)
	}
	valid.Status, valid.Evidence, valid.ExpiresAt = "accepted", "review", now.Add(time.Second).Format(time.RFC3339)
	records := []risk{valid}
	registry, err := admitRisks(records, now)
	if err != nil || len(registry) != 1 || registry[valid.ID] != valid {
		t.Fatalf("accepted admission = %#v, %v", registry, err)
	}
	records[0].Owner = "changed by caller"
	if registry[valid.ID].Owner != "maintainers" {
		t.Fatal("caller changed admitted registry")
	}
	registry[valid.ID] = risk{}
	again, err := admitRisks([]risk{valid}, now)
	if err != nil || again[valid.ID] != valid {
		t.Fatalf("registry reused across admissions: %#v, %v", again, err)
	}
}

func TestAdmitModulesPreservesScannerVerdictAndResidualConsistency(t *testing.T) {
	var decoded matrix
	if err := json.Unmarshal(testPassingMatrix(), &decoded); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	accepted := risk{ID: "SEC-1", Module: "github.com/acme/example", Severity: "medium", Status: "accepted", Evidence: "sha256:" + digest + ":security-matrix.json"}
	registry := map[string]risk{accepted.ID: accepted}
	for _, test := range []struct {
		name, category string
		change         func(*moduleRecord)
	}{
		{"valid pass", "", func(*moduleRecord) {}},
		{"failed scanner", "passing verdict has failed scanner", func(value *moduleRecord) { value.Scanners[0].Status = "failed" }},
		{"missing scanner", "passing verdict lacks a required scanner", func(value *moduleRecord) { value.Scanners = value.Scanners[1:] }},
		{"inapplicable scanner", "passing verdict requires passed scanners", func(value *moduleRecord) { value.Scanners[0].Status = "not-applicable" }},
		{"duplicate scanner", "module record has duplicate scanner", func(value *moduleRecord) { value.Scanners = append(value.Scanners, value.Scanners[0]) }},
		{"invalid scanner status", "module record has invalid scanner result", func(value *moduleRecord) { value.Scanners[0].Status = "pending" }},
		{"invalid scanner completion", "module record has invalid scanner completion", func(value *moduleRecord) { value.Scanners[0].CompletedAt = "tomorrow" }},
		{"invalid verdict", "module record has invalid release verdict", func(value *moduleRecord) { value.Verdict.Status = "ready" }},
		{"invalid verdict time", "module record has invalid release verdict time", func(value *moduleRecord) { value.Verdict.DecidedAt = "tomorrow" }},
		{"duplicate residual", "module record duplicates residual risk", func(value *moduleRecord) { value.Verdict.ResidualRisks = []string{"SEC-1", "SEC-1"} }},
		{"unknown residual", "module record references unknown residual risk", func(value *moduleRecord) { value.Verdict.ResidualRisks = []string{"SEC-2"} }},
		{"omitted accepted risk", "passing verdict omits an accepted risk", func(value *moduleRecord) { value.Verdict.ResidualRisks = nil }},
		{"blocked with failed scanner", "", func(value *moduleRecord) { value.Verdict.Status = "blocked"; value.Scanners[0].Status = "failed" }},
		{"retired and successor scanner", "module record has duplicate scanner", func(value *moduleRecord) {
			value.Revision = "f5c446ed762f5aeb75ab5b0c495cfe60e4b3e215"
			retired := value.Scanners[0]
			retired.Name = "staticcheck"
			value.Scanners = append(value.Scanners, retired)
		}},
		{"retired scanner at new revision", "module record uses a retired scanner name", func(value *moduleRecord) {
			for index := range value.Scanners {
				if value.Scanners[index].Name == "lint-floor" {
					value.Scanners[index].Name = "staticcheck"
				}
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := decoded.Modules[0]
			value.Scanners = append([]scanner(nil), value.Scanners...)
			value.Verdict.ResidualRisks = append([]string(nil), value.Verdict.ResidualRisks...)
			test.change(&value)
			before := registry[accepted.ID]
			err := admitModules([]moduleRecord{value}, registry, digest)
			if test.category == "" && err != nil || test.category != "" && (err == nil || err.Error() != test.category) {
				t.Fatalf("admitModules() = %v, want %q", err, test.category)
			}
			if registry[accepted.ID] != before || len(registry) != 1 {
				t.Fatal("module admission changed risk registry")
			}
		})
	}
	for _, test := range []struct{ name, severity, status, evidence, category string }{
		{"accepted high", "high", "accepted", accepted.Evidence, "passing verdict has unresolved critical or high risk"},
		{"open medium", "medium", "open", "", "residual risk must be accepted and module-owned"},
		{"different matrix", "medium", "accepted", "sha256:" + strings.Repeat("b", 64) + ":security-matrix.json", "resolved risk requires exact security matrix evidence"},
	} {
		t.Run(test.name, func(t *testing.T) {
			registered := accepted
			registered.Severity, registered.Status, registered.Evidence = test.severity, test.status, test.evidence
			if err := admitModules(decoded.Modules, map[string]risk{registered.ID: registered}, digest); err == nil || err.Error() != test.category {
				t.Fatalf("admitModules() = %v, want %q", err, test.category)
			}
		})
	}
}

func TestAdmitModulesInspectsOwnedRisksAcrossForeignEntries(t *testing.T) {
	var decoded matrix
	if err := json.Unmarshal(testPassingMatrix(), &decoded); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	foreign := risk{ID: "SEC-2", Module: "github.com/acme/other", Severity: "low", Status: "open"}
	for _, test := range []struct {
		name, category string
		owned          risk
		residual       []string
	}{
		{"unresolved owned high", "passing verdict has unresolved critical or high risk",
			risk{ID: "SEC-1", Module: "github.com/acme/example", Severity: "high", Status: "open"}, nil},
		{"wrong owned evidence", "resolved risk requires exact security matrix evidence",
			risk{ID: "SEC-1", Module: "github.com/acme/example", Severity: "medium", Status: "accepted",
				Evidence: "sha256:" + strings.Repeat("b", 64) + ":security-matrix.json"}, []string{"SEC-1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := decoded.Modules[0]
			value.Verdict.ResidualRisks = test.residual
			registry := map[string]risk{foreign.ID: foreign, test.owned.ID: test.owned}
			// Correct admission refuses on every map order. Repeated traversals
			// exercise foreign-first starts without relying on map insertion order.
			for attempt := range 256 {
				if err := admitModules([]moduleRecord{value}, registry, digest); err == nil || err.Error() != test.category {
					t.Fatalf("attempt %d: owned refusal=%v, want %q", attempt, err, test.category)
				}
			}
			if len(registry) != 2 || registry[foreign.ID] != foreign || registry[test.owned.ID] != test.owned {
				t.Fatal("module admission changed owned or foreign risk records")
			}
		})
	}
}
