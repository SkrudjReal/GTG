package updates

import (
	"context"
	"testing"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/tlpack"
)

type fakeRequest struct {
	name   string
	fields map[string]tlpack.Value
}

type fakeCaller struct {
	requests []fakeRequest
	results  []*tlpack.Object
}

func (x *fakeCaller) CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	x.requests = append(x.requests, fakeRequest{name: name, fields: fields})
	result := x.results[0]
	x.results = x.results[1:]
	return result, nil
}

func telegramStateValue(t *testing.T, pts, qts, date, sequence int32) *tlpack.Object {
	return fixture(t, "updates.state", map[string]any{"pts": pts, "qts": qts, "date": date, "seq": sequence})
}

func TestTelegramFetcherDifferenceAndEntities(t *testing.T) {
	caller := &fakeCaller{results: []*tlpack.Object{fixture(t, "updates.difference", map[string]any{
		"other_updates": []any{fixture(t, "updateNewMessage", map[string]any{
			"message":   fixture(t, "message", map[string]any{"id": int32(1), "date": int32(2), "message": "hi"}),
			"pts":       int32(11),
			"pts_count": int32(1),
		})},
		"new_messages": []any{},
		"users":        []any{fixture(t, "user", map[string]any{"id": int64(3), "access_hash": int64(4), "username": "Three"})},
		"chats":        []any{},
		"state":        telegramStateValue(t, 11, 2, 3, 4),
	})}}
	cache := entities.New()
	fetch := NewTelegramFetcher(caller, cache)
	difference, err := fetch(context.Background(), Snapshot{PTS: 10, QTS: 2, Date: 3, Seq: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(caller.requests) != 1 || caller.requests[0].name != "updates.getDifference" {
		t.Fatal("difference request mismatch")
	}
	if value, ok := caller.requests[0].fields["pts"]; !ok {
		t.Fatal("difference request pts missing")
	} else if number, ok := value.Int32(); !ok || number != 10 {
		t.Fatal("difference request pts mismatch")
	}
	if !difference.Final || len(difference.Updates) != 1 || difference.State.PTS != 11 {
		t.Fatal("difference parse mismatch")
	}
	if _, ok := cache.PeerByUsername("three"); !ok {
		t.Fatal("difference entities not ingested")
	}
}

func TestTelegramFetcherTooLongGetsState(t *testing.T) {
	caller := &fakeCaller{results: []*tlpack.Object{
		fixture(t, "updates.differenceTooLong", map[string]any{"pts": int32(99)}),
		telegramStateValue(t, 99, 7, 8, 9),
	}}
	fetch := NewTelegramFetcher(caller, nil)
	difference, err := fetch(context.Background(), Snapshot{PTS: 1})
	if err != nil || !difference.Final || difference.State.PTS != 99 || len(caller.requests) != 2 || caller.requests[1].name != "updates.getState" {
		t.Fatal("too long state recovery mismatch")
	}
}

func TestTelegramEngineRecoversTypedDifference(t *testing.T) {
	state, err := New(Snapshot{PTS: 10})
	if err != nil {
		t.Fatal(err)
	}
	caller := &fakeCaller{results: []*tlpack.Object{fixture(t, "updates.difference", map[string]any{
		"other_updates": []any{fixture(t, "updateFromDifference", map[string]any{"pts": int32(11), "pts_count": int32(1)})},
		"new_messages":  []any{},
		"users":         []any{},
		"chats":         []any{},
		"state":         telegramStateValue(t, 11, 0, 0, 0),
	})}}
	var seen []string
	engine, err := NewTelegramEngine(state, caller, entities.New(), func(ctx context.Context, value *tlpack.Object) error {
		seen = append(seen, objectName(value))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Apply(context.Background(), fixture(t, "updateCurrent", map[string]any{"pts": int32(12), "pts_count": int32(1)})); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "updateFromDifference" || seen[1] != "updateCurrent" || state.Snapshot().PTS != 12 {
		t.Fatal("engine recovery mismatch")
	}
}
