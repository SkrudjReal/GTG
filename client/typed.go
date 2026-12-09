package client

import (
	"context"
	"errors"

	core "github.com/i-execute/GTG/telegram/tltyped"
	"github.com/i-execute/GTG/telegram/typed"
)

func (x *Client) CallTyped(ctx context.Context, request typed.Value) (typed.Value, error) {
	if x == nil || request == nil || ctx == nil {
		return nil, ErrRPC
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.session == nil || x.typed == nil {
		return nil, ErrRPC
	}
	if !x.initialized {
		if err := x.initialize(ctx); err != nil {
			return nil, err
		}
	}
	encoded, err := encodeTyped(x.typed, request)
	if err != nil {
		return nil, err
	}
	defer clear(encoded)
	requestID, messages, err := x.session.Exchange(ctx, encoded)
	if err != nil {
		return nil, err
	}
	defer clearMessages(messages)
	expect := ""
	if declaration, ok := x.schemaNow().Declaration(request.TLName()); ok {
		expect = declaration.Result
	}
	for _, message := range messages {
		value, matched, err := x.decodeTypedRPCResult(message, requestID, expect)
		if err != nil {
			return nil, err
		}
		if matched {
			return value, nil
		}
	}
	return nil, ErrRPC
}

func encodeTyped(registry *typed.Registry, request typed.Value) ([]byte, error) {
	for size := 256; size <= 32<<20; size *= 2 {
		data, err := registry.EncodeAppend(make([]byte, 0, size), request)
		if !errors.Is(err, core.ErrShortBuffer) {
			return data, err
		}
	}
	return nil, core.ErrLimit
}

func (x *Client) decodeTypedRPCResult(message []byte, requestID uint64, expect string) (typed.Value, bool, error) {
	result, ok := x.schemaNow().Declaration("rpc_result")
	if !ok || len(message) < 12 || binaryLittle(message[:4]) != result.Constructor || binaryLittle64(message[4:12]) != requestID {
		return nil, false, nil
	}
	value, err := x.decodeTypedResult(message[12:], expect)
	return value, true, err
}

func (x *Client) decodeTypedResult(data []byte, expect string) (typed.Value, error) {
	decoded, matched, err := x.decodeResult(data, expect)
	if err != nil {
		return nil, err
	}
	if !matched || decoded.Name == "" {
		return nil, ErrRPC
	}
	value, err := x.typed.DecodeOwned(data)
	if errors.Is(err, core.ErrCodec) {
		return nil, ErrRPC
	}
	return value, err
}
