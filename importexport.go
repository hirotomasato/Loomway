package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"loomway-desktop/internal/ur"
)

// ImportCounts reports what a credential/state import did.
type ImportCounts struct {
	Added   int      `json:"added"`
	Skipped int      `json:"skipped"`
	Failed  int      `json:"failed"`
	Relays  int      `json:"relays"`
	Tokens  int      `json:"tokens"`
	Dir     string   `json:"dir"`
	Errors  []string `json:"errors"`
	Error   string   `json:"error,omitempty"`
}

func emptyCounts() ImportCounts {
	return ImportCounts{Dir: credsDir(), Errors: []string{}}
}

// importOneCreds writes one parsed creds document if it holds a usable key.
func importOneCreds(name string, b []byte, replace bool) (added, skipped, failed bool, errText string) {
	var c ur.Creds
	if err := json.Unmarshal(b, &c); err != nil {
		return false, false, true, name + ": not a creds file"
	}
	if c.APIKey == "" && c.URNKey == "" {
		return false, false, true, name + ": no urn_ key"
	}
	label := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(name), "creds-"), ".json")
	if label == "" || label == filepath.Base(name) {
		if c.NetworkName != "" {
			label = sanitizeLabel(c.NetworkName)
		} else {
			label = "acct"
		}
	}
	file := "creds-" + sanitizeLabel(label) + ".json"
	dst := filepath.Join(credsDir(), file)
	if _, err := os.Stat(dst); err == nil {
		if !replace {
			return false, true, false, ""
		}
	}
	if c.URNKey == "" {
		c.URNKey = c.APIKey
	}
	if c.APIKey == "" {
		c.APIKey = c.URNKey
	}
	if err := ur.SaveCreds(dst, &c); err != nil {
		return false, false, true, name + ": " + err.Error()
	}
	return true, false, false, ""
}

// importBundleBytes accepts a zip (creds + optional state/tokens) or a single
// creds JSON document.
func importBundleBytes(data []byte, replace bool) ImportCounts {
	res := emptyCounts()
	if err := ensureCredsDir(); err != nil {
		res.Error = "cannot create " + credsDir() + ": " + err.Error()
		return res
	}
	if len(data) >= 2 && data[0] == 'P' && data[1] == 'K' {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			res.Error = "unreadable zip: " + err.Error()
			return res
		}
		var stateRaw []byte
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				res.Failed++
				res.Errors = append(res.Errors, f.Name+": "+err.Error())
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, 8<<20))
			rc.Close()
			if err != nil {
				res.Failed++
				res.Errors = append(res.Errors, f.Name+": "+err.Error())
				continue
			}
			base := filepath.Base(f.Name)
			switch {
			case strings.HasPrefix(base, "creds-") && strings.HasSuffix(base, ".json"):
				a, s, fl, et := importOneCreds(base, b, replace)
				if a {
					res.Added++
				} else if s {
					res.Skipped++
				}
				if fl {
					res.Failed++
					res.Errors = append(res.Errors, et)
				}
			case base == "projects_state.json":
				stateRaw = b
			case base == "cf_tokens.json":
				if n, err := writeTokens(b); err != nil {
					res.Errors = append(res.Errors, "cf_tokens.json: "+err.Error())
				} else {
					res.Tokens = n
				}
			}
		}
		if len(stateRaw) > 0 {
			n, err := writeState(stateRaw)
			if err != nil {
				res.Errors = append(res.Errors, "projects_state.json: "+err.Error())
			} else {
				res.Relays = n
			}
		}
		return res
	}
	// single JSON document: either one creds file or a state map
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var cm map[string]json.RawMessage
		if json.Unmarshal(trimmed, &cm) == nil {
			// state file has project entries with host+uuid
			looksState := false
			for _, v := range cm {
				var e map[string]any
				if json.Unmarshal(v, &e) == nil {
					if _, ok := e["host"]; ok {
						if _, ok2 := e["uuid"]; ok2 {
							looksState = true
							break
						}
					}
				}
			}
			if looksState {
				n, err := writeState(trimmed)
				if err != nil {
					res.Error = err.Error()
					return res
				}
				res.Relays = n
				return res
			}
		}
		a, s, fl, et := importOneCreds("creds-json.json", trimmed, replace)
		if a {
			res.Added++
		}
		if s {
			res.Skipped++
		}
		if fl {
			res.Failed++
			res.Errors = append(res.Errors, et)
		}
		return res
	}
	res.Error = "unsupported file: expected a .zip bundle or a creds/state JSON"
	return res
}

// writeState saves projects_state.json to the first preferred state path.
func writeState(b []byte) (int, error) {
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return 0, fmt.Errorf("not valid JSON")
	}
	dst := filepath.Join(stateDir(), "projects_state.json")
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return 0, err
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return 0, err
	}
	return len(raw), nil
}

func stateDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".loomway")
}

// writeTokens stores Cloudflare tokens (account_id -> token) in ~/.ur/cf_tokens.json.
func writeTokens(b []byte) (int, error) {
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return 0, fmt.Errorf("expected {account_id: token}")
	}
	dst := filepath.Join(credsDir(), "cf_tokens.json")
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return 0, err
	}
	_ = os.Chmod(dst, 0o600)
	return len(m), nil
}

// ImportCredsData imports a bundle from a base64 string (for drag & drop).
func (a *App) ImportCredsData(b64 string, replace bool) ImportCounts {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		res := emptyCounts()
		res.Error = "bad base64 data"
		return res
	}
	return importBundleBytes(data, replace)
}

// ImportCredsFile opens a file picker and imports the chosen bundle.
func (a *App) ImportCredsFile(replace bool) ImportCounts {
	if a.ctx == nil {
		res := emptyCounts()
		res.Error = "no window context"
		return res
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Import Loomway accounts",
		Filters: []runtime.FileFilter{
			{DisplayName: "Loomway bundle (*.zip, *.json)", Pattern: "*.zip;*.json"},
		},
	})
	if err != nil || path == "" {
		res := emptyCounts()
		res.Error = "cancelled"
		return res
	}
	b, err := os.ReadFile(path)
	if err != nil {
		res := emptyCounts()
		res.Error = err.Error()
		return res
	}
	return importBundleBytes(b, replace)
}

// ImportCredsPath imports a bundle from a known path (CLI/tests).
func (a *App) ImportCredsPath(path string, replace bool) ImportCounts {
	b, err := os.ReadFile(path)
	if err != nil {
		res := emptyCounts()
		res.Error = err.Error()
		return res
	}
	return importBundleBytes(b, replace)
}

// ExportResult describes a written export bundle.
type ExportResult struct {
	Path  string `json:"path,omitempty"`
	Files int    `json:"files"`
	Error string `json:"error,omitempty"`
}

// ExportCreds writes every creds file (optionally with state and tokens) to a
// zip in ~/.loomway/exports and returns its path.
func (a *App) ExportCreds(withState, withTokens bool) ExportResult {
	out := ExportResult{}
	dir := filepath.Join(stateDir(), "exports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		out.Error = err.Error()
		return out
	}
	name := "loomway-accounts-" + time.Now().Format("20060102-150405") + ".zip"
	dst := filepath.Join(dir, name)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	add := func(path, arc string) error {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		w, err := zw.Create(arc)
		if err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		out.Files++
		return nil
	}

	entries, _ := os.ReadDir(credsDir())
	names := []string{}
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, "creds-") && strings.HasSuffix(n, ".json") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		_ = add(filepath.Join(credsDir(), n), "creds/"+n)
	}
	if withState {
		for _, p := range stateCandidates() {
			if _, err := os.Stat(p); err == nil {
				_ = add(p, "projects_state.json")
				break
			}
		}
	}
	if withTokens {
		_ = add(filepath.Join(credsDir(), "cf_tokens.json"), "cf_tokens.json")
	}
	if err := zw.Close(); err != nil {
		out.Error = err.Error()
		return out
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
		out.Error = err.Error()
		return out
	}
	out.Path = dst
	return out
}

// OpenPath opens a folder or file in the OS file manager.
func (a *App) OpenPath(path string) string {
	if path == "" {
		return "empty path"
	}
	if err := openInFileManager(path); err != nil {
		return err.Error()
	}
	return ""
}
