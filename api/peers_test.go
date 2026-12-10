package api

import (
	"context"
	"testing"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/tlpack"
)

type sequenceCapture struct {
	requests []string
	fields   []map[string]tlpack.Value
	results  []*tlpack.Object
}

func (x *sequenceCapture) CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	x.requests = append(x.requests, name)
	x.fields = append(x.fields, fields)
	result := x.results[0]
	x.results = x.results[1:]
	return result, nil
}

func TestSendToCachedPeer(t *testing.T) {
	cache := entities.New()
	if err := cache.Put(entities.Entity{ID: 7, AccessHash: 8, Kind: entities.User}); err != nil {
		t.Fatal(err)
	}
	dummy := apiObject(t, "inputPeerEmpty", nil)
	capture := &sequenceCapture{results: []*tlpack.Object{dummy}}
	client, err := NewWithEntities(capture, cache)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.SendTo(context.Background(), 7, "hello"); err != nil {
		t.Fatal(err)
	}
	if capture.requests[0] != "messages.sendMessage" {
		t.Fatal("cached peer send mismatch")
	}
	peer, ok := capture.fields[0]["peer"]
	if !ok {
		t.Fatal("peer missing")
	}
	peerObject, ok := peer.Object()
	if !ok || peerObject.Plan().Name != "inputPeerUser" {
		t.Fatal("peer kind mismatch")
	}
	if hash, ok := peerObject.Field("access_hash"); !ok {
		t.Fatal("access hash missing")
	} else if number, ok := hash.Int64(); !ok || number != 8 {
		t.Fatal("access hash mismatch")
	}
}

func TestResolveUsernameIngestsAndSends(t *testing.T) {
	resolved := apiObject(t, "contacts.resolvedPeer", map[string]any{
		"peer":  apiObject(t, "peerUser", map[string]any{"user_id": int64(7)}),
		"chats": []any{},
		"users": []any{apiObject(t, "user", map[string]any{"id": int64(7), "access_hash": int64(8), "username": "name"})},
	})
	dummy := apiObject(t, "inputPeerEmpty", nil)
	capture := &sequenceCapture{results: []*tlpack.Object{resolved, dummy}}
	client, err := NewWithEntities(capture, entities.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.SendToUsername(context.Background(), "@name", "hello"); err != nil {
		t.Fatal(err)
	}
	if len(capture.requests) != 2 || capture.requests[0] != "contacts.resolveUsername" || capture.requests[1] != "messages.sendMessage" {
		t.Fatal("username resolution call sequence mismatch")
	}
}
