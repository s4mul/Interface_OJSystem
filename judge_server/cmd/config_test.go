package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSupervisorConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "oj-supervisor")
	if err := os.WriteFile(file, []byte("test fixture"), 0755); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveSupervisorPath(file)
	if err != nil || resolved != file {
		t.Fatalf("resolveSupervisorPath = %q, %v", resolved, err)
	}
	for _, invalid := range []string{filepath.Dir(file), file + ".missing"} {
		if _, err := resolveSupervisorPath(invalid); err == nil {
			t.Fatalf("accepted invalid supervisor %q", invalid)
		}
	}
}
