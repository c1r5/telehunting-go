package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	const key = "TGHUNT_DOTENV_PROBE"
	previous, existed := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if existed {
			os.Setenv(key, previous)
			return
		}
		os.Unsetenv(key)
	})

	if err := loadDotEnv(); err != nil {
		t.Fatalf("ausente: %v", err)
	}
	if value, ok := os.LookupEnv(key); ok {
		t.Fatalf("ausente: %s=%q", key, value)
	}

	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(key+"=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadDotEnv(); err != nil {
		t.Fatalf("presente: %v", err)
	}
	got, ok := os.LookupEnv(key)
	if !ok {
		t.Fatalf("presente: %s ausente", key)
	}
	if got != "from-file" {
		t.Fatalf("presente: %s=%q", key, got)
	}
}
