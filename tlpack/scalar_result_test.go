package tlpack

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestScalarResultPrecisionAndLimits(t *testing.T) {
	reg := compileText(t, miniSchemaV2)
	for _, test := range []struct {
		expr string
		wire []byte
		want Value
	}{
		{"int", []byte{255, 255, 255, 255}, VInt32(-1)},
		{"long", binary.LittleEndian.AppendUint64(nil, 9007199254740993), VInt64(9007199254740993)},
		{"double", binary.LittleEndian.AppendUint64(nil, math.Float64bits(1.25)), VFloat64(1.25)},
		{"string", []byte{2, 'o', 'k', 0}, VString("ok")},
		{"bytes", []byte{2, 0, 255, 0}, VBytes([]byte{0, 255})},
		{"int128", make([]byte, 16), VInt128([16]byte{})},
		{"int256", make([]byte, 32), VInt256([32]byte{})},
	} {
		t.Run(test.expr, func(t *testing.T) {
			value, unknown, err := DecodeResult(reg, test.wire, Limits{}, test.expr)
			if err != nil || unknown != nil || value.Kind() != test.want.Kind() || value.i != test.want.i || value.f != test.want.f || string(value.b) != string(test.want.b) {
				t.Fatal("scalar decode mismatch", value, err)
			}
			if _, _, err := DecodeResult(reg, test.wire[:len(test.wire)-1], Limits{}, test.expr); err == nil {
				t.Fatal("truncated scalar accepted")
			}
			if _, _, err := DecodeResult(reg, append(append([]byte(nil), test.wire...), 0), Limits{}, test.expr); err == nil {
				t.Fatal("trailing bytes accepted")
			}
		})
	}
	wire := binary.LittleEndian.AppendUint32(nil, 1)
	wire = binary.LittleEndian.AppendUint64(wire, math.MaxUint64)
	value, _, err := DecodeResult(reg, wire, Limits{}, "vector<long>")
	list, ok := value.List()
	if err != nil || !ok || len(list) != 1 {
		t.Fatal("bare vector", err)
	}
	if n, _ := list[0].Int64(); n != -1 {
		t.Fatal("signed long changed", n)
	}
}
