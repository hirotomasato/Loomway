package connect

import (
	"encoding/json"
	"testing"
)

func TestBuildConfigTun(t *testing.T) {
	b, err := BuildConfigJSON(Request{Host: "au1.example.com", UUID: "u-1", Mode: "tun"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	in := cfg["inbounds"].([]any)[0].(map[string]any)
	if in["type"] != "tun" || in["auto_route"] != true {
		t.Fatalf("tun inbound wrong: %v", in)
	}
	ob := cfg["outbounds"].([]any)[0].(map[string]any)
	if ob["type"] != "vless" || ob["server"] != "au1.example.com" || ob["uuid"] != "u-1" {
		t.Fatalf("outbound wrong: %v", ob)
	}
	tr := ob["transport"].(map[string]any)
	if tr["type"] != "ws" {
		t.Fatalf("transport wrong: %v", tr)
	}
}

func TestBuildConfigMixed(t *testing.T) {
	b, _ := BuildConfigJSON(Request{Host: "h.example", UUID: "u", Mode: "mixed", MixedPort: 2081})
	var cfg map[string]any
	_ = json.Unmarshal(b, &cfg)
	in := cfg["inbounds"].([]any)[0].(map[string]any)
	if in["type"] != "mixed" || in["listen_port"].(float64) != 2081 {
		t.Fatalf("mixed inbound wrong: %v", in)
	}
}

func TestBuildConfigErrors(t *testing.T) {
	if _, err := BuildConfigJSON(Request{}); err == nil {
		t.Fatal("empty request should fail")
	}
	if _, err := BuildConfigJSON(Request{Host: "h", UUID: "u", Mode: "weird"}); err == nil {
		t.Fatal("unknown mode should fail")
	}
}

func TestBuildConfigRoutesDNS(t *testing.T) {
	b, err := BuildConfigJSON(Request{Host: "h.example", UUID: "u", Mode: "tun"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	_ = json.Unmarshal(b, &cfg)
	route := cfg["route"].(map[string]any)
	if route["default_domain_resolver"] != "system" {
		t.Fatalf("default_domain_resolver missing: %v", route["default_domain_resolver"])
	}
	rules := route["rules"].([]any)
	found := false
	for _, r := range rules {
		m := r.(map[string]any)
		if m["action"] == "hijack-dns" {
			found = true
		}
	}
	if !found {
		t.Fatalf("hijack-dns rule missing: %v", rules)
	}
	// the outbound must resolve its own server through the system resolver
	ob := cfg["outbounds"].([]any)[0].(map[string]any)
	if ob["domain_resolver"] != "system" {
		t.Fatalf("outbound domain_resolver missing: %v", ob["domain_resolver"])
	}
}

func TestBuildConfigDNSModes(t *testing.T) {
	b, _ := BuildConfigJSON(Request{Host: "h.example", UUID: "u", Mode: "tun", DNS: "cloudflare"})
	var cfg map[string]any
	_ = json.Unmarshal(b, &cfg)
	dns := cfg["dns"].(map[string]any)
	if dns["final"] != "remote" {
		t.Fatalf("dns final=%v, want remote", dns["final"])
	}
	servers := dns["servers"].([]any)
	if len(servers) != 2 {
		t.Fatalf("servers=%v", servers)
	}
	// mixed mode does not hijack DNS (the client resolves on its own)
	m, _ := BuildConfigJSON(Request{Host: "h.example", UUID: "u", Mode: "mixed"})
	var mcfg map[string]any
	_ = json.Unmarshal(m, &mcfg)
	for _, r := range mcfg["route"].(map[string]any)["rules"].([]any) {
		if r.(map[string]any)["action"] == "hijack-dns" {
			t.Fatal("mixed mode should not hijack DNS")
		}
	}
}

func TestProbeEndpoints(t *testing.T) {
	if len(probeEndpoints) < 2 {
		t.Fatal("need more than one probe endpoint")
	}
	for _, e := range probeEndpoints {
		if e == "" || (e[0] != 'h') {
			t.Fatalf("bad endpoint %q", e)
		}
	}
}

func TestBuildRouteRuleOrder(t *testing.T) {
	for _, mode := range []string{"tun", "mixed"} {
		b, err := BuildConfigJSON(Request{Host: "h.example", UUID: "u", Mode: mode})
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		_ = json.Unmarshal(b, &cfg)
		rules := cfg["route"].(map[string]any)["rules"].([]any)
		actionIdx, hijackIdx, privateIdx := -1, -1, -1
		for i, r := range rules {
			m := r.(map[string]any)
			if m["action"] == "sniff" {
				actionIdx = i
			}
			if m["action"] == "hijack-dns" {
				hijackIdx = i
			}
			if m["ip_is_private"] == true {
				privateIdx = i
			}
		}
		if mode == "tun" {
			if actionIdx < 0 || hijackIdx < 0 || privateIdx < 0 {
				t.Fatalf("tun rules incomplete: %v", rules)
			}
			if !(actionIdx < hijackIdx && hijackIdx < privateIdx) {
				t.Fatalf("tun rule order wrong: sniff=%d hijack=%d private=%d", actionIdx, hijackIdx, privateIdx)
			}
		} else {
			if hijackIdx >= 0 || actionIdx >= 0 {
				t.Fatalf("mixed mode must not sniff/hijack: %v", rules)
			}
			if privateIdx != 0 {
				t.Fatalf("mixed rules wrong: %v", rules)
			}
		}
	}
}
