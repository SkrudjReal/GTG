package tlpack

import (
	"math/bits"
	"strconv"
	"unsafe"
)

type Kind uint8

const (
	KindInvalid Kind = iota
	KindInt32
	KindInt64
	KindDouble
	KindString
	KindBytes
	KindTrue
	KindObject
	KindList
	KindUnknown
	KindInt128
	KindInt256
)

// Value is a compact 56-byte tagged union (two GC pointer slots: b.ptr and ptr).
// i, f, and b preserve direct field semantics; ptr stores either *Object or the
// backing *Value pointer for KindList (with i holding list length).
type Value struct {
	kind     Kind
	borrowed bool
	i        int64
	f        float64
	b        []byte
	ptr      unsafe.Pointer
}

func (v Value) rawBytes() []byte {
	return v.b
}

func (v Value) rawObj() *Object {
	return (*Object)(v.ptr)
}

func (v Value) rawList() []Value {
	return unsafe.Slice((*Value)(v.ptr), int(v.i))
}

func VInt32(value int32) Value {
	return Value{kind: KindInt32, i: int64(value)}
}

func VInt64(value int64) Value {
	return Value{kind: KindInt64, i: value}
}

func VFloat64(value float64) Value {
	return Value{kind: KindDouble, f: value}
}

func VString(value string) Value {
	return Value{kind: KindString, b: unsafe.Slice(unsafe.StringData(value), len(value))}
}

func VBytes(value []byte) Value {
	return Value{kind: KindBytes, b: append([]byte(nil), value...)}
}

func VInt128(value [16]byte) Value {
	cp := new([16]byte)
	*cp = value
	return Value{kind: KindInt128, b: cp[:]}
}

func VInt256(value [32]byte) Value {
	cp := new([32]byte)
	*cp = value
	return Value{kind: KindInt256, b: cp[:]}
}

func BorrowString(value []byte) Value {
	return Value{kind: KindString, b: value, borrowed: true}
}

func BorrowBytes(value []byte) Value {
	return Value{kind: KindBytes, b: value, borrowed: true}
}

func borrowFixed(kind Kind, value []byte) Value {
	return Value{kind: kind, b: value, borrowed: true}
}

func VTrue() Value {
	return Value{kind: KindTrue, i: 1}
}

func VObject(value *Object) Value {
	return Value{kind: KindObject, ptr: unsafe.Pointer(value)}
}

func VList(items []Value) Value {
	return Value{kind: KindList, ptr: unsafe.Pointer(unsafe.SliceData(items)), i: int64(len(items))}
}

func VUnknown(value Unknown) Value {
	return Value{kind: KindUnknown, i: int64(value.ID), b: value.Raw}
}

func (v Value) Kind() Kind { return v.kind }

func (v Value) Borrowed() bool { return v.borrowed }

func (v Value) Int32() (int32, bool) {
	if v.kind != KindInt32 {
		return 0, false
	}
	return int32(v.i), true
}

func (v Value) Int64() (int64, bool) {
	if v.kind != KindInt64 && v.kind != KindInt32 {
		return 0, false
	}
	return v.i, true
}

func (v Value) Float64() (float64, bool) {
	if v.kind != KindDouble {
		return 0, false
	}
	return v.f, true
}

func (v Value) String() (string, bool) {
	if v.kind != KindString {
		return "", false
	}
	if !v.borrowed {
		return unsafe.String(unsafe.SliceData(v.b), len(v.b)), true
	}
	return string(v.b), true
}

func (v Value) Bytes() ([]byte, bool) {
	if v.kind != KindBytes {
		return nil, false
	}
	return v.b, true
}

func (v Value) Int128() ([16]byte, bool) {
	var out [16]byte
	if v.kind != KindInt128 || len(v.b) != 16 {
		return out, false
	}
	copy(out[:], v.b)
	return out, true
}

func (v Value) Int256() ([32]byte, bool) {
	var out [32]byte
	if v.kind != KindInt256 || len(v.b) != 32 {
		return out, false
	}
	copy(out[:], v.b)
	return out, true
}

func (v Value) True() (bool, bool) {
	if v.kind != KindTrue {
		return false, false
	}
	return v.i != 0, true
}

func (v Value) Object() (*Object, bool) {
	if v.kind != KindObject {
		return nil, false
	}
	return v.rawObj(), true
}

func (v Value) List() ([]Value, bool) {
	if v.kind != KindList {
		return nil, false
	}
	return v.rawList(), true
}

func (v Value) Unknown() (Unknown, bool) {
	if v.kind != KindUnknown {
		return Unknown{}, false
	}
	return Unknown{ID: uint32(v.i), Raw: v.b}, true
}

func (v Value) Copy() Value {
	switch v.kind {
	case KindString:
		if !v.borrowed {
			return v
		}
		return VString(string(v.b))
	case KindBytes, KindInt128, KindInt256, KindUnknown:
		out := Value{kind: v.kind, i: v.i}
		if v.b != nil {
			out.b = append([]byte(nil), v.b...)
		}
		return out
	case KindObject:
		if v.ptr == nil {
			return Value{kind: KindObject}
		}
		return Value{kind: KindObject, ptr: unsafe.Pointer(v.rawObj().Copy())}
	case KindList:
		items := v.rawList()
		if items == nil {
			return Value{kind: KindList}
		}
		cp := make([]Value, len(items))
		for index := range items {
			cp[index] = items[index].Copy()
		}
		return Value{kind: KindList, ptr: unsafe.Pointer(unsafe.SliceData(cp)), i: int64(len(cp))}
	default:
		return Value{kind: v.kind, i: v.i, f: v.f}
	}
}

type Object struct {
	plan   *Plan
	values []Value
	*fieldMask
}

// Shallow Object copies share both their value slots and their occupancy mask.
type fieldMask struct {
	dirty uint64 // bitmask of written slots for <=64-field plans; ^uint64(0) for >64
}

// The mask and slots share a lifetime independent of the Object handle.
type (
	objSlab4 struct {
		fieldMask
		vals [4]Value
	}
	objSlab8 struct {
		fieldMask
		vals [8]Value
	}
	objSlab16 struct {
		fieldMask
		vals [16]Value
	}
	objSlab24 struct {
		fieldMask
		vals [24]Value
	}
)

func NewObject(plan *Plan) *Object {
	o := new(Object)
	o.initFields(plan, len(plan.ops))
	return o
}

func (o *Object) initFields(plan *Plan, n int) {
	o.plan = plan
	switch {
	case n == 0:
		o.fieldMask, o.values = new(fieldMask), nil
	case n <= 4:
		s := new(objSlab4)
		o.fieldMask, o.values = &s.fieldMask, s.vals[:n]
	case n <= 8:
		s := new(objSlab8)
		o.fieldMask, o.values = &s.fieldMask, s.vals[:n]
	case n <= 16:
		s := new(objSlab16)
		o.fieldMask, o.values = &s.fieldMask, s.vals[:n]
	case n <= 24:
		s := new(objSlab24)
		o.fieldMask, o.values = &s.fieldMask, s.vals[:n]
	default:
		o.fieldMask, o.values = new(fieldMask), make([]Value, n)
	}
}

func (o *Object) setSlot(index int, value Value) {
	if value.kind == KindInvalid {
		o.values[index] = Value{}
		if uint(index) < 64 && o.dirty != ^uint64(0) {
			o.dirty &^= 1 << uint(index)
		}
		return
	}
	o.values[index] = value
	if uint(index) < 64 {
		o.dirty |= 1 << uint(index)
	} else {
		o.dirty = ^uint64(0)
	}
}

func (o *Object) Plan() *Plan {
	if o == nil {
		return nil
	}
	return o.plan
}

func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.values)
}

func (o *Object) ValueAt(index int) (Value, bool) {
	if o == nil || index < 0 || index >= len(o.values) {
		return Value{}, false
	}
	return o.values[index], true
}

func (o *Object) SetValueAt(index int, value Value) bool {
	if o == nil || index < 0 || index >= len(o.values) {
		return false
	}
	o.setSlot(index, value)
	return true
}

func (o *Object) Field(name string) (Value, bool) {
	if o == nil || o.plan == nil {
		return Value{}, false
	}
	index, ok := o.plan.names[name]
	if !ok {
		return Value{}, false
	}
	return o.values[index], true
}

func (o *Object) Set(name string, value Value) bool {
	if o == nil || o.plan == nil {
		return false
	}
	index, ok := o.plan.names[name]
	if !ok {
		return false
	}
	o.setSlot(index, value)
	return true
}

func (o *Object) EachField(fn func(name string, value Value) bool) {
	if o == nil || o.plan == nil {
		return
	}
	for ord := range o.plan.ops {
		if o.values[ord].kind == KindInvalid {
			continue
		}
		if !fn(o.plan.ops[ord].name, o.values[ord]) {
			return
		}
	}
}

func (o *Object) At(path string) (Value, bool) {
	current := VObject(o)
	for start := 0; start <= len(path); {
		end := start
		for end < len(path) && path[end] != '.' {
			end++
		}
		segment := path[start:end]
		switch current.kind {
		case KindObject:
			next, ok := current.rawObj().Field(segment)
			if !ok {
				return Value{}, false
			}
			current = next
		case KindList:
			items := current.rawList()
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(items) {
				return Value{}, false
			}
			current = items[index]
		default:
			return Value{}, false
		}
		if end == len(path) {
			break
		}
		start = end + 1
	}
	return current, true
}

func (o *Object) Copy() *Object {
	if o == nil {
		return nil
	}
	if o.plan == nil {
		out := new(Object)
		out.initFields(nil, len(o.values))
		for index := range o.values {
			out.setSlot(index, o.values[index].Copy())
		}
		return out
	}
	out := NewObject(o.plan)
	if len(o.values) <= 64 && o.dirty != 0 && o.dirty != ^uint64(0) {
		out.dirty = o.dirty
		for m := o.dirty; m != 0; m &= m - 1 {
			idx := bits.TrailingZeros64(m)
			out.values[idx] = o.values[idx].Copy()
		}
		return out
	}
	for index := range o.values {
		if o.values[index].kind != KindInvalid {
			out.setSlot(index, o.values[index].Copy())
		}
	}
	return out
}
