package tlpack

import (
	"math"
	"strings"
)

func Encode(obj *Object) ([]byte, error) {
	return EncodeInto(nil, obj)
}

func EncodeInto(buf []byte, obj *Object) ([]byte, error) {
	if obj == nil || obj.plan == nil {
		return nil, ErrCodec
	}
	out := encoder{data: buf, start: len(buf)}
	if err := out.object(obj); err != nil {
		clear(out.data[out.start:])
		return nil, err
	}
	return out.data, nil
}

type encoder struct {
	data         []byte
	start, depth int
	err          error
}

func (e *encoder) u32(value uint32) {
	var raw [4]byte
	raw[0] = byte(value)
	raw[1] = byte(value >> 8)
	raw[2] = byte(value >> 16)
	raw[3] = byte(value >> 24)
	e.fixed(raw[:])
}

func (e *encoder) u64(value uint64) {
	var raw [8]byte
	for index := range raw {
		raw[index] = byte(value >> (8 * index))
	}
	e.fixed(raw[:])
}

func (e *encoder) fixed(value []byte) {
	if e.err != nil {
		return
	}
	if len(value) > DefaultLimits().MaxInput-(len(e.data)-e.start) {
		e.err = ErrLimit
		return
	}
	e.data = append(e.data, value...)
}

func (e *encoder) bytes(value []byte) {
	if len(value) > 0xffffff {
		e.err = ErrLimit
		return
	}
	if len(value) < 254 {
		e.fixed([]byte{byte(len(value))})
	} else {
		e.fixed([]byte{254, byte(len(value)), byte(len(value) >> 8), byte(len(value) >> 16)})
	}
	e.fixed(value)
	for e.err == nil && (len(e.data)-e.start)&3 != 0 {
		e.fixed([]byte{0})
	}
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
	e.depth++
	defer func() { e.depth-- }()
	plan := obj.plan
	words := make(map[int]uint32, 2)
	for key, members := range plan.groups {
		slot := key >> 8
		bit := uint(key & 0xff)
		any := false
		all := true
		for _, ord := range members {
			present := obj.values[ord].kind != KindInvalid
			if present {
				any = true
			} else {
				all = false
			}
		}
		if any && !all {
			return ErrCodec
		}
		if all {
			words[slot] |= 1 << bit
		}
	}
	for ord := range plan.ops {
		next := &plan.ops[ord]
		switch next.kind {
		case opFlags:
			e.u32(words[ord])
			continue
		case opTrue:
			value := obj.values[ord]
			if value.kind != KindInvalid && value.kind != KindTrue || next.slot < 0 && value.kind != KindTrue {
				return ErrCodec
			}
			continue
		}
		if next.slot >= 0 && words[next.slot]&(1<<next.bit) == 0 {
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
		if item.typeExpr != "Object" && item.typeExpr != "X" && !strings.HasPrefix(item.typeExpr, "!") {
			if value.obj.plan.Function || value.obj.plan.Result != item.typeExpr {
				return ErrCodec
			}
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
