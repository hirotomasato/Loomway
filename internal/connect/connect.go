// Package connect runs an embedded sing-box instance for one VLESS relay.
package connect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
)

// Request selects the relay and the tunnel mode.
type Request struct {
	Host            string `json:"host"`
	UUID            string `json:"uuid"`
	Path            string `json:"path,omitempty"`
	Fingerprint     string `json:"fingerprint,omitempty"`
	Label           string `json:"label,omitempty"`
	Mode            string `json:"mode,omitempty"` // "tun" or "mixed"
	MixedPort       int    `json:"mixed_port,omitempty"`
	TunName         string `json:"tun_name,omitempty"`
	MTU             int    `json:"mtu,omitempty"`
	ClashController string `json:"clash_controller,omitempty"`
	DNS             string `json:"dns,omitempty"` // "system" | "cloudflare" | "google"
	Debug           bool   `json:"debug,omitempty"`
}

// Status is the current tunnel state.
type Status struct {
	Connected     bool   `json:"connected"`
	Mode          string `json:"mode,omitempty"`
	Host          string `json:"host,omitempty"`
	Label         string `json:"label,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
	Uptime        string `json:"uptime,omitempty"`
	MixedAddr     string `json:"mixed_addr,omitempty"`
	Interface     string `json:"interface,omitempty"`
	Error         string `json:"error,omitempty"`
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	UpRate        int64  `json:"up_rate"`
	DownRate      int64  `json:"down_rate"`
	AutoReconnect bool   `json:"auto_reconnect"`
	Reconnects    int    `json:"reconnects"`
	Healthy       bool   `json:"healthy"`
	LastCheck     string `json:"last_check,omitempty"`
	DNS           string `json:"dns,omitempty"`
}

// Manager owns the single sing-box instance.
type Manager struct {
	mu       sync.Mutex
	inst     *box.Box
	status   Status
	started  time.Time
	req      Request
	clashURL string
	clashKey string

	up      atomic.Int64
	down    atomic.Int64
	lastUp  atomic.Int64
	lastDn  atomic.Int64
	reconn  atomic.Int64
	healthy atomic.Bool

	hcCancel context.CancelFunc
	hcWG     sync.WaitGroup

	autoReconnect bool
	hcInterval    time.Duration
	fallback      []Request
	fallbackIdx   int
}

func NewManager() *Manager { return &Manager{hcInterval: 30 * time.Second} }

// SetAutoReconnect enables the periodic health check and reconnect.
func (m *Manager) SetAutoReconnect(on bool) {
	m.mu.Lock()
	m.autoReconnect = on
	connected := m.status.Connected
	m.status.AutoReconnect = on
	m.mu.Unlock()
	if on && connected {
		m.healthy.Store(true) // optimistic until the first probe
		m.stopHealthCheck()
		m.startHealthCheck()
	} else if !on {
		m.stopHealthCheck()
		m.healthy.Store(true)
	}
}

// SetFallback gives the manager alternate relays to try when reconnect fails.
func (m *Manager) SetFallback(nodes []Request) {
	m.mu.Lock()
	m.fallback = nodes
	m.fallbackIdx = 0
	m.mu.Unlock()
}

// SetHealthInterval changes the check period (tests).
func (m *Manager) SetHealthInterval(d time.Duration) {
	m.mu.Lock()
	m.hcInterval = d
	m.mu.Unlock()
}

// BuildConfigJSON builds the sing-box JSON config for a request.
const (
	clashKey  = "loomway"
	clashPort = "9091"
	clashAddr = "127.0.0.1:" + clashPort
)

func logOutput(debug bool) string {
	if debug {
		return "stderr"
	}
	return ""
}

// logLevel returns the sing-box log level for the tunnel.
func logLevel(debug bool) string {
	if debug {
		return "debug"
	}
	return "warn"
}

// buildDNS builds the dns block. "system" keeps the OS resolver; "cloudflare"
// and "google" send DNS through the proxy, while the relay host itself is always
// resolved by the system resolver (outbound domain_resolver, no loop).
// systemServer returns the "system" DNS server entry. On Unix the OS resolver
// is read from /etc/resolv.conf and used as a plain UDP server; Windows keeps
// the native local resolver.
func systemServer() map[string]any {
	if runtime.GOOS != "windows" {
		if ip := resolvConfServer(); ip != "" {
			return map[string]any{"tag": "system", "type": "udp", "server": ip}
		}
	}
	return map[string]any{"tag": "system", "type": "local"}
}

// resolvConfServer returns the first nameserver in /etc/resolv.conf.
func resolvConfServer() string {
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "nameserver") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				return f[1]
			}
		}
	}
	return ""
}

func buildDNS(tunnelMode, dnsMode string) map[string]any {
	// TUN hijacks the OS resolver; default to DoH via the relay so DNS does not
	// leak to the local network. Mixed mode leaves resolution to the client.
	dnsMode = strings.ToLower(dnsMode)
	if dnsMode == "" && tunnelMode == "tun" {
		dnsMode = "cloudflare"
	}
	remote := ""
	sni := ""
	switch dnsMode {
	case "cloudflare":
		remote, sni = "1.1.1.1", "one.one.one.one"
	case "google":
		remote, sni = "8.8.8.8", "dns.google"
	}
	if remote == "" {
		return map[string]any{
			"servers": []map[string]any{systemServer()},
			"final":   "system",
		}
	}
	return map[string]any{
		"servers": []map[string]any{
			systemServer(),
			{
				"tag": "remote", "type": "https",
				"server": remote, "server_port": 443, "path": "/dns-query",
				"detour": "proxy",
				"tls":    map[string]any{"enabled": true, "server_name": sni},
			},
		},
		"rules": []map[string]any{
			{"ip_is_private": true, "server": "system"},
		},
		"final": "remote",
	}
}

// buildRouteRules returns the route rules for the mode.
func buildRouteRules(mode string) []map[string]any {
	rules := []map[string]any{}
	if mode == "tun" {
		// Windows points the TUN adapter's DNS server at the interface itself, so
		// the OS resolver sends DNS packets into the tun. Sniff first (the
		// protocol item only matches after the sniff action) and hijack those
		// packets into sing-box's DNS module. Private networks (the LAN resolver,
		// the relay's own resolution) are matched only after the DNS rule.
		rules = append(rules,
			map[string]any{"action": "sniff"},
			map[string]any{"protocol": []string{"dns"}, "action": "hijack-dns"},
		)
	}
	rules = append(rules, map[string]any{"ip_is_private": true, "outbound": "direct"})
	return rules
}

func BuildConfigJSON(req Request) ([]byte, error) {
	if req.Host == "" || req.UUID == "" {
		return nil, fmt.Errorf("host and uuid are required")
	}
	if req.ClashController == "" {
		req.ClashController = clashAddr
	}
	path := req.Path
	if path == "" {
		path = "/?ed=2048"
	}
	fp := req.Fingerprint
	if fp == "" {
		fp = "chrome"
	}
	mode := req.Mode
	if mode == "" {
		mode = "tun"
	}

	inbounds := []map[string]any{}
	switch mode {
	case "tun":
		name := req.TunName
		if name == "" {
			name = "loomway0"
		}
		mtu := req.MTU
		if mtu == 0 {
			mtu = 1500
		}
		inbounds = append(inbounds, map[string]any{
			"type": "tun", "tag": "tun-in", "interface_name": name,
			"address": []string{"172.19.0.1/30"}, "auto_route": true,
			"stack": "system", "mtu": mtu,
		})
	case "mixed":
		port := req.MixedPort
		if port == 0 {
			port = 2080
		}
		inbounds = append(inbounds, map[string]any{
			"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1",
			"listen_port": port,
		})
	default:
		return nil, fmt.Errorf("unknown mode: %s", mode)
	}

	cfg := map[string]any{
		"log":      map[string]any{"level": logLevel(req.Debug), "timestamp": false, "output": logOutput(req.Debug)},
		"inbounds": inbounds,
		"outbounds": []map[string]any{
			{
				"type": "vless", "tag": "proxy",
				"server": req.Host, "server_port": 443, "uuid": req.UUID,
				"domain_resolver": "system",
				"tls": map[string]any{
					"enabled": true, "server_name": req.Host,
					"utls": map[string]any{"enabled": true, "fingerprint": fp},
				},
				"transport": map[string]any{
					"type": "ws", "path": path,
					"headers": map[string]any{"Host": req.Host},
				},
			},
			{"type": "direct", "tag": "direct"},
		},
		"dns": buildDNS(mode, req.DNS),
		"route": map[string]any{
			"auto_detect_interface":   true,
			"default_domain_resolver": "system",
			"final":                   "proxy",
			"rules":                   buildRouteRules(mode),
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{
				"external_controller": req.ClashController, "secret": clashKey,
			},
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// Connect starts an embedded sing-box instance. Any previous instance is stopped.
func (m *Manager) Connect(req Request) Status {
	m.stopHealthCheck()
	m.mu.Lock()
	if m.inst != nil {
		_ = m.inst.Close()
		m.inst = nil
	}
	m.status = Status{Error: "", AutoReconnect: m.autoReconnect}
	st := m.connectLocked(req)
	m.mu.Unlock()
	if st.Connected {
		m.startHealthCheck()
	}
	return st
}

func (m *Manager) connectLocked(req Request) Status {
	// close the previous instance first: the Clash API port and TUN name are fixed
	if m.inst != nil {
		_ = m.inst.Close()
		m.inst = nil
	}
	b, err := BuildConfigJSON(req)
	if err != nil {
		m.status.Error = err.Error()
		return m.status
	}
	ctx := include.Context(context.Background())
	opts, err := sjson.UnmarshalExtendedContext[option.Options](ctx, b)
	if err != nil {
		m.status.Error = "config: " + err.Error()
		return m.status
	}
	inst, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		m.status.Error = "start: " + err.Error()
		return m.status
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		m.status.Error = "start: " + err.Error()
		return m.status
	}
	m.inst = inst
	m.req = req
	m.started = time.Now()
	m.up.Store(0)
	m.down.Store(0)
	m.lastUp.Store(0)
	m.lastDn.Store(0)
	mode := req.Mode
	if mode == "" {
		mode = "tun"
	}
	m.status = Status{
		Connected: true, Mode: mode, Host: req.Host, Label: req.Label,
		StartedAt:     m.started.UTC().Format(time.RFC3339),
		AutoReconnect: m.autoReconnect, Reconnects: int(m.reconn.Load()), Healthy: true,
		DNS: req.DNS,
	}
	if mode == "mixed" {
		port := req.MixedPort
		if port == 0 {
			port = 2080
		}
		m.status.MixedAddr = fmt.Sprintf("127.0.0.1:%d", port)
	} else {
		name := req.TunName
		if name == "" {
			name = "loomway0"
		}
		m.status.Interface = name
	}
	return m.status
}

// Disconnect stops the tunnel.
func (m *Manager) Disconnect() Status {
	m.stopHealthCheck()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inst != nil {
		_ = m.inst.Close()
		m.inst = nil
	}
	m.status = Status{AutoReconnect: m.autoReconnect}
	return m.status
}

// ResetStats zeroes the traffic counters of the current session.
func (m *Manager) ResetStats() {
	m.up.Store(0)
	m.down.Store(0)
	m.lastUp.Store(0)
	m.lastDn.Store(0)
	m.mu.Lock()
	m.status.UploadBytes = 0
	m.status.DownloadBytes = 0
	m.status.UpRate = 0
	m.status.DownRate = 0
	m.mu.Unlock()
}

// Status returns the current state (uptime, counters and rates on the fly).
func (m *Manager) Status() Status {
	m.mu.Lock()
	st := m.status
	m.mu.Unlock()
	if !st.Connected {
		return st
	}
	st.Uptime = time.Since(m.started).Round(time.Second).String()
	if up, dn, ok := m.fetchTotals(); ok {
		pu, pd := m.lastUp.Load(), m.lastDn.Load()
		st.UpRate = up - pu
		st.DownRate = dn - pd
		if st.UpRate < 0 {
			st.UpRate = 0
		}
		if st.DownRate < 0 {
			st.DownRate = 0
		}
		m.lastUp.Store(up)
		m.lastDn.Store(dn)
		st.UploadBytes = up
		st.DownloadBytes = dn
	}
	m.mu.Lock()
	if m.inst != nil {
		m.status.UploadBytes = st.UploadBytes
		m.status.DownloadBytes = st.DownloadBytes
		m.status.UpRate = st.UpRate
		m.status.DownRate = st.DownRate
		if m.autoReconnect {
			m.status.Healthy = m.healthy.Load()
		} else {
			m.status.Healthy = true // not being probed; connected means healthy
		}
		m.status.Reconnects = int(m.reconn.Load())
	}
	m.mu.Unlock()
	return st
}

// fetchTotals reads upload/download totals from the Clash API.
func (m *Manager) fetchTotals() (up int64, down int64, ok bool) {
	req, err := http.NewRequest("GET", "http://"+clashAddr+"/connections", nil)
	if err != nil {
		return 0, 0, false
	}
	req.Header.Set("Authorization", "Bearer "+clashKey)
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return 0, 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, 0, false
	}
	var d struct {
		UploadTotal   int64 `json:"uploadTotal"`
		DownloadTotal int64 `json:"downloadTotal"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&d) != nil {
		return 0, 0, false
	}
	return d.UploadTotal, d.DownloadTotal, true
}

// ---------- health check + auto reconnect ----------

func (m *Manager) startHealthCheck() {
	m.mu.Lock()
	interval := m.hcInterval
	var checkNow bool
	checkNow = m.autoReconnect && interval > 0
	m.mu.Unlock()
	if !checkNow {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.hcCancel = cancel
	m.hcWG.Add(1)
	go func() {
		defer m.hcWG.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		fails := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if m.probe() {
				fails = 0
				m.healthy.Store(true)
			} else {
				fails++
				m.healthy.Store(false)
				if fails >= 2 {
					fails = 0
					m.reconnect(ctx)
				}
			}
		}
	}()
}

func (m *Manager) stopHealthCheck() {
	m.mu.Lock()
	cancel := m.hcCancel
	m.hcCancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.hcWG.Wait()
}

// probe checks the tunnel by fetching a tiny URL through it.
// probeEndpoints are tried in order; any HTTP success through the tunnel counts.
var probeEndpoints = []string{
	"http://cp.cloudflare.com/generate_204",
	"https://api.ipify.org?format=json",
	"https://1.1.1.1/cdn-cgi/trace",
}

func (m *Manager) probe() bool {
	m.mu.Lock()
	if !m.status.Connected {
		m.mu.Unlock()
		return false
	}
	req := m.req
	mixed := m.status.MixedAddr
	m.mu.Unlock()

	tr := &http.Transport{}
	if req.Mode == "mixed" && mixed != "" {
		if pu, err := url.Parse("http://" + mixed); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	c := &http.Client{Timeout: 8 * time.Second, Transport: tr}
	for _, endpoint := range probeEndpoints {
		resp, err := c.Get(endpoint)
		if err != nil {
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			return true
		}
	}
	return false
}

// probeUnlocked probes the currently connected tunnel while m.mu is held.
func (m *Manager) probeUnlocked(delay time.Duration) bool {
	st := m.status
	req := m.req
	m.mu.Unlock()
	time.Sleep(delay)
	ok := m.probeState(req, st)
	m.mu.Lock()
	return ok
}

// probeState probes a tunnel state without locking.
func (m *Manager) probeState(req Request, st Status) bool {
	tr := &http.Transport{}
	if req.Mode == "mixed" && st.MixedAddr != "" {
		if pu, err := url.Parse("http://" + st.MixedAddr); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	c := &http.Client{Timeout: 8 * time.Second, Transport: tr}
	resp, err := c.Get("http://cp.cloudflare.com/generate_204")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == 204 || resp.StatusCode == 200
}

func (m *Manager) reconnect(ctx context.Context) {
	m.mu.Lock()
	req := m.req
	was := m.autoReconnect
	if !was {
		m.mu.Unlock()
		return
	}
	if m.inst != nil {
		_ = m.inst.Close()
		m.inst = nil
	}
	st := m.connectLocked(req)
	if st.Connected && !m.probeUnlocked(600*time.Millisecond) {
		st = Status{}
	}
	if (!st.Connected) && len(m.fallback) > 0 {
		// rotate through the alternate relays, same mode and ports
		for i := 0; i < len(m.fallback); i++ {
			alt := m.fallback[(m.fallbackIdx+i)%len(m.fallback)]
			if alt.Host == req.Host && alt.UUID == req.UUID {
				continue
			}
			alt.Mode = req.Mode
			alt.MixedPort = req.MixedPort
			alt.TunName = req.TunName
			alt.MTU = req.MTU
			if alt.Path == "" {
				alt.Path = req.Path
			}
			st = m.connectLocked(alt)
			if st.Connected && !m.probeUnlocked(600*time.Millisecond) {
				st = Status{}
			}
			if st.Connected {
				m.fallbackIdx = (m.fallbackIdx + i + 1) % len(m.fallback)
				m.req = alt
				break
			}
		}
	}
	m.mu.Unlock()
	if st.Connected {
		m.reconn.Add(1)
		m.healthy.Store(true)
		m.mu.Lock()
		m.status.Reconnects = int(m.reconn.Load())
		m.status.Label = m.req.Label
		m.status.Host = m.req.Host
		m.mu.Unlock()
	}
}

// ---------- helpers used by tests/UI ----------

// ClashAddr returns the local controller address.
func ClashAddr() string { return clashAddr }

// ClashSecret returns the controller bearer token.
func ClashSecret() string { return clashKey }

var _ = net.Dial
var _ = url.Parse
