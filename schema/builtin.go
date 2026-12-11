package schema

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

//go:embed builtin_api.tl
var builtinAPITL string

//go:embed builtin_mtproto.tl
var builtinMTProtoTL string

//go:embed builtin_wire.tl
var builtinWireTL string

var (
	builtinParseOnce sync.Once
	builtinDecls     []tl.Declaration
	builtinLayer     int
	builtinCount     int
	builtinParseErr  error

	builtinSchemaOnce sync.Once
	builtinSchema     *tl.Schema
	builtinSchemaErr  error

	builtinRegistryOnce sync.Once
	builtinRegistry     *tlpack.Registry
	builtinRegistryErr  error

	builtinSHAOnce sync.Once
	builtinSHA256  string
)

func initBuiltinParse() {
	builtinParseOnce.Do(func() {
		layer, err := layerFromTL([]byte(builtinAPITL))
		if err != nil {
			builtinParseErr = fmt.Errorf("%w: embedded builtin_api.tl: %v", ErrValidate, err)
			return
		}
		apiDecls, err := tlparse.ParseString(builtinAPITL)
		if err != nil {
			builtinParseErr = fmt.Errorf("%w: builtin_api.tl: %v", ErrValidate, err)
			return
		}
		mtDecls, err := tlparse.ParseString(builtinMTProtoTL)
		if err != nil {
			builtinParseErr = fmt.Errorf("%w: builtin_mtproto.tl: %v", ErrValidate, err)
			return
		}
		wireDecls, err := tlparse.ParseString(builtinWireTL)
		if err != nil {
			builtinParseErr = fmt.Errorf("%w: builtin_wire.tl: %v", ErrValidate, err)
			return
		}
		all := make([]tl.Declaration, 0, len(apiDecls)+len(mtDecls)+len(wireDecls))
		all = append(all, apiDecls...)
		all = append(all, mtDecls...)
		all = append(all, wireDecls...)
		builtinDecls = all
		builtinCount = len(all)
		builtinLayer = layer
	})
	if builtinParseErr != nil {
		panic(builtinParseErr)
	}
}

// Builtin returns the embedded pinned TL schema (compiled once from the
// embedded .tl snapshots without generated Go source files).
func Builtin() *tl.Schema {
	initBuiltinParse()
	builtinSchemaOnce.Do(func() {
		built, err := tl.Build(builtinDecls)
		if err != nil {
			builtinSchemaErr = fmt.Errorf("%w: builtin build: %v", ErrValidate, err)
			return
		}
		builtinSchema = built
	})
	if builtinSchemaErr != nil {
		panic(builtinSchemaErr)
	}
	return builtinSchema
}

// BuiltinRegistry returns the compiled tlpack.Registry for the embedded schema.
func BuiltinRegistry() *tlpack.Registry {
	initBuiltinParse()
	builtinRegistryOnce.Do(func() {
		reg, err := tlpack.Compile(builtinDecls)
		if err != nil {
			builtinRegistryErr = fmt.Errorf("%w: builtin compile: %v", ErrValidate, err)
			return
		}
		builtinRegistry = reg
	})
	if builtinRegistryErr != nil {
		panic(builtinRegistryErr)
	}
	return builtinRegistry
}

// BuiltinLayer returns the Telegram API layer declared in the embedded snapshot.
func BuiltinLayer() int {
	initBuiltinParse()
	return builtinLayer
}

// BuiltinSHA256 returns the SHA-256 digest of the embedded schema inputs.
func BuiltinSHA256() string {
	builtinSHAOnce.Do(func() {
		h := sha256.New()
		h.Write([]byte(builtinAPITL))
		h.Write([]byte(builtinMTProtoTL))
		h.Write([]byte(builtinWireTL))
		builtinSHA256 = hex.EncodeToString(h.Sum(nil))
	})
	return builtinSHA256
}

// BuiltinWire returns the MTProto wire-level envelope declarations that are
// commented out in upstream mtproto.tl files.
func BuiltinWire() []tl.Declaration {
	decls, err := tlparse.ParseString(builtinWireTL)
	if err != nil {
		panic(err)
	}
	return decls
}

// BuiltinSchema is an alias for Builtin kept for compatibility with callers
// referencing the embedded schema by its older name.
func BuiltinSchema() *tl.Schema {
	return Builtin()
}

// BuiltinDeclarations reports the number of declarations in the embedded schema.
func BuiltinDeclarations() int {
	initBuiltinParse()
	return builtinCount
}
