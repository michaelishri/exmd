package doc

import (
	"fmt"
	"os/exec"
	"sort"
)

// knownLanguages maps fence languages to the interpreter binary the v1
// adapter runs them with (SPEC.md §5.2). It is the single list of supported
// languages: the execution engine looks adapters up through Interpreter.
var knownLanguages = map[string]string{
	"bash":    "bash",
	"python3": "python3",
	"python":  "python3", // alias (SPEC.md §5.2)
}

// Interpreter returns the interpreter binary for a fence language, and
// false when no v1 adapter supports it.
func Interpreter(lang string) (string, bool) {
	bin, ok := knownLanguages[lang]
	return bin, ok
}

// Preflight performs the environment-dependent checks of SPEC.md §2.3:
// interpreter availability. It appends to the
// result's diagnostics and performs no other side effects.
func (r *Result) Preflight() {
	r.preflightInterpreters()
}

// preflightInterpreters reports unknown languages and missing interpreters.
// It reports each binary only once.
func (r *Result) preflightInterpreters() {
	var binaries []string
	seenBin := map[string]bool{}
	seenLang := map[string]bool{}
	for _, b := range r.Doc.Blocks {
		bin, ok := Interpreter(b.Lang)
		if !ok {
			if !seenLang[b.Lang] {
				seenLang[b.Lang] = true
				r.add(newBlockDiag(SeverityError, b.Line, b.Index, fmt.Sprintf("no adapter for language `%s` (v1 supports: bash, python3)", b.Lang)))
			}
			continue
		}
		if !seenBin[bin] {
			seenBin[bin] = true
			binaries = append(binaries, bin)
		}
	}
	sort.Strings(binaries)
	for _, bin := range binaries {
		if _, err := exec.LookPath(bin); err != nil {
			r.add(newDiag(SeverityError, 0, fmt.Sprintf("interpreter `%s` not found on PATH", bin)))
		}
	}
}
