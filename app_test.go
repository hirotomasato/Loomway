package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAddKeysAndList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	res := a.AddKeys("one|urn_test_key_one\nurn_test_key_two\nbad_line\n")
	if res.Added != 2 {
		t.Fatalf("expected 2 added, got %d", res.Added)
	}
	if len(res.Failed) != 1 {
		t.Fatalf("expected 1 failed, got %v", res.Failed)
	}
	rows := a.ListAccounts()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if _, err := os.Stat(filepath.Join(home, ".ur", "creds-one.json")); err != nil {
		t.Fatalf("creds file missing: %v", err)
	}
	// duplicate label gets a suffix
	res2 := a.AddKeys("one|urn_test_key_three\n")
	if res2.Added != 1 {
		t.Fatalf("expected third key added, got %d", res2.Added)
	}
	rows = a.ListAccounts()
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
}
