package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddKeysBOMAndFailures(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := NewApp()
	raw := "\ufeffboom|urn_key_one\r\nnot_a_key\r\nurn_key_two\n"
	res := a.AddKeys(raw)
	if res.Added != 2 {
		t.Fatalf("added=%d want 2 (%+v)", res.Added, res)
	}
	if len(res.Failures) != 1 || !strings.Contains(res.Failures[0], "urn_ prefix") {
		t.Fatalf("failures=%v", res.Failures)
	}
	if res.Dir == "" {
		t.Fatal("dir missing")
	}
	if _, err := os.Stat(filepath.Join(home, ".ur", "creds-boom.json")); err != nil {
		t.Fatalf("creds file: %v", err)
	}
}

func TestDeleteAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("UR_STATE_DIR", filepath.Join(home, ".loomway"))
	a := NewApp()
	a.AddKeys("x|urn_key_x\n")
	rows := a.ListAccounts()
	if len(rows) != 1 {
		t.Fatalf("rows=%d", len(rows))
	}
	res := a.DeleteAccount(rows[0].File)
	if res.Error != "" || res.Added != 1 {
		t.Fatalf("delete failed: %+v", res)
	}
	if got := a.ListAccounts(); len(got) != 0 {
		t.Fatalf("rows after delete=%d", len(got))
	}
}
