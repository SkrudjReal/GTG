package updates

import (
	"context"
	"errors"
	"github.com/i-execute/GTG/internal/mask"
	"math"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/tl"
)

var ErrTelegramDifference = errors.New("gtg: invalid telegram difference")

type Caller interface {
	Call(context.Context, tl.Dynamic) (tl.Dynamic, error)
}

func NewTelegramFetcher(caller Caller, cache *entities.Cache) Fetcher {
	if caller == nil {
		return nil
	}
	return func(ctx context.Context, from Snapshot) (Difference, error) {
		if from.PTS > math.MaxInt32 || from.QTS > math.MaxInt32 || from.Date > math.MaxInt32 {
			return Difference{}, ErrTelegramDifference
		}
		request := tl.Dynamic{
			Name: mask.UpdatesGetDifference.String(),
			Fields: map[string]any{
				"flags": int32(0),
				"pts":   int32(from.PTS),
				"date":  int32(from.Date),
				"qts":   int32(from.QTS),
			},
		}
		value, err := caller.Call(ctx, request)
		if err != nil {
			return Difference{}, err
		}
		if cache != nil {
			if err := cache.Ingest(value); err != nil {
				return Difference{}, err
			}
		}
		return telegramDifference(ctx, caller, value, from)
	}
}

func NewTelegramEngine(state *State, caller Caller, cache *entities.Cache, handle Handler) (*Engine, error) {
	fetch := NewTelegramFetcher(caller, cache)
	if caller == nil {
		return nil, ErrTelegramDifference
	}
	engine, err := NewEngine(state, fetch, handle)
	if err != nil || cache == nil {
		return engine, err
	}
	engine.observe = func(ctx context.Context, value tl.Dynamic) error {
		return cache.Ingest(value)
	}
	return engine, nil
}

func telegramDifference(ctx context.Context, caller Caller, value tl.Dynamic, from Snapshot) (Difference, error) {
	switch value.Name {
	case mask.UpdatesDifference.String():
		state, ok := snapshot(value.Fields["state"])
		if !ok {
			return Difference{}, ErrTelegramDifference
		}
		return Difference{Updates: differenceUpdates(value), State: state, Final: true}, nil
	case mask.UpdatesDifferenceSlice.String():
		state, ok := snapshot(value.Fields["intermediate_state"])
		if !ok {
			return Difference{}, ErrTelegramDifference
		}
		return Difference{Updates: differenceUpdates(value), State: state, Final: false}, nil
	case mask.UpdatesDifferenceEmpty.String():
		state := from
		date, dateOK := telegramInt(value.Fields["date"])
		sequence, sequenceOK := telegramInt(value.Fields["seq"])
		if !dateOK || !sequenceOK || date < from.Date || sequence < from.Seq {
			return Difference{}, ErrTelegramDifference
		}
		state.Date = date
		state.Seq = sequence
		return Difference{State: state, Final: true}, nil
	case mask.UpdatesDifferenceTooLong.String():
		return telegramState(ctx, caller)
	default:
		return Difference{}, ErrTelegramDifference
	}
}

func telegramState(ctx context.Context, caller Caller) (Difference, error) {
	value, err := caller.Call(ctx, tl.Dynamic{Name: mask.UpdatesGetState.String(), Fields: map[string]any{}})
	if err != nil {
		return Difference{}, err
	}
	state, ok := snapshot(value)
	if !ok {
		return Difference{}, ErrTelegramDifference
	}
	return Difference{State: state, Final: true}, nil
}

func differenceUpdates(value tl.Dynamic) []tl.Dynamic {
	updates := updatesField(value.Fields["other_updates"])
	for _, message := range updatesField(value.Fields["new_messages"]) {
		updates = append(updates, tl.Dynamic{Name: "updateNewMessage", Fields: map[string]any{"message": message}})
	}
	return updates
}

func updatesField(value any) []tl.Dynamic {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]tl.Dynamic, 0, len(raw))
	for _, item := range raw {
		if update, ok := item.(tl.Dynamic); ok {
			result = append(result, update)
		}
	}
	return result
}

func snapshot(value any) (Snapshot, bool) {
	dynamic, ok := value.(tl.Dynamic)
	if !ok || dynamic.Name != mask.UpdatesState.String() {
		return Snapshot{}, false
	}
	pts, ptsOK := telegramInt(dynamic.Fields["pts"])
	qts, qtsOK := telegramInt(dynamic.Fields["qts"])
	date, dateOK := telegramInt(dynamic.Fields["date"])
	sequence, sequenceOK := telegramInt(dynamic.Fields["seq"])
	if !ptsOK || !qtsOK || !dateOK || !sequenceOK || pts < 0 || qts < 0 || date < 0 || sequence < 0 {
		return Snapshot{}, false
	}
	return Snapshot{PTS: pts, QTS: qts, Date: date, Seq: sequence}, true
}

func telegramInt(value any) (int, bool) {
	switch value := value.(type) {
	case int:
		return value, value >= 0
	case int32:
		return int(value), value >= 0
	case int64:
		if value < 0 || value > math.MaxInt {
			return 0, false
		}
		return int(value), true
	}
	return 0, false
}
