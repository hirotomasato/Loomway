package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"loomway-desktop/internal/cf"
	"loomway-desktop/internal/connect"
	"loomway-desktop/internal/sub"
	"loomway-desktop/internal/ur"
)

// App is the Wails binding object. Every exported method is callable from the UI.
type App struct {
	ctx     context.Context
	connect *connect.Manager
	ap      autoPatrol

	bindMu     sync.Mutex
	bindCancel map[string]context.CancelFunc
}

func NewApp() *App {
	return &App{connect: connect.NewManager(), bindCancel: map[string]context.CancelFunc{}}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// ---------- filesystem paths ----------

func credsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ur")
}

func ensureCredsDir() error {
	return os.MkdirAll(credsDir(), 0o700)
}

// ---------- accounts ----------

// AccountRow is the table row for the Accounts page.
type AccountRow struct {
	Label   string `json:"label"`
	File    string `json:"file"`
	Country string `json:"country"`
	ExitIP  string `json:"exit_ip"`
	Tier    string `json:"tier"`
	ISP     string `json:"isp"`
	Status  string `json:"status"`
}

// ListAccounts scans ~/.ur/creds-*.json and returns a row per file.
func (a *App) ListAccounts() []AccountRow {
	ensureCredsDir()
	entries, err := os.ReadDir(credsDir())
	if err != nil {
		return []AccountRow{}
	}
	rows := []AccountRow{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "creds-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(credsDir(), name)
		c, err := ur.LoadCreds(path)
		if err != nil {
			continue
		}
		row := AccountRow{Label: strings.TrimSuffix(strings.TrimPrefix(name, "creds-"), ".json"), File: path}
		if c.NetworkName != "" {
			row.Label = c.NetworkName
		}
		if c.Winner != nil {
			row.Country = c.Winner.Country
			row.ExitIP = c.Winner.ExitIP
			if c.Winner.Tier != nil {
				row.Tier = *c.Winner.Tier
			}
			if c.Winner.Screen != nil && c.Winner.Screen.IPAPI != nil {
				if s, ok := c.Winner.Screen.IPAPI["isp"].(string); ok {
					row.ISP = s
				}
			}
			row.Status = "PINNED"
		} else {
			row.Status = "NO_WINNER"
		}
		rows = append(rows, row)
	}
	return rows
}

// AddKeysResult is returned by AddKeys.
type AddKeysResult struct {
	Added    int      `json:"added"`
	Failed   []string `json:"failed"`
	Total    int      `json:"total"`
	Dir      string   `json:"dir"`
	Error    string   `json:"error,omitempty"`
	Failures []string `json:"failures,omitempty"`
}

// AddKeys bulk-imports URnetwork keys (one per line). Each line may be
// "label|urn_key" or just the key. One creds file per key is written (mode 600).
func (a *App) AddKeys(raw string) AddKeysResult {
	res := AddKeysResult{Dir: credsDir(), Failed: []string{}, Failures: []string{}}
	if err := ensureCredsDir(); err != nil {
		res.Error = "cannot create " + credsDir() + ": " + err.Error()
		return res
	}
	raw = strings.TrimPrefix(raw, "\ufeff")
	lines := strings.Split(raw, "\n")
	existing := map[string]bool{}
	if ents, err := os.ReadDir(credsDir()); err == nil {
		for _, e := range ents {
			existing[e.Name()] = true
		}
	}
	valid := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		label, key := "", line
		if i := strings.Index(line, "|"); i >= 0 {
			label = strings.TrimSpace(line[:i])
			key = strings.TrimSpace(line[i+1:])
		}
		if !strings.HasPrefix(key, "urn_") {
			res.Failed = append(res.Failed, line)
			res.Failures = append(res.Failures, "no urn_ prefix: "+maskKey(line))
			continue
		}
		valid++
		if label == "" {
			label = fmt.Sprintf("acct-%02d", valid)
		}
		file := "creds-" + sanitizeLabel(label) + ".json"
		for n := 2; existing[file]; n++ {
			file = fmt.Sprintf("creds-%s-%d.json", sanitizeLabel(label), n)
		}
		path := filepath.Join(credsDir(), file)
		c := &ur.Creds{APIKey: key, URNKey: key, NetworkName: label}
		if err := ur.SaveCreds(path, c); err != nil {
			res.Failed = append(res.Failed, line)
			res.Failures = append(res.Failures, file+": "+err.Error())
			continue
		}
		existing[file] = true
		res.Added++
	}
	res.Total = res.Added + len(res.Failed)
	return res
}

func maskKey(s string) string {
	if len(s) <= 8 {
		return "***"
	}
	return s[:8] + "…"
}

func sanitizeLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == '-' || r == '_' || r == ' ' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "acct"
	}
	return out
}

// ValidateAccount checks the UR key against /network/proxies.
type ValidateResult struct {
	OK      bool   `json:"ok"`
	Clients int    `json:"clients"`
	Error   string `json:"error,omitempty"`
}

// ValidateAccount verifies one creds file.
func (a *App) ValidateAccount(file string) ValidateResult {
	ok, n, err := ur.Validate(file)
	out := ValidateResult{OK: ok, Clients: n}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// DeleteAccount removes one creds file (and its registry entries).
func (a *App) DeleteAccount(file string) AddKeysResult {
	res := AddKeysResult{Dir: credsDir()}
	if strings.TrimSpace(file) == "" {
		res.Error = "file is required"
		return res
	}
	if err := ur.DeleteCreds(file); err != nil {
		res.Error = err.Error()
		return res
	}
	res.Added = 1
	res.Total = 1
	return res
}

// ---------- countries ----------

// CountryInfo is a row in the Country picker.
type CountryInfo struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

var countryNames = map[string]string{
	"US": "United States", "GB": "United Kingdom", "DE": "Germany", "FR": "France",
	"CA": "Canada", "AU": "Australia", "BR": "Brazil", "HK": "Hong Kong",
	"SE": "Sweden", "NL": "Netherlands", "ES": "Spain", "IT": "Italy",
	"PH": "Philippines", "TH": "Thailand", "VN": "Vietnam", "MY": "Malaysia",
	"SG": "Singapore", "JP": "Japan", "KR": "South Korea", "IN": "India",
	"TR": "Türkiye", "MX": "Mexico", "BD": "Bangladesh", "UA": "Ukraine",
	"NG": "Nigeria", "PL": "Poland", "ID": "Indonesia", "TW": "Taiwan",
	"NZ": "New Zealand", "IE": "Ireland", "FI": "Finland", "NO": "Norway",
	"DK": "Denmark", "CZ": "Czechia", "AT": "Austria", "BE": "Belgium",
	"PT": "Portugal", "RO": "Romania", "HU": "Hungary", "GR": "Greece",
	"CH": "Switzerland", "RU": "Russia", "KZ": "Kazakhstan",
	"AE": "UAE", "IL": "Israel", "SA": "Saudi Arabia", "ZA": "South Africa",
	"AR": "Argentina", "CL": "Chile", "CO": "Colombia", "PE": "Peru",
}

// ListCountries queries URnetwork for all countries and their provider counts.
func (a *App) ListCountries(credsFile string) ([]CountryInfo, error) {
	c, err := ur.LoadCreds(credsFile)
	if err != nil {
		return nil, err
	}
	m, err := ur.CountryLocations(c.Token())
	if err != nil {
		return nil, err
	}
	var out []CountryInfo
	for _, l := range m {
		code := strings.ToUpper(l.CountryCode)
		if code == "" {
			continue
		}
		name := countryNames[code]
		if name == "" {
			name = l.Name
		}
		out = append(out, CountryInfo{Code: code, Name: name, Count: l.ProviderCount})
	}
	return out, nil
}

// ---------- scan / bind / inspect ----------

// ScanCountry enumerates providers for a country.
func (a *App) ScanCountry(credsFile, country, city string) (*ur.CountryProviders, error) {
	return ur.Enumerate(credsFile, country, city)
}

// BindResult is returned by Bind.
type BindResult struct {
	OK     bool       `json:"ok"`
	Winner *ur.Winner `json:"winner,omitempty"`
	Error  string     `json:"error,omitempty"`
	Tried  int        `json:"tried"`
}

// Bind pins a provider for one account, screens it and saves the winner.
func (a *App) Bind(credsFile, country string) *ur.BindResult {
	res, _, err := ur.BindDetailed(credsFile, country)
	if err != nil {
		return &ur.BindResult{Error: err.Error()}
	}
	return res
}

// BindWithAttempts runs a bind and returns every attempt for the rescan drawer.
func (a *App) BindWithAttempts(credsFile, country string, maxTries int) *BindResponse {
	ctx, cancel := context.WithCancel(context.Background())
	a.bindMu.Lock()
	if a.bindCancel == nil {
		a.bindCancel = map[string]context.CancelFunc{}
	}
	if prev, ok := a.bindCancel[credsFile]; ok {
		prev()
	}
	a.bindCancel[credsFile] = cancel
	a.bindMu.Unlock()
	defer func() {
		a.bindMu.Lock()
		delete(a.bindCancel, credsFile)
		a.bindMu.Unlock()
		cancel()
	}()

	res, attempts, err := ur.BindDetailedCtx(ctx, credsFile, country, maxTries, func(p ur.Progress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "rescan:progress", map[string]any{
				"file": credsFile, "index": p.Index, "total": p.Total,
				"step": p.Step, "text": p.Text, "city": p.City,
				"exit_ip": p.ExitIP, "verdict": p.Verdict, "elapsed_ms": p.Elapsed,
			})
		}
	})
	if attempts == nil {
		attempts = []ur.Attempt{}
	}
	out := &BindResponse{Attempts: attempts}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.OK = res.OK
	out.Winner = res.Winner
	out.Error = res.Error
	out.Tried = res.Tried
	return out
}

// CancelBind stops a running rescan for one account.
func (a *App) CancelBind(credsFile string) bool {
	a.bindMu.Lock()
	cancel, ok := a.bindCancel[credsFile]
	a.bindMu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// BindResponse is the detailed bind payload for the UI.
type BindResponse struct {
	OK       bool         `json:"ok"`
	Winner   *ur.Winner   `json:"winner,omitempty"`
	Error    string       `json:"error,omitempty"`
	Tried    int          `json:"tried"`
	Attempts []ur.Attempt `json:"attempts"`
}

// PoolStats returns how many providers are available/used for a country.
func (a *App) PoolStats(credsFile, country string) (*ur.PoolStats, error) {
	return ur.PoolStatsFor(credsFile, country)
}

// WinnerDetail returns the full winner record (gates, scores) for the detail card.
func (a *App) WinnerDetail(credsFile string) *ur.Winner {
	c, err := ur.LoadCreds(credsFile)
	if err != nil {
		return nil
	}
	return c.Winner
}

// Patrol checks one account's winner.
func (a *App) Patrol(credsFile string) (*ur.PatrolResult, error) {
	return ur.Patrol(credsFile)
}

// ---------- deploy ----------

// DeployOptions is the payload from the deploy form.
type DeployOptions struct {
	Token        string `json:"token"`
	AccountID    string `json:"account_id"`
	ProjectName  string `json:"project_name"`
	CredsFile    string `json:"creds_file"`
	CustomDomain string `json:"custom_domain"`
	NodePrefix   string `json:"node_prefix"`
	Fingerprint  string `json:"fingerprint"`
	WSPath       string `json:"ws_path"`
	AdminPwd     string `json:"admin_password"`
	UUID         string `json:"uuid"`
}

// DeployResultUI is what the UI shows after deploying.
type DeployResultUI struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	ProjectName  string `json:"project_name,omitempty"`
	PagesHost    string `json:"pages_host,omitempty"`
	ActiveHost   string `json:"active_host,omitempty"`
	UUID         string `json:"uuid,omitempty"`
	AdminPwd     string `json:"admin_password,omitempty"`
	VLESS        string `json:"vless,omitempty"`
	SubURL       string `json:"sub_url,omitempty"`
	CustomDomain any    `json:"custom_domain_result,omitempty"`
}

// Deploy deploys one account to Cloudflare Pages. A custom domain is required;
// the project name is generated in order (<country><n>) when left empty.
func (a *App) Deploy(o DeployOptions) DeployResultUI {
	if strings.TrimSpace(o.CustomDomain) == "" {
		return DeployResultUI{Error: "Custom domain is required for relay deploy."}
	}
	c, err := ur.LoadCreds(o.CredsFile)
	if err != nil || c.Winner == nil {
		return DeployResultUI{Error: "No winner in this account. Bind first."}
	}
	w := c.Winner
	outbound := w.OutboundURL()
	if outbound == "" {
		return DeployResultUI{Error: "Winner has no outbound proxy URL."}
	}
	accountID := o.AccountID
	if accountID == "" || accountID == "auto" {
		info, err := cf.VerifyToken(o.Token)
		if err != nil {
			return DeployResultUI{Error: err.Error()}
		}
		accountID = info.DefaultAcct
		if !info.HasDNSPerm {
			return DeployResultUI{Error: "Token needs DNS: Edit for the custom domain."}
		}
	}
	projName := strings.TrimSpace(o.ProjectName)
	if projName == "" {
		existing, err := cf.ExistingProjects(o.Token, accountID)
		if err != nil {
			return DeployResultUI{Error: err.Error()}
		}
		prefix := strings.ToLower(w.Country)
		if prefix == "" {
			prefix = "lw"
		}
		projName = cf.NextProjectName(existing, prefix)
	}
	opts := cf.DeployOptions{
		Token: o.Token, AccountID: accountID, ProjectName: projName,
		UUID: o.UUID, AdminPwd: o.AdminPwd, WSPath: o.WSPath,
		OutboundURI: outbound, CustomDomain: o.CustomDomain,
		NodePrefix: o.NodePrefix, Fingerprint: o.Fingerprint,
	}
	if opts.NodePrefix == "" {
		opts.NodePrefix = strings.ToUpper(projName)
	}
	res, err := cf.Deploy(opts)
	if err != nil {
		return DeployResultUI{Error: err.Error()}
	}
	active := res.ActiveHost
	if active == "" {
		active = res.PagesHost
	}
	bundle := sub.Node{Label: "LW-" + strings.ToUpper(res.ProjectName) + "-" + w.ExitIP, Host: active, Port: 443, UUID: res.UUID, FP: res.Fingerprint}
	return DeployResultUI{
		OK: true, ProjectName: res.ProjectName, PagesHost: res.PagesHost,
		ActiveHost: active, UUID: res.UUID, AdminPwd: res.AdminPassword,
		VLESS: bundle.URI(), SubURL: "https://" + active + "/sub?token=" + res.UUID,
		CustomDomain: res.CustomDomain,
	}
}

// HotUpdate writes the current winner's outbound into Workers KV.
func (a *App) HotUpdate(token, accountID, projectName, credsFile string) DeployResultUI {
	c, err := ur.LoadCreds(credsFile)
	if err != nil || c.Winner == nil {
		return DeployResultUI{Error: "No winner in this account."}
	}
	accountID = localAccountID(accountID)
	if err := cf.UpdateKVOutbound(token, accountID, projectName, "", c.Winner.OutboundURL()); err != nil {
		return DeployResultUI{Error: err.Error()}
	}
	return DeployResultUI{OK: true, ProjectName: projectName}
}

func localAccountID(id string) string {
	if id == "" || id == "auto" {
		return id
	}
	return id
}

// ---------- token ----------

// VerifyToken checks the Cloudflare token (binding wrapper).
func (a *App) VerifyToken(token string) (*cf.TokenInfo, error) {
	return cf.VerifyToken(token)
}

// Accounts returns existing project names and the next ordered name for a prefix.
func (a *App) NextName(token, accountID, prefix string) (string, error) {
	existing, err := cf.ExistingProjects(token, accountID)
	if err != nil {
		return "", err
	}
	return cf.NextProjectName(existing, prefix), nil
}

// ---------- export ----------

// ExportProxy returns the proxy-only export for an account (for users without a relay).
func (a *App) ExportProxy(credsFile string) string {
	c, err := ur.LoadCreds(credsFile)
	if err != nil || c.Winner == nil {
		return ""
	}
	w := c.Winner
	ippure, scam := -1, -1
	if w.Screen != nil {
		if w.Screen.IPPure != nil && w.Screen.IPPure.FraudScore != nil {
			ippure = *w.Screen.IPPure.FraudScore
		}
		if w.Screen.Scamalytics != nil && w.Screen.Scamalytics.FraudScore != nil {
			scam = *w.Screen.Scamalytics.FraudScore
		}
	}
	isp := ""
	if w.Screen != nil && w.Screen.IPAPI != nil {
		isp, _ = w.Screen.IPAPI["isp"].(string)
	}
	tier := ""
	if w.Tier != nil {
		tier = *w.Tier
	}
	return sub.ProxyOnly(w.ProxyHost, w.HTTPProxyPort, w.AuthToken, w.ExitIP, w.Country, isp, ippure, scam, tier)
}

// Shutdown is wired to the window close if needed.
func (a *App) Shutdown() {
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

func (a *App) Greet(name string) string {
	return fmt.Sprintf("Hello %s, It's show time!", name)
}

var _ = json.Marshal

// ---------- relays (projects_state.json) ----------

// Relay is one deployed project row for the Relays page.
type Relay struct {
	Project   string `json:"project"`
	Host      string `json:"host"`
	UUID      string `json:"uuid"`
	ExitIP    string `json:"exit_ip,omitempty"`
	Tier      string `json:"tier,omitempty"`
	Country   string `json:"country,omitempty"`
	AccountID string `json:"account_id,omitempty"`
	KV        string `json:"kv,omitempty"`
	Creds     string `json:"creds,omitempty"`
}

func stateCandidates() []string {
	var out []string
	if v := os.Getenv("LOOMWAY_STATE"); v != "" {
		out = append(out, v)
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".loomway", "projects_state.json"))
		out = append(out, filepath.Join(home, "loomway", "projects_state.json"))
	}
	if wd, err := os.Getwd(); err == nil {
		out = append(out, filepath.Join(wd, "projects_state.json"))
		out = append(out, filepath.Join(wd, "..", "loomway", "projects_state.json"))
	}
	return out
}

func loadProjectsState() (map[string]Relay, error) {
	for _, p := range stateCandidates() {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw map[string]map[string]any
		if err := json.Unmarshal(b, &raw); err != nil {
			continue
		}
		out := map[string]Relay{}
		for name, v := range raw {
			r := Relay{Project: name, Host: strOf(v["host"]), UUID: strOf(v["uuid"])}
			r.ExitIP = strOf(v["exit_ip"])
			r.Tier = strOf(v["tier"])
			r.Country = strOf(v["country"])
			r.AccountID = strOf(v["account_id"])
			r.KV = strOf(v["kv"])
			r.Creds = strOf(v["creds"])
			if r.Host != "" && r.UUID != "" {
				out[name] = r
			}
		}
		return out, nil
	}
	return map[string]Relay{}, nil
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// ListRelays returns every deployed relay.
func (a *App) ListRelays() []Relay {
	raw, _ := loadProjectsState()
	out := make([]Relay, 0, len(raw))
	for _, r := range raw {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Project < out[j].Project })
	return out
}

// ExportAll builds one export across all relays (vless/clash/singbox/base64).
func (a *App) ExportAll(format string, projects []string) string {
	raw, _ := loadProjectsState()
	want := map[string]bool{}
	for _, p := range projects {
		want[p] = true
	}
	var nodes []sub.Node
	for name, r := range raw {
		if len(want) > 0 && !want[name] {
			continue
		}
		label := "LW-" + strings.ToUpper(name)
		if r.ExitIP != "" {
			label += "-" + r.ExitIP
		}
		if r.Tier != "" {
			label += "-" + r.Tier
		}
		nodes = append(nodes, sub.Node{Label: label, Host: r.Host, Port: 443, UUID: r.UUID, Path: "/?ed=2048", FP: "chrome"})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Label < nodes[j].Label })
	switch strings.ToLower(format) {
	case "clash":
		return sub.ClashYAML(nodes)
	case "singbox", "sing-box", "json":
		return sub.SingBoxJSON(nodes)
	case "base64":
		return sub.SubscriptionBase64(nodes)
	default:
		lines := make([]string, 0, len(nodes))
		for _, n := range nodes {
			lines = append(lines, n.URI())
		}
		return strings.Join(lines, "\n") + "\n"
	}
}

// ---------- connect (phase 2) ----------

// ConnectNode is one selectable relay for the Connect page.
type ConnectNode struct {
	Label   string `json:"label"`
	Host    string `json:"host"`
	UUID    string `json:"uuid"`
	Path    string `json:"path"`
	Country string `json:"country,omitempty"`
	Tier    string `json:"tier,omitempty"`
	ExitIP  string `json:"exit_ip,omitempty"`
}

// ListConnectNodes returns the relays as connectable nodes (first is the default).
func (a *App) ListConnectNodes() []ConnectNode {
	raw, _ := loadProjectsState()
	out := make([]ConnectNode, 0, len(raw))
	for name, r := range raw {
		label := strings.ToUpper(name)
		if r.Country != "" {
			label += " · " + r.Country
		}
		out = append(out, ConnectNode{
			Label: label, Host: r.Host, UUID: r.UUID, Path: "/?ed=2048",
			Country: r.Country, Tier: r.Tier, ExitIP: r.ExitIP,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// Connect starts the embedded sing-box tunnel for one relay.
func (a *App) Connect(req connect.Request) connect.Status {
	if req.Path == "" {
		req.Path = "/?ed=2048"
	}
	// alternates for auto-reconnect rotation
	var alts []connect.Request
	for _, n := range a.ListConnectNodes() {
		if n.Host == req.Host {
			continue
		}
		alts = append(alts, connect.Request{Host: n.Host, UUID: n.UUID, Path: n.Path, Label: n.Label})
	}
	a.connect.SetFallback(alts)
	return a.connect.Connect(req)
}

// Disconnect stops the tunnel.
func (a *App) Disconnect() connect.Status {
	return a.connect.Disconnect()
}

// ConnectStatus returns the tunnel state.
func (a *App) ConnectStatus() connect.Status {
	return a.connect.Status()
}

// SetAutoReconnect toggles the periodic health check and automatic reconnect.
func (a *App) SetAutoReconnect(on bool) connect.Status {
	a.connect.SetAutoReconnect(on)
	return a.connect.Status()
}

// DataDirs returns the local data paths (shown in Settings).
type DataDirs struct {
	Creds    string `json:"creds"`
	Registry string `json:"registry"`
	History  string `json:"history"`
}

// DataDirs reports the paths Loomway reads and writes.
func (a *App) DataDirs() DataDirs {
	return DataDirs{Creds: credsDir(), Registry: ur.RegistryPath(), History: ur.HistoryPath()}
}

// ResetConnectStats zeroes the current session's traffic counters.
func (a *App) ResetConnectStats() connect.Status {
	a.connect.ResetStats()
	return a.connect.Status()
}

// OpenDataDir opens the creds directory in the system file manager.
func (a *App) OpenDataDir() string {
	dir := credsDir()
	_ = os.MkdirAll(dir, 0o700)
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		return err.Error()
	}
	return ""
}

// ScanResponse is the payload of a manual candidate scan.
type ScanResponse struct {
	Candidates []ur.Candidate `json:"candidates"`
	Tried      int            `json:"tried"`
	Filtered   int            `json:"filtered,omitempty"`
	Error      string         `json:"error,omitempty"`
	Hosted     bool           `json:"hosted,omitempty"`
}

// ScanCandidates screens providers and returns them for manual selection.
// The account is left with no active exit.
func (a *App) ScanCandidates(credsFile, country string, maxTries int, includeDatacenter bool) *ScanResponse {
	ctx, cancel := context.WithCancel(context.Background())
	a.bindMu.Lock()
	if a.bindCancel == nil {
		a.bindCancel = map[string]context.CancelFunc{}
	}
	if prev, ok := a.bindCancel[credsFile]; ok {
		prev()
	}
	a.bindCancel[credsFile] = cancel
	a.bindMu.Unlock()
	defer func() {
		a.bindMu.Lock()
		delete(a.bindCancel, credsFile)
		a.bindMu.Unlock()
		cancel()
	}()

	cands, filtered, err := ur.ScanCandidates(ctx, credsFile, country, maxTries, includeDatacenter, func(p ur.Progress) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "scan:progress", map[string]any{
				"file": credsFile, "index": p.Index, "total": p.Total,
				"step": p.Step, "text": p.Text, "city": p.City,
				"exit_ip": p.ExitIP, "verdict": p.Verdict, "elapsed_ms": p.Elapsed,
			})
		}
	})
	out := &ScanResponse{Candidates: cands, Filtered: filtered}
	if out.Candidates == nil {
		out.Candidates = []ur.Candidate{}
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	for i := range out.Candidates {
		if out.Candidates[i].Note != "" {
			if strings.Contains(strings.ToLower(out.Candidates[i].Note), "hosted") {
				out.Hosted = true
			}
		}
	}
	out.Tried = len(out.Candidates)
	return out
}

// UseCandidate pins one scanned candidate and screens it again.
func (a *App) UseCandidate(credsFile, providerID, country string) *BindResponse {
	res, att, err := ur.UseCandidate(context.Background(), credsFile, providerID, country)
	out := &BindResponse{}
	if att != nil {
		out.Attempts = []ur.Attempt{*att}
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if res == nil {
		return out
	}
	out.OK = res.OK
	out.Winner = res.Winner
	out.Error = res.Error
	out.Tried = res.Tried
	return out
}
