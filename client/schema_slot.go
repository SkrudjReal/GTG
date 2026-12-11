package client

import (
	"context"
	"sync"

	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

// SchemaSnapshot is a single immutable tuple of Schema, compiled Registry,
// layer number, and monotonic epoch. Reading it via one atomic load guarantees
// all four fields are mutually consistent without holding any mutex.
type SchemaSnapshot struct {
	Schema   *tl.Schema
	Registry *tlpack.Registry
	Layer    int
	Epoch    uint64
}

var (
	builtinSnapshotOnce sync.Once
	builtinSnapshotVal  *SchemaSnapshot
)

func builtinSnapshot() *SchemaSnapshot {
	builtinSnapshotOnce.Do(func() {
		builtinSnapshotVal = &SchemaSnapshot{
			Schema:   schema.Builtin(),
			Registry: schema.BuiltinRegistry(),
			Layer:    schema.BuiltinLayer(),
			Epoch:    0,
		}
	})
	return builtinSnapshotVal
}

// ActiveSnapshot returns the client's current immutable schema snapshot in a
// single atomic load. Callers never observe mismatched schema/registry/layer.
func (x *Client) ActiveSnapshot() *SchemaSnapshot {
	if x != nil {
		if snap := x.snapshot.Load(); snap != nil {
			return snap
		}
	}
	return builtinSnapshot()
}

func (x *Client) schemaNow() *tl.Schema {
	return x.ActiveSnapshot().Schema
}

func (x *Client) registryNow() *tlpack.Registry {
	return x.ActiveSnapshot().Registry
}

func (x *Client) ActiveSchema() *tl.Schema {
	return x.ActiveSnapshot().Schema
}

func (x *Client) ActiveRegistry() *tlpack.Registry {
	return x.ActiveSnapshot().Registry
}

func (x *Client) ActiveLayer() int {
	snap := x.ActiveSnapshot()
	if snap.Layer <= 0 {
		return schema.BuiltinLayer()
	}
	return snap.Layer
}

// SetSchema compiles value before acquiring the exclusive operation gate, then
// atomically publishes a new SchemaSnapshot with an incremented Epoch and
// forces the next RPC to re-send invokeWithLayer.
func (x *Client) SetSchema(value *tl.Schema, layer int) error {
	if x == nil || value == nil || layer <= 0 {
		return ErrRPC
	}
	reg, err := tlpack.Compile(value.Declarations())
	if err != nil {
		return err
	}
	return x.publishSnapshot(value, reg, layer)
}

func (x *Client) publishSnapshot(value *tl.Schema, reg *tlpack.Registry, layer int) error {
	if x == nil || value == nil || reg == nil || layer <= 0 {
		return ErrRPC
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	var nextEpoch uint64 = 1
	if prev := x.snapshot.Load(); prev != nil {
		nextEpoch = prev.Epoch + 1
	}
	x.snapshot.Store(&SchemaSnapshot{
		Schema:   value,
		Registry: reg,
		Layer:    layer,
		Epoch:    nextEpoch,
	})
	x.initialized = false
	return nil
}

// SyncSchema resolves (fetches/loads/validates/merges/compiles) the Telegram
// schema according to opts and atomically hot-swaps a new SchemaSnapshot onto
// the client, forcing the next RPC to re-send invokeWithLayer.
func (x *Client) SyncSchema(ctx context.Context, opts schema.ResolveOptions) (*schema.Accepted, error) {
	if x == nil || ctx == nil {
		return nil, ErrRPC
	}
	accepted, err := schema.Resolve(ctx, opts)
	if err != nil {
		return nil, err
	}
	if accepted.Schema == nil || accepted.Registry == nil || accepted.Layer <= 0 {
		return nil, ErrRPC
	}
	if err := x.publishSnapshot(accepted.Schema, accepted.Registry, accepted.Layer); err != nil {
		return nil, err
	}
	return accepted, nil
}
