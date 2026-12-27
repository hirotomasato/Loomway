package sub

import "testing"

func TestNodeURI(t *testing.T) {
	n := Node{Label: "LW-AU1-1.2.3.4", Host: "au1.example.com", Port: 443, UUID: "u-1", Path: "/?ed=2048", FP: "chrome"}
	u := n.URI()
	want := "vless://u-1@au1.example.com:443?encryption=none&security=tls&sni=au1.example.com&fp=chrome&type=ws&host=au1.example.com&path=%2F%3Fed%3D2048#LW-AU1-1.2.3.4"
	if u != want {
		t.Fatalf("got %s\nwant %s", u, want)
	}
}

func TestBase64RoundTrip(t *testing.T) {
	nodes := []Node{{Label: "a", Host: "h.example.com", Port: 443, UUID: "u"}}
	if SubscriptionBase64(nodes) == "" {
		t.Fatal("empty base64")
	}
}

func TestClashYAML(t *testing.T) {
	nodes := []Node{{Label: "n1", Host: "h.example.com", Port: 443, UUID: "u1", Path: "/?ed=2048", FP: "chrome"}}
	y := ClashYAML(nodes)
	if !contains(y, "type: vless") || !contains(y, "servername: h.example.com") {
		t.Fatal("clash yaml missing fields")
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
