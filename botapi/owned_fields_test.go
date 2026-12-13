package botapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http/httptest"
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

func TestUpdateFastPathOwnsFieldsAndPreservesMerges(t *testing.T) {
	const common = `{"update_id":7,"message":{"chat":{"first_name":"Ada","username":"user"},"from":{"first_name":"Ada","username":"user"},"text":"привет"}}`
	raw := []byte(common)
	var got, want Update
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !fastDecodeUpdate(raw, &got) {
		t.Fatal("unexpected fallback")
	}
	clear(raw)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("borrowed source")
	}
	*got.Message.From.Username = "edited"
	*got.Message.Chat.FirstName = "changed"
	if *got.Message.Chat.Username != "user" || got.Message.From.FirstName != "Ada" {
		t.Fatal("shared writable names")
	}
	old := got.Message
	if err := (Result{Raw: []byte(`{"update_id":9,"message":{"date":42}}`)}).Decode(&got); err != nil || got.Message != old || got.Message.Date != 42 || *got.Message.Text != "привет" {
		t.Fatal("message merge")
	}
}

func FuzzTypedUpdate(f *testing.F) {
	f.Add(`{"entities":[{"type":"bold","offset":0,"length":1}]}`)
	f.Add(`{"caption_entities":[{"url":"u","type":"text_link"}]}`)
	for _, s := range []string{`{"text":"ok"}`, `{"text":"a\nb"}`, `{"chat":null}`, `{"text":"ok","entities":[]}`, `{"message_id":01}`, `{"date":-9223372036854775808}`, `{"date":4,"date":6}`, `{},"update_id":44`, `{"from":{"id":3,"is_bot":true}}`, `{"chat":{"id":5},"chat":{"username":"x"}}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, body string) {
		raw := []byte(`{"update_id":7,"message":` + body + `}`)
		var got, want Update
		wantErr := json.Unmarshal(raw, &want)
		if fastDecodeUpdate(raw, &got) {
			if wantErr != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("fast decode differs from encoding/json")
			}
		} else if !reflect.DeepEqual(got, Update{}) {
			t.Fatal("partial mutation on fallback")
		}
		got = Update{}
		err := (Result{Raw: raw}).Decode(&got)
		if (err != nil) != (wantErr != nil) || err == nil && !reflect.DeepEqual(got, want) {
			t.Fatal("decode mismatch")
		}
	})
}

func TestPostBodyReplay(t *testing.T) {
	c, err := New("123:dummy")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, body := range [][]byte{nil, []byte(`{"chat_id":123}`), bytes.Repeat([]byte{0xff}, 8192)} {
		req := c.newPostRequest(context.Background(), "sendMessage", body, "application/json")
		if req.ContentLength != int64(len(body)) || req.GetBody == nil {
			t.Fatal("missing length or replay")
		}
		for i := 0; i < 3; i++ {
			reader := req.Body
			if i > 0 {
				reader, err = req.GetBody()
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := io.ReadAll(reader)
			reader.Close()
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("body %d: %v", i, err)
			}
		}
	}
}

func TestMessageEntityOwnershipAndFallback(t *testing.T) {
	const simple = `{"entities":[{"offset":2, "type":"bold", "length":5},{"url":"https://example.invalid","type":"text_link"},{"custom_emoji_id":"123","type":"custom_emoji"}],"caption_entities":[{"type":"pre","language":"go"}]}`
	for _, s := range []string{simple, `{"entities":[]}`, `{"caption_entities":[{"length":-1,"offset":9223372036854775807}]}`} {
		data := []byte(s)
		var got, want Message
		if err := json.Unmarshal(data, &want); err != nil || !fastDecodeMessage(data, &got) {
			t.Fatal(s, err)
		}
		clear(data)
		if !reflect.DeepEqual(got, want) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{`{"entities":null}`, `{"entities":[{"type":"text_mention","user":{"id":123}}]}`, `{"entities":[{"type":"a\nb"}]}`, `{"entities":[{"length":01}]}`, `{"entities":[{"type":"a",}]}`, `{"entities":[{"offset":0},]}`, `{"entities":[{"offset":0}],"entities":[]}`, `{"entities":[],"x":1}`} {
		var got, want Message
		data := []byte(s)
		if fastDecodeMessage(data, &got) || !reflect.DeepEqual(got, Message{}) {
			t.Fatal("non-atomic fallback", s)
		}
		a := json.Unmarshal(data, &want)
		b := (Result{Raw: data}).Decode(&got)
		if (a == nil) != (b == nil) || a == nil && !reflect.DeepEqual(got, want) {
			t.Fatal(s, a, b)
		}
	}
	entities := []MessageEntity{{Type: "pre", Length: 8}}
	got := Message{Entities: &entities}
	if err := (Result{Raw: []byte(`{"entities":[{"offset":1}]}`)}).Decode(&got); err != nil || got.Entities != &entities || entities[0] != (MessageEntity{Type: "pre", Offset: 1, Length: 8}) {
		t.Fatal("entity merge", err)
	}
}

func TestPopulatedMessageAliasing(t *testing.T) {
	s := "old"
	user := &User{ID: 5, FirstName: "kept"}
	m := Message{Text: &s, Caption: &s, From: user, ViaBot: user, Chat: Chat{ID: 7, Title: &s}}
	r := Result{Raw: []byte(`{"entities":[],"text":"new","from":{"id":9},"chat":{"type":"private"}}`)}
	if err := r.Decode(&m); err != nil || m.Text != &s || *m.Caption != "new" || m.From != user || m.ViaBot.ID != 9 || user.FirstName != "kept" || m.Chat.ID != 7 || m.Chat.Title != &s {
		t.Fatal("populated Message lost existing fields or pointer identity", err)
	}
	var chat Chat
	chat.Title = &s
	if err := (Result{Raw: []byte(`{"title":"updated"}`)}).Decode(&chat); err != nil || chat.Title != &s || s != "updated" {
		t.Fatal("Chat pointer replaced", err)
	}
	user.Username = &s
	if err := (Result{Raw: []byte(`{"username":"user"}`)}).Decode(user); err != nil || user.Username != &s || s != "user" {
		t.Fatal("User pointer replaced", err)
	}
}

type webhookBody struct{ buf []byte }

func (b *webhookBody) Read(p []byte) (int, error) {
	n := copy(p, `{"update_id":42}`)
	b.buf = p[:n]
	return n, io.EOF
}
func TestWebhookReleasesBodyBeforeHandler(t *testing.T) {
	body := new(webhookBody)
	handler, err := Webhook(func(_ context.Context, u Object) error {
		if string(u["update_id"]) != "42" || len(body.buf) == 0 || !bytes.Equal(body.buf, make([]byte, len(body.buf))) {
			t.Fatal("webhook retained input or lost update")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("POST", "/", body))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
}
