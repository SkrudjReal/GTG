package client

import (
	"context"
	"crypto/rand"
	"os"
	"sync/atomic"
	"testing"

	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/internal/bootstrap"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
)

// tomorrowSchemas returns the merged "layer 237" schema (the saved adjacent
// fixture with tomorrow's declarations) and the plain layer-236 schema.
func tomorrowSchemas(t *testing.T) (merged237 *tl.Schema, plain236 *tl.Schema) {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile("../schema/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	api237 := read("desktop_api_layer237.tl")
	api236 := read("desktop_api_layer236.tl")
	mtproto := read("desktop_mtproto.tl")
	options := schema.ValidateOptions{
		BuiltinLayer: schema.BuiltinLayer(),
		BuiltinDecls: 2657,
		TDLibLayer:   func(context.Context) (int, error) { return 234, nil },
	}
	report237, parsed237, err := schema.Validate(context.Background(), schema.DesktopBundle{
		API: api237, MTProto: mtproto, Meta: schema.DesktopMeta{Layer: 237},
	}, options)
	if err != nil {
		t.Fatalf("layer 237 fixture must validate: %v", err)
	}
	merged237, err = schema.Merge(parsed237, schema.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := merged237.Declaration("messages.sendFuture"); !ok {
		t.Fatal("merged schema must know tomorrow's method")
	}
	plain236, err = schema.BuildSchema(api236, mtproto)
	if err != nil {
		t.Fatal(err)
	}
	_ = report237
	return merged237, plain236
}

// TestTomorrowMethod covers the acceptance chain: the client builds tomorrow's
// request by name from the adopted schema, the wire fake decodes it, and the
// reply with a constructor unknown to the old schema decodes dynamically by
// names.
func TestTomorrowMethod(t *testing.T) {
	merged237, plain236 := tomorrowSchemas(t)

	server, err := bootstrap.StartFake(bootstrap.FakeConfig{Handshake: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetSchema(merged237)

	reply, err := merged237.Encode(tl.Dynamic{Name: "futureConfig", Fields: map[string]any{
		"expires": int32(123),
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The fake zeroes the payload it sends; keep our own copy for the old-schema view.
	replyCopy := append([]byte(nil), reply...)

	var sawTomorrow atomic.Bool
	server.SetHandler(func(request tl.Dynamic) ([]byte, error) {
		if request.Name != "messages.sendFuture" {
			return bootstrap.FakeDefaultResult(request.Name)
		}
		sawTomorrow.Store(true)
		message, ok := request.Fields["message"].(string)
		if !ok || message != "hi" {
			t.Errorf("message field = %#v", request.Fields["message"])
			return nil, bootstrap.ErrFake
		}
		return reply, nil
	})

	public, _ := server.PublicKey()
	auth, err := bootstrap.CreateAuthKeyWithKeys(context.Background(), server.Addr(), bootstrap.Intermediate, false, 1, []core.RSAPublicKey{public}, rand.Reader)
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	defer auth.Close()
	connection, err := Dial(context.Background(), configFromAuth(auth))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := connection.SetSchema(merged237, 237); err != nil {
		t.Fatal(err)
	}
	value, err := connection.Invoke(context.Background(), "messages.sendFuture", Params{
		"peer":    map[string]any{"_": "inputPeerSelf"},
		"message": "hi",
	})
	if err != nil {
		t.Fatalf("tomorrow's method must work by name: %v", err)
	}
	if !sawTomorrow.Load() {
		t.Fatal("wire fake never saw messages.sendFuture")
	}
	if expires := value.Get("expires"); expires != int32(123) {
		t.Fatalf("expires = %#v", expires)
	}

	// The same reply decoded against the old schema cannot name the constructor
	// and stays available as raw data keyed by its id — while the client above
	// read the field by name through the dynamic path (no typed Go struct exists
	// for futureConfig).
	_, unknown, err := plain236.Decode(replyCopy)
	if err != nil {
		t.Fatalf("old schema must decode the reply dynamically: %v", err)
	}
	futureID, ok := merged237.Declaration("futureConfig")
	if !ok {
		t.Fatal("futureConfig missing")
	}
	if unknown == nil || unknown.Constructor != futureID.Constructor {
		t.Fatalf("unknown = %#v, want constructor %#x", unknown, futureID.Constructor)
	}
	if len(unknown.Data) < 8 {
		t.Fatalf("raw data = %#x", unknown.Data)
	}
}
