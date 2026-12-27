package ur

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestTierRank(t *testing.T) {
	s := func(v int) *int { return &v }
	if r := TierRank(s(3)); r == nil || *r != 0 {
		t.Fatalf("3 should be tier 0, got %v", r)
	}
	if r := TierRank(s(20)); r == nil || *r != 1 {
		t.Fatal("20 should be tier 1")
	}
	if r := TierRank(s(50)); r == nil || *r != 3 {
		t.Fatal("50 should be tier 3")
	}
	if r := TierRank(s(51)); r == nil || *r != 4 {
		t.Fatal("51 should be tier 4")
	}
	if TierRank(nil) != nil {
		t.Fatal("nil score should be nil rank")
	}
}

func TestOutboundURL(t *testing.T) {
	w := &Winner{ProxyHost: "edge.example.com", HTTPProxyPort: 7118, AuthToken: "TOK"}
	if got := w.OutboundURL(); got != "http://TOK:@edge.example.com:7118" {
		t.Fatalf("unexpected outbound: %s", got)
	}
	if (&Winner{}).OutboundURL() != "" {
		t.Fatal("empty winner should give empty URL")
	}
}

func TestRegistryDuplicateGuard(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UR_STATE_DIR", dir)
	r := LoadRegistry()
	if len(r.Providers) != 0 {
		t.Fatal("registry should start empty")
	}
	r.MarkUsed("a1", "prov-1", "US", "1.2.3.4")
	SaveRegistry(r)
	r2 := LoadRegistry()
	if !r2.UsedProviders()["prov-1"] {
		t.Fatal("prov-1 should be marked used")
	}
	if !r2.UsedIPs()["1.2.3.4"] {
		t.Fatal("IP should be marked used")
	}
	if r2.UsedProviders()["prov-2"] {
		t.Fatal("prov-2 should not be used")
	}
}

func TestScreenVerdictHelpers(t *testing.T) {
	if !containsDC("akamai technologies") {
		t.Fatal("akamai should be datacenter")
	}
	if containsDC("telstra limited") {
		t.Fatal("telstra is not datacenter")
	}
}

func TestCredsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/creds-test.json"
	c := &Creds{APIKey: "urn_x", URNKey: "urn_x", NetworkName: "acct-1"}
	if err := SaveCreds(p, c); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCreds(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token() != "urn_x" {
		t.Fatal("token should round-trip")
	}
}

func TestCheckStatus(t *testing.T) {
	if err := checkStatus(200, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if err := checkStatus(401, map[string]any{}); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("401 should be a rejected-key error, got %v", err)
	}
	if err := checkStatus(502, map[string]any{"error": "boom"}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("502 should carry the message, got %v", err)
	}
}

func TestSleepCtx(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	start := time.Now()
	if sleepCtx(ctx, 5*time.Second) {
		t.Fatal("sleepCtx should report a cancelled context")
	}
	if time.Since(start) > time.Second {
		t.Fatal("sleepCtx did not return early on cancel")
	}
}

func TestIsLimitReached(t *testing.T) {
	if !isLimitReached(map[string]any{"error": map[string]any{"client_limit_exceeded": true}}) {
		t.Fatal("client_limit_exceeded should count as limit reached")
	}
	if isLimitReached(map[string]any{"error": map[string]any{"message": "other"}}) {
		t.Fatal("unrelated error should not count")
	}
	if isLimitReached(map[string]any{"client_id": "x"}) {
		t.Fatal("success response should not count")
	}
	if got := errorMessage(map[string]any{"error": map[string]any{"message": "plan limit"}}); got != "plan limit" {
		t.Fatalf("errorMessage=%q", got)
	}
}
