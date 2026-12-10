package client

import (
	"testing"

	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
)

func BenchmarkRPCResultDecode(b *testing.B) {
	s := schema.Builtin()
	encoded, err := s.Encode(tl.Dynamic{Name: "error", Fields: map[string]any{"code": int32(420), "text": "FLOOD_WAIT_10"}})
	if err != nil {
		b.Fatal(err)
	}
	instance := &Client{}
	instance.snapshot.Store(builtinSnapshot())
	b.ReportAllocs()
	for b.Loop() {
		value, matched, err := instance.decodeResult(encoded, "")
		if err != nil || !matched || value.Name != "error" {
			b.Fatal("ordinary result decode mismatch")
		}
	}
}
