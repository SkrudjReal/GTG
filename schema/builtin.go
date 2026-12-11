package schema

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"sync"

	"github.com/andybalholm/brotli"

	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

//go:embed builtin_bundle.dat
var builtinBundle []byte

var builtinAPITL string

var builtinMTProtoTL string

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

	builtinUnpackOnce sync.Once
	builtinUnpackErr  error
)

const builtinBundleSeed = 0x9e3779b9

func unpackBuiltinBundle() {
	builtinUnpackOnce.Do(func() {
		builtinAPITL, builtinMTProtoTL, builtinWireTL, builtinUnpackErr = unpackBundle(builtinBundle)
	})
	if builtinUnpackErr != nil {
		panic(builtinUnpackErr)
	}
}

func unpackBundle(data []byte) (string, string, string, error) {
	if len(data) < 12 || string(data[:8]) != "GTGBNDL1" {
		return "", "", "", fmt.Errorf("%w: invalid builtin bundle", ErrValidate)
	}
	blobLen := binary.LittleEndian.Uint32(data[8:12])
	if uint64(blobLen)+12 > uint64(len(data)) {
		return "", "", "", fmt.Errorf("%w: truncated builtin bundle", ErrValidate)
	}
	state := uint32(builtinBundleSeed)
	next := func() byte {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		return byte(state)
	}
	blob := make([]byte, blobLen)
	for i, b := range data[12 : 12+blobLen] {
		blob[i] = b ^ next()
	}
	raw, err := io.ReadAll(brotli.NewReader(bytes.NewReader(blob)))
	if err != nil {
		return "", "", "", fmt.Errorf("%w: builtin bundle: %v", ErrValidate, err)
	}
	if len(raw) < 12 {
		return "", "", "", fmt.Errorf("%w: short builtin bundle payload", ErrValidate)
	}
	lens := [3]uint32{
		binary.LittleEndian.Uint32(raw[0:4]),
		binary.LittleEndian.Uint32(raw[4:8]),
		binary.LittleEndian.Uint32(raw[8:12]),
	}
	total := uint64(12)
	for _, n := range lens {
		total += uint64(n)
	}
	if total != uint64(len(raw)) {
		return "", "", "", fmt.Errorf("%w: bad builtin bundle lengths", ErrValidate)
	}
	out := make([]string, 3)
	off := 12
	for i, n := range lens {
		out[i] = string(raw[off : off+int(n)])
		off += int(n)
	}
	return out[0], out[1], out[2], nil
}

func initBuiltinParse() {
	unpackBuiltinBundle()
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
	unpackBuiltinBundle()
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
	unpackBuiltinBundle()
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
