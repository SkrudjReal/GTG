package tlpack

import (
	"hash/crc32"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/i-execute/GTG/tl"
)

type Registry struct {
	plans      []*Plan
	byCtor     map[uint32]*Plan
	byName     map[string]*Plan
	resultSolo map[string]int32
	checksum   uint32
}

func Compile(input []tl.Declaration) (*Registry, error) {
	if len(input) == 0 {
		return nil, ErrSchema
	}
	decls := input
	for {
		reg := buildRegistry(decls)
		if reg == nil {
			return nil, ErrSchema
		}
		kept := make([]tl.Declaration, 0, len(decls))
		changed := false
		for _, decl := range decls {
			if declResolvable(reg, decl) {
				kept = append(kept, decl)
			} else {
				// Transport-only constructors may use manually decoded envelopes,
				// but accepting a schema must never silently remove an API method.
				if decl.Function {
					return nil, ErrSchema
				}
				changed = true
			}
		}
		if !changed {
			decls = kept
			break
		}
		if len(kept) == 0 {
			return nil, ErrSchema
		}
		decls = kept
	}
	reg := buildRegistry(decls)
	if reg == nil {
		return nil, ErrSchema
	}
	for index := range reg.plans {
		if err := compileFields(reg, reg.plans[index], decls[index].Fields); err != nil {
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

func buildRegistry(decls []tl.Declaration) *Registry {
	reg := &Registry{
		byCtor:     make(map[uint32]*Plan, len(decls)),
		byName:     make(map[string]*Plan, len(decls)),
		resultSolo: make(map[string]int32),
	}
	for index, decl := range decls {
		if decl.Name == "" || decl.Result == "" {
			return nil
		}
		if _, exists := reg.byName[decl.Name]; exists {
			return nil
		}
		if _, exists := reg.byCtor[decl.Constructor]; exists {
			return nil
		}
		plan := &Plan{
			Name:        decl.Name,
			Constructor: decl.Constructor,
			Result:      decl.Result,
			Function:    decl.Function,
			names:       make(map[string]int, len(decl.Fields)),
			groups:      make(map[int][]int),
		}
		plan.index = int32(index)
		reg.plans = append(reg.plans, plan)
		reg.byName[decl.Name] = plan
		reg.byCtor[decl.Constructor] = plan
	}
	for _, decl := range decls {
		if decl.Function {
			continue
		}
		if _, exists := reg.resultSolo[decl.Result]; exists {
			reg.resultSolo[decl.Result] = -1
			continue
		}
		reg.resultSolo[decl.Result] = reg.byName[decl.Name].index
	}
	return reg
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
	if r == nil {
		return nil, false
	}
	plan, ok := r.byCtor[constructor]
	return plan, ok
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
	lines := make([]string, 0, len(plans))
	for _, plan := range plans {
		lines = append(lines, plan.Name+"#"+strconv.FormatUint(uint64(plan.Constructor), 16)+"="+plan.Result)
	}
	sort.Strings(lines)
	return crc32.ChecksumIEEE([]byte(strings.Join(lines, "\n")))
}

var global atomic.Pointer[Registry]

func Set(reg *Registry) {
	global.Store(reg)
}

func Current() *Registry {
	return global.Load()
}
