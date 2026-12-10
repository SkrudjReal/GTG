package client

import (
	"context"
	"fmt"

	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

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

// Dynamic converts the ObjectResult into a legacy tl.Dynamic representation.
func (r *ObjectResult) Dynamic() tl.Dynamic {
	if r == nil {
		return tl.Dynamic{}
	}
	if r.object != nil {
		return tlpack.ObjectToDynamic(r.object)
	}
	if r.list != nil {
		items := make([]any, len(r.list))
		for i, item := range r.list {
			if converted, ok := tlpack.ValueToAny(item); ok {
				items[i] = converted
			}
		}
		return tl.Dynamic{Name: "Vector", Fields: map[string]any{"items": items}}
	}
	if r.unknown != nil {
		return tl.Dynamic{Name: "unknown", Fields: map[string]any{
			"_":    "unknownConstructor",
			"_cid": r.unknown.ID,
			"_raw": append([]byte(nil), r.unknown.Raw...),
		}}
	}
	return tl.Dynamic{}
}

// CallObject encodes and sends a pre-built tlpack.Object (typically produced by
// views.* constructors or reg.Build/BuildAny) and returns the decoded result.
func (x *Client) CallObject(ctx context.Context, req *tlpack.Object) (*ObjectResult, error) {
	if x == nil || req == nil || req.Plan() == nil {
		return nil, ErrRPC
	}
	reg := x.registryNow()
	if reg == nil {
		return nil, ErrRPC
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
	return x.callObjectLocked(ctx, reg, req)
}

func (x *Client) callObjectLocked(ctx context.Context, reg *tlpack.Registry, req *tlpack.Object) (*ObjectResult, error) {
	request, err := tlpack.Encode(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrParam, req.Plan().Name, err)
	}
	defer clear(request)
	requestID, messages, err := x.session.Exchange(ctx, request)
	if err != nil {
		return nil, err
	}
	defer clearMessages(messages)
	x.emitPushMessages(messages, reg, requestID)
	for _, message := range messages {
		result, matched, err := x.decodeObjectRPCResult(message, requestID, reg, req.Plan().Result)
		if err != nil {
			return nil, err
		}
		if matched {
			return result, nil
		}
	}
	return nil, fmt.Errorf("%w: response did not match request", ErrRPC)
}

func (x *Client) InvokeObject(ctx context.Context, name string, fields map[string]tlpack.Value) (*ObjectResult, error) {
	if x == nil || name == "" {
		return nil, ErrRPC
	}
	reg := x.registryNow()
	if reg == nil {
		return nil, ErrRPC
	}
	plan, ok := reg.PlanByName(name)
	if !ok || !plan.Function {
		return nil, fmt.Errorf("%w: unknown method %q", ErrRPC, name)
	}
	obj, err := reg.Build(name, fields)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrParam, err)
	}
	return x.CallObject(ctx, obj)
}

// InvokeAny builds and invokes any Telegram API method directly by name using
// native Go parameter values (no generated types or hardcoded constructor IDs).
func (x *Client) InvokeAny(ctx context.Context, name string, params Params) (*ObjectResult, error) {
	if x == nil || name == "" {
		return nil, ErrRPC
	}
	reg := x.registryNow()
	if reg == nil {
		return nil, ErrRPC
	}
	plan, ok := reg.PlanByName(name)
	if !ok || !plan.Function {
		return nil, fmt.Errorf("%w: unknown method %q", ErrRPC, name)
	}
	obj, err := reg.BuildAny(name, map[string]any(params))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrParam, err)
	}
	return x.CallObject(ctx, obj)
}

func (x *Client) decodeObjectRPCResult(message []byte, requestID uint64, reg *tlpack.Registry, resultExpr string) (*ObjectResult, bool, error) {
	rpcResult, ok := reg.PlanByName("rpc_result")
	if !ok || len(message) < 12 || binaryLittle(message[:4]) != rpcResult.Constructor {
		return nil, false, nil
	}
	if binaryLittle64(message[4:12]) != requestID {
		return nil, false, nil
	}
	return x.decodeObjectResult(message[12:], reg, resultExpr)
}

func (x *Client) decodeObjectResult(data []byte, reg *tlpack.Registry, resultExpr string) (*ObjectResult, bool, error) {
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
		return x.decodeObjectResult(plain, reg, resultExpr)
	}
	value, unknown, err := tlpack.DecodeResult(reg, data, tlpack.DefaultLimits(), resultExpr)
	if err != nil {
		return nil, true, fmt.Errorf("%w: cannot decode %q: %v", ErrRPC, resultExpr, err)
	}
	if unknown != nil {
		return &ObjectResult{unknown: unknown}, true, nil
	}
	if list, ok := value.List(); ok {
		owned := make([]tlpack.Value, len(list))
		for i := range list {
			owned[i] = list[i].Copy()
		}
		return &ObjectResult{list: owned}, true, nil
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
	return &ObjectResult{object: obj.Copy()}, true, nil
}
