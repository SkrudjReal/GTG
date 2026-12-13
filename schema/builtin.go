package schema

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/i-execute/GTG/internal/tlparse"
	"github.com/i-execute/GTG/tl"
	"github.com/i-execute/GTG/tlpack"
)

//go:generate go run pack_gen.go

//go:embed builtin_bundle.dat
var builtinBundle []byte

var (
	builtinRawOnce   sync.Once
	builtinAPITL     string
	builtinMTProtoTL string
	builtinWireTL    string
	builtinRawErr    error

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

func xorBuiltinStream(data, nonce []byte) {
	s0 := binary.LittleEndian.Uint64(nonce[0:8]) ^ 0x9e3779b97f4a7c15
	s1 := binary.LittleEndian.Uint64(nonce[8:16]) ^ 0xbf58476d1ce4e5b9
	i := 0
	for i < len(data) {
		s0 += 0x9e3779b97f4a7c15
		z := s0 ^ s1
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		z ^= z >> 31
		s1 = (s1 << 17) | (s1 >> 47)
		s1 ^= z
		for b := 0; b < 8 && i < len(data); b++ {
			data[i] ^= byte(z >> (8 * b))
			i++
		}
	}
}

func initBuiltinRaw() {
	builtinRawOnce.Do(func() {
		if len(builtinBundle) <= 16 {
			builtinRawErr = fmt.Errorf("%w: truncated embedded schema bundle", ErrValidate)
			return
		}
		masked := make([]byte, len(builtinBundle)-16)
		copy(masked, builtinBundle[16:])
		xorBuiltinStream(masked, builtinBundle[:16])

		zr := flate.NewReader(bytes.NewReader(masked))
		// The embedded TL text expands about fourfold. Keep the three
		// immutable strings in one backing store, including on bundle updates.
		var text strings.Builder
		text.Grow(4 * len(masked))
		_, err := io.Copy(&text, zr)
		_ = zr.Close()
		clear(masked)
		if err != nil {
			builtinRawErr = fmt.Errorf("%w: unpack embedded schema bundle: %v", ErrValidate, err)
			return
		}
		plain := text.String()
		readPart := func(off int) (string, int, bool) {
			if off+4 > len(plain) {
				return "", 0, false
			}
			n := int(binary.LittleEndian.Uint32([]byte(plain[off : off+4])))
			off += 4
			if n < 0 || n > len(plain)-off {
				return "", 0, false
			}
			return plain[off : off+n], off + n, true
		}
		api, off, ok := readPart(0)
		if !ok {
			builtinRawErr = fmt.Errorf("%w: invalid embedded schema part 0", ErrValidate)
			return
		}
		mt, off, ok := readPart(off)
		if !ok {
			builtinRawErr = fmt.Errorf("%w: invalid embedded schema part 1", ErrValidate)
			return
		}
		wire, off, ok := readPart(off)
		if !ok || off != len(plain) {
			builtinRawErr = fmt.Errorf("%w: invalid embedded schema part 2", ErrValidate)
			return
		}
		builtinAPITL = api
		builtinMTProtoTL = mt
		builtinWireTL = wire
	})
	if builtinRawErr != nil {
		panic(builtinRawErr)
	}
}

func initBuiltinParse() {
	initBuiltinRaw()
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
	initBuiltinRaw()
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
	initBuiltinRaw()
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
