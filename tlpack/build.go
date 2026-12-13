package tlpack

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// maxSafeFloatInt is 2^53 - 1 (9007199254740991). Any IEEE-754 float64 with
// |v| > maxSafeFloatInt cannot uniquely represent consecutive int64 values
// (e.g. 9007199254740993 rounds silently to 9007199254740992, and 2^63 wraps
// to math.MinInt64 on int64 conversion), so BuildAny rejects such floats.
const maxSafeFloatInt = float64((1 << 53) - 1)

// Build constructs an Object for the named constructor or method in reg,
// validating that every supplied field exists, matches its expected TL kind
// and union result type, satisfies shared-flag-bit groups, and sets every
// required field.
func (r *Registry) Build(name string, fields map[string]Value) (*Object, error) {
	if r == nil {
		return nil, ErrRegistry
	}
	plan, ok := r.PlanByName(name)
	if !ok {
		return nil, fmt.Errorf("%w: unknown %q", ErrCodec, name)
	}
	for key := range fields {
		if _, ok := plan.FieldIndex(key); !ok {
			return nil, fmt.Errorf("%w: %s: unknown field %q", ErrCodec, name, key)
		}
	}
	obj := NewObject(plan)
	for ord := range plan.ops {
		next := &plan.ops[ord]
		if next.kind == opFlags {
			continue
		}
		value, present := fields[next.name]
		if !present || value.kind == KindInvalid {
			if next.slot >= 0 {
				continue
			}
			return nil, fmt.Errorf("%w: %s: missing required field %q", ErrCodec, name, next.name)
		}
		if next.kind == opTrue {
			flag, ok := value.True()
			if !ok {
				return nil, fmt.Errorf("%w: %s.%s: want true flag", ErrCodec, name, next.name)
			}
			if !flag {
				continue
			}
		}
		if err := validateOpValue(next, value); err != nil {
			return nil, fmt.Errorf("%w: %s.%s: %v", ErrCodec, name, next.name, err)
		}
		obj.setSlot(ord, value)
	}
	if err := validateFlagGroups(obj); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrCodec, name, err)
	}
	return obj, nil
}

func validateFlagGroups(obj *Object) error {
	for _, members := range obj.plan.groups {
		if len(members) > 1 {
			present := obj.values[members[0]].kind != KindInvalid
			for _, ord := range members[1:] {
				if (obj.values[ord].kind != KindInvalid) != present {
					return fmt.Errorf("incomplete shared flag group")
				}
			}
		}
	}
	return nil
}

func validateOpValue(item *op, value Value) error {
	switch item.kind {
	case opTrue:
		if value.kind != KindTrue {
			return fmt.Errorf("want true")
		}
	case opInt32:
		if value.kind != KindInt32 {
			return fmt.Errorf("want int32")
		}
	case opInt64:
		if value.kind != KindInt64 {
			return fmt.Errorf("want int64")
		}
	case opDouble:
		if value.kind != KindDouble {
			return fmt.Errorf("want double")
		}
	case opString:
		if value.kind != KindString {
			return fmt.Errorf("want string")
		}
		if len(value.rawBytes()) > 0xffffff {
			return ErrLimit
		}
	case opBytes:
		if value.kind != KindBytes {
			return fmt.Errorf("want bytes")
		}
		if len(value.rawBytes()) > 0xffffff {
			return ErrLimit
		}
	case opInt128:
		if value.kind != KindInt128 || len(value.rawBytes()) != 16 {
			return fmt.Errorf("want int128")
		}
	case opInt256:
		if value.kind != KindInt256 || len(value.rawBytes()) != 32 {
			return fmt.Errorf("want int256")
		}
	case opBoxed:
		if value.kind == KindUnknown {
			return nil
		}
		if value.kind != KindObject {
			return fmt.Errorf("want %s object", item.typeExpr)
		}
		obj := value.rawObj()
		if obj == nil || obj.plan == nil {
			return fmt.Errorf("want %s object", item.typeExpr)
		}
		if strings.HasPrefix(item.typeExpr, "!") {
			if !obj.plan.Function {
				return fmt.Errorf("%q is not a function for generic %s", obj.plan.Name, item.typeExpr)
			}
		} else if item.typeExpr != "Object" && item.typeExpr != "X" {
			if obj.plan.Function || obj.plan.Result != item.typeExpr {
				return fmt.Errorf("object %q produces %s, want %s", obj.plan.Name, obj.plan.Result, item.typeExpr)
			}
		}
	case opBare:
		if value.kind != KindObject {
			return fmt.Errorf("want bare %s object", item.typeExpr)
		}
		obj := value.rawObj()
		if obj == nil || obj.plan == nil || obj.plan.index != item.planIdx {
			return fmt.Errorf("want bare %s object", item.typeExpr)
		}
	case opVector, opBareVector:
		if value.kind != KindList {
			return fmt.Errorf("want list")
		}
		items := value.rawList()
		if len(items) > DefaultLimits().MaxVector {
			return ErrLimit
		}
		for i := range items {
			if err := validateOpValue(item.item, items[i]); err != nil {
				return fmt.Errorf("item %d: %w", i, err)
			}
		}
	}
	return nil
}

// BuildAny constructs an Object from native Go / JSON values (int, int32,
// int64, decimal string or json.Number for exact 64-bit IDs, safe float64,
// string, []byte, bool, *Object, Value, slices, or map[string]any with a "_"
// constructor name). Unsafe float64 values outside IEEE-754 exact integer
// precision, cyclic graphs, mismatched union types, and oversized structures
// are rejected.
func (r *Registry) BuildAny(name string, params map[string]any) (*Object, error) {
	if r == nil {
		return nil, ErrRegistry
	}
	plan, ok := r.PlanByName(name)
	if !ok {
		return nil, fmt.Errorf("%w: unknown %q", ErrCodec, name)
	}
	b := anyBuilder{
		reg:      r,
		limits:   DefaultLimits(),
		seenMaps: make(map[uintptr]struct{}),
	}
	return b.buildPlan(plan, params, 0)
}

type anyBuilder struct {
	reg      *Registry
	limits   Limits
	nodes    int
	seenMaps map[uintptr]struct{}
	seenObjs objectPath
}

func (b *anyBuilder) stepNode() error {
	b.nodes++
	if b.nodes > b.limits.MaxVector*4 {
		return ErrLimit
	}
	return nil
}

func (b *anyBuilder) checkObjectCycle(obj *Object, depth int) error {
	if obj == nil || obj.fieldMask == nil {
		return nil
	}
	if depth >= b.limits.MaxDepth {
		return ErrLimit
	}
	if !b.seenObjs.push(obj) {
		return ErrLimit
	}
	defer b.seenObjs.pop(obj)
	for i := range obj.values {
		if err := b.checkValueCycle(obj.values[i], depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (b *anyBuilder) checkValueCycle(v Value, depth int) error {
	if depth >= b.limits.MaxDepth {
		return ErrLimit
	}
	switch v.kind {
	case KindObject:
		return b.checkObjectCycle(v.rawObj(), depth)
	case KindList:
		items := v.rawList()
		if len(items) > b.limits.MaxVector {
			return ErrLimit
		}
		for i := range items {
			if err := b.checkValueCycle(items[i], depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *anyBuilder) buildPlan(plan *Plan, params map[string]any, depth int) (*Object, error) {
	if depth >= b.limits.MaxDepth {
		return nil, ErrLimit
	}
	if err := b.stepNode(); err != nil {
		return nil, err
	}
	if params != nil {
		ptr := reflect.ValueOf(params).Pointer()
		if _, active := b.seenMaps[ptr]; active {
			return nil, ErrLimit
		}
		b.seenMaps[ptr] = struct{}{}
		defer delete(b.seenMaps, ptr)
	}

	for key := range params {
		if key == "_" {
			continue
		}
		if _, ok := plan.FieldIndex(key); !ok {
			return nil, fmt.Errorf("%w: %s: unknown field %q", ErrCodec, plan.Name, key)
		}
	}
	obj := NewObject(plan)
	for ord := range plan.ops {
		next := &plan.ops[ord]
		if next.kind == opFlags {
			continue
		}
		raw, present := params[next.name]
		if !present || raw == nil {
			if next.slot >= 0 {
				continue
			}
			return nil, fmt.Errorf("%w: %s: missing required field %q (%s)", ErrCodec, plan.Name, next.name, next.typeExpr)
		}
		if next.kind == opTrue {
			switch v := raw.(type) {
			case bool:
				if v {
					obj.setSlot(ord, VTrue())
				}
				continue
			case Value:
				if flag, ok := v.True(); ok {
					if flag {
						obj.setSlot(ord, VTrue())
					}
					continue
				}
				return nil, fmt.Errorf("%w: %s.%s: want bool", ErrCodec, plan.Name, next.name)
			default:
				return nil, fmt.Errorf("%w: %s.%s: want bool, got %T", ErrCodec, plan.Name, next.name, raw)
			}
		}
		value, err := b.coerceOp(next, raw, depth+1)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.%s: %w", ErrCodec, plan.Name, next.name, err)
		}
		obj.setSlot(ord, value)
	}
	if err := validateFlagGroups(obj); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrCodec, plan.Name, err)
	}
	return obj, nil
}

func (b *anyBuilder) coerceOp(item *op, raw any, depth int) (Value, error) {
	if depth >= b.limits.MaxDepth {
		return Value{}, ErrLimit
	}
	if existing, ok := raw.(Value); ok {
		if err := validateOpValue(item, existing); err != nil {
			return Value{}, err
		}
		if err := b.checkValueCycle(existing, depth); err != nil {
			return Value{}, err
		}
		return existing, nil
	}
	switch item.kind {
	case opInt32:
		v, err := coerceInt32(raw)
		if err != nil {
			return Value{}, err
		}
		return VInt32(v), nil
	case opInt64:
		v, err := coerceInt64(raw)
		if err != nil {
			return Value{}, err
		}
		return VInt64(v), nil
	case opDouble:
		v, err := coerceFloat64(raw)
		if err != nil {
			return Value{}, err
		}
		return VFloat64(v), nil
	case opString:
		v, ok := raw.(string)
		if !ok {
			return Value{}, fmt.Errorf("want string, got %T", raw)
		}
		if len(v) > 0xffffff {
			return Value{}, ErrLimit
		}
		return VString(v), nil
	case opBytes:
		switch v := raw.(type) {
		case []byte:
			if len(v) > 0xffffff {
				return Value{}, ErrLimit
			}
			return VBytes(v), nil
		case string:
			if len(v) > 0xffffff {
				return Value{}, ErrLimit
			}
			return VBytes([]byte(v)), nil
		}
		return Value{}, fmt.Errorf("want bytes, got %T", raw)
	case opInt128:
		rawBytes, err := coerceFixedBytes(raw, 16)
		if err != nil {
			return Value{}, err
		}
		var out [16]byte
		copy(out[:], rawBytes)
		return VInt128(out), nil
	case opInt256:
		rawBytes, err := coerceFixedBytes(raw, 32)
		if err != nil {
			return Value{}, err
		}
		var out [32]byte
		copy(out[:], rawBytes)
		return VInt256(out), nil
	case opTrue:
		v, ok := raw.(bool)
		if !ok {
			return Value{}, fmt.Errorf("want bool, got %T", raw)
		}
		if v {
			return VTrue(), nil
		}
		return Value{}, nil
	case opBoxed:
		return b.coerceBoxed(item.typeExpr, raw, depth)
	case opBare:
		target := b.reg.plans[item.planIdx]
		return b.coerceBare(target, raw, depth)
	case opVector, opBareVector:
		return b.coerceList(item.item, raw, depth)
	}
	return Value{}, ErrCodec
}

func (b *anyBuilder) coerceBoxed(typeExpr string, raw any, depth int) (Value, error) {
	isQuery := strings.HasPrefix(typeExpr, "!")
	base := strings.TrimPrefix(typeExpr, "!")
	if !isQuery && base == "Bool" {
		if flag, ok := raw.(bool); ok {
			name := "boolFalse"
			if flag {
				name = "boolTrue"
			}
			plan, ok := b.reg.PlanByName(name)
			if !ok {
				return Value{}, fmt.Errorf("missing %s in registry", name)
			}
			return VObject(NewObject(plan)), nil
		}
	}
	switch v := raw.(type) {
	case *Object:
		if v == nil || v.plan == nil {
			return Value{}, fmt.Errorf("nil object for %s", typeExpr)
		}
		if err := b.checkObjectCycle(v, depth); err != nil {
			return Value{}, err
		}
		if isQuery {
			if !v.plan.Function {
				return Value{}, fmt.Errorf("%q is not a function for generic %s", v.plan.Name, typeExpr)
			}
		} else if base != "X" && base != "Object" {
			if v.plan.Function {
				return Value{}, fmt.Errorf("%q is a function, not %s", v.plan.Name, base)
			}
			if v.plan.Result != base {
				return Value{}, fmt.Errorf("object %q has result %s, want %s", v.plan.Name, v.plan.Result, base)
			}
		}
		return VObject(v), nil
	case map[string]any:
		name, _ := v["_"].(string)
		if name == "" {
			return Value{}, fmt.Errorf("want %s object with \"_\" constructor name", typeExpr)
		}
		plan, ok := b.reg.PlanByName(name)
		if !ok {
			return Value{}, fmt.Errorf("unknown constructor %q", name)
		}
		if isQuery {
			if !plan.Function {
				return Value{}, fmt.Errorf("%q is not a function for generic %s", name, typeExpr)
			}
		} else if base != "X" && base != "Object" {
			if plan.Function {
				return Value{}, fmt.Errorf("%q is a function, not %s", name, base)
			}
			if plan.Result != base {
				return Value{}, fmt.Errorf("constructor %q produces %s, want %s", name, plan.Result, base)
			}
		}
		obj, err := b.buildPlan(plan, v, depth)
		if err != nil {
			return Value{}, err
		}
		return VObject(obj), nil
	}
	return Value{}, fmt.Errorf("want %s object, got %T", typeExpr, raw)
}

func (b *anyBuilder) coerceBare(target *Plan, raw any, depth int) (Value, error) {
	switch v := raw.(type) {
	case *Object:
		if v == nil || v.plan == nil || v.plan.index != target.index {
			return Value{}, fmt.Errorf("want bare %s object", target.Name)
		}
		if err := b.checkObjectCycle(v, depth); err != nil {
			return Value{}, err
		}
		return VObject(v), nil
	case map[string]any:
		obj, err := b.buildPlan(target, v, depth)
		if err != nil {
			return Value{}, err
		}
		return VObject(obj), nil
	}
	return Value{}, fmt.Errorf("want bare %s, got %T", target.Name, raw)
}

func (b *anyBuilder) coerceList(item *op, raw any, depth int) (Value, error) {
	if existing, ok := raw.([]Value); ok {
		if len(existing) > b.limits.MaxVector {
			return Value{}, ErrLimit
		}
		for i := range existing {
			if err := validateOpValue(item, existing[i]); err != nil {
				return Value{}, fmt.Errorf("item %d: %w", i, err)
			}
			if err := b.checkValueCycle(existing[i], depth+1); err != nil {
				return Value{}, err
			}
		}
		return VList(existing), nil
	}
	rv := reflect.ValueOf(raw)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return Value{}, fmt.Errorf("want slice, got %T", raw)
	}
	n := rv.Len()
	if n > b.limits.MaxVector {
		return Value{}, ErrLimit
	}
	out := make([]Value, n)
	for index := 0; index < n; index++ {
		coerced, err := b.coerceOp(item, rv.Index(index).Interface(), depth+1)
		if err != nil {
			return Value{}, fmt.Errorf("item %d: %w", index, err)
		}
		out[index] = coerced
	}
	return VList(out), nil
}

func parseStrictDecimalInt64(s string) (int64, error) {
	if len(s) == 0 || len(s) > 20 {
		return 0, fmt.Errorf("invalid decimal int64 %q", s)
	}
	start := 0
	if s[0] == '-' {
		start = 1
		if len(s) == 1 {
			return 0, fmt.Errorf("invalid decimal int64 %q", s)
		}
	}
	for i := start; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid decimal int64 %q", s)
		}
	}
	return strconv.ParseInt(s, 10, 64)
}

func coerceInt32(raw any) (int32, error) {
	switch v := raw.(type) {
	case int32:
		return v, nil
	case int:
		if int64(v) >= math.MinInt32 && int64(v) <= math.MaxInt32 {
			return int32(v), nil
		}
	case int64:
		if v >= math.MinInt32 && v <= math.MaxInt32 {
			return int32(v), nil
		}
	case uint32:
		if v <= math.MaxInt32 {
			return int32(v), nil
		}
	case uint64:
		if v <= math.MaxInt32 {
			return int32(v), nil
		}
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) && v == math.Trunc(v) && v >= math.MinInt32 && v <= math.MaxInt32 {
			return int32(v), nil
		}
	case json.Number:
		n, err := parseStrictDecimalInt64(string(v))
		if err == nil && n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), nil
		}
	case string:
		n, err := parseStrictDecimalInt64(v)
		if err == nil && n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), nil
		}
	}
	return 0, fmt.Errorf("want int32, got %T", raw)
}

func coerceInt64(raw any) (int64, error) {
	switch v := raw.(type) {
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case uint64:
		if v <= math.MaxInt64 {
			return int64(v), nil
		}
	case float64:
		// Reject NaN/Inf, non-integers, and values outside exact IEEE-754 integer
		// precision (|v| > 2^53-1) so 64-bit IDs cannot silently lose low bits or
		// wrap around int64 overflow.
		if !math.IsNaN(v) && !math.IsInf(v, 0) && v == math.Trunc(v) && math.Abs(v) <= maxSafeFloatInt {
			return int64(v), nil
		}
	case json.Number:
		return parseStrictDecimalInt64(string(v))
	case string:
		return parseStrictDecimalInt64(v)
	}
	return 0, fmt.Errorf("want int64 (or decimal string), got %T", raw)
}

func coerceFloat64(raw any) (float64, error) {
	switch v := raw.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case json.Number:
		return v.Float64()
	}
	return 0, fmt.Errorf("want double, got %T", raw)
}

func coerceFixedBytes(raw any, size int) ([]byte, error) {
	switch v := raw.(type) {
	case []byte:
		if len(v) == size {
			return v, nil
		}
	case [16]byte:
		if size == 16 {
			return v[:], nil
		}
	case [32]byte:
		if size == 32 {
			return v[:], nil
		}
	}
	return nil, fmt.Errorf("want %d fixed bytes, got %T", size, raw)
}

// objectPath tracks active ancestors only, allowing the same object in siblings.
type objectPath struct {
	stack [16]*Object
	n     int
	deep  map[*Object]struct{}
}

func (p *objectPath) push(obj *Object) bool {
	for _, parent := range p.stack[:min(p.n, len(p.stack))] {
		if parent == obj {
			return false
		}
	}
	if p.n < len(p.stack) {
		p.stack[p.n] = obj
	} else {
		if _, exists := p.deep[obj]; exists {
			return false
		}
		if p.deep == nil {
			p.deep = make(map[*Object]struct{})
		}
		p.deep[obj] = struct{}{}
	}
	p.n++
	return true
}

func (p *objectPath) pop(obj *Object) {
	p.n--
	if p.n < len(p.stack) {
		p.stack[p.n] = nil
	} else {
		delete(p.deep, obj)
	}
}
