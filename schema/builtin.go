package schema

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"

	"github.com/i-execute/GTG/tl"
)

//go:embed testdata/desktop_api_layer237.tl
var builtinAPI []byte

//go:embed testdata/desktop_mtproto.tl
var builtinMTProto []byte

var builtinOnce sync.Once

var (
	builtinSchema *tl.Schema
	builtinLayer  int
	builtinErr    error
)

var builtinManual = []tl.Declaration{
	{Name: "rpc_result", Constructor: 0xf35c6d01, Result: "RpcResult", Fields: []tl.Field{
		{Name: "req_msg_id", Type: "long", Flag: -1},
		{Name: "result", Type: "string", Flag: -1},
	}},
	{Name: "msg_container", Constructor: 0x73f1f8dc, Result: "MessageContainer", Fields: []tl.Field{
		{Name: "messages", Type: "vector<%Message>", Flag: -1},
	}},
}

func loadBuiltin() {
	parsed, err := BuildSchema(builtinAPI, builtinMTProto)
	if err != nil {
		builtinErr = err
		return
	}
	declarations := append(parsed.Declarations(), builtinManual...)
	builtinSchema, builtinErr = tl.Build(declarations)
	if builtinErr != nil {
		return
	}
	builtinLayer = parseLayer(builtinAPI)
}

func parseLayer(source []byte) int {
	for _, line := range strings.Split(string(source), "\n") {
		trimmed := strings.TrimSpace(line)
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))
		if strings.HasPrefix(trimmed, "LAYER ") {
			if value, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trimmed, "LAYER "))); err == nil {
				return value
			}
		}
	}
	return 0
}

func BuiltinSchema() *tl.Schema {
	builtinOnce.Do(loadBuiltin)
	if builtinErr != nil {
		panic(builtinErr)
	}
	return builtinSchema
}

func BuiltinLayer() int {
	builtinOnce.Do(loadBuiltin)
	return builtinLayer
}

func BuiltinDeclarations() int {
	return len(BuiltinSchema().Declarations())
}
