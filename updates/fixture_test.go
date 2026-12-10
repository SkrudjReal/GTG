package updates

import (
	"testing"

	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tlpack"
)

const fixtureSchema = `
update#00000001 pts:int pts_count:int = Update;
updateOne#00000002 pts:int pts_count:int = Update;
updateTwo#00000003 pts:int pts_count:int = Update;
updateFromDifference#00000004 pts:int pts_count:int = Update;
updateCurrent#00000005 pts:int pts_count:int = Update;
difference#00000006 pts:int pts_count:int = Update;
updateNewMessage#00000007 message:Message pts:int pts_count:int = Update;
message#00000008 id:int date:int message:string = Message;
user#00000009 flags:# min:flags.10?true id:long access_hash:flags.0?long username:flags.2?string phone:flags.4?string = User;
chat#0000000a id:long title:string = Chat;
channel#0000000b flags:# min:flags.10?true id:long access_hash:flags.0?long username:flags.2?string = Channel;
updates#0000000c updates:vector<Update> users:vector<User> chats:vector<Chat> date:int seq:int = Updates;
updatesCombined#0000000d updates:vector<Update> users:vector<User> chats:vector<Chat> date:int seq_start:int seq:int = Updates;
updateShort#0000000e update:Update date:int = Updates;
updates.state#0000000f pts:int qts:int date:int seq:int = updates.State;
updates.difference#00000010 new_messages:vector<Message> other_updates:vector<Update> users:vector<User> chats:vector<Chat> state:updates.State = updates.Difference;
updates.differenceSlice#00000011 new_messages:vector<Message> other_updates:vector<Update> users:vector<User> chats:vector<Chat> intermediate_state:updates.State = updates.Difference;
updates.differenceEmpty#00000012 date:int seq:int = updates.Difference;
updates.differenceTooLong#00000013 pts:int = updates.Difference;
`

func fixtureRegistry(t testing.TB) *tlpack.Registry {
	t.Helper()
	parsed, err := tlparse.Parse([]byte(fixtureSchema))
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

func fixture(t testing.TB, name string, fields map[string]any) *tlpack.Object {
	t.Helper()
	reg := fixtureRegistry(t)
	plan, ok := reg.PlanByName(name)
	if !ok {
		t.Fatalf("missing %s", name)
	}
	obj := tlpack.NewObject(plan)
	for key, value := range fields {
		if !obj.Set(key, fixtureValue(t, value)) {
			t.Fatalf("%s: set %s failed", name, key)
		}
	}
	return obj
}

func fixtureValue(t testing.TB, value any) tlpack.Value {
	t.Helper()
	switch value := value.(type) {
	case *tlpack.Object:
		return tlpack.VObject(value)
	case []any:
		list := make([]tlpack.Value, 0, len(value))
		for _, item := range value {
			list = append(list, fixtureValue(t, item))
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
