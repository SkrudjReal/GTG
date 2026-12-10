package tlpack

import (
	"bytes"
	"testing"

	"github.com/i-execute/GTG/tl"
)

func buildMiniDecls() []tl.Declaration {
	return []tl.Declaration{
		{
			Name:        "peerUser",
			Constructor: 0x59511722,
			Result:      "Peer",
			Fields: []tl.Field{
				{Name: "user_id", Type: "long", Flag: -1},
			},
		},
		{
			Name:        "msg",
			Constructor: 0x11223344,
			Result:      "Msg",
			Fields: []tl.Field{
				{Name: "flags", Type: "#", Flag: -1},
				{Name: "out", Type: "flags.1?true", Flag: 1},
				{Name: "id", Type: "int", Flag: -1},
				{Name: "peer_id", Type: "Peer", Flag: -1},
				{Name: "text", Type: "string", Flag: -1},
				{Name: "views", Type: "flags.10?int", Flag: 10},
				{Name: "forwards", Type: "flags.10?int", Flag: 10},
			},
		},
	}
}

func TestBuildAndBuildAny(t *testing.T) {
	reg, err := Compile(buildMiniDecls())
	if err != nil {
		t.Fatalf("compile: %v", err)
	}

	// Build with explicit tlpack.Value fields.
	peerObj, err := reg.Build("peerUser", map[string]Value{
		"user_id": VInt64(42),
	})
	if err != nil {
		t.Fatalf("Build peerUser: %v", err)
	}
	msgObj, err := reg.Build("msg", map[string]Value{
		"out":     VTrue(),
		"id":      VInt32(7),
		"peer_id": VObject(peerObj),
		"text":    VString("hello"),
	})
	if err != nil {
		t.Fatalf("Build msg: %v", err)
	}
	wire1, err := Encode(msgObj)
	if err != nil {
		t.Fatalf("Encode msg: %v", err)
	}

	// BuildAny with native Go types + nested map constructor.
	msgAny, err := reg.BuildAny("msg", map[string]any{
		"out": true,
		"id":  7,
		"peer_id": map[string]any{
			"_":       "peerUser",
			"user_id": 42,
		},
		"text": "hello",
	})
	if err != nil {
		t.Fatalf("BuildAny msg: %v", err)
	}
	wire2, err := Encode(msgAny)
	if err != nil {
		t.Fatalf("Encode BuildAny: %v", err)
	}
	if !bytes.Equal(wire1, wire2) {
		t.Fatalf("wire mismatch: %x vs %x", wire1, wire2)
	}

	// Validation: unknown field and missing required field must fail.
	if _, err := reg.Build("peerUser", map[string]Value{"user_id": VInt64(1), "extra": VInt32(2)}); err == nil {
		t.Fatal("expected unknown field error")
	}
	if _, err := reg.Build("peerUser", map[string]Value{}); err == nil {
		t.Fatal("expected missing required field error")
	}
	if _, err := reg.BuildAny("msg", map[string]any{
		"id":      7,
		"peer_id": map[string]any{"_": "peerUser", "user_id": 42},
		"text":    12345, // wrong type
	}); err == nil {
		t.Fatal("expected type mismatch error")
	}
}

func TestObjectDynamicRoundTrip(t *testing.T) {
	reg, err := Compile(buildMiniDecls())
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	orig, err := reg.BuildAny("msg", map[string]any{
		"out":      true,
		"id":       99,
		"peer_id":  map[string]any{"_": "peerUser", "user_id": int64(777)},
		"text":     "roundtrip",
		"views":    10,
		"forwards": 3,
	})
	if err != nil {
		t.Fatalf("BuildAny: %v", err)
	}
	dyn := ObjectToDynamic(orig)
	if dyn.Name != "msg" {
		t.Fatalf("dyn.Name = %q", dyn.Name)
	}
	back, err := DynamicToObject(reg, dyn)
	if err != nil {
		t.Fatalf("DynamicToObject: %v", err)
	}
	w1, err := Encode(orig)
	if err != nil {
		t.Fatal(err)
	}
	w2, err := Encode(back)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(w1, w2) {
		t.Fatalf("roundtrip bytes mismatch: %x vs %x", w1, w2)
	}
}

func TestDecodeResultRPCErrorOnVectorMethod(t *testing.T) {
	decls := append(buildMiniDecls(), tl.Declaration{
		Name:        "rpc_error",
		Constructor: 0x2144ca19,
		Result:      "RpcError",
		Fields: []tl.Field{
			{Name: "error_code", Type: "int", Flag: -1},
			{Name: "error_message", Type: "string", Flag: -1},
		},
	})
	reg, err := Compile(decls)
	if err != nil {
		t.Fatal(err)
	}
	rpcErrObj, err := reg.Build("rpc_error", map[string]Value{
		"error_code":    VInt32(401),
		"error_message": VString("AUTH_KEY_UNREGISTERED"),
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Encode(rpcErrObj)
	if err != nil {
		t.Fatal(err)
	}
	val, unknown, err := DecodeResult(reg, raw, DefaultLimits(), "Vector<Peer>")
	if err != nil || unknown != nil {
		t.Fatalf("DecodeResult rpc_error on Vector<Peer>: val=%v unknown=%v err=%v", val, unknown, err)
	}
	got, ok := val.Object()
	if !ok || got.Plan().Name != "rpc_error" {
		t.Fatalf("expected rpc_error object, got %v", val)
	}
	msg, _ := got.Field("error_message")
	text, _ := msg.String()
	if text != "AUTH_KEY_UNREGISTERED" {
		t.Fatalf("error_message = %q", text)
	}
}
