package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunFlagValidation(t *testing.T) {
	if err := run([]string{"--port", "70000", "--no-open"}); err == nil {
		t.Fatalf("expected error for invalid port")
	}

	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	if err := run([]string{"--dir", missingDir, "--no-open"}); err == nil {
		t.Fatalf("expected error for missing directory")
	}

	filePath := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"--dir", filePath, "--no-open"}); err == nil {
		t.Fatalf("expected error when --dir points to a file")
	}

	if err := run([]string{"--version"}); err != nil {
		t.Fatalf("--version unexpected error: %v", err)
	}
}
