package tlpack

import "strconv"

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

type Value struct {
	kind     Kind
	borrowed bool
	i        int64
	f        float64
	b        []byte
	obj      *Object
	list     []Value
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
	return Value{kind: KindString, b: []byte(value)}
}

func VBytes(value []byte) Value {
	return Value{kind: KindBytes, b: append([]byte(nil), value...)}
}

func VInt128(value [16]byte) Value {
	return Value{kind: KindInt128, b: append([]byte(nil), value[:]...)}
}

func VInt256(value [32]byte) Value {
	return Value{kind: KindInt256, b: append([]byte(nil), value[:]...)}
}

func BorrowString(value []byte) Value {
	return Value{kind: KindString, b: value, borrowed: true}
}

func BorrowBytes(value []byte) Value {
	return Value{kind: KindBytes, b: value, borrowed: true}
}

func VTrue() Value {
	return Value{kind: KindTrue, i: 1}
}

func VObject(value *Object) Value {
	return Value{kind: KindObject, obj: value}
}

func VList(items []Value) Value {
	return Value{kind: KindList, list: items}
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
	return v.obj, true
}

func (v Value) List() ([]Value, bool) {
	if v.kind != KindList {
		return nil, false
	}
	return v.list, true
}

func (v Value) Unknown() (Unknown, bool) {
	if v.kind != KindUnknown {
		return Unknown{}, false
	}
	return Unknown{ID: uint32(v.i), Raw: v.b}, true
}

func (v Value) Copy() Value {
	out := Value{kind: v.kind, i: v.i, f: v.f, borrowed: false}
	if v.b != nil {
		out.b = append([]byte(nil), v.b...)
	}
	if v.obj != nil {
		out.obj = v.obj.Copy()
	}
	if v.list != nil {
		out.list = make([]Value, len(v.list))
		for index := range v.list {
			out.list[index] = v.list[index].Copy()
		}
	}
	return out
}

type Object struct {
	plan   *Plan
	values []Value
}

func NewObject(plan *Plan) *Object {
	return &Object{plan: plan, values: make([]Value, len(plan.ops))}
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
	o.values[index] = value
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
	o.values[index] = value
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
	current := Value{kind: KindObject, obj: o}
	for _, segment := range splitPath(path) {
		switch current.kind {
		case KindObject:
			next, ok := current.obj.Field(segment)
			if !ok {
				return Value{}, false
			}
			current = next
		case KindList:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(current.list) {
				return Value{}, false
			}
			current = current.list[index]
		default:
			return Value{}, false
		}
	}
	return current, true
}

func (o *Object) Copy() *Object {
	if o == nil {
		return nil
	}
	out := &Object{plan: o.plan, values: make([]Value, len(o.values))}
	for index := range o.values {
		out.values[index] = o.values[index].Copy()
	}
	return out
}

func splitPath(path string) []string {
	segments := make([]string, 0, 4)
	start := 0
	for index := 0; index <= len(path); index++ {
		if index == len(path) || path[index] == '.' {
			segments = append(segments, path[start:index])
			start = index + 1
		}
	}
	return segments
}
