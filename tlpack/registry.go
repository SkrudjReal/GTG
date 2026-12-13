package tlpack

import (
	"bytes"
	"hash/crc32"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/i-execute/GTG/tl"
)

type ctorSlot struct {
	id   uint32
	plan *Plan
}

type Registry struct {
	plans      []*Plan
	ctorTable  []ctorSlot
	ctorMask   uint32
	byName     map[string]*Plan
	resultSolo map[string]int32
	checksum   uint32
}

func Compile(input []tl.Declaration) (*Registry, error) {
	if len(input) == 0 {
		return nil, ErrSchema
	}
	decls := input
	reg := newRegistry(len(decls))
	for {
		if !reg.indexDeclarations(decls) {
			return nil, ErrSchema
		}
		var kept []tl.Declaration
		for i, decl := range decls {
			if declResolvable(reg, decl) {
				if kept != nil {
					kept = append(kept, decl)
				}
				continue
			}
			if decl.Function {
				return nil, ErrSchema
			}
			if kept == nil {
				kept = make([]tl.Declaration, i, len(decls))
				copy(kept, decls[:i])
			}
		}
		if kept == nil {
			break
		}
		if len(kept) == 0 {
			return nil, ErrSchema
		}
		// Reuse the unpublished tables and plans while pruning unresolved
		// declarations. Rebuild all indexes because result cardinality can change.
		clear(reg.byName)
		clear(reg.resultSolo)
		clear(reg.ctorTable)
		clear(reg.plans[len(kept):])
		reg.plans = reg.plans[:len(kept)]
		decls = kept
	}
	totalOps := 0
	for i := range decls {
		totalOps += len(decls[i].Fields)
	}
	opSlab := make([]op, totalOps)
	var err error
	for index := range reg.plans {
		opSlab, err = compileFields(reg, reg.plans[index], decls[index].Fields, opSlab)
		if err != nil {
			return nil, err
		}
		if reg.plans[index].Function {
			if _, err := parseTypeOp(reg, reg.plans[index].Result); err != nil {
				return nil, err
			}
		}
	}
	reg.checksum = checksum(reg.plans)
	return reg, nil
}

func newRegistry(n int) *Registry {
	tableCap := 16
	for tableCap < n*2 {
		tableCap <<= 1
	}
	mask := uint32(tableCap - 1)
	planSlab := make([]Plan, n)
	reg := &Registry{
		plans:      make([]*Plan, n),
		ctorTable:  make([]ctorSlot, tableCap),
		ctorMask:   mask,
		byName:     make(map[string]*Plan, n),
		resultSolo: make(map[string]int32, n/2),
	}
	for i := range planSlab {
		reg.plans[i] = &planSlab[i]
	}
	return reg
}

func (reg *Registry) indexDeclarations(decls []tl.Declaration) bool {
	mask := reg.ctorMask
	for index, decl := range decls {
		if decl.Name == "" || decl.Result == "" {
			return false
		}
		if _, exists := reg.byName[decl.Name]; exists {
			return false
		}
		plan := reg.plans[index]
		plan.Name = decl.Name
		plan.Constructor = decl.Constructor
		plan.Result = decl.Result
		plan.Function = decl.Function
		plan.index = int32(index)
		slot := (decl.Constructor * 0x9e3779b1) & mask
		for {
			cur := reg.ctorTable[slot]
			if cur.plan == nil {
				reg.ctorTable[slot] = ctorSlot{id: decl.Constructor, plan: plan}
				break
			}
			if cur.id == decl.Constructor {
				return false
			}
			slot = (slot + 1) & mask
		}
		reg.byName[decl.Name] = plan
	}
	for index, decl := range decls {
		if decl.Function {
			continue
		}
		if _, exists := reg.resultSolo[decl.Result]; exists {
			reg.resultSolo[decl.Result] = -1
			continue
		}
		reg.resultSolo[decl.Result] = int32(index)
	}
	return true
}

func declResolvable(reg *Registry, decl tl.Declaration) bool {
	for _, field := range decl.Fields {
		if field.Type == "#" {
			continue
		}
		if !typeResolvable(reg, field.Type) {
			return false
		}
	}
	return true
}

func typeResolvable(reg *Registry, typeExpr string) bool {
	if offset := strings.IndexByte(typeExpr, '?'); offset >= 0 {
		typeExpr = typeExpr[offset+1:]
	}
	typeExpr = strings.TrimPrefix(typeExpr, "!")
	if strings.HasPrefix(typeExpr, "Vector<") && strings.HasSuffix(typeExpr, ">") {
		return typeResolvable(reg, typeExpr[7:len(typeExpr)-1])
	}
	if strings.HasPrefix(typeExpr, "vector<") && strings.HasSuffix(typeExpr, ">") {
		return typeResolvable(reg, typeExpr[7:len(typeExpr)-1])
	}
	switch typeExpr {
	case "int", "long", "double", "string", "bytes", "int128", "int256", "true":
		return true
	}
	name := strings.TrimPrefix(typeExpr, "%")
	bare := name != typeExpr
	if !bare {
		last := name
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			last = name[dot+1:]
		}
		if len(last) > 0 && last[0] >= 'a' && last[0] <= 'z' {
			bare = true
		}
	}
	if !bare {
		return true
	}
	if _, ok := reg.byName[name]; ok {
		return true
	}
	solo, ok := reg.resultSolo[name]
	return ok && solo >= 0
}

func (r *Registry) Len() int {
	if r == nil {
		return 0
	}
	return len(r.plans)
}

func (r *Registry) Plan(constructor uint32) (*Plan, bool) {
	if r == nil || len(r.ctorTable) == 0 {
		return nil, false
	}
	mask := r.ctorMask
	slot := (constructor * 0x9e3779b1) & mask
	for {
		cur := r.ctorTable[slot]
		if cur.plan == nil {
			return nil, false
		}
		if cur.id == constructor {
			return cur.plan, true
		}
		slot = (slot + 1) & mask
	}
}

func (r *Registry) PlanByName(name string) (*Plan, bool) {
	if r == nil {
		return nil, false
	}
	plan, ok := r.byName[name]
	return plan, ok
}

func (r *Registry) Checksum() uint32 {
	if r == nil {
		return 0
	}
	return r.checksum
}

func checksum(plans []*Plan) uint32 {
	// Sort the complete on-wire records. A name can be a prefix of another.
	size := 0
	for _, p := range plans {
		size += len(p.Name) + len(p.Result) + 11 // newline, '#', 8 hex digits, '='
	}
	data := make([]byte, 0, size)
	lines := make([][]byte, 0, len(plans))
	for _, p := range plans {
		start := len(data)
		data = append(data, '\n')
		data = append(data, p.Name...)
		data = append(data, '#')
		data = strconv.AppendUint(data, uint64(p.Constructor), 16)
		data = append(data, '=')
		data = append(data, p.Result...)
		lines = append(lines, data[start:])
	}
	slices.SortFunc(lines, bytes.Compare)
	var sum uint32
	for i, line := range lines {
		if i == 0 {
			line = line[1:]
		}
		sum = crc32.Update(sum, crc32.IEEETable, line)
	}
	return sum
}

var global atomic.Pointer[Registry]

func Set(reg *Registry) {
	global.Store(reg)
}

func Current() *Registry {
	return global.Load()
}
