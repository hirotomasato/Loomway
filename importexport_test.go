package main

import (
	"os"
	"path/filepath"
	"testing"

	"loomway-desktop/internal/ur"
)

func TestExportImportRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LOOMWAY_STATE", "")
	if err := os.MkdirAll(filepath.Join(home, ".ur"), 0o700); err != nil {
		t.Fatal(err)
	}
	// two creds files
	c1 := &ur.Creds{APIKey: "urn_test_one", URNKey: "urn_test_one", NetworkName: "alpha"}
	tier := "treasure"
	c1.Winner = &ur.Winner{Country: "JP", ExitIP: "1.2.3.4", Tier: &tier}
	if err := ur.SaveCreds(filepath.Join(home, ".ur", "creds-alpha.json"), c1); err != nil {
		t.Fatal(err)
	}
	c2 := &ur.Creds{APIKey: "urn_test_two", URNKey: "urn_test_two", NetworkName: "beta"}
	if err := ur.SaveCreds(filepath.Join(home, ".ur", "creds-beta.json"), c2); err != nil {
		t.Fatal(err)
	}
	// tokens
	if err := os.WriteFile(filepath.Join(home, ".ur", "cf_tokens.json"), []byte(`{"acct1":"tok1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// state
	if err := os.MkdirAll(filepath.Join(home, ".loomway"), 0o700); err != nil {
		t.Fatal(err)
	}
	state := `{"us5":{"host":"us5.example.id","uuid":"11111111-1111-1111-1111-111111111111","exit_ip":"1.2.3.4","tier":"treasure","country":"JP"}}`
	if err := os.WriteFile(filepath.Join(home, ".loomway", "projects_state.json"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	exp := a.ExportCreds(true, true)
	if exp.Error != "" {
		t.Fatalf("export error: %s", exp.Error)
	}
	if exp.Files != 4 {
		t.Fatalf("expected 4 files in bundle, got %d", exp.Files)
	}

	// wipe target dirs, then import
	os.RemoveAll(filepath.Join(home, ".ur"))
	os.RemoveAll(filepath.Join(home, ".loomway", "projects_state.json"))
	res := a.ImportCredsPath(exp.Path, false)
	if res.Error != "" {
		t.Fatalf("import error: %s", res.Error)
	}
	if res.Added != 2 {
		t.Fatalf("expected 2 creds added, got %d (errs %v)", res.Added, res.Errors)
	}
	if res.Relays != 1 {
		t.Fatalf("expected 1 relay, got %d", res.Relays)
	}
	if res.Tokens != 1 {
		t.Fatalf("expected 1 token, got %d", res.Tokens)
	}

	rows := a.ListAccounts()
	if len(rows) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(rows))
	}
	relays := a.ListRelays()
	if len(relays) != 1 || relays[0].Project != "us5" {
		t.Fatalf("relays: %+v", relays)
	}

	// skip existing by default
	res2 := a.ImportCredsPath(exp.Path, false)
	if res2.Added != 0 || res2.Skipped != 2 {
		t.Fatalf("expected skip, got %+v", res2)
	}
	// replace when asked
	res3 := a.ImportCredsPath(exp.Path, true)
	if res3.Added != 2 {
		t.Fatalf("expected replace adds 2, got %+v", res3)
	}
}
