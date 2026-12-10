package tlpack

import (
	"encoding/binary"
	"math"
)

func Encode(obj *Object) ([]byte, error) {
	return EncodeTo(nil, obj)
}

// EncodedSize validates obj and returns its boxed wire size without copying payloads.
func EncodedSize(obj *Object) (int, error) {
	var out encoder
	if err := out.object(obj); err != nil {
		return 0, err
	}
	return out.size, nil
}

func EncodeInto(buf []byte, obj *Object) ([]byte, error) {
	return EncodeTo(buf, obj)
}

// EncodeTo appends a boxed object to dst. The writable suffix of dst must
// not overlap any input fields. On error the prefix is preserved and any
// partially written bytes are cleared.
func EncodeTo(dst []byte, obj *Object) ([]byte, error) {
	out := encoder{data: dst}
	if err := out.object(obj); err != nil {
		clear(out.data[len(dst):])
		return nil, err
	}
	if len(out.data)-len(dst) == out.size {
		return out.data, nil
	}
	// The first pass measured the complete object after filling the available
	// space. Allocate once, including large byte fields and their alignment.
	clear(out.data[len(dst):])
	if out.size > int(^uint(0)>>1)-len(dst) {
		return nil, ErrLimit
	}
	buf := make([]byte, len(dst), len(dst)+out.size)
	copy(buf, dst)
	out = encoder{data: buf}
	if err := out.object(obj); err != nil {
		clear(out.data[len(dst):])
		return nil, err
	}
	return out.data, nil
}

type encoder struct {
	data        []byte
	size, depth int
	measuring   bool
	objects     objectPath
	err         error
}

// Once a reservation exceeds capacity, count the remaining bytes without
// writing. size is relative to the constructor, even after an odd-size prefix.
func (e *encoder) reserve(n int) []byte {
	if e.err != nil || n > DefaultLimits().MaxInput-e.size {
		e.err = ErrLimit
		return nil
	}
	e.size += n
	if e.measuring || n > cap(e.data)-len(e.data) {
		e.measuring = true
		return nil
	}
	start := len(e.data)
	e.data = e.data[:start+n]
	return e.data[start:]
}

func (e *encoder) u32(v uint32) {
	if out := e.reserve(4); out != nil {
		binary.LittleEndian.PutUint32(out, v)
	}
}

func (e *encoder) u64(v uint64) {
	if out := e.reserve(8); out != nil {
		binary.LittleEndian.PutUint64(out, v)
	}
}

func (e *encoder) fixed(v []byte) {
	copy(e.reserve(len(v)), v)
}

func (e *encoder) bytes(v []byte) {
	n := len(v)
	if n > 0xffffff {
		e.err = ErrLimit
		return
	}
	header := 1
	if n >= 254 {
		header = 4
	}
	padding := -(e.size + header + n) & 3
	out := e.reserve(header + n + padding)
	if out == nil {
		return
	}
	if header == 1 {
		out[0] = byte(n)
	} else {
		binary.LittleEndian.PutUint32(out, uint32(n)<<8|254)
	}
	copy(out[header:], v)
	clear(out[header+n:])
}

func (e *encoder) object(obj *Object) error {
	if obj == nil || obj.plan == nil {
		return ErrCodec
	}
	e.u32(obj.plan.Constructor)
	return e.fields(obj)
}

func (e *encoder) fields(obj *Object) error {
	if e.err != nil {
		return e.err
	}
	if e.depth >= DefaultLimits().MaxDepth {
		return ErrLimit
	}
	if !e.objects.push(obj) {
		return ErrLimit
	}
	defer e.objects.pop(obj)
	e.depth++
	defer func() { e.depth-- }()
	plan := obj.plan
	for ord := range plan.ops {
		next := &plan.ops[ord]
		switch next.kind {
		case opFlags:
			word, ok := obj.flagWord(ord)
			if !ok {
				return ErrCodec
			}
			e.u32(word)
			continue
		case opTrue:
			value := obj.values[ord]
			if value.kind != KindInvalid && value.kind != KindTrue || next.slot < 0 && value.kind != KindTrue {
				return ErrCodec
			}
			continue
		}
		if next.slot >= 0 && obj.values[ord].kind == KindInvalid {
			continue
		}
		if err := e.value(next, obj.values[ord]); err != nil {
			return err
		}
	}
	return e.err
}

func (e *encoder) value(item *op, value Value) error {
	if e.err != nil {
		return e.err
	}
	switch item.kind {
	case opTrue:
		if value.kind != KindTrue {
			return ErrCodec
		}
		return nil
	case opInt32:
		if value.kind != KindInt32 {
			return ErrCodec
		}
		e.u32(uint32(value.i))
		return nil
	case opInt64:
		if value.kind != KindInt64 {
			return ErrCodec
		}
		e.u64(uint64(value.i))
		return nil
	case opDouble:
		if value.kind != KindDouble {
			return ErrCodec
		}
		e.u64(math.Float64bits(value.f))
		return nil
	case opString:
		if value.kind != KindString {
			return ErrCodec
		}
		e.bytes(value.b)
		return nil
	case opBytes:
		if value.kind != KindBytes {
			return ErrCodec
		}
		e.bytes(value.b)
		return nil
	case opInt128:
		if value.kind != KindInt128 || len(value.b) != 16 {
			return ErrCodec
		}
		e.fixed(value.b)
		return nil
	case opInt256:
		if value.kind != KindInt256 || len(value.b) != 32 {
			return ErrCodec
		}
		e.fixed(value.b)
		return nil
	case opBoxed:
		if value.kind == KindUnknown {
			raw := value.b
			e.fixed(raw)
			return nil
		}
		if value.kind != KindObject {
			return ErrCodec
		}
		if value.obj == nil || value.obj.plan == nil {
			return ErrCodec
		}
		if !item.acceptsBoxed(value.obj.plan) {
			return ErrCodec
		}
		return e.object(value.obj)
	case opBare:
		if value.kind != KindObject || value.obj == nil || value.obj.plan == nil {
			return ErrCodec
		}
		if value.obj.plan.index != item.planIdx {
			return ErrCodec
		}
		return e.fields(value.obj)
	case opVector, opBareVector:
		if value.kind != KindList {
			return ErrCodec
		}
		if len(value.list) > DefaultLimits().MaxVector || e.depth >= DefaultLimits().MaxDepth {
			return ErrLimit
		}
		e.depth++
		defer func() { e.depth-- }()
		if item.kind == opVector {
			e.u32(vectorID)
		}
		e.u32(uint32(len(value.list)))
		for index := range value.list {
			if err := e.value(item.item, value.list[index]); err != nil {
				return err
			}
		}
		return e.err
	}
	return ErrCodec
}
