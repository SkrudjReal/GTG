package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
	"github.com/i-execute/GTG/updates"
)

const mtprotoFixtureSchema = `
peerUser#59511722 user_id:long = Peer;
inputPeerUser#dde31ef3 user_id:long access_hash:long = InputPeer;
messageEntityBold#666559d3 offset:int length:int = MessageEntity;
message#7600b9d3 flags:# id:int peer_id:Peer from_id:flags.8?Peer date:int message:string = Message;
updateNewMessage#1f2b0afd message:Message pts:int pts_count:int = Update;
user#d165f6b2 flags:# min:flags.10?true id:long access_hash:flags.0?long username:flags.2?string phone:flags.4?string = User;
chat#41cbf256 id:long title:string = Chat;
updates.state#a56c2a3e pts:int qts:int date:int seq:int = updates.State;
updates.difference#00f49ca0 new_messages:vector<Message> other_updates:vector<Update> users:vector<User> chats:vector<Chat> state:updates.State = updates.Difference;
`

func mtprotoRegistry(t *testing.T) *tlpack.Registry {
	t.Helper()
	parsed, err := tlparse.Parse([]byte(mtprotoFixtureSchema))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tlpack.Compile(parsed)
	if err != nil {
		t.Fatal(err)
	}
	tlpack.Set(reg)
	return reg
}

func mtprotoObject(t *testing.T, name string, fields map[string]any) *tlpack.Object {
	t.Helper()
	reg := mtprotoRegistry(t)
	plan, ok := reg.PlanByName(name)
	if !ok {
		t.Fatalf("missing %s", name)
	}
	obj := tlpack.NewObject(plan)
	for key, value := range fields {
		if !obj.Set(key, mtprotoValue(t, value)) {
			t.Fatalf("%s: set %s failed", name, key)
		}
	}
	return obj
}

func mtprotoValue(t *testing.T, value any) tlpack.Value {
	t.Helper()
	switch value := value.(type) {
	case *tlpack.Object:
		return tlpack.VObject(value)
	case []any:
		list := make([]tlpack.Value, 0, len(value))
		for _, item := range value {
			list = append(list, mtprotoValue(t, item))
		}
		return tlpack.VList(list)
	case int32:
		return tlpack.VInt32(value)
	case int64:
		return tlpack.VInt64(value)
	case string:
		return tlpack.VString(value)
	case bool:
		if value {
			return tlpack.VTrue()
		}
	}
	t.Fatalf("unsupported fixture value %T", value)
	return tlpack.Value{}
}

type fakeMTProtoCaller struct {
	mu         sync.Mutex
	difference *tlpack.Object
	state      *tlpack.Object
	calls      []tl.Dynamic
	objects    []fakeMTRequest
	authorized bool
}

type fakeMTRequest struct {
	name   string
	fields map[string]tlpack.Value
}

func (x *fakeMTProtoCaller) Call(ctx context.Context, value tl.Dynamic) (tl.Dynamic, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.calls = append(x.calls, value)
	return tl.Dynamic{Name: "updates", Fields: map[string]any{}}, nil
}

func (x *fakeMTProtoCaller) CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.objects = append(x.objects, fakeMTRequest{name: name, fields: fields})
	if name == "updates.getState" {
		return x.state, nil
	}
	if name == "updates.getDifference" {
		return x.difference, nil
	}
	return x.state, nil
}

func (x *fakeMTProtoCaller) AuthorizeBot(ctx context.Context, token []byte) (tl.Dynamic, error) {
	x.mu.Lock()
	x.authorized = len(token) != 0
	x.mu.Unlock()
	return tl.Dynamic{Name: "auth.authorization", Fields: map[string]any{}}, nil
}

func TestMTProtoAdapterRunSendAndErrors(t *testing.T) {
	message := mtprotoObject(t, "message", map[string]any{
		"id":      int32(7),
		"date":    int32(8),
		"peer_id": mtprotoObject(t, "peerUser", map[string]any{"user_id": int64(9)}),
		"from_id": mtprotoObject(t, "peerUser", map[string]any{"user_id": int64(10)}),
		"message": "hello",
	})
	caller := &fakeMTProtoCaller{
		difference: mtprotoObject(t, "updates.difference", map[string]any{
			"new_messages":  []any{},
			"other_updates": []any{mtprotoObject(t, "updateNewMessage", map[string]any{"message": message, "pts": int32(1), "pts_count": int32(1)})},
			"users":         []any{},
			"chats":         []any{},
			"state":         mtprotoObject(t, "updates.state", map[string]any{"pts": int32(0), "qts": int32(0), "date": int32(0), "seq": int32(0)}),
		}),
		state: mtprotoObject(t, "updates.state", map[string]any{"pts": int32(1), "qts": int32(0), "date": int32(0), "seq": int32(0)}),
	}
	state, err := updates.New(updates.Snapshot{})
	if err != nil {
		t.Fatal(err)
	}
	cache := entities.New()
	if err := cache.Put(entities.Entity{ID: 9, AccessHash: 10, Kind: entities.User}); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewMTProtoAdapter(caller, state, cache, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.AuthorizeBot(context.Background(), []byte("token")); err != nil {
		t.Fatal(err)
	}
	router := NewRouter()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got Update
	if _, err := router.Handle(0, 0, func(ctx context.Context, update Update) error {
		got = update.Copy()
		cancel()
		return nil
	}, Type(KindMessage)); err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(WithTransport(TransportMTProto), WithMTProto(adapter), WithRouter(router))
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("run = %v", err)
	}
	if got.Transport != TransportMTProto || got.Message == nil || got.Message.Text.String() != "hello" || got.Message.Chat.ID != 9 || got.UserID() != 10 {
		t.Fatalf("update = %#v", got)
	}
	if _, err := client.Send(context.Background(), 9, FormattedText{Text: "hello", Entities: []Entity{{Type: "bold", Offset: 0, Length: 5}}}); err != nil {
		t.Fatal(err)
	}
	caller.mu.Lock()
	var sent fakeMTRequest
	for _, value := range caller.objects {
		if value.name == "messages.sendMessage" {
			sent = value
		}
	}
	authorized := caller.authorized
	caller.mu.Unlock()
	sentText := ""
	if sent.fields != nil {
		if message, ok := sent.fields["message"]; ok {
			sentText, _ = message.String()
		}
	}
	_, sentEntities := sent.fields["entities"]
	if !authorized || sent.fields == nil || sentText != "hello" || !sentEntities {
		t.Fatalf("send = %#v authorized=%t", sent, authorized)
	}
	if _, err := client.AnswerCallback(context.Background(), Bytes("id"), "", false); !errors.Is(err, ErrTransport) {
		t.Fatalf("callback error = %v", err)
	}
	if _, err := client.AnswerInline(context.Background(), Bytes("id"), []InlineResult{{ID: "one", Title: "one", Text: "one"}}, 0); !errors.Is(err, ErrTransport) {
		t.Fatalf("inline error = %v", err)
	}
}

func TestDecodeMTProtoUpdateVariants(t *testing.T) {
	callback, err := DecodeMTProtoUpdate(tl.Dynamic{Name: "updateBotCallbackQuery", Fields: map[string]any{
		"query_id": int64(1),
		"user_id":  int64(2),
		"peer":     tl.Dynamic{Name: "peerUser", Fields: map[string]any{"user_id": int64(3)}},
		"msg_id":   int32(4),
		"data":     []byte("data"),
	}})
	if err != nil || len(callback) != 1 || callback[0].CallbackQuery == nil || callback[0].CallbackQuery.Data.String() != "data" {
		t.Fatalf("callback = %#v %v", callback, err)
	}
	inline, err := DecodeMTProtoUpdate(tl.Dynamic{Name: "updateBotInlineQuery", Fields: map[string]any{"query_id": int64(1), "user_id": int64(2), "query": "q", "offset": ""}})
	if err != nil || len(inline) != 1 || inline[0].InlineQuery == nil || inline[0].InlineQuery.Query.String() != "q" {
		t.Fatalf("inline = %#v %v", inline, err)
	}
	unknown, err := DecodeMTProtoUpdate(tl.Dynamic{Name: "updateUnknown", Fields: map[string]any{}})
	if err != nil || unknown != nil {
		t.Fatalf("unknown = %#v %v", unknown, err)
	}
}
