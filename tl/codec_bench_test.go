//go:build benchmark

package tl_test

import (
	"testing"

	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
)

func BenchmarkGeneratedCodec(b *testing.B) {
	s := schema.Builtin()
	input := tl.Dynamic{Name: "error", Fields: map[string]any{"code": int32(400), "text": "FLOOD_WAIT_10"}}
	encoded, err := s.Encode(input)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("encode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			value, err := s.Encode(input)
			if err != nil {
				b.Fatal(err)
			}
			codecSink = value
		}
	})
	b.Run("decode_owned", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			value, unknown, err := s.Decode(encoded)
			if err != nil || unknown != nil {
				b.Fatal(err)
			}
			codecDynamicSink = value
		}
	})
	b.Run("decode_borrowed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			value, unknown, err := s.DecodeZeroCopy(encoded)
			if err != nil || unknown != nil {
				b.Fatal(err)
			}
			codecDynamicSink = value
		}
	})
}

var codecSink []byte
var codecDynamicSink tl.Dynamic
