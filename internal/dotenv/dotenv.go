// Package dotenv reads .env files and merges them under the real process
// environment. Values never appear in errors or return values meant for
// display: a .env file commonly holds secrets.
package dotenv

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
)

// Entry is one name=value assignment from a .env file.
type Entry struct {
	Name  string
	Value string
}

// ParseError reports a malformed line. It names the line and the problem,
// never the line's content.
type ParseError struct {
	Path string
	Line int
	Msg  string
}

func (e *ParseError) Error() string {
	if e.Path == "" {
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return fmt.Sprintf("%s:%d: %s", e.Path, e.Line, e.Msg)
}

// Load reads and parses the file at path. A missing file is reported as an
// error wrapping fs.ErrNotExist so callers can treat it as "no .env".
func Load(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	entries, err := Parse(data)
	var pe *ParseError
	if errors.As(err, &pe) {
		pe.Path = path
	}
	return entries, err
}

// IsNotExist reports whether err means the file is simply absent.
func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// Parse reads dotenv syntax:
//
//	KEY=value
//	export KEY=value
//	KEY="double quoted, with \n \t \" \\ escapes"
//	KEY='single quoted, literal'
//	KEY=value # trailing comment
//
// Blank lines and lines starting with # are skipped. Values are single-line
// and are never expanded. When a name repeats, the last assignment wins.
func Parse(data []byte) ([]Entry, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var entries []Entry
	index := map[string]int{}
	for i, raw := range strings.Split(string(data), "\n") {
		lineNo := i + 1
		a, ok, err := ParseAssignment(raw)
		if err != nil {
			return nil, &ParseError{Line: lineNo, Msg: err.Error()}
		}
		if !ok {
			continue
		}
		if at, dup := index[a.Name]; dup {
			entries[at].Value = a.Value
			continue
		}
		index[a.Name] = len(entries)
		entries = append(entries, Entry{Name: a.Name, Value: a.Value})
	}
	return entries, nil
}

// cutExport strips a leading "export" keyword that is followed by blanks.
func cutExport(line string) (string, bool) {
	const kw = "export"
	if len(line) > len(kw) && strings.HasPrefix(line, kw) && (line[len(kw)] == ' ' || line[len(kw)] == '\t') {
		return strings.TrimLeft(line[len(kw):], " \t"), true
	}
	return line, false
}

// ValidName reports whether name is a legal variable name.
func ValidName(name string) bool { return validName(name) }

func validName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// Quote is the quoting style of a value in a file.
type Quote byte

const (
	// Bare is an unquoted value.
	Bare Quote = 0
	// Single is a 'single quoted' value: literal, no escapes.
	Single Quote = '\''
	// Double is a "double quoted" value with \n \r \t \" \\ escapes.
	Double Quote = '"'
)

// Assignment is one parsed NAME=VALUE line. ValueStart and ValueEnd are the
// byte span of the value text within the line, quotes included, so a caller
// can replace just the value and keep everything else on the line.
type Assignment struct {
	Name       string
	Value      string
	Quote      Quote
	ValueStart int
	ValueEnd   int
}

// ParseAssignment reads one line. ok is false for a blank line or a comment.
// Messages in err never quote the value.
func ParseAssignment(line string) (a Assignment, ok bool, err error) {
	line = strings.TrimSuffix(line, "\r")
	trimmed := strings.TrimLeft(line, " \t")
	if trimmed == "" || trimmed[0] == '#' {
		return a, false, nil
	}
	pos := len(line) - len(trimmed)
	if rest, found := cutExport(trimmed); found {
		pos += len(trimmed) - len(rest)
		trimmed = rest
	}
	name, value, found := strings.Cut(trimmed, "=")
	if !found {
		return a, false, errors.New("expected NAME=VALUE")
	}
	name = strings.TrimRight(name, " \t")
	if !validName(name) {
		return a, false, errors.New("invalid variable name")
	}
	raw := value
	val, start, end, quote, err := scanValue(raw)
	if err != nil {
		return a, false, err
	}
	if strings.ContainsRune(val, 0) {
		return a, false, errors.New("value contains a NUL byte")
	}
	base := pos + len(trimmed) - len(raw)
	return Assignment{Name: name, Value: val, Quote: quote, ValueStart: base + start, ValueEnd: base + end}, true, nil
}

// scanValue reads the text after "=". It returns the value, the byte span of
// the value text within raw (quotes included), and its quote style. Messages
// it returns never quote the value.
func scanValue(raw string) (val string, start, end int, quote Quote, err error) {
	s := strings.TrimLeft(raw, " \t")
	start = len(raw) - len(s)
	if s == "" {
		return "", start, start, Bare, nil
	}
	// A # only starts a comment after a blank, as in the shell: KEY=#fff is
	// the value "#fff" but KEY= #note is empty.
	if s[0] == '#' && len(s) < len(raw) {
		return "", start, start, Bare, nil
	}
	switch s[0] {
	case '\'':
		close := strings.IndexByte(s[1:], '\'')
		if close < 0 {
			return "", 0, 0, 0, errors.New("unterminated single quote")
		}
		return s[1 : 1+close], start, start + 2 + close, Single, trailing(s[2+close:])
	case '"':
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			switch c := s[i]; {
			case c == '"':
				return b.String(), start, start + i + 1, Double, trailing(s[i+1:])
			case c == '\\' && i+1 < len(s):
				i++
				switch s[i] {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case '"', '\\':
					b.WriteByte(s[i])
				default:
					b.WriteByte('\\')
					b.WriteByte(s[i])
				}
			default:
				b.WriteByte(c)
			}
		}
		return "", 0, 0, 0, errors.New("unterminated double quote")
	}
	// Unquoted: a # that follows a blank starts a comment.
	for i := 1; i < len(s); i++ {
		if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
			s = s[:i]
			break
		}
	}
	text := strings.TrimRight(s, " \t")
	return text, start, start + len(text), Bare, nil
}

// Format writes value as it must appear after "=", keeping the quote style
// the line already had when that style can hold the value, and falling back
// to double quotes otherwise. Reading the result back gives value exactly.
// A value with a NUL byte cannot be stored.
func Format(value string, prefer Quote) (string, error) {
	if strings.ContainsRune(value, 0) {
		return "", errors.New("value contains a NUL byte")
	}
	switch prefer {
	case Single:
		if !strings.ContainsAny(value, "'\n\r") {
			return "'" + value + "'", nil
		}
	case Bare:
		if bareSafe(value) {
			return value, nil
		}
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(value); i++ {
		switch c := value[i]; c {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// bareSafe reports whether value reads back unchanged when written without
// quotes.
func bareSafe(v string) bool {
	if v == "" {
		return true
	}
	if strings.ContainsAny(v, "\n\r") || v[0] == ' ' || v[0] == '\t' ||
		v[len(v)-1] == ' ' || v[len(v)-1] == '\t' {
		return false
	}
	switch v[0] {
	case '\'', '"', '#':
		return false
	}
	return !strings.Contains(v, " #") && !strings.Contains(v, "\t#")
}

// trailing accepts only blanks or a comment after a closing quote.
func trailing(rest string) error {
	rest = strings.TrimLeft(rest, " \t")
	if rest == "" || rest[0] == '#' {
		return nil
	}
	return errors.New("unexpected text after closing quote")
}

// Blocked reports whether name must never come from a .env file. These
// names change how the shell or interpreters start up, or belong to the
// runner's own harness, so a stray file in the working directory must not be
// able to set them.
func Blocked(name string) bool {
	if _, ok := blockedNames[name]; ok {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

var blockedNames = map[string]struct{}{
	"PATH": {}, "IFS": {}, "CDPATH": {}, "GLOBIGNORE": {},
	"BASH_ENV": {}, "ENV": {}, "SHELLOPTS": {}, "BASHOPTS": {},
	"PS4": {}, "PROMPT_COMMAND": {},
	"PYTHONPATH": {}, "PYTHONSTARTUP": {}, "PYTHONHOME": {}, "PYTHONINSPECT": {},
}

var blockedPrefixes = []string{"LD_", "DYLD_", "BASH_FUNC_", "__MDEXEC_"}

// Status says what happened to one .env entry when it was merged.
type Status int

const (
	// StatusLoaded means the name was not in the process environment and the
	// file added it.
	StatusLoaded Status = iota
	// StatusOverrides means the process environment had the name and the
	// file's value replaced it.
	StatusOverrides
	// StatusBlocked means the name is Blocked and was ignored.
	StatusBlocked
)

// Report is one entry's fate. Value is the file's value, kept so a viewer
// can show it on request; it is secret and must never reach logs or errors.
type Report struct {
	Name   string
	Value  string
	Status Status
}

// Result is the outcome of merging a .env file into an environment.
type Result struct {
	// Env is the merged environment: the process entries in their original
	// order with file values replacing theirs, then the names the file added.
	Env []string
	// Loaded counts the .env names that reached the environment, whether
	// they were added or replaced a process value.
	Loaded int
	// Blocked lists the names ignored because they are Blocked, sorted.
	Blocked []string
	// Report has one item per entry, in file order.
	Report []Report
}

// Merge applies entries over process: the file wins, so a name the process
// already has takes the file's value. Blocked names are skipped and reported.
func Merge(process []string, entries []Entry) Result {
	res := Result{}
	index := make(map[string]int, len(process))
	counted := map[string]bool{}
	for _, kv := range process {
		name, _, _ := strings.Cut(kv, "=")
		if _, dup := index[name]; dup {
			continue
		}
		index[name] = len(res.Env)
		res.Env = append(res.Env, kv)
	}
	for _, e := range entries {
		if Blocked(e.Name) {
			res.Blocked = append(res.Blocked, e.Name)
			res.Report = append(res.Report, Report{e.Name, e.Value, StatusBlocked})
			continue
		}
		if !counted[e.Name] {
			counted[e.Name] = true
			res.Loaded++
		}
		if i, set := index[e.Name]; set {
			res.Env[i] = e.Name + "=" + e.Value
			res.Report = append(res.Report, Report{e.Name, e.Value, StatusOverrides})
			continue
		}
		index[e.Name] = len(res.Env)
		res.Env = append(res.Env, e.Name+"="+e.Value)
		res.Report = append(res.Report, Report{e.Name, e.Value, StatusLoaded})
	}
	sort.Strings(res.Blocked)
	return res
}
