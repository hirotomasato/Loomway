// Package ur is the URnetwork client: enumerate, bind, egress, gates, registry.
package ur

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const baseURL = "https://api.bringyour.com"

var httpClient = &http.Client{Timeout: 30 * time.Second}

// ---------- HTTP core ----------

func apiCall(method, path string, body any, token string) (map[string]any, int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, baseURL+path, rd)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "close")
	req.Header.Set("User-Agent", "Loomway/1.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		out = map[string]any{"_raw": string(raw)}
	}
	return out, resp.StatusCode, nil
}

// ---------- credentials ----------

// Creds is the per-account file stored in ~/.ur/creds-*.json.
type Creds struct {
	APIKey      string  `json:"api_key,omitempty"`
	URNKey      string  `json:"urn_key,omitempty"`
	JWT         string  `json:"jwt,omitempty"`
	AuthCode    string  `json:"auth_code,omitempty"`
	NetworkName string  `json:"network_name,omitempty"`
	Winner      *Winner `json:"winner,omitempty"`
}

// GateResult holds the raw response from one reputation source.
type GateResult struct {
	OK            bool     `json:"ok"`
	Note          string   `json:"note,omitempty"`
	FraudScore    *int     `json:"fraud_score,omitempty"`
	IsProxy       *bool    `json:"is_proxy,omitempty"`
	IsResidential *bool    `json:"is_residential,omitempty"`
	IsBroadcast   *bool    `json:"is_broadcast,omitempty"`
	IP            string   `json:"ip,omitempty"`
	CountryCode   string   `json:"country_code,omitempty"`
	ISP           string   `json:"isp,omitempty"`
	BlacklistHits []string `json:"blacklist_hits,omitempty"`
}

// Screen holds the screening outcome saved with the winner.
type Screen struct {
	Verdict     string         `json:"verdict"`
	ExitIP      string         `json:"exit_ip,omitempty"`
	Tier        *string        `json:"tier"`
	TierRank    *int           `json:"tier_rank"`
	EgressTests []string       `json:"egress_tests,omitempty"`
	IPAPI       map[string]any `json:"ip_api,omitempty"`
	IPPure      *GateResult    `json:"ippure,omitempty"`
	Scamalytics *GateResult    `json:"scamalytics,omitempty"`
	IP2Location *GateResult    `json:"ip2location,omitempty"`
}

// Winner is the pinned exit record.
type Winner struct {
	ProviderClientID string  `json:"provider_client_id"`
	ProxyClientID    string  `json:"proxy_client_id"`
	Country          string  `json:"country"`
	ProxyHost        string  `json:"proxy_host"`
	HTTPProxyPort    int     `json:"http_proxy_port"`
	HTTPSProxyPort   int     `json:"https_proxy_port"`
	HTTPSProxyURL    string  `json:"https_proxy_url,omitempty"`
	AuthToken        string  `json:"auth_token"`
	BoundAt          string  `json:"bound_at,omitempty"`
	ExitIP           string  `json:"exit_ip,omitempty"`
	Tier             *string `json:"tier,omitempty"`
	TierRank         *int    `json:"tier_rank,omitempty"`
	Screen           *Screen `json:"screen,omitempty"`
}

func LoadCreds(path string) (*Creds, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Creds
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func SaveCreds(path string, c *Creds) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return err
	}
	// chmod is best effort: Windows ignores POSIX modes and some filesystems
	// (FAT/exFAT, redirected profiles) reject it; the write above already landed.
	_ = os.Chmod(path, 0o600)
	return nil
}

// DeleteCreds removes one creds file and its registry entries.
func DeleteCreds(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	label := strings.TrimPrefix(strings.TrimSuffix(filepath.Base(path), ".json"), "creds-")
	reg := LoadRegistry()
	changed := false
	for id, e := range reg.Providers {
		if e.Label == label {
			delete(reg.Providers, id)
			changed = true
		}
	}
	for cc, list := range reg.Countries {
		out := list[:0]
		for _, e := range list {
			if e.Label != label {
				out = append(out, e)
			}
		}
		if len(out) != len(list) {
			reg.Countries[cc] = out
			changed = true
		}
	}
	if changed {
		_ = SaveRegistry(reg)
	}
	return nil
}

// Token returns the bearer token to use.
func (c *Creds) Token() string {
	if c.APIKey != "" {
		return c.APIKey
	}
	if c.URNKey != "" {
		return c.URNKey
	}
	if c.JWT != "" {
		return c.JWT
	}
	return ""
}

// Validate calls /network/proxies to see whether the key works.
func Validate(credsPath string) (bool, int, error) {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return false, 0, err
	}
	m, code, err := apiCall("GET", "/network/proxies", nil, c.Token())
	if err != nil {
		return false, code, err
	}
	if m["plan"] == nil && m["error"] != nil {
		return false, code, fmt.Errorf("URnetwork key rejected")
	}
	clients, _ := m["clients"].([]any)
	return true, len(clients), nil
}

// Setup exchanges an auth_code for a JWT and api_key.
func Setup(credsPath string) error {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return err
	}
	if c.APIKey != "" || c.URNKey != "" {
		return nil
	}
	if c.AuthCode == "" {
		return fmt.Errorf("creds needs auth_code or api_key")
	}
	r, _, err := apiCall("POST", "/auth/code-login", map[string]any{"auth_code": c.AuthCode}, "")
	if err != nil {
		return err
	}
	jwt, _ := r["by_jwt"].(string)
	if jwt == "" {
		return fmt.Errorf("code-login failed")
	}
	c.JWT = jwt
	r, _, err = apiCall("POST", "/account/api-key", map[string]any{}, jwt)
	if err != nil {
		return err
	}
	key, _ := r["api_key"].(string)
	if key == "" {
		return fmt.Errorf("api-key failed")
	}
	c.APIKey = key
	c.URNKey = key
	return SaveCreds(credsPath, c)
}

// ---------- enumerate ----------

type Location struct {
	LocationID    string `json:"location_id"`
	LocationType  string `json:"location_type"`
	Name          string `json:"name"`
	CountryCode   string `json:"country_code"`
	ProviderCount int    `json:"provider_count"`
}

type Provider struct {
	ClientID   string         `json:"client_id"`
	Tier       int            `json:"tier"`
	BPS        float64        `json:"estimated_bytes_per_second"`
	Location   map[string]any `json:"location"`
	SourceCity string         `json:"source_city,omitempty"`
}

// CountryProviders holds an enumeration result.
type CountryProviders struct {
	Country   string     `json:"country"`
	Locations []Location `json:"locations"`
	Providers []Provider `json:"providers"`
}

var usCities = []string{
	"Atlanta", "Dallas", "Houston", "Seattle", "Chicago", "Phoenix", "Denver", "Miami",
	"Charlotte", "Nashville", "Columbus", "Portland", "Las Vegas", "Austin",
	"San Antonio", "Jacksonville", "Indianapolis", "Kansas City", "Oklahoma City",
	"Salt Lake City", "Tampa", "Orlando", "Minneapolis", "Cleveland", "Pittsburgh",
	"Sacramento", "Tucson",
}

// checkStatus turns an URnetwork HTTP error into a readable error.
func checkStatus(status int, m map[string]any) error {
	if status < 400 {
		return nil
	}
	if status == 401 || status == 403 {
		return fmt.Errorf("URnetwork key rejected (HTTP %d)", status)
	}
	msg, _ := m["error"].(string)
	if msg == "" {
		msg, _ = m["message"].(string)
	}
	if msg == "" {
		msg = fmt.Sprintf("URnetwork returned HTTP %d", status)
	}
	return fmt.Errorf("URnetwork: %s", msg)
}

func locate(token, query string) ([]Location, error) {
	m, status, err := apiCall("POST", "/network/find-provider-locations", map[string]any{"query": query}, token)
	if err != nil {
		return nil, err
	}
	if err := checkStatus(status, m); err != nil {
		return nil, err
	}
	raw, _ := m["locations"].([]any)
	out := make([]Location, 0, len(raw))
	for _, it := range raw {
		d, _ := it.(map[string]any)
		if d == nil {
			continue
		}
		l := Location{}
		l.LocationID, _ = d["location_id"].(string)
		l.LocationType, _ = d["location_type"].(string)
		l.Name, _ = d["name"].(string)
		l.CountryCode, _ = d["country_code"].(string)
		if n, ok := d["provider_count"].(float64); ok {
			l.ProviderCount = int(n)
		}
		out = append(out, l)
	}
	return out, nil
}

func providersAt(token, locationID string, seen map[string]bool, rounds int) ([]Provider, error) {
	var out []Provider
	for r := 0; r < rounds; r++ {
		body := map[string]any{"specs": []map[string]any{{"location_id": locationID}}, "count": 20, "rank_mode": "quality"}
		if len(seen) > 0 {
			ex := make([]string, 0, len(seen))
			for k := range seen {
				ex = append(ex, k)
			}
			sort.Strings(ex)
			body["exclude_client_ids"] = ex
		}
		m, status, err := apiCall("POST", "/network/find-providers2", body, token)
		if err != nil {
			return nil, err
		}
		if err := checkStatus(status, m); err != nil {
			return nil, err
		}
		raw, _ := m["providers"].([]any)
		newCount := 0
		for _, it := range raw {
			d, _ := it.(map[string]any)
			if d == nil {
				continue
			}
			id, _ := d["client_id"].(string)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			newCount++
			p := Provider{ClientID: id}
			if t, ok := d["tier"].(float64); ok {
				p.Tier = int(t)
			}
			if b, ok := d["estimated_bytes_per_second"].(float64); ok {
				p.BPS = b
			}
			if loc, ok := d["location"].(map[string]any); ok {
				p.Location = loc
			}
			out = append(out, p)
		}
		if newCount == 0 {
			break
		}
	}
	return out, nil
}

// Enumerate lists providers for a country (US walks 27 cities, others the national pool).
func Enumerate(credsPath, country, city string) (*CountryProviders, error) {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return nil, err
	}
	token := c.Token()
	country = strings.ToUpper(strings.TrimSpace(country))
	if country == "" {
		country = "US"
	}
	seen := map[string]bool{}
	var provs []Provider
	var locs []Location

	if city != "" {
		all, err := locate(token, city)
		if err != nil {
			return nil, err
		}
		var match []Location
		for _, l := range all {
			if l.LocationType == "city" && strings.EqualFold(l.Name, city) {
				match = append(match, l)
			}
		}
		if len(match) == 0 {
			return nil, fmt.Errorf("city not found: %s", city)
		}
		best := match[0]
		for _, l := range match {
			if l.ProviderCount > best.ProviderCount {
				best = l
			}
		}
		locs = append(locs, best)
		p, err := providersAt(token, best.LocationID, seen, 2)
		if err != nil {
			return nil, err
		}
		provs = append(provs, p...)
	} else if country == "US" {
		var firstErr error
		for _, cty := range usCities {
			all, err := locate(token, cty)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			var best *Location
			for i := range all {
				l := &all[i]
				if l.LocationType == "city" && l.Name == cty && l.ProviderCount > 0 {
					if best == nil || l.ProviderCount > best.ProviderCount {
						best = l
					}
				}
			}
			if best == nil {
				continue
			}
			got, err := providersAt(token, best.LocationID, seen, 2)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			for i := range got {
				got[i].SourceCity = cty
			}
			provs = append(provs, got...)
			locs = append(locs, *best)
		}
		if len(provs) == 0 && firstErr != nil {
			return nil, firstErr
		}
	} else {
		all, err := locate(token, country)
		if err != nil {
			return nil, err
		}
		var exact []Location
		for _, l := range all {
			if l.LocationType == "country" {
				exact = append(exact, l)
			}
		}
		if len(exact) == 0 {
			return nil, fmt.Errorf("country not found: %s", country)
		}
		best := exact[0]
		for _, l := range exact {
			if l.ProviderCount > best.ProviderCount {
				best = l
			}
		}
		locs = append(locs, best)
		p, err := providersAt(token, best.LocationID, seen, 6)
		if err != nil {
			return nil, err
		}
		provs = append(provs, p...)
	}

	sort.SliceStable(provs, func(i, j int) bool {
		if provs[i].Tier != provs[j].Tier {
			return provs[i].Tier < provs[j].Tier
		}
		return provs[i].BPS > provs[j].BPS
	})
	if locs == nil {
		locs = []Location{}
	}
	if provs == nil {
		provs = []Provider{}
	}
	return &CountryProviders{Country: country, Locations: locs, Providers: provs}, nil
}

// ---------- bind ----------

// ListProxies returns the active client ids on this account.
func ListProxies(credsPath string) ([]string, error) {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return nil, err
	}
	m, _, err := apiCall("GET", "/network/proxies", nil, c.Token())
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, key := range []string{"proxies", "clients"} {
		if raw, ok := m[key].([]any); ok {
			for _, it := range raw {
				if d, ok := it.(map[string]any); ok {
					if id, _ := d["client_id"].(string); id != "" {
						ids = append(ids, id)
					}
				}
			}
		}
	}
	return ids, nil
}

// CleanupProxies removes active proxies so the free slot is free.
func CleanupProxies(credsPath string) (int, error) {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return 0, err
	}
	token := c.Token()
	ids, err := ListProxies(credsPath)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, id := range ids {
		_, _, err := apiCall("POST", "/network/remove-client", map[string]any{"client_id": id}, token)
		if err == nil {
			removed++
		}
	}
	return removed, nil
}

// CreateProxy pins an exit to the chosen provider.
func CreateProxy(credsPath, providerClientID string, wait time.Duration) (map[string]any, error) {
	return CreateProxyCtx(context.Background(), credsPath, providerClientID, wait, nil)
}

// CreateProxyCtx pins an exit to the chosen provider. The free tier keeps one
// active exit per account, so an existing one is removed first and the slot
// gets a short cooldown; a fresh account with no active exit skips the wait.
func CreateProxyCtx(ctx context.Context, credsPath, providerClientID string, wait time.Duration, onWait func(d time.Duration)) (map[string]any, error) {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return nil, err
	}
	had, err := ListProxies(credsPath)
	if err != nil {
		return nil, err
	}
	if len(had) > 0 {
		if _, err := CleanupProxies(credsPath); err != nil {
			return nil, err
		}
		if wait == 0 {
			wait = 13 * time.Second
		}
		if onWait != nil {
			onWait(wait)
		}
		if !sleepCtx(ctx, wait) {
			return nil, context.Canceled
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	body := map[string]any{"proxy_config": map[string]any{
		"initial_device_state": map[string]any{
			"location": map[string]any{
				"connect_location_id": map[string]any{"client_id": providerClientID},
			},
		},
	}}
	m, status, err := apiCall("POST", "/network/auth-client", body, c.Token())
	if err != nil {
		return nil, err
	}
	if err := checkStatus(status, m); err != nil {
		return nil, err
	}
	if isLimitReached(m) {
		// The slot was not actually free yet: clear it again and retry once.
		_, _ = CleanupProxies(credsPath)
		if onWait != nil {
			onWait(10 * time.Second)
		}
		if !sleepCtx(ctx, 10*time.Second) {
			return nil, context.Canceled
		}
		m, status, err = apiCall("POST", "/network/auth-client", body, c.Token())
		if err != nil {
			return nil, err
		}
		if err := checkStatus(status, m); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// isLimitReached reports whether auth-client refused because the account
// already has an active proxy.
func isLimitReached(m map[string]any) bool {
	e, _ := m["error"].(map[string]any)
	if e == nil {
		return false
	}
	if b, _ := e["client_limit_exceeded"].(bool); b {
		return true
	}
	if b, _ := e["upgrade_required"].(bool); b {
		return true
	}
	return false
}

// errorMessage extracts a human message from an URnetwork error response.
func errorMessage(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	if e != nil {
		if s, _ := e["message"].(string); s != "" {
			return s
		}
	}
	if s, _ := m["error"].(string); s != "" {
		return s
	}
	return ""
}

// WinnerFromResponse converts the auth-client reply into a Winner.
func WinnerFromResponse(resp map[string]any, providerClientID, country string) *Winner {
	w := &Winner{ProviderClientID: providerClientID, Country: strings.ToUpper(country)}
	if id, _ := resp["client_id"].(string); id != "" {
		w.ProxyClientID = id
	}
	pcr, _ := resp["proxy_config_result"].(map[string]any)
	if pcr != nil {
		w.ProxyHost, _ = pcr["proxy_host"].(string)
		if p, ok := pcr["http_proxy_port"].(float64); ok {
			w.HTTPProxyPort = int(p)
		}
		if p, ok := pcr["https_proxy_port"].(float64); ok {
			w.HTTPSProxyPort = int(p)
		}
		w.HTTPSProxyURL, _ = pcr["https_proxy_url"].(string)
		w.AuthToken, _ = pcr["auth_token"].(string)
	}
	w.BoundAt = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	return w
}

// OutboundURL is the worker outbound_proxy value.
func (w *Winner) OutboundURL() string {
	if w == nil || w.ProxyHost == "" || w.AuthToken == "" || w.HTTPProxyPort == 0 {
		return ""
	}
	return fmt.Sprintf("http://%s:@%s:%d", w.AuthToken, w.ProxyHost, w.HTTPProxyPort)
}

// ---------- registry (duplicate guard) ----------

type RegistryEntry struct {
	Label   string `json:"label"`
	Country string `json:"country"`
	ExitIP  string `json:"exit_ip"`
}

type Registry struct {
	Providers map[string]RegistryEntry   `json:"providers"`
	Countries map[string][]RegistryEntry `json:"countries"`
}

func RegistryPath() string {
	if p := os.Getenv("UR_STATE_DIR"); p != "" {
		return filepath.Join(p, "used.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".loomway", "used.json")
}

func LoadRegistry() *Registry {
	r := &Registry{Providers: map[string]RegistryEntry{}, Countries: map[string][]RegistryEntry{}}
	b, err := os.ReadFile(RegistryPath())
	if err != nil {
		return r
	}
	_ = json.Unmarshal(b, r)
	if r.Providers == nil {
		r.Providers = map[string]RegistryEntry{}
	}
	if r.Countries == nil {
		r.Countries = map[string][]RegistryEntry{}
	}
	return r
}

func SaveRegistry(r *Registry) error {
	p := RegistryPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func (r *Registry) MarkUsed(label, providerID, country, exitIP string) {
	if providerID == "" {
		return
	}
	r.Providers[providerID] = RegistryEntry{Label: label, Country: country, ExitIP: exitIP}
	r.Countries[strings.ToUpper(country)] = append(r.Countries[strings.ToUpper(country)], RegistryEntry{Label: label, Country: country, ExitIP: exitIP})
}

// UsedProviders returns the ids already recorded.
func (r *Registry) UsedProviders() map[string]bool {
	m := make(map[string]bool, len(r.Providers))
	for k := range r.Providers {
		m[k] = true
	}
	return m
}

// UsedIPs returns all recorded exit IPs.
func (r *Registry) UsedIPs() map[string]bool {
	m := make(map[string]bool, len(r.Providers))
	for _, v := range r.Providers {
		if v.ExitIP != "" {
			m[v.ExitIP] = true
		}
	}
	return m
}

// ---------- tiering ----------

var TierLabels = []string{"treasure", "qualified", "expanded", "low"}

// TierRank maps an IPPure score to the tier index (0..3), 4 = worse than low.
func TierRank(score *int) *int {
	if score == nil {
		return nil
	}
	for i, cap := range []int{10, 20, 35, 50} {
		if *score <= cap {
			v := i
			return &v
		}
	}
	v := 4
	return &v
}

func TierLabel(score *int) *string {
	rank := TierRank(score)
	if rank == nil || *rank >= len(TierLabels) {
		return nil
	}
	s := TierLabels[*rank]
	return &s
}

// ---------- plain HTTP helper for the gates ----------

var plainClient = &http.Client{Timeout: 15 * time.Second}

func getText(u string) string {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Loomway/1.0")
	resp, err := plainClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 262144))
	return string(b)
}

func ptrBool(v any) *bool {
	b, ok := v.(bool)
	if !ok {
		return nil
	}
	return &b
}

func ptrInt(v any) *int {
	f, ok := v.(float64)
	if !ok {
		return nil
	}
	i := int(f)
	return &i
}

// GateIPAPI runs the ip-api gate.
func GateIPAPI(ip string) (map[string]any, error) {
	txt := getText("http://ip-api.com/json/" + url.QueryEscape(ip) + "?fields=status,countryCode,regionName,city,isp,org,as,proxy,hosting,mobile,query")
	var d map[string]any
	if err := json.Unmarshal([]byte(txt), &d); err != nil {
		return nil, err
	}
	return d, nil
}

// GateIP2Location runs the IP2Location gate.
func GateIP2Location(ip string) *GateResult {
	txt := getText("https://api.ip2location.io/?ip=" + url.QueryEscape(ip))
	if txt == "" {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(txt), &d); err != nil {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	isProxy := false
	if v, ok := d["is_proxy"].(bool); ok {
		isProxy = v
	} else if s, ok := d["is_proxy"].(string); ok {
		isProxy = strings.EqualFold(s, "true") || s == "1" || strings.EqualFold(s, "yes")
	}
	return &GateResult{OK: true, IsProxy: &isProxy, CountryCode: str(d["country_code"]), ISP: str(d["isp"])}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// GateScamalytics parses the Scamalytics page.
func GateScamalytics(ip string) *GateResult {
	html := getText("https://scamalytics.com/ip/" + url.QueryEscape(ip))
	if len(html) < 500 {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	re := regexp.MustCompile(`Fraud Score:\s*(\d+)`)
	m := re.FindStringSubmatch(html)
	if len(m) < 2 {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	score, _ := strconv.Atoi(m[1])
	hits := []string{}
	for _, name := range []string{"Firehol", "IPsum", "Spamhaus", "X4Bnet", "Barracuda", "SORBS"} {
		seg := regexp.MustCompile(regexp.QuoteMeta(name) + `[^<]{0,120}`).FindString(html)
		if seg != "" && regexp.MustCompile(`\bYes\b`).MatchString(seg) {
			hits = append(hits, name)
		}
	}
	return &GateResult{OK: true, FraudScore: &score, BlacklistHits: hits}
}

// ---------- egress through the pinned proxy ----------

func proxyClient(w *Winner, timeout time.Duration) *http.Client {
	u, err := url.Parse(fmt.Sprintf("http://%s:%d", w.ProxyHost, w.HTTPProxyPort))
	if err != nil {
		return nil
	}
	if w.AuthToken != "" {
		u.User = url.UserPassword(w.AuthToken, "")
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(u),
		},
	}
}

// EgressIP reads api.ipify.org through the proxy.
func EgressIP(w *Winner, timeout time.Duration) string {
	client := proxyClient(w, timeout)
	if client == nil {
		return ""
	}
	resp, err := client.Get("https://api.ipify.org?format=json")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var d map[string]any
	if json.Unmarshal(b, &d) != nil {
		return ""
	}
	return str(d["ip"])
}

// Progress is one step of a bind, emitted to the UI while it runs.
type Progress struct {
	Index   int    `json:"index"`
	Total   int    `json:"total"`
	Step    string `json:"step"` // cooling | egress | gates | done
	Text    string `json:"text"`
	City    string `json:"city,omitempty"`
	ExitIP  string `json:"exit_ip,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	Elapsed int    `json:"elapsed_ms,omitempty"`
}

// sleepCtx waits for d or until ctx is cancelled.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// EgressThree reads egress until three consecutive reads agree.
func EgressThree(w *Winner, attempts int, timeout time.Duration) (string, []string) {
	return EgressThreeCtx(context.Background(), w, attempts, timeout, nil)
}

// EgressThreeCtx is EgressThree with cancellation and progress.
func EgressThreeCtx(ctx context.Context, w *Winner, attempts int, timeout time.Duration, onRead func(i, n int)) (string, []string) {
	if attempts == 0 {
		attempts = 4
	}
	if timeout == 0 {
		timeout = 25 * time.Second
	}
	var reads []string
	empty := 0
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return "", reads
		}
		if onRead != nil {
			onRead(i+1, attempts)
		}
		ip := EgressIP(w, timeout)
		reads = append(reads, ip)
		if ip == "" {
			empty++
			if empty >= 2 {
				return "", reads // the exit is dead, no point testing again
			}
			if !sleepCtx(ctx, 1500*time.Millisecond) {
				return "", reads
			}
			continue
		}
		empty = 0
		good := []string{}
		for _, r := range reads {
			if r != "" {
				good = append(good, r)
			}
		}
		if len(good) >= 3 {
			last3 := good[len(good)-3:]
			if last3[0] == last3[1] && last3[1] == last3[2] {
				return last3[2], reads
			}
			// disagree => unstable
			diff := false
			for _, r := range good {
				if r != good[0] {
					diff = true
					break
				}
			}
			if diff {
				return "", reads
			}
		}
		if i+1 < attempts && !sleepCtx(ctx, 2*time.Second) {
			return "", reads
		}
	}
	return "", reads
}

// GateIPPure queries IPPure through the exit.
func GateIPPure(w *Winner) *GateResult {
	client := proxyClient(w, 25*time.Second)
	if client == nil {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	resp, err := client.Get("https://my.ippure.com/v1/info")
	if err != nil {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var d map[string]any
	if json.Unmarshal(b, &d) != nil {
		return &GateResult{OK: false, Note: "unavailable"}
	}
	g := &GateResult{OK: true, IP: str(d["ip"])}
	if s := ptrInt(d["fraudScore"]); s != nil {
		g.FraudScore = s
	}
	if v := ptrBool(d["isResidential"]); v != nil {
		g.IsResidential = v
	}
	if v := ptrBool(d["isBroadcast"]); v != nil {
		g.IsBroadcast = v
	}
	return g
}

// ---------- screening ----------

// ScreenCandidate runs the egress identity check and the four reputation gates.
func ScreenCandidate(w *Winner) *Screen {
	return ScreenCandidateCtx(context.Background(), w, nil)
}

// ScreenCandidateCtx is ScreenCandidate with cancellation and gate progress.
func ScreenCandidateCtx(ctx context.Context, w *Winner, onStep func(step string)) *Screen {
	if onStep != nil {
		onStep("egress")
	}
	ip, reads := EgressThreeCtx(ctx, w, 0, 25*time.Second, func(i, n int) {
		if onStep != nil {
			onStep(fmt.Sprintf("egress %d/%d", i, n))
		}
	})
	if ip == "" {
		return &Screen{Verdict: "unstable_or_timeout", EgressTests: reads}
	}
	if ctx.Err() != nil {
		return &Screen{Verdict: "cancelled", ExitIP: ip, EgressTests: reads}
	}
	if onStep != nil {
		onStep("gates")
	}
	ipapi, _ := GateIPAPI(ip)
	org := strings.ToLower(str(ipapi["org"]) + " " + str(ipapi["isp"]))
	ip2 := GateIP2Location(ip)
	ipure := GateIPPure(w)
	scam := GateScamalytics(ip)

	verdict := "pass"
	if str(ipapi["status"]) != "success" {
		verdict = "unknown"
	} else if b, _ := ipapi["hosting"].(bool); b || ipapi["proxy"] == true || containsDC(org) {
		verdict = "datacenter"
	} else if ip2.OK && ip2.IsProxy != nil && *ip2.IsProxy {
		verdict = "proxy_flagged"
	} else if ipure.OK && ipure.IsResidential != nil && !*ipure.IsResidential {
		verdict = "not_residential"
	} else if scam.OK && (len(scam.BlacklistHits) > 0 || (scam.FraudScore != nil && *scam.FraudScore > 10)) {
		verdict = "dirty"
	}
	score := (*int)(nil)
	if ipure.OK {
		score = ipure.FraudScore
	}
	tier := TierLabel(score)
	rank := TierRank(score)
	return &Screen{Verdict: verdict, ExitIP: ip, EgressTests: reads, IPAPI: ipapi, IPPure: ipure, Scamalytics: scam, IP2Location: ip2, Tier: tier, TierRank: rank}
}

var dcKeywords = []string{
	"amazon", "google cloud", "google llc", "microsoft", "azure", "digitalocean", "ovh", "hetzner",
	"vultr", "linode", "akamai", "cloudflare", "oracle", "alibaba", "tencent",
	"contabo", "leaseweb", "choopa", "m247", "datacamp", "packethub", "cogent",
	"gocodeit", "3xk", "hostpapa", "atlas networks",
}

func containsDC(s string) bool {
	for _, k := range dcKeywords {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// ---------- patrol ----------

type PatrolResult struct {
	Status   string `json:"status"`
	Observed string `json:"observed_ip,omitempty"`
	WinnerIP string `json:"winner_ip,omitempty"`
}

// Patrol checks the current winner once (two reads with a 32 s timeout).
func Patrol(credsPath string) (*PatrolResult, error) {
	c, err := LoadCreds(credsPath)
	if err != nil {
		return nil, err
	}
	w := c.Winner
	if w == nil || w.ProxyHost == "" {
		return &PatrolResult{Status: "NO_WINNER"}, nil
	}
	ip := EgressIP(w, 32*time.Second)
	if ip == "" {
		ip = EgressIP(w, 32*time.Second)
	}
	if ip == "" {
		AppendHistory(HistoryEntry{Account: strings.TrimPrefix(strings.TrimSuffix(filepath.Base(credsPath), ".json"), "creds-"), Kind: "patrol", Status: "DOWN", ExitIP: w.ExitIP})
		return &PatrolResult{Status: "DOWN"}, nil
	}
	label := strings.TrimSuffix(filepath.Base(credsPath), ".json")
	label = strings.TrimPrefix(label, "creds-")
	if ip == w.ExitIP {
		AppendHistory(HistoryEntry{Account: label, Kind: "patrol", Status: "HEALTHY", ExitIP: w.ExitIP, Observed: ip})
		return &PatrolResult{Status: "HEALTHY", Observed: ip, WinnerIP: w.ExitIP}, nil
	}
	AppendHistory(HistoryEntry{Account: label, Kind: "patrol", Status: "DRIFTED", ExitIP: w.ExitIP, Observed: ip})
	return &PatrolResult{Status: "DRIFTED", Observed: ip, WinnerIP: w.ExitIP}, nil
}

// ---------- batch helpers used by the app ----------

// AccountStatus is a lightweight view for the UI table.
type AccountStatus struct {
	Label    string `json:"label"`
	Creds    string `json:"creds"`
	Country  string `json:"country"`
	ExitIP   string `json:"exit_ip"`
	Tier     string `json:"tier"`
	ISP      string `json:"isp"`
	Status   string `json:"status"`
	Observed string `json:"observed,omitempty"`
}

// InspectAccount builds the table row (no network call).
func InspectAccount(credsPath string) *AccountStatus {
	c, _ := LoadCreds(credsPath)
	if c == nil {
		return &AccountStatus{Creds: credsPath, Status: "BAD_CREDS"}
	}
	out := &AccountStatus{Creds: credsPath, Status: "NO_WINNER"}
	if c.NetworkName != "" {
		out.Label = c.NetworkName
	} else {
		out.Label = strings.TrimSuffix(filepath.Base(credsPath), ".json")
	}
	if c.Winner != nil {
		out.Country = c.Winner.Country
		out.ExitIP = c.Winner.ExitIP
		if c.Winner.Tier != nil {
			out.Tier = *c.Winner.Tier
		}
		if c.Winner.Screen != nil && c.Winner.Screen.IPAPI != nil {
			out.ISP = str(c.Winner.Screen.IPAPI["isp"])
		}
		out.Status = "PINNED"
	}
	return out
}

// ---------- math helpers ----------

func toMB(bps float64) float64 {
	return math.Round(bps/1e6*10) / 10
}

// BandwidthMB returns the estimated bandwidth in MB/s (for UI display).
func BandwidthMB(p Provider) float64 { return toMB(p.BPS) }

// net helpers kept here to avoid unused-import churn later.
var _ = net.IPv4len
var _ atomic.Bool
var _ sync.Mutex

// CountryLocations returns all countries with provider counts (used by the picker).
func CountryLocations(token string) ([]Location, error) {
	all, err := locate(token, "")
	if err != nil {
		return nil, err
	}
	out := make([]Location, 0, len(all))
	for _, l := range all {
		if l.LocationType == "country" {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ProviderCount > out[j].ProviderCount })
	return out, nil
}

// PoolStats describes the provider pool for a country relative to the local registry.
type PoolStats struct {
	Country    string         `json:"country"`
	Total      int            `json:"total"`
	Fresh      int            `json:"fresh"`
	Used       int            `json:"used"`
	Cities     int            `json:"cities"`
	CityCounts map[string]int `json:"city_counts"`
	Top        []Provider     `json:"top"`
}

// PoolStatsFor enumerates the country pool and splits it by the registry.
func PoolStatsFor(credsPath, country string) (*PoolStats, error) {
	cp, err := Enumerate(credsPath, country, "")
	if err != nil {
		return nil, err
	}
	reg := LoadRegistry()
	usedProv := reg.UsedProviders()
	stats := &PoolStats{Country: strings.ToUpper(country), Total: len(cp.Providers), CityCounts: map[string]int{}}
	for _, p := range cp.Providers {
		city := str(p.Location["city"])
		if city == "" {
			city = "unknown"
		}
		stats.CityCounts[city]++
		if usedProv[p.ClientID] {
			stats.Used++
		} else {
			stats.Fresh++
		}
	}
	stats.Cities = len(stats.CityCounts)
	// top fresh providers by bandwidth
	fresh := make([]Provider, 0, len(cp.Providers))
	for _, p := range cp.Providers {
		if !usedProv[p.ClientID] {
			fresh = append(fresh, p)
		}
	}
	sort.SliceStable(fresh, func(i, j int) bool { return fresh[i].BPS > fresh[j].BPS })
	if len(fresh) > 12 {
		fresh = fresh[:12]
	}
	stats.Top = fresh
	return stats, nil
}

// BindResult is returned by BindDetailed.
type BindResult struct {
	OK     bool    `json:"ok"`
	Winner *Winner `json:"winner,omitempty"`
	Error  string  `json:"error,omitempty"`
	Tried  int     `json:"tried"`
}

// Attempt is one provider try during a bind.
type Attempt struct {
	ProviderID string `json:"provider_id"`
	City       string `json:"city,omitempty"`
	ExitIP     string `json:"exit_ip,omitempty"`
	Verdict    string `json:"verdict"`
	Tier       string `json:"tier,omitempty"`
	ISP        string `json:"isp,omitempty"`
	IPPure     *int   `json:"ippure,omitempty"`
	Scam       *int   `json:"scamalytics,omitempty"`
	UsedIP     bool   `json:"used_ip,omitempty"`
	Skip       string `json:"skip,omitempty"`
	Note       string `json:"note,omitempty"`
	Millis     int    `json:"millis,omitempty"`
}

// BindDetailed pins providers one by one and records every attempt for the UI.
func BindDetailed(credsPath, country string) (*BindResult, []Attempt, error) {
	return BindDetailedCtx(context.Background(), credsPath, country, 0, nil)
}

// BindDetailedCtx is BindDetailed with cancellation and progress reporting.
// maxTries caps how many providers are screened (0 = 20).
func BindDetailedCtx(ctx context.Context, credsPath, country string, maxTries int, onProgress func(Progress)) (*BindResult, []Attempt, error) {
	if maxTries <= 0 {
		maxTries = 20
	}
	emit := func(p Progress) {
		if onProgress != nil {
			onProgress(p)
		}
	}
	start := time.Now()
	reg := LoadRegistry()
	usedProv := reg.UsedProviders()
	usedIPs := reg.UsedIPs()
	cp, err := Enumerate(credsPath, country, "")
	if err != nil {
		return nil, nil, err
	}
	country = strings.ToUpper(country)
	// only providers that would actually be tried count toward the total
	candidates := make([]Provider, 0, len(cp.Providers))
	for _, p := range cp.Providers {
		if !usedProv[p.ClientID] {
			candidates = append(candidates, p)
		}
	}
	var attempts []Attempt
	tried := 0
	for _, p := range candidates {
		if ctx.Err() != nil {
			break
		}
		if tried >= maxTries {
			break
		}
		tried++
		city := str(p.Location["city"])
		att := Attempt{ProviderID: p.ClientID, City: city}
		attemptStart := time.Now()
		emit(Progress{Index: tried, Total: len(candidates), Step: "cooling", City: city,
			Text: "pinning provider", Elapsed: int(time.Since(start).Milliseconds())})
		resp, err := CreateProxyCtx(ctx, credsPath, p.ClientID, 0, func(d time.Duration) {
			emit(Progress{Index: tried, Total: len(candidates), Step: "cooling", City: city,
				Text: fmt.Sprintf("releasing the old exit, waiting %s", d), Elapsed: int(time.Since(start).Milliseconds())})
		})
		if err != nil || resp["error"] != nil {
			if ctx.Err() != nil {
				break
			}
			att.Verdict = "create_fail"
			if err != nil {
				att.Note = err.Error()
			} else {
				att.Note = errorMessage(resp)
				if att.Note == "" {
					att.Note = "auth-client refused"
				}
			}
			att.Millis = int(time.Since(attemptStart).Milliseconds())
			attempts = append(attempts, att)
			continue
		}
		w := WinnerFromResponse(resp, p.ClientID, country)
		screen := ScreenCandidateCtx(ctx, w, func(step string) {
			emit(Progress{Index: tried, Total: len(candidates), Step: step, City: city,
				Text: "checking " + step, Elapsed: int(time.Since(start).Milliseconds())})
		})
		if ctx.Err() != nil {
			break
		}
		att.Verdict = screen.Verdict
		att.ExitIP = screen.ExitIP
		if screen.Tier != nil {
			att.Tier = *screen.Tier
		}
		if screen.IPPure != nil && screen.IPPure.FraudScore != nil {
			att.IPPure = screen.IPPure.FraudScore
		}
		if screen.Scamalytics != nil && screen.Scamalytics.FraudScore != nil {
			att.Scam = screen.Scamalytics.FraudScore
		}
		if screen.IPAPI != nil {
			att.ISP = str(screen.IPAPI["isp"])
		}
		if screen.ExitIP != "" && usedIPs[screen.ExitIP] {
			att.UsedIP = true
			att.Skip = "exit IP already in use"
		}
		if screen.Verdict == "pass" && !att.UsedIP && screen.IPPure != nil && screen.IPPure.FraudScore != nil && *screen.IPPure.FraudScore > 35 {
			att.Skip = "IPPure > 35"
		}
		att.Millis = int(time.Since(attemptStart).Milliseconds())
		attempts = append(attempts, att)
		emit(Progress{Index: tried, Total: len(candidates), Step: "done", City: city, ExitIP: screen.ExitIP,
			Verdict: screen.Verdict, Text: screen.Verdict, Elapsed: int(time.Since(start).Milliseconds())})
		if screen.Verdict != "pass" || screen.ExitIP == "" || usedIPs[screen.ExitIP] {
			continue
		}
		// strict gate: skip high IPPure scores so a dead node is not replaced by junk
		if screen.IPPure != nil && screen.IPPure.FraudScore != nil && *screen.IPPure.FraudScore > 35 {
			continue
		}
		w.ExitIP = screen.ExitIP
		w.Screen = screen
		w.Tier = screen.Tier
		w.TierRank = screen.TierRank
		c, err := LoadCreds(credsPath)
		if err == nil {
			c.Winner = w
			_ = SaveCreds(credsPath, c)
		}
		reg.MarkUsed(strings.TrimSuffix(filepath.Base(credsPath), ".json"), p.ClientID, country, screen.ExitIP)
		_ = SaveRegistry(reg)
		tier := ""
		if screen.Tier != nil {
			tier = *screen.Tier
		}
		AppendHistory(HistoryEntry{Account: strings.TrimPrefix(strings.TrimSuffix(filepath.Base(credsPath), ".json"), "creds-"), Kind: "bind", Status: "PASS", ExitIP: screen.ExitIP, Tier: tier})
		return &BindResult{OK: true, Winner: w, Tried: tried}, attempts, nil
	}
	if ctx.Err() != nil {
		return &BindResult{Error: "cancelled"}, attempts, nil
	}
	msg := fmt.Sprintf("no qualifying provider after %d tries", tried)
	if tried > 0 {
		fail := 0
		skips := map[string]int{}
		verdicts := map[string]int{}
		gates := 0
		for _, a := range attempts {
			switch {
			case a.Skip != "":
				skips[a.Skip]++
			case a.Verdict == "pass":
				gates++
			default:
				fail++
				v := a.Verdict
				if v == "" {
					v = "no verdict"
				}
				verdicts[v]++
			}
		}
		if len(skips) > 0 || gates > 0 || fail > 0 {
			parts := []string{}
			if fail > 0 {
				top := ""
				best := 0
				for k, n := range verdicts {
					if n > best {
						best, top = n, k
					}
				}
				parts = append(parts, fmt.Sprintf("%d failed (%s %d)", fail, top, best))
				if top == "create_fail" {
					for _, a := range attempts {
						if a.Verdict == "create_fail" && a.Note != "" {
							parts = append(parts, "first error: "+a.Note)
							break
						}
					}
				}
			}
			for k, n := range skips {
				parts = append(parts, fmt.Sprintf("%d skipped (%s)", n, k))
			}
			if gates > 0 {
				parts = append(parts, fmt.Sprintf("%d passed gates", gates))
			}
			msg += ": " + strings.Join(parts, ", ")
		}
		if len(candidates) > tried {
			msg += fmt.Sprintf(" · %d more available", len(candidates)-tried)
		}
	}
	return &BindResult{Error: msg, Tried: tried}, attempts, nil
}

// ---------- history (persistent, ~/.loomway/history.jsonl) ----------

// HistoryEntry is one recorded bind/patrol event.
type HistoryEntry struct {
	Time     string `json:"time"`
	Account  string `json:"account"`
	Kind     string `json:"kind"` // bind | patrol | rebind
	Status   string `json:"status"`
	ExitIP   string `json:"exit_ip,omitempty"`
	PrevIP   string `json:"prev_ip,omitempty"`
	Observed string `json:"observed,omitempty"`
	Tier     string `json:"tier,omitempty"`
	Note     string `json:"note,omitempty"`
}

func HistoryPath() string {
	if p := os.Getenv("LOOMWAY_HISTORY"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".loomway", "history.jsonl")
}

// AppendHistory writes one entry (best effort, never fails the caller).
func AppendHistory(e HistoryEntry) {
	if e.Time == "" {
		e.Time = time.Now().UTC().Format(time.RFC3339)
	}
	p := HistoryPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	b, _ := json.Marshal(e)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// ReadHistory returns the last n entries, newest first.
func ReadHistory(n int) []HistoryEntry {
	if n <= 0 {
		n = 100
	}
	b, err := os.ReadFile(HistoryPath())
	if err != nil {
		return []HistoryEntry{}
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	out := make([]HistoryEntry, 0, n)
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		var e HistoryEntry
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// ---------- manual scan: screen candidates, let the user pick ----------

// Candidate is one screened provider offered for manual selection.
type Candidate struct {
	ProviderID string `json:"provider_id"`
	City       string `json:"city,omitempty"`
	ExitIP     string `json:"exit_ip,omitempty"`
	ISP        string `json:"isp,omitempty"`
	Tier       string `json:"tier,omitempty"`
	IPPure     *int   `json:"ippure,omitempty"`
	Scam       *int   `json:"scamalytics,omitempty"`
	Verdict    string `json:"verdict"`
	Skip       string `json:"skip,omitempty"`
	Note       string `json:"note,omitempty"`
	Millis     int    `json:"millis,omitempty"`
}

// ScanCandidates screens up to maxTries providers and returns them without
// pinning one. The proxy slot is released after each candidate, so the account
// ends with no active exit. With includeDatacenter set, every screened
// candidate is returned (datacenter included); otherwise only passable ones.
func ScanCandidates(ctx context.Context, credsPath, country string, maxTries int, includeDatacenter bool, onProgress func(Progress)) ([]Candidate, int, error) {
	filtered := 0
	if maxTries <= 0 {
		maxTries = 10
	}
	cp, err := Enumerate(credsPath, country, "")
	if err != nil {
		return nil, 0, err
	}
	country = strings.ToUpper(country)
	reg := LoadRegistry()
	usedProv := reg.UsedProviders()
	usedIPs := reg.UsedIPs()
	candidates := make([]Provider, 0, len(cp.Providers))
	for _, p := range cp.Providers {
		if !usedProv[p.ClientID] {
			candidates = append(candidates, p)
		}
	}
	if maxTries > len(candidates) {
		maxTries = len(candidates)
	}
	out := make([]Candidate, 0, maxTries)
	for i, p := range candidates {
		if ctx.Err() != nil || i >= maxTries {
			break
		}
		tried := i + 1
		city := str(p.Location["city"])
		start := time.Now()
		emit := func(step, text string, exitIP, verdict string) {
			if onProgress != nil {
				onProgress(Progress{Index: tried, Total: maxTries, Step: step, Text: text, City: city,
					ExitIP: exitIP, Verdict: verdict, Elapsed: int(time.Since(start).Milliseconds())})
			}
		}
		emit("cooling", "pinning provider", "", "")
		resp, err := CreateProxyCtx(ctx, credsPath, p.ClientID, 0, func(d time.Duration) {
			emit("cooling", fmt.Sprintf("releasing the old exit, waiting %s", d), "", "")
		})
		if err != nil || resp["error"] != nil {
			if ctx.Err() != nil {
				break
			}
			cand := Candidate{ProviderID: p.ClientID, City: city, Verdict: "create_fail"}
			if err != nil {
				cand.Note = err.Error()
			} else {
				cand.Note = errorMessage(resp)
				if cand.Note == "" {
					cand.Note = "auth-client refused"
				}
			}
			cand.Millis = int(time.Since(start).Milliseconds())
			if includeDatacenter {
				out = append(out, cand)
			}
			emit("done", cand.Note, "", "create_fail")
			_ = cp
			continue
		}
		w := WinnerFromResponse(resp, p.ClientID, country)
		screen := ScreenCandidateCtx(ctx, w, func(step string) { emit(step, "checking "+step, "", "") })
		if ctx.Err() != nil {
			break
		}
		cand := Candidate{ProviderID: p.ClientID, City: city, Verdict: screen.Verdict, ExitIP: screen.ExitIP}
		if screen.Tier != nil {
			cand.Tier = *screen.Tier
		}
		if screen.IPPure != nil && screen.IPPure.FraudScore != nil {
			cand.IPPure = screen.IPPure.FraudScore
		}
		if screen.Scamalytics != nil && screen.Scamalytics.FraudScore != nil {
			cand.Scam = screen.Scamalytics.FraudScore
		}
		if screen.IPAPI != nil {
			cand.ISP = str(screen.IPAPI["isp"])
		}
		if screen.ExitIP != "" && usedIPs[screen.ExitIP] {
			cand.Skip = "exit IP already in use"
		}
		if screen.Verdict == "pass" && cand.Skip == "" && screen.IPPure != nil && screen.IPPure.FraudScore != nil && *screen.IPPure.FraudScore > 35 {
			cand.Skip = "IPPure > 35"
		}
		cand.Millis = int(time.Since(start).Milliseconds())
		keep := includeDatacenter || (cand.Verdict == "pass" && cand.Skip == "")
		if keep {
			out = append(out, cand)
		} else {
			filtered++
		}
		emit("done", cand.Verdict, cand.ExitIP, cand.Verdict)
		// free the slot for the next candidate (and leave no active exit behind)
		_, _ = CleanupProxies(credsPath)
	}
	return out, filtered, nil
}

// UseCandidate pins one provider from a scan and runs it through the gates once
// more, then saves it as the account's winner.
func UseCandidate(ctx context.Context, credsPath, providerID, country string) (*BindResult, *Attempt, error) {
	if providerID == "" {
		return nil, nil, fmt.Errorf("provider id is required")
	}
	start := time.Now()
	resp, err := CreateProxyCtx(ctx, credsPath, providerID, 0, nil)
	if err != nil {
		return &BindResult{Error: err.Error()}, &Attempt{Verdict: "create_fail", Note: err.Error()}, nil
	}
	if resp["error"] != nil {
		msg := errorMessage(resp)
		if msg == "" {
			msg = "auth-client refused"
		}
		return &BindResult{Error: msg}, &Attempt{Verdict: "create_fail", Note: msg, Millis: int(time.Since(start).Milliseconds())}, nil
	}
	w := WinnerFromResponse(resp, providerID, strings.ToUpper(country))
	screen := ScreenCandidateCtx(ctx, w, nil)
	att := &Attempt{ProviderID: providerID, Verdict: screen.Verdict, ExitIP: screen.ExitIP, Millis: int(time.Since(start).Milliseconds())}
	if screen.Tier != nil {
		att.Tier = *screen.Tier
	}
	if screen.IPPure != nil && screen.IPPure.FraudScore != nil {
		att.IPPure = screen.IPPure.FraudScore
	}
	if screen.Scamalytics != nil && screen.Scamalytics.FraudScore != nil {
		att.Scam = screen.Scamalytics.FraudScore
	}
	if screen.IPAPI != nil {
		att.ISP = str(screen.IPAPI["isp"])
	}
	if screen.ExitIP == "" {
		// no usable egress: release the slot again and refuse
		_, _ = CleanupProxies(credsPath)
		return &BindResult{Error: "no egress from this provider: " + screen.Verdict, Tried: 1}, att, nil
	}
	// Manual pick: the user chose this provider, so a datacenter/dirty verdict is
	// still saved. The attempt carries the verdict so the UI can show it.
	w.ExitIP = screen.ExitIP
	w.Screen = screen
	w.Tier = screen.Tier
	w.TierRank = screen.TierRank
	c, err := LoadCreds(credsPath)
	if err == nil {
		c.Winner = w
		_ = SaveCreds(credsPath, c)
	}
	reg := LoadRegistry()
	reg.MarkUsed(strings.TrimSuffix(filepath.Base(credsPath), ".json"), providerID, strings.ToUpper(country), screen.ExitIP)
	_ = SaveRegistry(reg)
	tier := ""
	if screen.Tier != nil {
		tier = *screen.Tier
	}
	AppendHistory(HistoryEntry{Account: strings.TrimPrefix(strings.TrimSuffix(filepath.Base(credsPath), ".json"), "creds-"), Kind: "bind", Status: "PASS", ExitIP: screen.ExitIP, Tier: tier})
	return &BindResult{OK: true, Winner: w, Tried: 1}, att, nil
}
