package schema

import (
	"fmt"
	"sort"

	"github.com/i-execute/GTG/tl"
)

type NameChange struct {
	Name string
	From uint32
	To   uint32
}

type DiffReport struct {
	CacheLayer   int
	BuiltinLayer int
	Added        []NameChange
	Removed      []NameChange
	Changed      []NameChange
}

func (x DiffReport) Summary() string {
	return fmt.Sprintf("layer cache=%d builtin=%d added=%d removed=%d changed=%d",
		x.CacheLayer, x.BuiltinLayer, len(x.Added), len(x.Removed), len(x.Changed))
}

func (x DiffReport) Examples(limit int) []string {
	lines := make([]string, 0, len(x.Added)+len(x.Removed)+len(x.Changed))
	appendExamples := func(prefix string, items []NameChange) {
		for index, item := range items {
			if index >= limit {
				lines = append(lines, fmt.Sprintf("  %s: ...", prefix))
				return
			}
			switch prefix {
			case "added":
				lines = append(lines, fmt.Sprintf("  added %s#%08x", item.Name, item.To))
			case "removed":
				lines = append(lines, fmt.Sprintf("  removed %s#%08x", item.Name, item.From))
			default:
				lines = append(lines, fmt.Sprintf("  changed %s#%08x -> #%08x", item.Name, item.From, item.To))
			}
		}
	}
	appendExamples("added", x.Added)
	appendExamples("removed", x.Removed)
	appendExamples("changed", x.Changed)
	return lines
}

func DiffSchemas(cache, builtin *tl.Schema) DiffReport {
	report := DiffReport{}
	if cache == nil || builtin == nil {
		return report
	}
	builtinByName := make(map[string]tl.Declaration, len(builtin.Declarations()))
	for _, declaration := range builtin.Declarations() {
		builtinByName[declaration.Name] = declaration
	}
	seen := make(map[string]bool, len(cache.Declarations()))
	for _, declaration := range cache.Declarations() {
		seen[declaration.Name] = true
		previous, ok := builtinByName[declaration.Name]
		if !ok {
			report.Added = append(report.Added, NameChange{Name: declaration.Name, To: declaration.Constructor})
			continue
		}
		if previous.Constructor != declaration.Constructor {
			report.Changed = append(report.Changed, NameChange{Name: declaration.Name, From: previous.Constructor, To: declaration.Constructor})
		}
	}
	for _, declaration := range builtin.Declarations() {
		if !seen[declaration.Name] {
			report.Removed = append(report.Removed, NameChange{Name: declaration.Name, From: declaration.Constructor})
		}
	}
	sortChanges(report.Added)
	sortChanges(report.Removed)
	sortChanges(report.Changed)
	return report
}

func sortChanges(items []NameChange) {
	sort.Slice(items, func(left, right int) bool {
		return items[left].Name < items[right].Name
	})
}
