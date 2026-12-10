package updates

import (
	"context"
	"errors"
	"math"

	"github.com/i-execute/GTG/entities"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

var ErrTelegramDifference = errors.New("gtg: invalid telegram difference")

type Caller interface {
	Call(context.Context, tl.Dynamic) (tl.Dynamic, error)
}

type ObjectCaller interface {
	CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error)
}

func NewTelegramFetcher(caller ObjectCaller, cache *entities.Cache) Fetcher {
	if caller == nil {
		return nil
	}
	return func(ctx context.Context, from Snapshot) (Difference, error) {
		if from.PTS > math.MaxInt32 || from.QTS > math.MaxInt32 || from.Date > math.MaxInt32 {
			return Difference{}, ErrTelegramDifference
		}
		value, err := caller.CallObject(ctx, "updates.getDifference", map[string]tlpack.Value{
			"pts":  tlpack.VInt32(int32(from.PTS)),
			"date": tlpack.VInt32(int32(from.Date)),
			"qts":  tlpack.VInt32(int32(from.QTS)),
		})
		if err != nil {
			return Difference{}, err
		}
		if cache != nil {
			if err := cache.IngestObject(value); err != nil {
				return Difference{}, err
			}
		}
		return telegramDifference(ctx, caller, value, from)
	}
}

func NewTelegramEngine(state *State, caller ObjectCaller, cache *entities.Cache, handle Handler) (*Engine, error) {
	fetch := NewTelegramFetcher(caller, cache)
	if caller == nil {
		return nil, ErrTelegramDifference
	}
	engine, err := NewEngine(state, fetch, handle)
	if err != nil || cache == nil {
		return engine, err
	}
	engine.observe = func(ctx context.Context, value *tlpack.Object) error {
		return cache.IngestObject(value)
	}
	return engine, nil
}

func telegramDifference(ctx context.Context, caller ObjectCaller, value *tlpack.Object, from Snapshot) (Difference, error) {
	switch objectName(value) {
	case "updates.difference":
		stateValue, ok := objectObject(value, "state")
		if !ok {
			return Difference{}, ErrTelegramDifference
		}
		state, ok := snapshot(stateValue)
		if !ok {
			return Difference{}, ErrTelegramDifference
		}
		updates, err := differenceUpdates(value)
		if err != nil {
			return Difference{}, err
		}
		return Difference{Updates: updates, State: state, Final: true}, nil
	case "updates.differenceSlice":
		stateValue, ok := objectObject(value, "intermediate_state")
		if !ok {
			return Difference{}, ErrTelegramDifference
		}
		state, ok := snapshot(stateValue)
		if !ok {
			return Difference{}, ErrTelegramDifference
		}
		updates, err := differenceUpdates(value)
		if err != nil {
			return Difference{}, err
		}
		return Difference{Updates: updates, State: state, Final: false}, nil
	case "updates.differenceEmpty":
		state := from
		date, dateOK := objectInt(value, "date")
		sequence, sequenceOK := objectInt(value, "seq")
		if !dateOK || !sequenceOK || date < from.Date || sequence < from.Seq {
			return Difference{}, ErrTelegramDifference
		}
		state.Date = date
		state.Seq = sequence
		return Difference{State: state, Final: true}, nil
	case "updates.differenceTooLong":
		return telegramState(ctx, caller)
	default:
		return Difference{}, ErrTelegramDifference
	}
}

func telegramState(ctx context.Context, caller ObjectCaller) (Difference, error) {
	value, err := caller.CallObject(ctx, "updates.getState", nil)
	if err != nil {
		return Difference{}, err
	}
	state, ok := snapshot(value)
	if !ok {
		return Difference{}, ErrTelegramDifference
	}
	return Difference{State: state, Final: true}, nil
}

func differenceUpdates(value *tlpack.Object) ([]*tlpack.Object, error) {
	updates, _ := objectObjects(value, "other_updates")
	messages, ok := objectObjects(value, "new_messages")
	if ok && len(messages) > 0 {
		reg := tlpack.Current()
		if reg == nil {
			return nil, ErrTelegramDifference
		}
		plan, ok := reg.PlanByName("updateNewMessage")
		if !ok {
			return nil, ErrTelegramDifference
		}
		for _, message := range messages {
			wrapped := tlpack.NewObject(plan)
			wrapped.Set("message", tlpack.VObject(message))
			updates = append(updates, wrapped)
		}
	}
	return updates, nil
}

func snapshot(value *tlpack.Object) (Snapshot, bool) {
	if objectName(value) != "updates.state" {
		return Snapshot{}, false
	}
	pts, ptsOK := objectInt(value, "pts")
	qts, qtsOK := objectInt(value, "qts")
	date, dateOK := objectInt(value, "date")
	sequence, sequenceOK := objectInt(value, "seq")
	if !ptsOK || !qtsOK || !dateOK || !sequenceOK {
		return Snapshot{}, false
	}
	return Snapshot{PTS: pts, QTS: qts, Date: date, Seq: sequence}, true
}
