package doc

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"
)

var langRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-]*$`)

// fenceInfo is the outcome of parsing a fence info string.
type fenceInfo struct {
	lang     string
	attrs    []BlockAttribute
	matched  bool   // the fence is executable
	oldStyle bool   // written in the retired `lang:exec` form
	badQuote string // the attribute text left open by an unterminated quote
}

// oldFenceRE matches the retired `lang:exec` form so it can be reported
// with its replacement instead of silently becoming a display fence.
var oldFenceRE = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_+\-]*):exec(\s|$)`)

// parseFenceInfo implements the fence-info grammar of SPEC.md §3.1:
//
//	fence-info := lang SP "exec" *( SP attribute )
//
// The language comes first, so Markdown editors and renderers highlight the
// block as ordinary code; the `exec` word makes it executable. Anything else
// — `bash`, `exec`, `bash execute`, `bash title=x exec` — is a display fence.
func parseFenceInfo(info string) fenceInfo {
	info = strings.TrimSpace(info)
	if m := oldFenceRE.FindStringSubmatch(info); m != nil {
		return fenceInfo{lang: m[1], matched: true, oldStyle: true}
	}
	fields := strings.Fields(info)
	if len(fields) < 2 || fields[1] != "exec" || !langRE.MatchString(fields[0]) {
		return fenceInfo{}
	}
	fi := fenceInfo{lang: fields[0], matched: true}
	rest := strings.TrimSpace(info[len(fields[0]):])
	rest = strings.TrimSpace(rest[len("exec"):])
	fi.attrs, fi.badQuote = parseAttributes(rest)
	return fi
}

// parseAttributes splits `key=value key="quoted value"` into attributes. A
// token without `=` or with an empty key is kept as malformed so it can be
// diagnosed; an unterminated quote ends parsing and is returned.
func parseAttributes(s string) ([]BlockAttribute, string) {
	var attrs []BlockAttribute
	for {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return attrs, ""
		}
		end := strings.IndexAny(s, " \t=")
		if end < 0 || s[end] != '=' {
			if end < 0 {
				end = len(s)
			}
			attrs = append(attrs, BlockAttribute{Key: s[:end], Malformed: true})
			s = s[end:]
			continue
		}
		key := s[:end]
		s = s[end+1:]
		var value string
		if strings.HasPrefix(s, `"`) {
			closeAt := strings.IndexByte(s[1:], '"')
			if closeAt < 0 {
				return attrs, key + "=" + s
			}
			value, s = s[1:1+closeAt], s[2+closeAt:]
		} else {
			stop := strings.IndexAny(s, " \t")
			if stop < 0 {
				stop = len(s)
			}
			value, s = s[:stop], s[stop:]
		}
		attrs = append(attrs, BlockAttribute{Key: key, Value: value, Malformed: key == ""})
	}
}

// collectBlock turns a fenced code block into a *Block, or nil when the
// fence is display-only (SPEC.md §3.3).
func collectBlock(b *ast.FencedCodeBlock, src []byte, starts []int, docdir string) (*Block, []Diagnostic) {
	if b.Info == nil {
		return nil, nil
	}
	info := strings.TrimSpace(string(b.Info.Value(src)))
	fi := parseFenceInfo(info)
	if !fi.matched {
		return nil, nil
	}

	blk := &Block{
		Lang:  fi.lang,
		Attrs: fi.attrs,
		Line:  lineOf(starts, b.Info.Segment.Start),
	}
	diags := attributeDiags(fi, blk.Line)

	segs := b.Lines()
	blk.BodyLine = blk.Line + 1
	// Goldmark appends one segment per body line and consumes the closing
	// fence without appending it, so this is the closing fence's line
	// (or one past the last body line for an unclosed fence).
	blk.EndLine = blk.BodyLine + segs.Len()

	var body strings.Builder
	for i := 0; i < segs.Len(); i++ {
		seg := segs.At(i)
		body.Write(seg.Value(src))
	}
	bodyStr := strings.TrimRight(body.String(), "\n")

	if strings.TrimSpace(bodyStr) == "" {
		diags = append(diags, newDiag(SeverityError, blk.Line, "empty executable block"))
		return blk, diags
	}

	if p, ok := scriptRef(bodyStr); ok {
		if p == "" {
			diags = append(diags, newDiag(SeverityError, blk.BodyLine, "empty script path"))
		} else {
			blk.Kind = KindScript
			blk.ScriptPath = p
			blk.ScriptAbs = resolvePath(docdir, p)
		}
		return blk, diags
	}

	blk.Body = bodyStr
	return blk, diags
}

// attributeDiags reports problems on the fence line. Attribute syntax is
// part of the spec (SPEC.md §3.1), so malformed or repeated attributes and
// the retired `lang:exec` form are errors. Which attributes exist is up to
// the runner: exmd warns about ones it does not know (toolAttributeDiags).
func attributeDiags(fi fenceInfo, line int) []Diagnostic {
	var diags []Diagnostic
	if fi.oldStyle {
		return append(diags, newDiag(SeverityError, line, fmt.Sprintf(
			"`%s:exec` is the old fence syntax; write `%s exec` (the language first, so editors highlight the block)",
			fi.lang, fi.lang)))
	}
	seen := map[string]bool{}
	for _, a := range fi.attrs {
		switch {
		case a.Malformed:
			diags = append(diags, newDiag(SeverityError, line,
				fmt.Sprintf("malformed block attribute `%s` (expected key=value)", a.Key)))
		case seen[a.Key]:
			diags = append(diags, newDiag(SeverityError, line,
				fmt.Sprintf("block attribute `%s` is set more than once", a.Key)))
		default:
			seen[a.Key] = true
			diags = append(diags, toolAttributeDiags(a, line)...)
		}
	}
	if fi.badQuote != "" {
		diags = append(diags, newDiag(SeverityError, line,
			fmt.Sprintf("unterminated quote in block attribute `%s`", fi.badQuote)))
	}
	return diags
}

// scriptRef reports the path when the body is a single @script line.
func scriptRef(body string) (string, bool) {
	lines := strings.Split(body, "\n")
	if len(lines) != 1 {
		return "", false
	}
	trimmed := strings.TrimSpace(lines[0])
	if !strings.HasPrefix(trimmed, "@") {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(trimmed, "@")), true
}

// resolvePath resolves a script-reference path against the document
// directory (SPEC.md §3.2); absolute paths are used as-is.
func resolvePath(dir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, filepath.FromSlash(p))
}

// normalizeNewlines converts CRLF and lone CR to LF (SPEC.md §2.1 accepts
// CRLF documents; block source is passed to interpreters normalized). The
// common LF-only case returns src unchanged.
func normalizeNewlines(src []byte) []byte {
	if !bytes.ContainsAny(src, "\r") {
		return src
	}
	out := make([]byte, 0, len(src))
	for i := 0; i < len(src); i++ {
		if src[i] == '\r' {
			if i+1 < len(src) && src[i+1] == '\n' {
				i++
			}
			out = append(out, '\n')
			continue
		}
		out = append(out, src[i])
	}
	return out
}

// indexLines records the byte offset where each line starts.
func indexLines(src []byte) []int {
	starts := []int{0}
	for i, c := range src {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// lineOf converts a byte offset into a 1-based source line using a
// precomputed line index, avoiding a full scan per heading or block.
func lineOf(starts []int, offset int) int {
	return sort.SearchInts(starts, offset+1)
}
