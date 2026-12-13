package botapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestPlainTextRequestOwnershipAndEncoding(t *testing.T) {
	c, e := New("123:dummy", WithBaseURL("https://example.invalid/prefix"))
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	for _, s := range []string{"", "hello", strings.Repeat("x", 4096), "Лето 🎉", "<&>\n\u2028", string([]byte{255})} {
		params := Params{"chat_id": int64(math.MinInt64), "text": s}
		want, _ := json.Marshal(params)
		body, ct, err := c.encode(params)
		if err != nil || !bytes.Equal(body, want) {
			t.Fatalf("encoding %q: %v", s, err)
		}
		for _, method := range []string{"sendMessage", "getUpdates", "otherMethod"} {
			req := c.newPostRequest(context.Background(), method, body, ct)
			if req.URL.String() != c.methodURL(method) {
				t.Fatal(req.URL.Path)
			}
			req.URL.Path = "/changed"
			replay, e := req.GetBody()
			if e != nil {
				t.Fatal(e)
			}
			got, e := io.ReadAll(replay)
			replay.Close()
			req.Body.Close()
			if e != nil || !bytes.Equal(got, want) {
				t.Fatal("body replay")
			}
		}
	}
	c.value.maxUpload = 1024
	if _, _, e := c.encode(Params{"chat_id": int64(-1), "text": strings.Repeat("a", 1010)}); e != ErrLimit {
		t.Fatal("limit not enforced")
	}
}

func TestFastMessageOwnsNamesAndText(t *testing.T) {
	for _, kind := range []string{"private", "group", "supergroup", "channel", "unknown"} {
		raw := []byte(`{"chat":{"type":"` + kind + `","first_name":"Ada","username":"u"},"from":{"id":8,"username":"other"},"text":"hello"}`)
		var got, want Message
		if e := json.Unmarshal(raw, &want); e != nil {
			t.Fatal(e)
		}
		if !fastDecodeMessage(raw, &got) {
			t.Fatal("unexpected fallback")
		}
		clear(raw)
		if !reflect.DeepEqual(got, want) {
			t.Fatal("message changed with input")
		}
		*got.Chat.Username = "another"
		if *got.Chat.FirstName != "Ada" || *got.From.Username != "other" || *got.Text != "hello" {
			t.Fatal("aliased fields")
		}
	}
}
