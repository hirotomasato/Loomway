// Package cf is the Cloudflare REST client: token verify, Pages deploy, KV, domains.
package cf

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const apiBase = "https://api.cloudflare.com/client/v4"

var client = &http.Client{Timeout: 45 * time.Second}

// Error carries an HTTP status and Cloudflare error code.
type Error struct {
	Status int
	Code   int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func friendlyError(status int, payload map[string]any) *Error {
	msg := fmt.Sprintf("Cloudflare API returned HTTP %d", status)
	code := 0
	if errs, ok := payload["errors"].([]any); ok && len(errs) > 0 {
		if e0, ok := errs[0].(map[string]any); ok {
			if c, ok := e0["code"].(float64); ok {
				code = int(c)
			}
			if m, ok := e0["message"].(string); ok && m != "" {
				switch code {
				case 8000007:
					msg = "A Pages project with this name already exists. Pick another name or restore the existing project."
				case 8000015:
					msg = "This custom domain is already bound to this or another Pages project."
				default:
					msg = "Cloudflare API error: " + m
				}
			}
		}
	}
	if status == 401 || status == 403 {
		msg = "Cloudflare permission denied or invalid token. Check account-level Pages, Workers KV and Account Settings permissions."
	}
	return &Error{Status: status, Code: code, Msg: msg}
}

func request(method, path, token string, jsonBody any, rawBody []byte, contentType string) (map[string]any, error) {
	var rd io.Reader
	if jsonBody != nil {
		b, _ := json.Marshal(jsonBody)
		rd = bytes.NewReader(b)
		contentType = "application/json"
	} else if rawBody != nil {
		rd = bytes.NewReader(rawBody)
	}
	req, err := http.NewRequest(method, apiBase+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "Loomway/1.0")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &Error{Status: 502, Msg: "Cannot reach the Cloudflare API. Check your network."}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		if resp.StatusCode >= 400 {
			return nil, &Error{Status: resp.StatusCode, Msg: fmt.Sprintf("Cloudflare API returned HTTP %d", resp.StatusCode)}
		}
		return nil, fmt.Errorf("invalid Cloudflare response")
	}
	if success, ok := out["success"].(bool); ok && !success {
		return nil, friendlyError(resp.StatusCode, out)
	}
	if resp.StatusCode >= 400 {
		return nil, friendlyError(resp.StatusCode, out)
	}
	return out, nil
}

// TokenInfo is the verify result shown on the token page.
type TokenInfo struct {
	OK            bool      `json:"ok"`
	TokenStatus   string    `json:"token_status"`
	Accounts      []Account `json:"accounts"`
	DefaultAcct   string    `json:"default_account_id"`
	HasDNSPerm    bool      `json:"has_dns_permission"`
	Zones         []Zone    `json:"zones"`
	ExistingCount int       `json:"existing_projects_count"`
}

type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{20,}$`)

// VerifyToken checks the Cloudflare token and returns accounts and zones.
func VerifyToken(token string) (*TokenInfo, error) {
	token = strings.TrimSpace(token)
	if !tokenRe.MatchString(token) {
		return nil, &Error{Status: 400, Msg: "The API token format looks wrong. Copy the whole token."}
	}
	info := &TokenInfo{OK: true, TokenStatus: "unknown"}

	if r, err := request("GET", "/user/tokens/verify", token, nil, nil, ""); err == nil {
		if res, ok := r["result"].(map[string]any); ok {
			if s, _ := res["status"].(string); s != "" {
				info.TokenStatus = s
			}
		}
	}

	acctRes, err := request("GET", "/accounts?per_page=50", token, nil, nil, "")
	if err != nil {
		return nil, err
	}
	for _, it := range asList(acctRes["result"]) {
		d := asMap(it)
		if d == nil {
			continue
		}
		info.Accounts = append(info.Accounts, Account{ID: str(d["id"]), Name: str(d["name"])})
	}
	if len(info.Accounts) == 0 {
		return nil, &Error{Status: 403, Msg: "Cannot read the Cloudflare account list. Use an Account token with Account Settings: Read."}
	}
	info.DefaultAcct = info.Accounts[0].ID

	if zr, err := request("GET", "/zones?per_page=50", token, nil, nil, ""); err == nil {
		info.HasDNSPerm = true
		for _, it := range asList(zr["result"]) {
			d := asMap(it)
			if d != nil {
				info.Zones = append(info.Zones, Zone{ID: str(d["id"]), Name: str(d["name"]), Status: str(d["status"])})
			}
		}
	}

	if pr, err := request("GET", "/accounts/"+info.DefaultAcct+"/pages/projects", token, nil, nil, ""); err == nil {
		info.ExistingCount = len(asList(pr["result"]))
	}
	return info, nil
}

// ---------- helpers ----------

func asList(v any) []any         { l, _ := v.([]any); return l }
func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func str(v any) string           { s, _ := v.(string); return s }
func num(v any) int              { f, _ := v.(float64); return int(f) }
func fl(v any) float64           { f, _ := v.(float64); return f }

// ---------- KV ----------

func ensureKV(token, accountID, title string) (string, error) {
	r, err := request("POST", "/accounts/"+accountID+"/storage/kv/namespaces", token, map[string]any{"title": title}, nil, "")
	if err == nil {
		if res := asMap(r["result"]); res != nil {
			if id := str(res["id"]); id != "" {
				return id, nil
			}
		}
	}
	// list & match by title
	lr, err2 := request("GET", "/accounts/"+accountID+"/storage/kv/namespaces?per_page=100", token, nil, nil, "")
	if err2 != nil {
		if err != nil {
			return "", err
		}
		return "", err2
	}
	for _, it := range asList(lr["result"]) {
		d := asMap(it)
		if d != nil && d["title"] == title {
			return str(d["id"]), nil
		}
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("failed to create Workers KV namespace %s", title)
}

func kvPutJSON(token, accountID, kvID, key string, value any) error {
	b, _ := json.Marshal(value)
	_, err := request("PUT", "/accounts/"+accountID+"/storage/kv/namespaces/"+kvID+"/values/"+url.PathEscape(key), token, nil, b, "application/json")
	return err
}

func kvGetJSON(token, accountID, kvID, key string) (map[string]any, error) {
	req, err := http.NewRequest("GET", apiBase+"/accounts/"+accountID+"/storage/kv/namespaces/"+kvID+"/values/"+url.PathEscape(key), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "Loomway/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, &Error{Status: resp.StatusCode, Msg: "KV read failed"}
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------- worker rendering ----------

func jsEscape(v string) string {
	v = strings.ReplaceAll(v, "\\", "\\\\")
	v = strings.ReplaceAll(v, "'", "\\'")
	v = strings.ReplaceAll(v, "\n", "\\n")
	v = strings.ReplaceAll(v, "\r", "")
	return v
}

// RenderWorker fills the embedded worker template.
func RenderWorker(userUUID, proxyIP, outboundProxy, wsPath, adminPassword, nodePrefix, fingerprint string) []byte {
	s := string(workerTemplate)
	s = strings.ReplaceAll(s, "__LOOMWAY_UUID__", jsEscape(userUUID))
	s = strings.ReplaceAll(s, "__LOOMWAY_PROXYIP__", jsEscape(proxyIP))
	s = strings.ReplaceAll(s, "__LOOMWAY_OUTBOUND_PROXY__", jsEscape(outboundProxy))
	s = strings.ReplaceAll(s, "__LOOMWAY_WS_PATH__", jsEscape(wsPath))
	s = strings.ReplaceAll(s, "__LOOMWAY_ADMIN_PASSWORD__", jsEscape(adminPassword))
	s = strings.ReplaceAll(s, "__LOOMWAY_NODE_PREFIX__", jsEscape(nodePrefix))
	s = strings.ReplaceAll(s, "__LOOMWAY_FINGERPRINT__", jsEscape(fingerprint))
	return []byte(s)
}

func multipartBody(fields map[string]string, fileName, fileContentType string, fileData []byte) (string, []byte) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		_ = w.WriteField(k, fields[k])
	}
	fw, _ := w.CreateFormFile("_worker.js", fileName)
	_, _ = fw.Write(fileData)
	_ = w.Close()
	_ = fileContentType
	return w.FormDataContentType(), buf.Bytes()
}

// ---------- project naming (ordered, no random suffix) ----------

// ExistingProjects lists project names on the account (all pages).
func ExistingProjects(token, accountID string) ([]string, error) {
	var names []string
	for page := 1; page <= 6; page++ {
		r, err := request("GET", fmt.Sprintf("/accounts/%s/pages/projects?page=%d", accountID, page), token, nil, nil, "")
		if err != nil {
			return nil, err
		}
		list := asList(r["result"])
		for _, it := range list {
			if d := asMap(it); d != nil {
				if n := str(d["name"]); n != "" {
					names = append(names, n)
				}
			}
		}
		if len(list) == 0 {
			break
		}
	}
	return names, nil
}

// NextProjectName returns <prefix><n> where n is the next free number.
func NextProjectName(existing []string, prefix string) string {
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `(\d+)$`)
	max := 0
	for _, n := range existing {
		if m := re.FindStringSubmatch(n); m != nil {
			var v int
			fmt.Sscanf(m[1], "%d", &v)
			if v > max {
				max = v
			}
		}
	}
	return fmt.Sprintf("%s%d", prefix, max+1)
}

// ---------- custom domain ----------

var freeSecondLevel = map[string]bool{
	"ccwu.cc": true, "cc.cd": true, "us.ci": true, "de5.net": true, "us.kg": true, "dpdns.org": true,
}

// NormalizeBindHostname keeps a hostname as-is, or adds "node." for a bare apex.
func NormalizeBindHostname(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(raw))
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimSuffix(host, "/")
	if strings.Contains(host, "/") || strings.Contains(host, " ") {
		return "", fmt.Errorf("invalid hostname: %s", raw)
	}
	parts := strings.Split(host, ".")
	if len(parts) == 2 {
		return "node." + host, nil
	}
	if len(parts) == 3 && freeSecondLevel[strings.Join(parts[1:], ".")] {
		return "node." + host, nil
	}
	return host, nil
}

// BindCustomDomain finds the zone, upserts the proxied CNAME to the real pages.dev
// subdomain and attaches the custom domain to the Pages project.
func BindCustomDomain(token, accountID, projectName, domain, kvID string) (map[string]any, error) {
	host, err := NormalizeBindHostname(domain)
	if err != nil {
		return nil, err
	}
	// zone lookup
	zr, err := request("GET", "/zones?per_page=50", token, nil, nil, "")
	if err != nil {
		return nil, err
	}
	var zoneID, zoneName string
	bestLen := -1
	for _, it := range asList(zr["result"]) {
		z := asMap(it)
		if z == nil {
			continue
		}
		zn := strings.ToLower(strsTrimDot(str(z["name"])))
		if zn == "" {
			continue
		}
		if host == zn || strings.HasSuffix(host, "."+zn) {
			if len(zn) > bestLen {
				bestLen = len(zn)
				zoneID, zoneName = str(z["id"]), zn
			}
		}
	}
	if zoneID == "" {
		return nil, &Error{Status: 400, Msg: "No hosted zone in this account matches " + host + ". Add the domain to Cloudflare first."}
	}
	// real pages.dev subdomain (can carry a suffix)
	pagesTarget := projectName + ".pages.dev"
	if pr, err := request("GET", "/accounts/"+accountID+"/pages/projects/"+projectName, token, nil, nil, ""); err == nil {
		if res := asMap(pr["result"]); res != nil {
			if sd := str(res["subdomain"]); sd != "" {
				pagesTarget = sd
			}
		}
	}
	// upsert CNAME
	cname := map[string]any{"type": "CNAME", "name": host, "content": pagesTarget, "ttl": 1, "proxied": true}
	rr, err := request("GET", "/zones/"+zoneID+"/dns_records?name="+url.QueryEscape(host), token, nil, nil, "")
	if err != nil {
		return nil, err
	}
	records := asList(rr["result"])
	if len(records) > 0 {
		rid := str(asMap(records[0])["id"])
		if _, err := request("PUT", "/zones/"+zoneID+"/dns_records/"+rid, token, cname, nil, ""); err != nil {
			return nil, err
		}
	} else {
		if _, err := request("POST", "/zones/"+zoneID+"/dns_records", token, cname, nil, ""); err != nil {
			return nil, err
		}
	}
	// attach to Pages project
	_, attachErr := request("POST", "/accounts/"+accountID+"/pages/projects/"+projectName+"/domains", token, map[string]any{"name": host}, nil, "")
	status := "active"
	if attachErr != nil {
		status = "pending"
	}
	if kvID != "" {
		if meta, err := kvGetJSON(token, accountID, kvID, "meta"); err == nil && meta != nil {
			meta["custom_domain"] = host
			_ = kvPutJSON(token, accountID, kvID, "meta", meta)
		}
	}
	return map[string]any{"ok": true, "hostname": host, "pages_target": pagesTarget, "zone_name": zoneName, "status": status}, nil
}

func strsTrimDot(s string) string { return strings.TrimRight(strings.TrimSpace(s), ".") }

// ---------- deploy ----------

// DeployOptions configures a Pages deployment.
type DeployOptions struct {
	Token        string
	AccountID    string
	ProjectName  string
	UUID         string
	AdminPwd     string
	WSPath       string
	ProxyIP      string
	OutboundURI  string
	CustomDomain string
	NodePrefix   string
	Fingerprint  string
}

// DeployResult is what the app shows after a deploy.
type DeployResult struct {
	OK            bool   `json:"ok"`
	AccountID     string `json:"account_id"`
	ProjectName   string `json:"project_name"`
	KVNamespaceID string `json:"kv_namespace_id"`
	PagesHost     string `json:"pages_host"`
	ActiveHost    string `json:"active_host"`
	UUID          string `json:"uuid"`
	AdminPassword string `json:"admin_password"`
	WSPath        string `json:"ws_path"`
	Fingerprint   string `json:"fingerprint"`
	ExitIP        string `json:"exit_ip,omitempty"`
	CustomDomain  any    `json:"custom_domain_result,omitempty"`
	OutboundProxy string `json:"outbound_proxy,omitempty"`
	NodeKey       string `json:"node_key,omitempty"`
}

func generatePassword(n int) string {
	const alpha = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		rr := make([]byte, 1)
		_, _ = rand.Read(rr)
		b[i] = alpha[int(rr[0])%len(alpha)]
	}
	return string(b)
}

func sanitizeProjectName(name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		return "loomway-" + hex.EncodeToString(b), nil
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,57}[a-z0-9]$`).MatchString(name) {
		return "", &Error{Status: 400, Msg: "Project names allow lowercase letters, digits and hyphens (3 to 58 characters)."}
	}
	return name, nil
}

// Deploy creates or updates the Pages project and uploads the worker.
func Deploy(o DeployOptions) (*DeployResult, error) {
	o.Token = strings.TrimSpace(o.Token)
	if o.AccountID == "" {
		return nil, &Error{Status: 400, Msg: "Cloudflare account ID is missing."}
	}
	projName, err := sanitizeProjectName(o.ProjectName)
	if err != nil {
		return nil, err
	}
	uuid := o.UUID
	if uuid == "" {
		uuid = newUUID()
	}
	pwd := o.AdminPwd
	if pwd == "" {
		pwd = generatePassword(12)
	}
	wsPath := o.WSPath
	if wsPath == "" {
		wsPath = "/"
	}
	fp := o.Fingerprint
	if fp == "" {
		fp = "chrome"
	}
	nodePrefix := o.NodePrefix
	if nodePrefix == "" {
		nodePrefix = "Loomway"
	}

	kvID, err := ensureKV(o.Token, o.AccountID, projName+"-kv")
	if err != nil {
		return nil, err
	}
	meta := map[string]any{
		"project_name": projName, "uuid": uuid, "admin_password": pwd,
		"ws_path": wsPath, "proxy_ip": o.ProxyIP, "outbound_proxy": o.OutboundURI,
		"node_prefix": nodePrefix, "fingerprint": fp, "custom_domain": "",
		"created_at": time.Now().UTC().Format(time.RFC3339),
	}
	if err := kvPutJSON(o.Token, o.AccountID, kvID, "meta", meta); err != nil {
		return nil, err
	}

	prodConfig := map[string]any{
		"compatibility_date": "2024-09-23",
		"env_vars": map[string]any{
			"UUID":           map[string]any{"type": "plain_text", "value": uuid},
			"ADMIN_PASSWORD": map[string]any{"type": "secret_text", "value": pwd},
			"PROXYIP":        map[string]any{"type": "plain_text", "value": o.ProxyIP},
			"OUTBOUND_PROXY": map[string]any{"type": "secret_text", "value": o.OutboundURI},
			"WS_PATH":        map[string]any{"type": "plain_text", "value": wsPath},
			"FINGERPRINT":    map[string]any{"type": "plain_text", "value": fp},
		},
		"kv_namespaces": map[string]any{"KV": map[string]any{"namespace_id": kvID}},
	}
	pagesHost := projName + ".pages.dev"
	_, err = request("POST", "/accounts/"+o.AccountID+"/pages/projects", o.Token, map[string]any{
		"name": projName, "production_branch": "main",
		"deployment_configs": map[string]any{"production": prodConfig, "preview": prodConfig},
	}, nil, "")
	if err != nil {
		if ce, ok := err.(*Error); ok && (ce.Code == 8000007 || strings.Contains(strings.ToLower(ce.Msg), "already exists") || strings.Contains(strings.ToLower(ce.Msg), "limit of projects")) {
			// existing project (limit-of-projects shows when the project name exists at the cap)
			patchRes, perr := request("PATCH", "/accounts/"+o.AccountID+"/pages/projects/"+projName, o.Token, map[string]any{
				"deployment_configs": map[string]any{"production": prodConfig, "preview": prodConfig},
			}, nil, "")
			if perr != nil {
				return nil, err
			}
			if res := asMap(patchRes["result"]); res != nil {
				if sd := str(res["subdomain"]); sd != "" {
					pagesHost = sd
				}
			}
		} else {
			return nil, err
		}
	}

	// upload token
	tokRes, err := request("GET", "/accounts/"+o.AccountID+"/pages/projects/"+projName+"/upload-token", o.Token, nil, nil, "")
	if err != nil {
		return nil, err
	}
	jwt := str(asMap(tokRes["result"])["jwt"])
	if jwt == "" {
		return nil, &Error{Status: 502, Msg: "Failed to obtain the Pages upload token."}
	}
	robots := []byte("User-agent: *\nDisallow: /\n")
	sum := md5.Sum(robots)
	assetHash := hex.EncodeToString(sum[:])
	_, _ = request("POST", "/pages/assets/upload", jwt, []map[string]any{{
		"key": assetHash, "value": base64.StdEncoding.EncodeToString(robots),
		"metadata": map[string]any{"contentType": "text/plain; charset=utf-8"}, "base64": true,
	}}, nil, "")
	_, _ = request("POST", "/pages/assets/upsert-hashes", jwt, map[string]any{"hashes": []string{assetHash}}, nil, "")

	worker := RenderWorker(uuid, o.ProxyIP, o.OutboundURI, wsPath, pwd, nodePrefix, fp)
	manifest, _ := json.Marshal(map[string]string{"/robots.txt": assetHash})
	ctype, body := multipartBody(map[string]string{"manifest": string(manifest), "branch": "main"}, "_worker.js", "application/javascript", worker)
	if _, err := request("POST", "/accounts/"+o.AccountID+"/pages/projects/"+projName+"/deployments", o.Token, nil, body, ctype); err != nil {
		return nil, err
	}
	// read the actual subdomain (may carry a suffix)
	if pr, err := request("GET", "/accounts/"+o.AccountID+"/pages/projects/"+projName, o.Token, nil, nil, ""); err == nil {
		if res := asMap(pr["result"]); res != nil {
			if sd := str(res["subdomain"]); sd != "" {
				pagesHost = sd
			}
		}
	}

	activeHost := pagesHost
	var domainRes any
	if strings.TrimSpace(o.CustomDomain) != "" {
		dr, derr := BindCustomDomain(o.Token, o.AccountID, projName, o.CustomDomain, kvID)
		if derr != nil {
			domainRes = map[string]any{"ok": false, "error": derr.Error(), "hostname": o.CustomDomain}
		} else {
			domainRes = dr
			activeHost = str(dr["hostname"])
		}
	}
	return &DeployResult{
		OK: true, AccountID: o.AccountID, ProjectName: projName, KVNamespaceID: kvID,
		PagesHost: pagesHost, ActiveHost: activeHost, UUID: uuid, AdminPassword: pwd,
		WSPath: wsPath, Fingerprint: fp, ExitIP: "", CustomDomain: domainRes,
		OutboundProxy: o.OutboundURI, NodeKey: projName,
	}, nil
}

// UpdateKVOutbound hot-writes outbound_proxy into KV meta (no redeploy).
func UpdateKVOutbound(token, accountID, projectName, kvID, outbound string) error {
	if kvID == "" {
		kvID = projectName + "-kv"
	}
	// find namespace by title when id is not supplied
	if !strings.Contains(kvID, "") || len(kvID) < 20 {
		r, err := request("GET", "/accounts/"+accountID+"/storage/kv/namespaces?per_page=100", token, nil, nil, "")
		if err != nil {
			return err
		}
		found := ""
		for _, it := range asList(r["result"]) {
			d := asMap(it)
			if d != nil && d["title"] == kvID {
				found = str(d["id"])
				break
			}
		}
		if found != "" {
			kvID = found
		}
	}
	meta, err := kvGetJSON(token, accountID, kvID, "meta")
	if err != nil {
		return err
	}
	meta["outbound_proxy"] = outbound
	return kvPutJSON(token, accountID, kvID, "meta", meta)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

var _ = tls.VersionTLS12
var _ = os.Getenv
