package schema

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

type Accepted struct {
	Schema   *tl.Schema
	Registry *tlpack.Registry
	Layer    int
	Report   Report
	Meta     DesktopMeta
}

type Runtime struct {
	mode       Mode
	allowLower bool
	builtin    *Accepted
	current    atomic.Pointer[Accepted]
	mu         sync.Mutex
	adoptErr   error
}

func NewRuntime(mode Mode, builtin *tl.Schema, builtinLayer int, allowLower bool) *Runtime {
	var reg *tlpack.Registry
	if builtin != nil {
		reg, _ = tlpack.Compile(builtin.Declarations())
	}
	value := &Runtime{mode: mode, allowLower: allowLower, builtin: &Accepted{Schema: builtin, Registry: reg, Layer: builtinLayer}}
	value.current.Store(value.builtin)
	return value
}

func NewBuiltinRuntime(mode Mode, allowLower bool) *Runtime {
	value := &Runtime{
		mode:       mode,
		allowLower: allowLower,
		builtin: &Accepted{
			Schema:   Builtin(),
			Registry: BuiltinRegistry(),
			Layer:    BuiltinLayer(),
		},
	}
	value.current.Store(value.builtin)
	return value
}

func (x *Runtime) Registry() *tlpack.Registry {
	cur := x.Current()
	if cur == nil {
		return nil
	}
	return cur.Registry
}

func (x *Runtime) Mode() Mode {
	if x == nil {
		return ModePinned
	}
	return x.mode
}

func (x *Runtime) Builtin() *Accepted {
	if x == nil {
		return nil
	}
	return x.builtin
}

func (x *Runtime) Current() *Accepted {
	if x == nil {
		return nil
	}
	return x.current.Load()
}

func (x *Runtime) LastError() error {
	if x == nil {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.adoptErr
}

func (x *Runtime) Adopt(candidate *Accepted) error {
	if x == nil || candidate == nil || candidate.Schema == nil {
		err := fmt.Errorf("%w: empty candidate", ErrValidate)
		x.remember(err)
		return err
	}
	active := x.current.Load()
	if active != nil && active.Schema != nil {
		if candidate.Layer < active.Layer && !x.allowLower {
			err := fmt.Errorf("%w: refusing layer %d below active layer %d", ErrValidate, candidate.Layer, active.Layer)
			x.remember(err)
			return err
		}
		if candidate.Layer < active.Layer {
			x.remember(fmt.Errorf("%w: active layer lowered from %d to %d by explicit flag", ErrValidate, active.Layer, candidate.Layer))
		} else {
			x.remember(nil)
		}
	}
	if candidate.Registry == nil {
		reg, err := tlpack.Compile(candidate.Schema.Declarations())
		if err != nil {
			err = fmt.Errorf("%w: compile registry: %v", ErrValidate, err)
			x.remember(err)
			return err
		}
		candidate.Registry = reg
	}
	x.current.Store(candidate)
	return nil
}

func (x *Runtime) AdoptValidated(candidate *Accepted, report Report, meta DesktopMeta) error {
	if candidate == nil {
		err := fmt.Errorf("%w: empty candidate", ErrValidate)
		x.remember(err)
		return err
	}
	candidate.Report = report
	candidate.Meta = meta
	return x.Adopt(candidate)
}

func (x *Runtime) remember(err error) {
	x.mu.Lock()
	x.adoptErr = err
	x.mu.Unlock()
}

func (x *Runtime) ResetToBuiltin() {
	if x == nil {
		return
	}
	x.current.Store(x.builtin)
	x.remember(nil)
}
