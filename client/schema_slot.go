package client

import (
	"context"

	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

func (x *Client) schemaNow() *tl.Schema {
	if x == nil {
		return schema.Builtin()
	}
	if value := x.schema.Load(); value != nil {
		return value
	}
	return schema.Builtin()
}

func (x *Client) registryNow() *tlpack.Registry {
	if x == nil {
		return schema.BuiltinRegistry()
	}
	if reg := x.registry.Load(); reg != nil {
		return reg
	}
	return schema.BuiltinRegistry()
}

func (x *Client) ActiveSchema() *tl.Schema {
	return x.schemaNow()
}

func (x *Client) ActiveRegistry() *tlpack.Registry {
	return x.registryNow()
}

func (x *Client) ActiveLayer() int {
	if x == nil {
		return schema.BuiltinLayer()
	}
	layer := int(x.layer.Load())
	if layer <= 0 {
		return schema.BuiltinLayer()
	}
	return layer
}

func (x *Client) SetSchema(value *tl.Schema, layer int) error {
	if x == nil || value == nil || layer <= 0 {
		return ErrRPC
	}
	reg, err := tlpack.Compile(value.Declarations())
	if err != nil {
		return err
	}
	x.schema.Store(value)
	x.registry.Store(reg)
	x.layer.Store(int32(layer))
	x.mu.Lock()
	x.initialized = false
	x.mu.Unlock()
	return nil
}

func (x *Client) SetRegistry(reg *tlpack.Registry, layer int) error {
	if x == nil || reg == nil || layer <= 0 {
		return ErrRPC
	}
	x.registry.Store(reg)
	x.layer.Store(int32(layer))
	x.mu.Lock()
	x.initialized = false
	x.mu.Unlock()
	return nil
}

// SyncSchema resolves (fetches/loads/validates/merges) the Telegram schema
// according to opts and atomically hot-swaps it onto the client, forcing the
// next RPC to re-send invokeWithLayer with the new layer.
func (x *Client) SyncSchema(ctx context.Context, opts schema.ResolveOptions) (*schema.Accepted, error) {
	if x == nil {
		return nil, ErrRPC
	}
	accepted, err := schema.Resolve(ctx, opts)
	if err != nil {
		return nil, err
	}
	if accepted.Schema != nil {
		x.schema.Store(accepted.Schema)
	}
	if accepted.Registry != nil {
		x.registry.Store(accepted.Registry)
	}
	if accepted.Layer > 0 {
		x.layer.Store(int32(accepted.Layer))
	}
	x.mu.Lock()
	x.initialized = false
	x.mu.Unlock()
	return accepted, nil
}
