package tlpack

import (
	"bytes"
	"encoding/binary"
)

const (
	defaultMaxInput  = 32 << 20
	defaultMaxVector = 1 << 20
	defaultMaxDepth  = 64
)

func Encode(obj *Object) ([]byte, error) {
	// Most method calls fit in a small stack buffer. Validate and emit their
	// wire representation in one pass, then return an exactly sized result.
	var small [192]byte
	e := encoder{data: small[:0]}
	if err := e.object(obj); err != nil {
		clear(e.data)
		return nil, err
	}
	if len(e.data) == e.size {
		out := make([]byte, e.size)
		copy(out, e.data)
		clear(e.data)
		return out, nil
	}
	if n := len(e.data) + 4 + len(e.tail); e.tail != nil && e.size == (n+3)&^3 {
		// A final large byte field fits as a header, payload and 0..3 pad
		// bytes. Join writes the owned wire directly, without a zero pass.
		var pad [3]byte
		prefix := binary.LittleEndian.AppendUint32(e.data, uint32(len(e.tail))<<8|254)
		out := bytes.Join([][]byte{prefix, e.tail, pad[:e.size-n]}, nil)
		clear(e.data)
		return out, nil
	}
	clear(e.data)
	return appendObject(make([]byte, 0, e.size), obj)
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
	if dst == nil {
		return Encode(obj)
	}
	return appendObject(dst, obj)
}

func appendObject(dst []byte, obj *Object) ([]byte, error) {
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
	tail        []byte
	size, depth int
	measuring   bool
	objects     objectPath
	limited     bool
}

func (e *encoder) limitError() error {
	if e.limited {
		return ErrLimit
	}
	return nil
}

// Once a reservation exceeds capacity, count the remaining bytes without
// writing. size is relative to the constructor, even after an odd-size prefix.
func (e *encoder) reserve(n int) []byte {
	if e.limited || n > defaultMaxInput-e.size {
		e.limited = true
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
		e.limited = true
		return
	}
	header := 1
	if n >= 254 {
		header = 4
	}
	padding := -(e.size + header + n) & 3
	out := e.reserve(header + n + padding)
	if out == nil {
		if !e.limited && header == 4 && len(e.data)+header+n+padding == e.size && cap(e.data)-len(e.data) >= header {
			e.tail = v
		}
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
	if e.limited {
		return ErrLimit
	}
	if e.depth >= defaultMaxDepth {
		return ErrLimit
	}
	if !e.objects.push(obj) {
		return ErrLimit
	}
	e.depth++
	plan := obj.plan
	var err error
	if plan.singleFlagOrd >= 0 && obj.fieldMask != nil && obj.dirty != 0 && (obj.dirty&plan.optionalMask) == 0 {
		// Fast path: no optional fields were set, so flags == 0 and all conditional ops are skipped.
		for i, ord8 := range plan.zeroFlagOps {
			ord := int(ord8)
			next := &plan.ops[ord]
			if len(obj.values) != len(plan.ops) {
				ord = i
			}
			switch next.kind {
			case opFlags:
				e.u32(0)
				continue
			case opTrue:
				if obj.values[ord].kind != KindTrue {
					err = ErrCodec
					goto done
				}
				continue
			}
			if err = e.value(next, obj.values[ord]); err != nil {
				goto done
			}
		}
		err = e.limitError()
		goto done
	}
	for ord := range plan.ops {
		next := &plan.ops[ord]
		switch next.kind {
		case opFlags:
			word, ok := obj.flagWord(ord)
			if !ok {
				err = ErrCodec
				goto done
			}
			e.u32(word)
			continue
		case opTrue:
			value := obj.values[ord]
			if value.kind != KindInvalid && value.kind != KindTrue || next.slot < 0 && value.kind != KindTrue {
				err = ErrCodec
				goto done
			}
			continue
		}
		if next.slot >= 0 && obj.values[ord].kind == KindInvalid {
			continue
		}
		if err = e.value(next, obj.values[ord]); err != nil {
			goto done
		}
	}
	err = e.limitError()
done:
	e.depth--
	e.objects.pop(obj)
	return err
}

func (e *encoder) value(item *op, value Value) error {
	if e.limited {
		return ErrLimit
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
		e.u64(uint64(value.i))
		return nil
	case opString:
		if value.kind != KindString {
			return ErrCodec
		}
		e.bytes(value.rawBytes())
		return nil
	case opBytes:
		if value.kind != KindBytes {
			return ErrCodec
		}
		e.bytes(value.rawBytes())
		return nil
	case opInt128:
		if value.kind != KindInt128 || len(value.rawBytes()) != 16 {
			return ErrCodec
		}
		e.fixed(value.rawBytes())
		return nil
	case opInt256:
		if value.kind != KindInt256 || len(value.rawBytes()) != 32 {
			return ErrCodec
		}
		e.fixed(value.rawBytes())
		return nil
	case opBoxed:
		if value.kind == KindUnknown {
			e.fixed(value.rawBytes())
			return nil
		}
		if value.kind != KindObject {
			return ErrCodec
		}
		obj := value.rawObj()
		if obj == nil || obj.plan == nil {
			return ErrCodec
		}
		if !item.acceptsBoxed(obj.plan) {
			return ErrCodec
		}
		return e.object(obj)
	case opBare:
		if value.kind != KindObject {
			return ErrCodec
		}
		obj := value.rawObj()
		if obj == nil || obj.plan == nil {
			return ErrCodec
		}
		if obj.plan.index != item.planIdx {
			return ErrCodec
		}
		return e.fields(obj)
	case opVector, opBareVector:
		if value.kind != KindList {
			return ErrCodec
		}
		items := value.rawList()
		if len(items) > defaultMaxVector || e.depth >= defaultMaxDepth {
			return ErrLimit
		}
		e.depth++
		if item.kind == opVector {
			e.u32(vectorID)
		}
		e.u32(uint32(len(items)))
		for index := range items {
			if err := e.value(item.item, items[index]); err != nil {
				e.depth--
				return err
			}
		}
		e.depth--
		return e.limitError()
	}
	return ErrCodec
}
