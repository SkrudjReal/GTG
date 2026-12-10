package client

import (
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

func (x *Client) schemaNow() *tl.Schema {
	if x == nil {
		return schema.BuiltinSchema()
	}
	if value := x.schema.Load(); value != nil {
		return value
	}
	return schema.BuiltinSchema()
}

func (x *Client) ActiveSchema() *tl.Schema {
	return x.schemaNow()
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
	x.schema.Store(value)
	x.layer.Store(int32(layer))
	if reg, err := tlpack.Compile(value.Declarations()); err == nil {
		tlpack.Set(reg)
	}
	x.mu.Lock()
	x.initialized = false
	x.mu.Unlock()
	return nil
}
