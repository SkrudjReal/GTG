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
	plans    []*Plan
	byCtor   map[uint32]*Plan
	byName   map[string]*Plan
	checksum uint32
}

func Compile(decls []tl.Declaration) (*Registry, error) {
	if len(decls) == 0 {
		return nil, ErrSchema
	}
	reg := &Registry{
		byCtor: make(map[uint32]*Plan, len(decls)),
		byName: make(map[string]*Plan, len(decls)),
	}
	for index, decl := range decls {
		if decl.Name == "" || decl.Result == "" {
			return nil, ErrSchema
		}
		if _, exists := reg.byName[decl.Name]; exists {
			return nil, ErrSchema
		}
		if _, exists := reg.byCtor[decl.Constructor]; exists {
			return nil, ErrSchema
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
	for index, decl := range decls {
		if err := compileFields(reg, reg.plans[index], decl.Fields); err != nil {
			return nil, err
		}
	}
	reg.checksum = checksum(reg.plans)
	return reg, nil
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
