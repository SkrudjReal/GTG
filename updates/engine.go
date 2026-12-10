package updates

import (
	"context"
	"errors"
	"math"
	"sync"

	"github.com/i-execute/GTG/tlpack"
)

var ErrDifference = errors.New("gtg: update difference recovery failed")

type Difference struct {
	Updates []*tlpack.Object
	State   Snapshot
	Final   bool
}

type Fetcher func(context.Context, Snapshot) (Difference, error)
type Handler func(context.Context, *tlpack.Object) error

type Engine struct {
	mu          sync.Mutex
	state       *State
	fetch       Fetcher
	observe     Handler
	handle      Handler
	maxRecovery int
}

func NewEngine(state *State, fetch Fetcher, handle Handler) (*Engine, error) {
	if state == nil {
		return nil, ErrState
	}
	return &Engine{state: state, fetch: fetch, handle: handle, maxRecovery: 16}, nil
}

func (x *Engine) State() *State {
	if x == nil {
		return nil
	}
	return x.state
}

func (x *Engine) Apply(ctx context.Context, value *tlpack.Object) error {
	return x.ApplyBatch(ctx, []*tlpack.Object{value})
}

func (x *Engine) ApplyBatch(ctx context.Context, values []*tlpack.Object) error {
	if x == nil || x.state == nil {
		return ErrState
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, value := range values {
		if err := x.apply(ctx, value); err != nil {
			return err
		}
	}
	return nil
}

func (x *Engine) Recover(ctx context.Context) error {
	if x == nil || x.state == nil {
		return ErrState
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.recover(ctx)
}

func (x *Engine) apply(ctx context.Context, value *tlpack.Object) error {
	if x.observe != nil {
		if err := x.observe(ctx, value); err != nil {
			return err
		}
	}
	switch objectName(value) {
	case "updates", "updatesCombined":
		return x.applyEnvelope(ctx, value)
	case "updateShort":
		date, ok := objectInt(value, "date")
		if !ok {
			return ErrState
		}
		if err := x.applySeq(ctx, 0, 0, date); err != nil {
			return err
		}
		update, ok := objectObject(value, "update")
		if !ok {
			return ErrState
		}
		return x.applySingle(ctx, update)
	default:
		return x.applySingle(ctx, value)
	}
}

func (x *Engine) applyEnvelope(ctx context.Context, value *tlpack.Object) error {
	date, ok := objectInt(value, "date")
	if !ok {
		return ErrState
	}
	sequence, sequenceOK := objectInt(value, "seq")
	if !sequenceOK {
		return ErrState
	}
	start := sequence
	if objectName(value) == "updatesCombined" {
		var startOK bool
		start, startOK = objectInt(value, "seq_start")
		if !startOK {
			return ErrState
		}
	}
	if err := x.applySeq(ctx, start, sequence, date); err != nil {
		return err
	}
	updates, ok := objectObjects(value, "updates")
	if !ok {
		return ErrState
	}
	for _, update := range updates {
		if err := x.applySingle(ctx, update); err != nil {
			return err
		}
	}
	return nil
}

func (x *Engine) applySingle(ctx context.Context, value *tlpack.Object) error {
	if err := x.applyCounters(ctx, value); err != nil {
		var gap *Gap
		if !errors.As(err, &gap) {
			return err
		}
		if err := x.recover(ctx); err != nil {
			return err
		}
		if err := x.applyCounters(ctx, value); err != nil {
			return err
		}
	}
	return x.dispatch(ctx, value)
}

func (x *Engine) applySeq(ctx context.Context, start, end, date int) error {
	if err := x.state.ApplySeqRange(start, end, date); err != nil {
		var gap *Gap
		if !errors.As(err, &gap) {
			return err
		}
		if err := x.recover(ctx); err != nil {
			return err
		}
		return x.state.ApplySeqRange(start, end, date)
	}
	return nil
}

func (x *Engine) recover(ctx context.Context) error {
	if x.fetch == nil {
		return ErrDifference
	}
	for attempt := 0; attempt < x.maxRecovery; attempt++ {
		difference, err := x.fetch(ctx, x.state.Snapshot())
		if err != nil {
			return err
		}
		for _, value := range difference.Updates {
			if err := x.apply(ctx, value); err != nil {
				return err
			}
		}
		if err := x.state.Replace(difference.State); err != nil {
			return err
		}
		if difference.Final {
			return nil
		}
	}
	return ErrDifference
}

func (x *Engine) dispatch(ctx context.Context, value *tlpack.Object) error {
	if x.handle == nil {
		return nil
	}
	return x.handle(ctx, value)
}

func (x *Engine) applyCounters(ctx context.Context, value *tlpack.Object) error {
	if pts, ok := objectInt(value, "pts"); ok {
		count, _ := objectInt(value, "pts_count")
		if err := x.state.ApplyPTS(pts, count); err != nil {
			return err
		}
	}
	if qts, ok := objectInt(value, "qts"); ok {
		if err := x.state.ApplyQTS(qts); err != nil {
			return err
		}
	}
	if sequence, ok := objectInt(value, "seq"); ok {
		date, _ := objectInt(value, "date")
		if err := x.applySeq(ctx, sequence, sequence, date); err != nil {
			return err
		}
	}
	return nil
}

func objectName(value *tlpack.Object) string {
	if value == nil {
		return ""
	}
	plan := value.Plan()
	if plan == nil {
		return ""
	}
	return plan.Name
}

func objectInt(value *tlpack.Object, name string) (int, bool) {
	if value == nil {
		return 0, false
	}
	field, ok := value.Field(name)
	if !ok {
		return 0, false
	}
	number, ok := field.Int64()
	if !ok || number < 0 || number > math.MaxInt {
		return 0, false
	}
	return int(number), true
}

func objectObject(value *tlpack.Object, name string) (*tlpack.Object, bool) {
	if value == nil {
		return nil, false
	}
	field, ok := value.Field(name)
	if !ok {
		return nil, false
	}
	nested, ok := field.Object()
	if !ok {
		return nil, false
	}
	return nested, true
}

func objectObjects(value *tlpack.Object, name string) ([]*tlpack.Object, bool) {
	if value == nil {
		return nil, false
	}
	field, ok := value.Field(name)
	if !ok {
		return nil, false
	}
	list, ok := field.List()
	if !ok {
		return nil, false
	}
	result := make([]*tlpack.Object, 0, len(list))
	for _, item := range list {
		nested, ok := item.Object()
		if !ok {
			return nil, false
		}
		result = append(result, nested)
	}
	return result, true
}
