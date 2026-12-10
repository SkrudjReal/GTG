package tlpack

import (
	"strconv"
	"strings"

	"github.com/i-execute/GTG/tl"
)

type opKind uint8

const (
	opFlags opKind = iota
	opInt32
	opInt64
	opDouble
	opString
	opBytes
	opInt128
	opInt256
	opTrue
	opBoxed
	opBare
	opVector
	opBareVector
)

type op struct {
	name     string
	typeExpr string
	item     *op
	slot     int
	flagNext int // Next optional field controlled by this word; zero ends the chain.
	planIdx  int32
	kind     opKind
	bit      uint8
}

type Plan struct {
	Name        string
	Constructor uint32
	Result      string
	Function    bool
	index       int32
	ops         []op
	names       map[string]int
	groups      map[int][]int
}

func (p *Plan) Len() int { return len(p.ops) }

func (p *Plan) FieldIndex(name string) (int, bool) {
	index, ok := p.names[name]
	return index, ok
}

func compileFields(reg *Registry, plan *Plan, fields []tl.Field) error {
	if len(fields) > 0 {
		plan.names = make(map[string]int, len(fields))
		plan.ops = make([]op, 0, len(fields))
	}
	flagOrds := make(map[string]int, 2)
	for _, field := range fields {
		if _, duplicate := plan.names[field.Name]; duplicate || field.Name == "" || field.Flag < -1 || field.Flag > 31 {
			return ErrSchema
		}
		if field.Type == "#" {
			if field.Flag != -1 {
				return ErrSchema
			}
			ord := len(plan.ops)
			plan.ops = append(plan.ops, op{kind: opFlags, name: field.Name, slot: -1})
			plan.names[field.Name] = ord
			flagOrds[field.Name] = ord
			continue
		}
		next := op{name: field.Name}
		typeExpr := field.Type
		if field.Flag >= 0 {
			offset := strings.IndexByte(typeExpr, '?')
			if offset <= 0 {
				return ErrSchema
			}
			prefix := typeExpr[:offset]
			dot := strings.IndexByte(prefix, '.')
			if dot <= 0 {
				return ErrSchema
			}
			slot, ok := flagOrds[prefix[:dot]]
			if !ok {
				return ErrSchema
			}
			bit, err := strconv.Atoi(prefix[dot+1:])
			if err != nil || bit != field.Flag {
				return ErrSchema
			}
			next.slot = slot
			next.bit = uint8(field.Flag)
			typeExpr = typeExpr[offset+1:]
		} else {
			if strings.ContainsRune(typeExpr, '?') {
				return ErrSchema
			}
			next.slot = -1
		}
		built, err := parseTypeOp(reg, typeExpr)
		if err != nil {
			return err
		}
		next.kind = built.kind
		next.item = built.item
		next.planIdx = built.planIdx
		next.typeExpr = built.typeExpr
		ord := len(plan.ops)
		if next.slot >= 0 {
			next.flagNext = plan.ops[next.slot].flagNext
			plan.ops[next.slot].flagNext = ord
		}
		plan.ops = append(plan.ops, next)
		plan.names[field.Name] = ord
		if next.slot >= 0 {
			if plan.groups == nil {
				plan.groups = make(map[int][]int)
			}
			key := next.slot<<8 | int(next.bit)
			plan.groups[key] = append(plan.groups[key], ord)
		}
	}
	return nil
}

func parseTypeOp(reg *Registry, typeExpr string) (op, error) {
	built, err := parseTypeCore(reg, typeExpr)
	if err != nil {
		return op{}, err
	}
	built.typeExpr = typeExpr
	return built, nil
}

func parseTypeCore(reg *Registry, typeExpr string) (op, error) {
	generic := strings.HasPrefix(typeExpr, "!")
	typeExpr = strings.TrimPrefix(typeExpr, "!")
	if strings.HasPrefix(typeExpr, "Vector<") && strings.HasSuffix(typeExpr, ">") {
		item, err := parseTypeOp(reg, typeExpr[7:len(typeExpr)-1])
		if err != nil {
			return op{}, err
		}
		return op{kind: opVector, item: &item, slot: -1}, nil
	}
	if strings.HasPrefix(typeExpr, "vector<") && strings.HasSuffix(typeExpr, ">") {
		item, err := parseTypeOp(reg, typeExpr[7:len(typeExpr)-1])
		if err != nil {
			return op{}, err
		}
		return op{kind: opBareVector, item: &item, slot: -1}, nil
	}
	switch typeExpr {
	case "int":
		return op{kind: opInt32, slot: -1}, nil
	case "long":
		return op{kind: opInt64, slot: -1}, nil
	case "double":
		return op{kind: opDouble, slot: -1}, nil
	case "string":
		return op{kind: opString, slot: -1}, nil
	case "bytes":
		return op{kind: opBytes, slot: -1}, nil
	case "int128":
		return op{kind: opInt128, slot: -1}, nil
	case "int256":
		return op{kind: opInt256, slot: -1}, nil
	case "true":
		return op{kind: opTrue, slot: -1}, nil
	}
	name := strings.TrimPrefix(typeExpr, "%")
	bare := name != typeExpr
	if !bare && !generic {
		last := name
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			last = name[dot+1:]
		}
		if len(last) > 0 && last[0] >= 'a' && last[0] <= 'z' {
			bare = true
		}
	}
	if !bare {
		return op{kind: opBoxed, planIdx: -1, slot: -1}, nil
	}
	plan, ok := reg.byName[name]
	if !ok {
		solo, exists := reg.resultSolo[name]
		if !exists || solo < 0 {
			return op{}, ErrSchema
		}
		plan = reg.plans[solo]
	}
	return op{kind: opBare, planIdx: plan.index, slot: -1}, nil
}

func (item *op) acceptsBoxed(plan *Plan) bool {
	if strings.HasPrefix(item.typeExpr, "!") {
		return true // Generic query binding is checked when building/resolving the method.
	}
	return item.typeExpr == "Object" || item.typeExpr == "X" || !plan.Function && plan.Result == item.typeExpr
}

// A shared bit must agree for every member, including flag-only true fields.
func (obj *Object) flagWord(slot int) (uint32, bool) {
	var present, absent uint32
	for ord := obj.plan.ops[slot].flagNext; ord != 0; ord = obj.plan.ops[ord].flagNext {
		op := &obj.plan.ops[ord]
		mask := uint32(1) << op.bit
		if obj.values[ord].kind == KindInvalid {
			absent |= mask
		} else {
			present |= mask
		}
	}
	return present, present&absent == 0
}
