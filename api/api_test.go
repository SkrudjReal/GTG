package api

import (
	"context"
	"testing"

	"github.com/i-execute/GTG/tlpack"
)

type capture struct {
	name   string
	fields map[string]tlpack.Value
}

func (x *capture) CallObject(_ context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	x.name = name
	x.fields = fields
	peer, err := apiObjectProbe()
	if err != nil {
		return nil, err
	}
	return peer, nil
}

func apiObjectProbe() (*tlpack.Object, error) {
	reg := tlpack.Current()
	if reg == nil {
		return nil, ErrAPI
	}
	plan, ok := reg.PlanByName("inputPeerEmpty")
	if !ok {
		return nil, ErrAPI
	}
	return tlpack.NewObject(plan), nil
}

func TestSavedMessagesOnlyAndReads(t *testing.T) {
	apiRegistry(t)
	capture := &capture{}
	client, err := New(capture)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.SendSaved(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	peer, ok := capture.fields["peer"]
	if !ok {
		t.Fatal("peer missing")
	}
	peerObject, ok := peer.Object()
	if !ok || peerObject.Plan().Name != "inputPeerSelf" || capture.name != "messages.sendMessage" {
		t.Fatal("send target is not Saved Messages")
	}
	if _, err := client.SavedHistory(t.Context(), 0, 10); err != nil || capture.name != "messages.getHistory" {
		t.Fatal(err)
	}
	if _, err := client.Dialogs(t.Context(), 10); err != nil || capture.name != "messages.getDialogs" {
		t.Fatal(err)
	}
}

func TestEscapeMarkdownV2(t *testing.T) {
	if got := EscapeMarkdownV2("a_b!"); got != "a\\_b\\!" {
		t.Fatal(got)
	}
}
