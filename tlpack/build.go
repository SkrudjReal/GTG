package tlpack

import (
	"fmt"
	"math"
	"reflect"
	"strings"
)

// Build constructs an Object for the named constructor or method in reg,
// validating that every supplied field exists and every required field is set.
func (r *Registry) Build(name string, fields map[string]Value) (*Object, error) {
	if r == nil {
		return nil, ErrRegistry
	}
	plan, ok := r.PlanByName(name)
	if !ok {
		return nil, fmt.Errorf("%w: unknown %q", ErrCodec, name)
	}
	for key := range fields {
		if _, ok := plan.names[key]; !ok {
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
		obj.values[ord] = value
	}
	return obj, nil
}

// BuildAny constructs an Object from native Go values (int, int32, int64,
// float64, string, []byte, bool, *Object, Value, slices, or map[string]any
// with a "_" constructor name). Fields are coerced and validated against the
// compiled plan for name.
func (r *Registry) BuildAny(name string, params map[string]any) (*Object, error) {
	if r == nil {
		return nil, ErrRegistry
	}
	plan, ok := r.PlanByName(name)
	if !ok {
		return nil, fmt.Errorf("%w: unknown %q", ErrCodec, name)
	}
	return r.buildPlanAny(plan, params, 0)
}

func (r *Registry) buildPlanAny(plan *Plan, params map[string]any, depth int) (*Object, error) {
	if depth > 32 {
		return nil, ErrLimit
	}
	for key := range params {
		if _, ok := plan.names[key]; !ok {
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
					obj.values[ord] = VTrue()
				}
				continue
			case Value:
				if flag, ok := v.True(); ok {
					if flag {
						obj.values[ord] = VTrue()
					}
					continue
				}
				return nil, fmt.Errorf("%w: %s.%s: want bool", ErrCodec, plan.Name, next.name)
			default:
				return nil, fmt.Errorf("%w: %s.%s: want bool, got %T", ErrCodec, plan.Name, next.name, raw)
			}
		}
		value, err := r.coerceOp(next, raw, depth+1)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.%s: %v", ErrCodec, plan.Name, next.name, err)
		}
		obj.values[ord] = value
	}
	return obj, nil
}

func (r *Registry) coerceOp(item *op, raw any, depth int) (Value, error) {
	if depth > 32 {
		return Value{}, ErrLimit
	}
	if existing, ok := raw.(Value); ok {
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
		switch v := raw.(type) {
		case float64:
			return VFloat64(v), nil
		case float32:
			return VFloat64(float64(v)), nil
		case int:
			return VFloat64(float64(v)), nil
		case int32:
			return VFloat64(float64(v)), nil
		case int64:
			return VFloat64(float64(v)), nil
		}
		return Value{}, fmt.Errorf("want double, got %T", raw)
	case opString:
		v, ok := raw.(string)
		if !ok {
			return Value{}, fmt.Errorf("want string, got %T", raw)
		}
		return VString(v), nil
	case opBytes:
		switch v := raw.(type) {
		case []byte:
			return VBytes(v), nil
		case string:
			return VBytes([]byte(v)), nil
		}
		return Value{}, fmt.Errorf("want bytes, got %T", raw)
	case opInt128:
		b, err := coerceFixedBytes(raw, 16)
		if err != nil {
			return Value{}, err
		}
		var out [16]byte
		copy(out[:], b)
		return VInt128(out), nil
	case opInt256:
		b, err := coerceFixedBytes(raw, 32)
		if err != nil {
			return Value{}, err
		}
		var out [32]byte
		copy(out[:], b)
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
		return r.coerceBoxed(item.typeExpr, raw, depth)
	case opBare:
		target := r.plans[item.planIdx]
		return r.coerceBare(target, raw, depth)
	case opVector, opBareVector:
		return r.coerceList(item.item, raw, depth)
	}
	return Value{}, ErrCodec
}

func (r *Registry) coerceBoxed(typeExpr string, raw any, depth int) (Value, error) {
	base := strings.TrimPrefix(typeExpr, "!")
	if base == "Bool" {
		if flag, ok := raw.(bool); ok {
			name := "boolFalse"
			if flag {
				name = "boolTrue"
			}
			plan, ok := r.PlanByName(name)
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
		if !genericExpr(typeExpr) && base != "X" && v.plan.Result != base {
			return Value{}, fmt.Errorf("object %q has result %s, want %s", v.plan.Name, v.plan.Result, base)
		}
		return VObject(v), nil
	case map[string]any:
		name, _ := v["_"].(string)
		if name == "" {
			return Value{}, fmt.Errorf("want %s object with \"_\" constructor name", typeExpr)
		}
		plan, ok := r.PlanByName(name)
		if !ok {
			return Value{}, fmt.Errorf("unknown constructor %q", name)
		}
		if !genericExpr(typeExpr) && base != "X" {
			if plan.Function {
				return Value{}, fmt.Errorf("%q is a function, not %s", name, base)
			}
			if plan.Result != base {
				return Value{}, fmt.Errorf("constructor %q produces %s, want %s", name, plan.Result, base)
			}
		}
		fields := make(map[string]any, len(v))
		for k, val := range v {
			if k == "_" {
				continue
			}
			fields[k] = val
		}
		obj, err := r.buildPlanAny(plan, fields, depth)
		if err != nil {
			return Value{}, err
		}
		return VObject(obj), nil
	}
	return Value{}, fmt.Errorf("want %s object, got %T", typeExpr, raw)
}

func (r *Registry) coerceBare(target *Plan, raw any, depth int) (Value, error) {
	switch v := raw.(type) {
	case *Object:
		if v == nil || v.plan == nil || v.plan.index != target.index {
			return Value{}, fmt.Errorf("want bare %s object", target.Name)
		}
		return VObject(v), nil
	case map[string]any:
		fields := make(map[string]any, len(v))
		for k, val := range v {
			if k == "_" {
				continue
			}
			fields[k] = val
		}
		obj, err := r.buildPlanAny(target, fields, depth)
		if err != nil {
			return Value{}, err
		}
		return VObject(obj), nil
	}
	return Value{}, fmt.Errorf("want bare %s, got %T", target.Name, raw)
}

func (r *Registry) coerceList(item *op, raw any, depth int) (Value, error) {
	if existing, ok := raw.([]Value); ok {
		return VList(existing), nil
	}
	rv := reflect.ValueOf(raw)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return Value{}, fmt.Errorf("want slice, got %T", raw)
	}
	out := make([]Value, rv.Len())
	for index := 0; index < rv.Len(); index++ {
		coerced, err := r.coerceOp(item, rv.Index(index).Interface(), depth+1)
		if err != nil {
			return Value{}, fmt.Errorf("item %d: %v", index, err)
		}
		out[index] = coerced
	}
	return VList(out), nil
}

func genericExpr(typeExpr string) bool {
	return strings.HasPrefix(typeExpr, "!") || typeExpr == "X"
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
	case float64:
		if v == math.Trunc(v) && v >= math.MinInt32 && v <= math.MaxInt32 {
			return int32(v), nil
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
		if v == math.Trunc(v) && v >= math.MinInt64 && v <= math.MaxInt64 {
			return int64(v), nil
		}
	}
	return 0, fmt.Errorf("want int64, got %T", raw)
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
