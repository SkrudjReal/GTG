package schema

import (
	"bufio"
	"bytes"
	"hash/crc32"
	"regexp"
	"strings"
)

var (
	vectorBracket = regexp.MustCompile(`^(Vector|vector)<(.+)>$`)
	arraySyntax   = regexp.MustCompile(`^\[\s*(.+?)\s*\]$`)
)

func canonicalType(raw string) string {
	value := strings.TrimSpace(raw)
	if match := vectorBracket.FindStringSubmatch(value); match != nil {
		return match[1] + " " + canonicalType(match[2])
	}
	if match := arraySyntax.FindStringSubmatch(value); match != nil {
		return "Vector " + canonicalType(match[1])
	}
	if index := strings.Index(value, "?"); index > 0 && !strings.Contains(value[:index], "<") {
		return value[:index+1] + canonicalType(value[index+1:])
	}
	return value
}

func canonicalDeclaration(line string) (string, uint32, bool) {
	line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ";"))
	hash := strings.Index(line, "#")
	equal := strings.Index(line, "=")
	if hash < 0 || equal < 0 || equal < hash {
		return "", 0, false
	}
	rest := line[hash+1 : equal]
	space := strings.Index(rest, " ")
	idText := rest
	fieldsText := ""
	if space >= 0 {
		idText = rest[:space]
		fieldsText = strings.TrimSpace(rest[space+1:])
	}
	if len(idText) != 8 {
		return "", 0, false
	}
	var id uint32
	for _, digit := range idText {
		value := byte(0)
		switch {
		case digit >= '0' && digit <= '9':
			value = byte(digit - '0')
		case digit >= 'a' && digit <= 'f':
			value = byte(digit-'a') + 10
		case digit >= 'A' && digit <= 'F':
			value = byte(digit-'A') + 10
		default:
			return "", 0, false
		}
		id = id<<4 | uint32(value)
	}
	name := line[:hash]
	result := strings.TrimSpace(line[equal+1:])
	var builder strings.Builder
	builder.WriteString(name)
	if fieldsText != "" {
		for _, field := range strings.Fields(fieldsText) {
			if strings.HasPrefix(field, "{") && strings.HasSuffix(field, "}") {
				field = field[1 : len(field)-1]
			}
			builder.WriteByte(' ')
			if index := strings.Index(field, ":"); index > 0 {
				builder.WriteString(field[:index])
				builder.WriteByte(':')
				builder.WriteString(canonicalType(field[index+1:]))
			} else {
				builder.WriteString(field)
			}
		}
	}
	builder.WriteString(" = ")
	builder.WriteString(canonicalType(result))
	return builder.String(), id, true
}

type CRCReport struct {
	Total    int
	Matches  int
	Mismatch int
}

func (x CRCReport) Ratio() float64 {
	if x.Total == 0 {
		return 0
	}
	return float64(x.Matches) / float64(x.Total)
}

func CheckCRC(sources ...[]byte) CRCReport {
	var report CRCReport
	for _, source := range sources {
		scanner := bufio.NewScanner(bytes.NewReader(source))
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			canonical, id, ok := canonicalDeclaration(line)
			if !ok {
				continue
			}
			report.Total++
			if crc32.ChecksumIEEE([]byte(canonical)) == id {
				report.Matches++
			}
		}
	}
	report.Mismatch = report.Total - report.Matches
	return report
}
