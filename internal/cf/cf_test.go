package cf

import "testing"

func TestNextProjectName(t *testing.T) {
	existing := []string{"au1", "au2", "au4", "de1"}
	if got := NextProjectName(existing, "au"); got != "au5" {
		t.Fatalf("expected au5, got %s", got)
	}
	if got := NextProjectName(existing, "de"); got != "de2" {
		t.Fatalf("expected de2, got %s", got)
	}
	if got := NextProjectName(nil, "fr"); got != "fr1" {
		t.Fatalf("expected fr1, got %s", got)
	}
	if got := NextProjectName([]string{"loomway-abc"}, "au"); got != "au1" {
		t.Fatalf("non-numeric names should not count, got %s", got)
	}
}

func TestNormalizeBindHostname(t *testing.T) {
	cases := map[string]string{
		"us1.example.com":   "us1.example.com",
		"myhost.example.id": "myhost.example.id", // 3-part apex stays as given
		"demo.ccwu.cc":      "node.demo.ccwu.cc",
		"example.com":       "node.example.com",
	}
	for in, want := range cases {
		got, err := NormalizeBindHostname(in)
		if err != nil || got != want {
			t.Fatalf("%s: got %s (%v), want %s", in, got, err, want)
		}
	}
	if _, err := NormalizeBindHostname("bad host"); err == nil {
		t.Fatal("space in host should error")
	}
}

func TestRenderWorkerPlaceholders(t *testing.T) {
	w := RenderWorker("11111111-2222-4333-8444-555555555555", "", "http://T:@h:1", "/", "pw", "AU1", "chrome")
	s := string(w)
	for _, bad := range []string{"__LOOMWAY_UUID__", "__LOOMWAY_OUTBOUND_PROXY__"} {
		if contains(s, bad) {
			t.Fatalf("placeholder %s left in output", bad)
		}
	}
	if !contains(s, "11111111-2222-4333-8444-555555555555") {
		t.Fatal("uuid missing")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
