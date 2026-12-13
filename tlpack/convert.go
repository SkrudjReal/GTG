package tlpack

import (
	"fmt"

	"github.com/i-execute/GTG/tl"
)

// ObjectToDynamic converts a tlpack.Object into a legacy tl.Dynamic map value
// (deep-copying strings and byte slices so the result does not retain wire buffers).
func ObjectToDynamic(obj *Object) tl.Dynamic {
	if obj == nil || obj.plan == nil {
		return tl.Dynamic{}
	}
	fields := make(map[string]any, len(obj.plan.ops))
	for ord := range obj.plan.ops {
		next := &obj.plan.ops[ord]
		val := obj.values[ord]
		if val.kind == KindInvalid {
			continue
		}
		if next.kind == opFlags {
			if n, ok := val.Int32(); ok {
				fields[next.name] = uint32(n)
			}
			continue
		}
		converted, ok := valueToAny(val)
		if ok {
			fields[next.name] = converted
		}
	}
	return tl.Dynamic{Name: obj.plan.Name, Fields: fields}
}

// ValueToAny converts a tlpack.Value into a standard Go/tl.Dynamic value.
func ValueToAny(val Value) (any, bool) {
	return valueToAny(val)
}

func valueToAny(val Value) (any, bool) {
	switch val.kind {
	case KindInt32:
		return int32(val.i), true
	case KindInt64:
		return val.i, true
	case KindDouble:
		return val.Float64()
	case KindString:
		s, _ := val.String()
		return s, true
	case KindBytes:
		return append([]byte(nil), val.rawBytes()...), true
	case KindInt128, KindInt256:
		return append([]byte(nil), val.rawBytes()...), true
	case KindTrue:
		return val.i != 0, true
	case KindObject:
		obj := val.rawObj()
		if obj == nil {
			return nil, false
		}
		return ObjectToDynamic(obj), true
	case KindList:
		items := val.rawList()
		out := make([]any, len(items))
		for index, item := range items {
			converted, ok := valueToAny(item)
			if ok {
				out[index] = converted
			}
		}
		return out, true
	case KindUnknown:
		return tl.Dynamic{Name: "unknown", Fields: map[string]any{
			"_":    "unknownConstructor",
			"_cid": val.id,
			"_raw": append([]byte(nil), val.rawBytes()...),
		}}, true
	default:
		return nil, false
	}
}

// DynamicToObject converts a tl.Dynamic into a compiled tlpack.Object using reg.
func DynamicToObject(reg *Registry, value tl.Dynamic) (*Object, error) {
	if reg == nil {
		return nil, ErrRegistry
	}
	if value.Name == "" {
		return nil, fmt.Errorf("%w: empty dynamic name", ErrCodec)
	}
	plan, ok := reg.PlanByName(value.Name)
	if !ok {
		return nil, fmt.Errorf("%w: unknown %q", ErrCodec, value.Name)
	}
	return dynamicPlanToObject(reg, plan, value.Fields, 0)
}

func dynamicPlanToObject(reg *Registry, plan *Plan, fields map[string]any, depth int) (*Object, error) {
	if depth > 32 {
		return nil, ErrLimit
	}
	obj := NewObject(plan)
	for ord := range plan.ops {
		next := &plan.ops[ord]
		if next.kind == opFlags {
			continue
		}
		raw, present := fields[next.name]
		if !present || raw == nil {
			if next.slot >= 0 {
				continue
			}
			return nil, fmt.Errorf("%w: %s: missing required field %q", ErrCodec, plan.Name, next.name)
		}
		if next.kind == opTrue {
			if flag, ok := raw.(bool); ok {
				if flag {
					obj.setSlot(ord, VTrue())
				}
				continue
			}
			return nil, fmt.Errorf("%w: %s.%s: want bool", ErrCodec, plan.Name, next.name)
		}
		converted, err := dynamicFieldToValue(reg, next, raw, depth+1)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.%s: %v", ErrCodec, plan.Name, next.name, err)
		}
		obj.setSlot(ord, converted)
	}
	return obj, nil
}

func dynamicFieldToValue(reg *Registry, item *op, raw any, depth int) (Value, error) {
	if dyn, ok := raw.(tl.Dynamic); ok {
		if item.kind == opBare {
			target := reg.plans[item.planIdx]
			obj, err := dynamicPlanToObject(reg, target, dyn.Fields, depth)
			if err != nil {
				return Value{}, err
			}
			return VObject(obj), nil
		}
		plan, ok := reg.PlanByName(dyn.Name)
		if !ok {
			return Value{}, fmt.Errorf("unknown constructor %q", dyn.Name)
		}
		obj, err := dynamicPlanToObject(reg, plan, dyn.Fields, depth)
		if err != nil {
			return Value{}, err
		}
		return VObject(obj), nil
	}
	if list, ok := raw.([]any); ok && (item.kind == opVector || item.kind == opBareVector) {
		out := make([]Value, len(list))
		for index, elem := range list {
			v, err := dynamicFieldToValue(reg, item.item, elem, depth+1)
			if err != nil {
				return Value{}, err
			}
			out[index] = v
		}
		return VList(out), nil
	}
	b := anyBuilder{
		reg:      reg,
		limits:   DefaultLimits(),
		seenMaps: make(map[uintptr]struct{}),
	}
	return b.coerceOp(item, raw, depth)
}
