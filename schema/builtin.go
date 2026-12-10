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
var builtinAPITL []byte

//go:embed builtin_mtproto.tl
var builtinMTProtoTL []byte

//go:embed builtin_wire.tl
var builtinWireTL []byte

var (
	builtinOnce     sync.Once
	builtinSchema   *tl.Schema
	builtinRegistry *tlpack.Registry
	builtinLayer    int
	builtinCount    int
	builtinSHA256   string
	builtinErr      error
)

func initBuiltin() {
	builtinOnce.Do(func() {
		layer, err := layerFromTL(builtinAPITL)
		if err != nil {
			builtinErr = fmt.Errorf("%w: embedded builtin_api.tl: %v", ErrValidate, err)
			return
		}
		apiDecls, err := tlparse.Parse(builtinAPITL)
		if err != nil {
			builtinErr = fmt.Errorf("%w: builtin_api.tl: %v", ErrValidate, err)
			return
		}
		mtDecls, err := tlparse.Parse(builtinMTProtoTL)
		if err != nil {
			builtinErr = fmt.Errorf("%w: builtin_mtproto.tl: %v", ErrValidate, err)
			return
		}
		wireDecls, err := tlparse.Parse(builtinWireTL)
		if err != nil {
			builtinErr = fmt.Errorf("%w: builtin_wire.tl: %v", ErrValidate, err)
			return
		}
		all := make([]tl.Declaration, 0, len(apiDecls)+len(mtDecls)+len(wireDecls))
		all = append(all, apiDecls...)
		all = append(all, mtDecls...)
		all = append(all, wireDecls...)
		built, err := tl.Build(all)
		if err != nil {
			builtinErr = fmt.Errorf("%w: builtin build: %v", ErrValidate, err)
			return
		}
		reg, err := tlpack.Compile(all)
		if err != nil {
			builtinErr = fmt.Errorf("%w: builtin compile: %v", ErrValidate, err)
			return
		}
		h := sha256.New()
		h.Write(builtinAPITL)
		h.Write(builtinMTProtoTL)
		h.Write(builtinWireTL)
		builtinSHA256 = hex.EncodeToString(h.Sum(nil))
		builtinCount = len(all)
		builtinSchema = built
		builtinRegistry = reg
		builtinLayer = layer
	})
	if builtinErr != nil {
		panic(builtinErr)
	}
}

// Builtin returns the embedded pinned TL schema (compiled once from the
// embedded .tl snapshots without generated Go source files).
func Builtin() *tl.Schema {
	initBuiltin()
	return builtinSchema
}

// BuiltinRegistry returns the compiled tlpack.Registry for the embedded schema.
func BuiltinRegistry() *tlpack.Registry {
	initBuiltin()
	return builtinRegistry
}

// BuiltinLayer returns the Telegram API layer declared in the embedded snapshot.
func BuiltinLayer() int {
	initBuiltin()
	return builtinLayer
}

// BuiltinSHA256 returns the SHA-256 digest of the embedded schema inputs.
func BuiltinSHA256() string {
	initBuiltin()
	return builtinSHA256
}

// BuiltinWire returns the MTProto wire-level envelope declarations that are
// commented out in upstream mtproto.tl files.
func BuiltinWire() []tl.Declaration {
	decls, err := tlparse.Parse(builtinWireTL)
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
	initBuiltin()
	return builtinCount
}
