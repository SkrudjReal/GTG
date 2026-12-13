package tlparse

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/i-execute/GTG/tl"
)

var ErrParse = errors.New("gtg: invalid TL schema source")

func Parse(source []byte) ([]tl.Declaration, error) {
	return ParseString(string(source))
}

func ParseString(text string) ([]tl.Declaration, error) {
	function := false
	estDecls := min(4096, strings.Count(text, ";\n")+1)
	result := make([]tl.Declaration, 0, estDecls)
	fieldSlab := make([]tl.Field, 0, estDecls*4)
	for lineNumber := 1; text != ""; lineNumber++ {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		line = trimSpaceASCII(line)
		if strings.HasPrefix(line, "//") {
			continue
		}
		if comment := strings.Index(line, "//"); comment >= 0 {
			line = trimSpaceASCII(line[:comment])
		}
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
		if line[len(line)-1] != ';' {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		head := firstToken(line[:eq])
		if strings.IndexByte(head, '#') < 0 {
			continue
		}
		var declaration tl.Declaration
		var err error
		declaration, fieldSlab, err = parseLine(line[:len(line)-1], eq, function, fieldSlab)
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

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' || b == '\v' || b == '\f'
}

func trimSpaceASCII(s string) string {
	start := 0
	for start < len(s) && isASCIISpace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isASCIISpace(s[end-1]) {
		end--
	}
	s = s[start:end]
	if len(s) > 0 && (s[0] >= 0x80 || s[len(s)-1] >= 0x80) {
		return strings.TrimSpace(s)
	}
	return s
}

func firstToken(s string) string {
	for i := 0; i < len(s); i++ {
		if isASCIISpace(s[i]) {
			return s[:i]
		}
		if s[i] >= 0x80 {
			if space := strings.IndexFunc(s, unicode.IsSpace); space >= 0 {
				return s[:space]
			}
			return s
		}
	}
	return s
}

func nextToken(s string, pos int) (string, int) {
	for pos < len(s) {
		if isASCIISpace(s[pos]) {
			pos++
			continue
		}
		if s[pos] >= utf8.RuneSelf {
			r, size := utf8.DecodeRuneInString(s[pos:])
			if unicode.IsSpace(r) {
				pos += size
				continue
			}
		}
		break
	}
	if pos >= len(s) {
		return "", pos
	}
	start := pos
	for pos < len(s) && !isASCIISpace(s[pos]) {
		if s[pos] >= 0x80 {
			// Fallback for non-ASCII whitespace inside line.
			rest := s[start:]
			if idx := strings.IndexFunc(rest, unicode.IsSpace); idx >= 0 {
				return rest[:idx], start + idx
			}
			return rest, len(s)
		}
		pos++
	}
	return s[start:pos], pos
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

func parseLine(line string, eq int, function bool, fieldSlab []tl.Field) (tl.Declaration, []tl.Field, error) {
	var result tl.Declaration
	lhs := line[:eq]
	resultName := trimSpaceASCII(line[eq+1:])
	first, pos := nextToken(lhs, 0)
	if first == "" || resultName == "" {
		return result, fieldSlab, ErrParse
	}
	name, id, ok := strings.Cut(first, "#")
	if !ok || name == "" || len(id) == 0 || len(id) > 8 {
		return result, fieldSlab, ErrParse
	}
	constructor, err := strconv.ParseUint(id, 16, 32)
	if err != nil {
		return result, fieldSlab, ErrParse
	}
	result.Name = name
	result.Constructor = uint32(constructor)
	result.Result = resultName
	result.Function = function
	fieldStart := len(fieldSlab)
	for {
		var token string
		token, pos = nextToken(lhs, pos)
		if token == "" {
			break
		}
		if token[0] == '{' && token[len(token)-1] == '}' {
			continue
		}
		if token == "#" || token == "[" || token == "]" || token == "t" {
			continue
		}
		fname, typ, ok := strings.Cut(token, ":")
		if !ok || fname == "" || typ == "" {
			return tl.Declaration{}, fieldSlab[:fieldStart], ErrParse
		}
		field := tl.Field{Name: fname, Type: typ, Flag: -1}
		if offset := strings.IndexByte(field.Type, '?'); offset > 0 {
			prefix := field.Type[:offset]
			word, bit, ok := strings.Cut(prefix, ".")
			if !ok || word == "" {
				return tl.Declaration{}, fieldSlab[:fieldStart], ErrParse
			}
			flag, err := strconv.Atoi(bit)
			if err != nil || flag < 0 || flag > 31 {
				return tl.Declaration{}, fieldSlab[:fieldStart], ErrParse
			}
			field.Flag = flag
		}
		fieldSlab = append(fieldSlab, field)
	}
	if len(fieldSlab) > fieldStart {
		result.Fields = fieldSlab[fieldStart:len(fieldSlab):len(fieldSlab)]
	}
	return result, fieldSlab, nil
}
