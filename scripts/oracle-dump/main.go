package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/i-execute/GTG/internal/tlgen"
	"github.com/i-execute/GTG/tl"
)

type lcg struct{ state uint64 }

func (l *lcg) next() uint64 {
	l.state = l.state*6364136223846793005 + 1442695040888963407
	return l.state >> 11
}

func (l *lcg) intn(n int) int {
	if n <= 0 {
		return 0
	}
	return int(l.next() % uint64(n))
}

type generator struct {
	rng     *lcg
	byUnion map[string][]tl.Declaration
	depth   int
}

func baseType(value string) string {
	if offset := strings.IndexByte(value, '?'); offset >= 0 {
		value = value[offset+1:]
	}
	value = strings.TrimPrefix(value, "!")
	value = strings.TrimPrefix(value, "%")
	return value
}

func bareRef(value string) bool {
	if offset := strings.IndexByte(value, '?'); offset >= 0 {
		value = value[offset+1:]
	}
	if strings.HasPrefix(value, "%") {
		return true
	}
	if strings.HasPrefix(value, "!") {
		return false
	}
	base := baseType(value)
	if strings.HasPrefix(base, "vector<") {
		return true
	}
	if strings.HasPrefix(base, "Vector<") && strings.HasSuffix(base, ">") {
		return bareRef(base[7 : len(base)-1])
	}
	switch base {
	case "int", "long", "double", "string", "bytes", "int128", "int256", "true", "#":
		return false
	}
	if strings.HasPrefix(base, "Vector<") {
		return false
	}
	last := base
	if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
		last = base[dot+1:]
	}
	return len(last) > 0 && last[0] >= 'a' && last[0] <= 'z'
}

func hasBareField(decl tl.Declaration) bool {
	for _, field := range decl.Fields {
		if field.Type == "#" {
			continue
		}
		if bareRef(field.Type) {
			return true
		}
	}
	return false
}

func leafDecl(decl tl.Declaration) bool {
	for _, field := range decl.Fields {
		if field.Type == "#" {
			continue
		}
		base := baseType(field.Type)
		if strings.HasPrefix(base, "vector<") || strings.HasPrefix(base, "Vector<") {
			return false
		}
		switch base {
		case "int", "long", "double", "string", "bytes", "int128", "int256", "true":
			continue
		default:
			return false
		}
	}
	return true
}

func (g *generator) text() string {
	raw := make([]byte, g.rng.intn(9))
	for index := range raw {
		raw[index] = byte('a' + g.rng.intn(26))
	}
	return string(raw)
}

func (g *generator) blob(size int) []byte {
	raw := make([]byte, g.rng.intn(size))
	for index := range raw {
		raw[index] = byte(g.rng.intn(256))
	}
	return raw
}

func (g *generator) fixed(size int) []byte {
	raw := make([]byte, size)
	for index := range raw {
		raw[index] = byte(g.rng.intn(256))
	}
	return raw
}

func (g *generator) value(typeExpr string) (any, bool) {
	if g.depth > 5 {
		return nil, false
	}
	if strings.HasPrefix(typeExpr, "flags.") {
		typeExpr = typeExpr[strings.IndexByte(typeExpr, '?')+1:]
	}
	bare := strings.TrimPrefix(typeExpr, "!")
	generic := bare != typeExpr
	typeExpr = bare
	switch typeExpr {
	case "int":
		return int32(g.rng.next() >> 40), true
	case "long":
		return int64(g.rng.next()), true
	case "double":
		return float64(g.rng.intn(1000000)) / 7, true
	case "string":
		return g.text(), true
	case "bytes":
		return g.blob(24), true
	case "int128":
		return g.fixed(16), true
	case "int256":
		return g.fixed(32), true
	case "true":
		return true, true
	}
	if strings.HasPrefix(typeExpr, "Vector<") && strings.HasSuffix(typeExpr, ">") {
		item := typeExpr[7 : len(typeExpr)-1]
		count := g.rng.intn(4)
		list := make([]any, 0, count)
		for index := 0; index < count; index++ {
			value, ok := g.value(item)
			if !ok {
				return nil, false
			}
			list = append(list, value)
		}
		return list, true
	}
	name := typeExpr
	candidates := g.byUnion[name]
	if generic {
		for _, decl := range g.byUnion["*"] {
			candidates = append(candidates, decl)
		}
	}
	if len(candidates) == 0 {
		return nil, false
	}
	g.depth++
	defer func() { g.depth-- }()
	for tries := 0; tries < 8; tries++ {
		pick := candidates[g.rng.intn(len(candidates))]
		if g.depth > 4 && !leafDecl(pick) {
			continue
		}
		object, ok := g.object(pick)
		if ok {
			return object, true
		}
	}
	return nil, false
}

func (g *generator) object(decl tl.Declaration) (tl.Dynamic, bool) {
	fields := make(map[string]any, len(decl.Fields))
	groups := map[string][]tl.Field{}
	for _, field := range decl.Fields {
		if field.Type == "#" {
			continue
		}
		if field.Flag >= 0 {
			name := field.Type[:strings.IndexByte(field.Type, '.')]
			key := fmt.Sprintf("%s.%d", name, field.Flag)
			groups[key] = append(groups[key], field)
			continue
		}
		value, ok := g.value(field.Type)
		if !ok {
			return tl.Dynamic{}, false
		}
		fields[field.Name] = value
	}
	for _, members := range groups {
		if g.rng.intn(100) >= 55 {
			continue
		}
		values := make([]any, 0, len(members))
		ok := true
		for _, member := range members {
			value, built := g.value(member.Type)
			if !built {
				ok = false
				break
			}
			values = append(values, value)
		}
		if !ok {
			continue
		}
		for index, member := range members {
			fields[member.Name] = values[index]
		}
	}
	return tl.Dynamic{Name: decl.Name, Fields: fields}, true
}

func valJSON(value any) (any, bool) {
	switch item := value.(type) {
	case int32:
		return map[string]any{"i32": item}, true
	case int:
		return map[string]any{"i32": int32(item)}, true
	case int64:
		return map[string]any{"i64": fmt.Sprintf("%d", item)}, true
	case float64:
		return map[string]any{"f64": item}, true
	case string:
		return map[string]any{"str": item}, true
	case []byte:
		return map[string]any{"bin": hex.EncodeToString(item)}, true
	case bool:
		return map[string]any{"true": 1}, true
	case tl.Dynamic:
		fields := make(map[string]any, len(item.Fields))
		for name, inner := range item.Fields {
			converted, ok := valJSON(inner)
			if !ok {
				return nil, false
			}
			fields[name] = converted
		}
		return map[string]any{"o": item.Name, "f": fields}, true
	case []any:
		list := make([]any, 0, len(item))
		for _, inner := range item {
			converted, ok := valJSON(inner)
			if !ok {
				return nil, false
			}
			list = append(list, converted)
		}
		return map[string]any{"l": list}, true
	}
	return nil, false
}

func main() {
	schema := tlgen.Schema()
	decls := schema.Declarations()
	rng := &lcg{state: 0x9e3779b97f4a7c15}
	g := &generator{rng: rng, byUnion: map[string][]tl.Declaration{}}
	for _, decl := range decls {
		if !decl.Function {
			g.byUnion[decl.Result] = append(g.byUnion[decl.Result], decl)
		}
		g.byUnion["*"] = append(g.byUnion["*"], decl)
	}
	skippedBare := 0
	skippedGen := 0
	emitted := 0
	for _, decl := range decls {
		if hasBareField(decl) {
			skippedBare++
			continue
		}
		value, ok := g.object(decl)
		if !ok {
			skippedGen++
			continue
		}
		wire, err := schema.Encode(value)
		if err != nil {
			skippedGen++
			continue
		}
		converted, ok := valJSON(value)
		if !ok {
			skippedGen++
			continue
		}
		entry := map[string]any{"name": decl.Name, "ctor": decl.Constructor, "wire": hex.EncodeToString(wire), "value": converted}
		encoded, err := json.Marshal(entry)
		if err != nil {
			panic(err)
		}
		fmt.Println(string(encoded))
		emitted++
	}
	fmt.Fprintf(os.Stderr, "emitted=%d skipped-bare=%d skipped-gen=%d decls=%d\n", emitted, skippedBare, skippedGen, len(decls))
}
