package tlpack

import (
	"encoding/binary"
	"strings"
)

func DecodeResult(reg *Registry, data []byte, limits Limits, resultExpr string) (Value, *Unknown, error) {
	if reg == nil {
		return Value{}, nil, ErrRegistry
	}
	if len(data) >= 4 {
		if errPlan, ok := reg.PlanByName("rpc_error"); ok && binary.LittleEndian.Uint32(data[:4]) == errPlan.Constructor {
			obj, unknown, err := DecodeWith(reg, data, limits)
			if err != nil {
				return Value{}, nil, err
			}
			if unknown != nil {
				return Value{}, unknown, nil
			}
			return VObject(obj), nil, nil
		}
	}
	boxed, item, ok := vectorResult(resultExpr)
	if !ok {
		obj, unknown, err := DecodeWith(reg, data, limits)
		if err != nil {
			return Value{}, nil, err
		}
		if unknown != nil {
			return Value{}, unknown, nil
		}
		return VObject(obj), nil, nil
	}
	limits, normalized := limits.normalized()
	if !normalized || len(data) > limits.MaxInput {
		return Value{}, nil, ErrLimit
	}
	in := decoder{data: data, limits: limits, reg: reg, arena: &Arena{}, root: data}
	if boxed {
		constructor, err := in.readU32()
		if err != nil {
			return Value{}, nil, err
		}
		if constructor != vectorID {
			return Value{}, nil, ErrCodec
		}
	}
	itemOp, err := parseTypeOp(reg, item)
	if err != nil {
		return Value{}, nil, err
	}
	value, err := in.decodeList(&itemOp)
	if err != nil {
		return Value{}, nil, err
	}
	if in.remaining() != 0 {
		return Value{}, nil, ErrCodec
	}
	return value, nil, nil
}

func vectorResult(resultExpr string) (bool, string, bool) {
	if strings.HasPrefix(resultExpr, "Vector<") && strings.HasSuffix(resultExpr, ">") {
		return true, resultExpr[7 : len(resultExpr)-1], true
	}
	if strings.HasPrefix(resultExpr, "vector<") && strings.HasSuffix(resultExpr, ">") {
		return false, resultExpr[7 : len(resultExpr)-1], true
	}
	return false, "", false
}
