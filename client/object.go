package client

import (
	"context"
	"fmt"
	"sync"

	"github.com/i-execute/GTG/internal/tlgen"
	"github.com/i-execute/GTG/tlpack"
)

var (
	defaultRegistryOnce sync.Once
	defaultRegistry     *tlpack.Registry
)

func registryNow() *tlpack.Registry {
	if reg := tlpack.Current(); reg != nil {
		return reg
	}
	defaultRegistryOnce.Do(func() {
		reg, err := tlpack.Compile(tlgen.Schema().Declarations())
		if err == nil {
			defaultRegistry = reg
			tlpack.Set(reg)
		}
	})
	if reg := tlpack.Current(); reg != nil {
		return reg
	}
	return defaultRegistry
}

type ObjectResult struct {
	object  *tlpack.Object
	list    []tlpack.Value
	unknown *tlpack.Unknown
}

func (r *ObjectResult) Object() *tlpack.Object {
	if r == nil {
		return nil
	}
	return r.object
}

func (r *ObjectResult) List() []tlpack.Value {
	if r == nil {
		return nil
	}
	return r.list
}

func (r *ObjectResult) Unknown() *tlpack.Unknown {
	if r == nil {
		return nil
	}
	return r.unknown
}

func (r *ObjectResult) At(path string) (tlpack.Value, bool) {
	if r == nil || r.object == nil {
		return tlpack.Value{}, false
	}
	return r.object.At(path)
}

func buildObjectRequest(reg *tlpack.Registry, name string, fields map[string]tlpack.Value) (*tlpack.Plan, []byte, error) {
	plan, ok := reg.PlanByName(name)
	if !ok || !plan.Function {
		return nil, nil, fmt.Errorf("%w: unknown method %q", ErrRPC, name)
	}
	for key := range fields {
		if _, ok := plan.FieldIndex(key); !ok {
			return nil, nil, fmt.Errorf("%w: %s: unknown field %q", ErrParam, name, key)
		}
	}
	obj := tlpack.NewObject(plan)
	for key, value := range fields {
		obj.Set(key, value)
	}
	request, err := tlpack.Encode(obj)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %s: %v", ErrParam, name, err)
	}
	return plan, request, nil
}

func (x *Client) InvokeObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*ObjectResult, error) {
	if x == nil || name == "" {
		return nil, ErrRPC
	}
	reg := registryNow()
	if reg == nil {
		return nil, ErrRPC
	}
	plan, request, err := buildObjectRequest(reg, name, fields)
	if err != nil {
		return nil, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil {
		return nil, ErrRPC
	}
	if !x.initialized {
		if err := x.initialize(ctx); err != nil {
			return nil, err
		}
	}
	requestID, messages, err := x.session.Exchange(ctx, request)
	if err != nil {
		return nil, err
	}
	defer clearMessages(messages)
	for _, message := range messages {
		result, matched, err := decodeObjectRPCResult(message, requestID, reg, plan.Result)
		if err != nil {
			return nil, err
		}
		if matched {
			return result, nil
		}
	}
	return nil, fmt.Errorf("%w: response did not match request", ErrRPC)
}

func (x *Client) CallObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*tlpack.Object, error) {
	result, err := x.InvokeObject(ctx, name, fields)
	if err != nil {
		return nil, err
	}
	object := result.Object()
	if object == nil {
		return nil, ErrRPC
	}
	return object, nil
}

func decodeObjectRPCResult(message []byte, requestID uint64, reg *tlpack.Registry, resultExpr string) (*ObjectResult, bool, error) {
	rpcResult, ok := reg.PlanByName("rpc_result")
	if !ok || len(message) < 12 || binaryLittle(message[:4]) != rpcResult.Constructor {
		return nil, false, nil
	}
	if binaryLittle64(message[4:12]) != requestID {
		return nil, false, nil
	}
	return decodeObjectResult(message[12:], reg, resultExpr)
}

func decodeObjectResult(data []byte, reg *tlpack.Registry, resultExpr string) (*ObjectResult, bool, error) {
	result, matched, err := decodeObjectResultBorrowed(data, reg, resultExpr)
	if result == nil {
		return result, matched, err
	}
	return &ObjectResult{object: result.object.Copy(), list: copyValues(result.list), unknown: result.unknown}, matched, err
}

func copyValues(values []tlpack.Value) []tlpack.Value {
	if values == nil {
		return nil
	}
	out := make([]tlpack.Value, len(values))
	for index := range values {
		out[index] = values[index].Copy()
	}
	return out
}

func decodeObjectResultBorrowed(data []byte, reg *tlpack.Registry, resultExpr string) (*ObjectResult, bool, error) {
	gzipPlan, hasGzip := reg.PlanByName("gzip_packed")
	if hasGzip && len(data) >= 4 && binaryLittle(data[:4]) == gzipPlan.Constructor {
		packed, err := tlBytes(data[4:])
		if err != nil {
			return nil, true, ErrRPC
		}
		plain, err := unpackGzip(packed)
		clear(packed)
		if err != nil {
			return nil, true, ErrRPC
		}
		defer clear(plain)
		return decodeObjectResultBorrowed(plain, reg, resultExpr)
	}
	value, unknown, err := tlpack.DecodeResult(reg, data, tlpack.DefaultLimits(), resultExpr)
	if err != nil {
		return nil, true, fmt.Errorf("%w: cannot decode %q: %v", ErrRPC, resultExpr, err)
	}
	if unknown != nil {
		return &ObjectResult{unknown: unknown}, true, nil
	}
	if list, ok := value.List(); ok {
		return &ObjectResult{list: list}, true, nil
	}
	obj, ok := value.Object()
	if !ok {
		return nil, true, fmt.Errorf("%w: decode %q produced neither object nor list", ErrRPC, resultExpr)
	}
	if plan := obj.Plan(); plan != nil && plan.Name == "rpc_error" {
		code, codeOK := obj.Field("error_code")
		message, messageOK := obj.Field("error_message")
		number, numberOK := code.Int32()
		text, textOK := message.String()
		if !codeOK || !messageOK || !numberOK || !textOK {
			return nil, true, fmt.Errorf("%w: rpc_error did not decode (expect %q)", ErrRPC, resultExpr)
		}
		return nil, true, parseRPCError(int(number), text)
	}
	return &ObjectResult{object: obj}, true, nil
}
