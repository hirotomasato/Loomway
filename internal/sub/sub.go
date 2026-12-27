// Package sub builds the VLESS URI and the export formats (Clash, sing-box, curl).
package sub

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Node is one entry in the subscription.
type Node struct {
	Label string `json:"label"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Path  string `json:"path"`
	UUID  string `json:"uuid"`
	FP    string `json:"fp"`
}

// URI renders the VLESS-over-WS URI.
func (n Node) URI() string {
	host := n.Host
	port := n.Port
	if port == 0 {
		port = 443
	}
	fp := n.FP
	if fp == "" {
		fp = "chrome"
	}
	path := n.Path
	if path == "" {
		path = "/?ed=2048"
	}
	encPath := url.QueryEscape(path)
	encHost := url.QueryEscape(host)
	return fmt.Sprintf("vless://%s@%s:%d?encryption=none&security=tls&sni=%s&fp=%s&type=ws&host=%s&path=%s#%s",
		n.UUID, host, port, encHost, fp, encHost, encPath, url.QueryEscape(n.Label))
}

// SubscriptionBase64 joins URIs and base64-encodes them.
func SubscriptionBase64(nodes []Node) string {
	lines := make([]string, 0, len(nodes))
	for _, n := range nodes {
		lines = append(lines, n.URI())
	}
	return base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))
}

// ClashYAML renders a minimal mihomo/clash config.
func ClashYAML(nodes []Node) string {
	var b strings.Builder
	b.WriteString("mixed-port: 7890\nallow-lan: false\nmode: rule\nlog-level: info\n\nproxies:\n")
	for _, n := range nodes {
		fp := n.FP
		if fp == "" {
			fp = "chrome"
		}
		path := n.Path
		if path == "" {
			path = "/?ed=2048"
		}
		fmt.Fprintf(&b, "  - name: %q\n    type: vless\n    server: %s\n    port: %d\n    uuid: %s\n    network: ws\n    tls: true\n    udp: true\n    servername: %s\n    client-fingerprint: %s\n    ws-opts:\n      path: %q\n      headers:\n        Host: %s\n\n",
			n.Label, n.Host, n.Port, n.UUID, n.Host, fp, path, n.Host)
	}
	b.WriteString("rules:\n  - MATCH,PROXY\n\ndns:\n  enable: true\n")
	return b.String()
}

// SingBoxJSON renders a sing-box outbounds config for the first node.
func SingBoxJSON(nodes []Node) string {
	outbounds := []map[string]any{}
	for _, n := range nodes {
		path := n.Path
		if path == "" {
			path = "/?ed=2048"
		}
		fp := n.FP
		if fp == "" {
			fp = "chrome"
		}
		outbounds = append(outbounds, map[string]any{
			"type": "vless", "tag": n.Label,
			"server": n.Host, "server_port": n.Port, "uuid": n.UUID,
			"tls":       map[string]any{"enabled": true, "server_name": n.Host, "utls": map[string]any{"enabled": true, "fingerprint": fp}},
			"transport": map[string]any{"type": "ws", "path": path, "headers": map[string]any{"Host": n.Host}},
		})
	}
	cfg := map[string]any{
		"outbounds": outbounds,
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return string(b)
}

// ProxyOnly renders the proxy detail (for users who do not want a relay).
func ProxyOnly(host string, port int, token string, exitIP, country, isp string, ippure, scamalytics int, tier string) string {
	return fmt.Sprintf("exit_ip: %s\ncountry: %s\nisp: %s\nippure: %d\nscamalytics: %d\ntier: %s\nproxy: http://%s:@%s:%d", exitIP, country, isp, ippure, scamalytics, tier, token, host, port)
}
