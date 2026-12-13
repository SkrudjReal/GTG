package runtime

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestBotMessageAttributesMatchJSON(t *testing.T) {
	for _, extra := range []string{
		`"s":"hello","nil":null,"exp":1.25e2,"array":[1,{"x":true}],"extra":{"x":"ok"}`,
		`"text":"first","text":"last","a\u002fb":"x\/y","user":"\ud83d\ude00"`,
		`"odd":"\ud800","\u006eested":{"a":1},"from":{"id":1,"id":2,"name":"x","extra":[false,null]}`,
		`"overflow":1e9999`,
		`"date":0,"date":2,"media_group_id":"9223372036854775808"`,
	} {
		raw := []byte(`{"message_id":1,"chat":{"id":2,"type":"private"},` + extra + `}`)
		var want map[string]any
		if err := json.Unmarshal(raw, &want); err != nil {
			want = nil
		}
		msg := decodeMessage(raw)
		if msg == nil || !reflect.DeepEqual(msg.Attrs, want) {
			t.Fatalf("%s: got %#v, want %#v", raw, msg, want)
		}
		if want != nil && want["media_group_id"] != nil && (msg.Date != 0 || msg.GroupedID != math.MaxInt64) {
			t.Fatalf("date=%d group=%d", msg.Date, msg.GroupedID)
		}
		if want != nil && want["text"] == "last" && msg.Text.String() != "first" {
			t.Fatalf("typed text = %q", msg.Text)
		}
	}
	if _, err := DecodeBotUpdate([]byte(`{"update_id":-1,"update_id":42}`)); err == nil {
		t.Fatal("accepted invalid first update_id")
	}
}

func TestMessagePeerFieldOwnership(t *testing.T) {
	for _, raw := range []string{
		`"chat":{"id":7,"first_name":"Ada","username":"user","type":"private"},"from":{"id":7,"username":"user","first_name":"Ada"}`,
		`"from":{"id":7,"first_name":"Ada","username":"user"},"chat":{"id":7,"username":"user","first_name":"Ada"}`,
		`"chat":{"id":7,"username":"a\\nb"},"from":{"id":8,"username":"a\nb"}`,
		`"chat":{"id":7,"username":null,"username":"second"},"from":{"id":9,"id":2,"is_bot":false,"is_bot":true}`,
	} {
		data := []byte(`{"message_id":1,` + raw + `}`)
		var want map[string]any
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatal(err)
		}
		m := decodeMessage(data)
		if m == nil || m.From == nil {
			t.Fatal(raw)
		}
		if strings.Contains(raw, `"id":9,"id":2`) && (m.From.ID != 9 || m.Chat.Username != nil || m.From.IsBot) {
			t.Fatal("duplicate peer field should keep first typed value")
		}
		clear(data)
		if !reflect.DeepEqual(m.Attrs, want) {
			t.Fatal("owned attributes differ", raw)
		}
		m.Attrs["from"].(map[string]any)["username"] = "changed"
		if !reflect.DeepEqual(m.Attrs["chat"], want["chat"]) {
			t.Fatal("shared writable maps")
		}
	}
}
