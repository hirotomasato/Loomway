package connect

import (
	"testing"

	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
)

func TestConfigParsesWithSniff(t *testing.T) {
	b, err := BuildConfigJSON(Request{Host: "h.example", UUID: "u", Mode: "tun"})
	if err != nil { t.Fatal(err) }
	ctx := include.Context(t.Context())
	if _, err := sjson.UnmarshalExtendedContext[option.Options](ctx, b); err != nil {
		t.Fatalf("config parse failed: %v", err)
	}
}
