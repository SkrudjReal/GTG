package client

import (
	"github.com/i-execute/GTG/tl"
	"testing"

	"github.com/i-execute/GTG/schema"
)

func BenchmarkRPCResultDecode(b *testing.B) {
	schema := schema.BuiltinSchema()
	encoded, err := schema.Encode(tl.Dynamic{Name: "error", Fields: map[string]any{"code": 420, "text": "FLOOD_WAIT_10"}})
	if err != nil {
		b.Fatal(err)
	}
	instance := &Client{}
	instance.schema.Store(schema)
	b.ReportAllocs()
	for b.Loop() {
		value, matched, err := instance.decodeResult(encoded, "")
		if err != nil || !matched || value.Name != "error" {
			b.Fatal("ordinary result decode mismatch")
		}
	}
}
