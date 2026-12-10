package tlparse

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/i-execute/GTG/tl"
)

var ErrParse = errors.New("gtg: invalid TL schema source")

func Parse(source []byte) ([]tl.Declaration, error) {
	text := string(source)
	function := false
	result := make([]tl.Declaration, 0, min(4096, strings.Count(text, ";\n")+1))
	for lineNumber := 1; text != ""; lineNumber++ {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//") {
			continue
		}
		line, _, _ = strings.Cut(line, "//")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "---functions---" {
			function = true
			continue
		}
		if line == "---types---" {
			function = false
			continue
		}
		if !strings.HasSuffix(line, ";") || !strings.Contains(line, "=") {
			continue
		}
		head := line
		if space := strings.IndexFunc(line, unicode.IsSpace); space >= 0 {
			head = line[:space]
		}
		if !strings.Contains(head, "#") {
			continue
		}
		declaration, err := parseLine(strings.TrimSuffix(line, ";"), function)
		if err != nil {
			return nil, fmt.Errorf("%w at line %d", err, lineNumber)
		}
		result = append(result, declaration)
	}
	if len(result) == 0 {
		return nil, ErrParse
	}
	return deduplicate(result), nil
}

func deduplicate(input []tl.Declaration) []tl.Declaration {
	indexes := make(map[uint32]int, len(input))
	result := input[:0]
	for _, declaration := range input {
		index, exists := indexes[declaration.Constructor]
		if !exists {
			indexes[declaration.Constructor] = len(result)
			result = append(result, declaration)
			continue
		}
		current := result[index]
		if (declaration.Function && !current.Function) || len(declaration.Fields) > len(current.Fields) {
			result[index] = declaration
		}
	}
	clear(input[len(result):])
	if len(result) < cap(result)/2 {
		return slices.Clone(result)
	}
	return result
}

func parseLine(line string, function bool) (tl.Declaration, error) {
	var result tl.Declaration
	lhs, rhs, ok := strings.Cut(line, "=")
	if !ok {
		return result, ErrParse
	}
	left := strings.Fields(lhs)
	resultName := strings.TrimSpace(rhs)
	if len(left) == 0 || resultName == "" {
		return result, ErrParse
	}
	name, id, ok := strings.Cut(left[0], "#")
	if !ok || name == "" || len(id) == 0 || len(id) > 8 {
		return result, ErrParse
	}
	constructor, err := strconv.ParseUint(id, 16, 32)
	if err != nil {
		return result, ErrParse
	}
	result.Name = name
	result.Constructor = uint32(constructor)
	result.Result = resultName
	result.Function = function
	for _, token := range left[1:] {
		if strings.HasPrefix(token, "{") && strings.HasSuffix(token, "}") {
			continue
		}
		if token == "#" || token == "[" || token == "]" || token == "t" {
			continue
		}
		name, typ, ok := strings.Cut(token, ":")
		if !ok || name == "" || typ == "" {
			return tl.Declaration{}, ErrParse
		}
		field := tl.Field{Name: name, Type: typ, Flag: -1}
		if result.Fields == nil {
			result.Fields = make([]tl.Field, 0, min(64, len(left)-1))
		}
		if offset := strings.IndexByte(field.Type, '?'); offset > 0 {
			prefix := field.Type[:offset]
			word, bit, ok := strings.Cut(prefix, ".")
			if !ok || word == "" {
				return tl.Declaration{}, ErrParse
			}
			flag, err := strconv.Atoi(bit)
			if err != nil || flag < 0 || flag > 31 {
				return tl.Declaration{}, ErrParse
			}
			field.Flag = flag
		}
		result.Fields = append(result.Fields, field)
	}
	return result, nil
}
