package api

import (
	"testing"

	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tlpack"
)

const apiFixtureSchema = `
inputPeerEmpty#7f3b18ea = InputPeer;
inputPeerSelf#7da07ec9 = InputPeer;
inputPeerUser#dde31ef3 user_id:long access_hash:long = InputPeer;
inputPeerChat#35a95cb9 chat_id:long = InputPeer;
inputPeerChannel#27bcbbfc channel_id:long access_hash:long = InputPeer;
user#d165f6b2 flags:# min:flags.10?true id:long access_hash:flags.0?long username:flags.2?string phone:flags.4?string = User;
chat#41cbf256 id:long title:string = Chat;
channel#7ad15240 flags:# min:flags.10?true id:long access_hash:flags.0?long username:flags.2?string title:string = Channel;
peerUser#59511722 user_id:long = Peer;
peerChat#36c6019a chat_id:long = Peer;
peerChannel#a2a5371e channel_id:long = Peer;
contacts.resolvedPeer#78642ae1 peer:Peer chats:vector<Chat> users:vector<User> = contacts.ResolvedPeer;
update#00000001 flags:# id:int = Update;
`

func apiRegistry(t *testing.T) *tlpack.Registry {
	t.Helper()
	parsed, err := tlparse.Parse([]byte(apiFixtureSchema))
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

func apiObject(t *testing.T, name string, fields map[string]any) *tlpack.Object {
	t.Helper()
	reg := apiRegistry(t)
	plan, ok := reg.PlanByName(name)
	if !ok {
		t.Fatalf("missing %s", name)
	}
	obj := tlpack.NewObject(plan)
	for key, value := range fields {
		converted := tlpack.Value{}
		switch value := value.(type) {
		case *tlpack.Object:
			converted = tlpack.VObject(value)
		case []any:
			list := make([]tlpack.Value, 0, len(value))
			for _, item := range value {
				switch item := item.(type) {
				case *tlpack.Object:
					list = append(list, tlpack.VObject(item))
				default:
					t.Fatalf("unsupported list item %T", item)
				}
			}
			converted = tlpack.VList(list)
		case int32:
			converted = tlpack.VInt32(value)
		case int64:
			converted = tlpack.VInt64(value)
		case string:
			converted = tlpack.VString(value)
		case bool:
			if value {
				converted = tlpack.VTrue()
			}
		default:
			t.Fatalf("unsupported fixture value %T", value)
		}
		if !obj.Set(key, converted) {
			t.Fatalf("%s: set %s failed", name, key)
		}
	}
	return obj
}
