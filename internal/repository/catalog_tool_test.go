package repository_test

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCurrentCatalogToolUnitTests runs the offline unit tests of the current
// catalog generator and freshness check, which use a fake module proxy.
func TestCurrentCatalogToolUnitTests(t *testing.T) {
	command := exec.CommandContext(t.Context(), "python3", "-B", filepath.Join(projectRoot(t), "tools/catalog/test_current.py"))
	if data, err := command.CombinedOutput(); err != nil {
		t.Fatalf("current catalog tool tests: %v: %s", err, data)
	}
}
