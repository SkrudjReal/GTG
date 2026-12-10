package gtg

import (
	"context"
	"testing"

	"github.com/i-execute/GTG/runtime"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

type fakeCaller struct {
	names  []string
	fields []map[string]tlpack.Value
}

func (x *fakeCaller) CallObject(_ context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	x.names = append(x.names, name)
	x.fields = append(x.fields, fields)
	reg, err := currentRegistry()
	if err != nil {
		return nil, err
	}
	object, err := tlpack.FromDynamic(reg, tl.Dynamic{Name: "userEmpty", Fields: map[string]any{"id": int32(1)}})
	if err != nil {
		return nil, err
	}
	return object, nil
}

func (*fakeCaller) Close() error { return nil }

func TestBotUsesObjectRequests(t *testing.T) {
	caller := &fakeCaller{}
	bot, err := NewBot(WithTransport(MTProto), WithMTProto(caller), WithBotToken("test-token"), WithAPI(1, "test-hash"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bot.Authorize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if caller.names[0] != "auth.importBotAuthorization" {
		t.Fatalf("authorization request: %s", caller.names[0])
	}
	if token, _ := caller.fields[0]["bot_auth_token"].String(); token != "test-token" {
		t.Fatal("authorization token")
	}
	peerRegistry, err := currentRegistry()
	if err != nil {
		t.Fatal(err)
	}
	peerObject, err := tlpack.FromDynamic(peerRegistry, tl.Dynamic{Name: "inputPeerUser", Fields: map[string]any{"user_id": int64(1), "access_hash": int64(2)}})
	if err != nil {
		t.Fatal(err)
	}
	peer := tlpack.VObject(peerObject)
	if _, err := bot.Send(context.Background(), peer, runtime.Plain("hello")); err != nil {
		t.Fatal(err)
	}
	if caller.names[1] != "messages.sendMessage" {
		t.Fatalf("send request: %s", caller.names[1])
	}
	if message, _ := caller.fields[1]["message"].String(); message != "hello" {
		t.Fatal("send message text")
	}
}
