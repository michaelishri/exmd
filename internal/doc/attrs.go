package doc

import (
	"fmt"
	"sort"
	"strconv"
)

// toolAttributes are the block attributes exmd understands. The spec defines
// none (SPEC.md §3.1): these only change how exmd presents a block, never how
// it runs. Each entry validates a value and describes what it accepts.
var toolAttributes = map[string]struct {
	valid func(string) bool
	want  string
}{
	// tail=N shows only the last N lines of a block's output in the viewer.
	"tail": {valid: positiveInt, want: "a whole number of lines, 1 or more"},
}

func positiveInt(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= 1
}

// toolAttributeDiags warns about an attribute exmd does not know, or a value
// it cannot use. Warnings never stop a runbook: another runner may know the
// attribute, and it cannot change what a block does.
func toolAttributeDiags(a BlockAttribute, line int) []Diagnostic {
	spec, ok := toolAttributes[a.Key]
	if !ok {
		msg := fmt.Sprintf("unknown block attribute `%s` (ignored)", a.Key)
		if near := nearestAttribute(a.Key); near != "" {
			msg = fmt.Sprintf("unknown block attribute `%s` (ignored; did you mean `%s`?)", a.Key, near)
		}
		return []Diagnostic{newDiag(SeverityWarning, line, msg)}
	}
	if !spec.valid(a.Value) {
		return []Diagnostic{newDiag(SeverityWarning, line,
			fmt.Sprintf("block attribute `%s=%s` ignored: expected %s", a.Key, a.Value, spec.want))}
	}
	return nil
}

// nearestAttribute suggests a known attribute within two edits of key.
func nearestAttribute(key string) string {
	names := make([]string, 0, len(toolAttributes))
	for name := range toolAttributes {
		names = append(names, name)
	}
	sort.Strings(names)
	best, bestDist := "", 3
	for _, name := range names {
		if d := editDistance(key, name); d < bestDist {
			best, bestDist = name, d
		}
	}
	return best
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// Attr returns the value of a block attribute.
func (b *Block) Attr(key string) (string, bool) {
	for _, a := range b.Attrs {
		if a.Key == key && !a.Malformed {
			return a.Value, true
		}
	}
	return "", false
}

// Tail is the number of output lines exmd shows for the block (tail=N), or 0
// when every line is shown.
func (b *Block) Tail() int {
	v, ok := b.Attr("tail")
	if !ok || !positiveInt(v) {
		return 0
	}
	n, _ := strconv.Atoi(v)
	return n
}
