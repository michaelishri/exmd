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
		line := strings.TrimLeft(strings.TrimSuffix(raw, "\r"), " \t")
		if line == "" || line[0] == '#' {
			continue
		}
		if rest, ok := cutExport(line); ok {
			line = rest
		}
		name, value, found := strings.Cut(line, "=")
		if !found {
			return nil, &ParseError{Line: lineNo, Msg: "expected NAME=VALUE"}
		}
		name = strings.TrimRight(name, " \t")
		if !validName(name) {
			return nil, &ParseError{Line: lineNo, Msg: "invalid variable name"}
		}
		val, err := parseValue(value)
		if err != nil {
			return nil, &ParseError{Line: lineNo, Msg: err.Error()}
		}
		if strings.ContainsRune(val, 0) {
			return nil, &ParseError{Line: lineNo, Msg: "value contains a NUL byte"}
		}
		if at, dup := index[name]; dup {
			entries[at].Value = val
			continue
		}
		index[name] = len(entries)
		entries = append(entries, Entry{Name: name, Value: val})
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

// parseValue reads the text after "=". Messages it returns never quote the
// value.
func parseValue(raw string) (string, error) {
	s := strings.TrimLeft(raw, " \t")
	if s == "" {
		return "", nil
	}
	// A # only starts a comment after a blank, as in the shell: KEY=#fff is
	// the value "#fff" but KEY= #note is empty.
	if s[0] == '#' && len(s) < len(raw) {
		return "", nil
	}
	switch s[0] {
	case '\'':
		end := strings.IndexByte(s[1:], '\'')
		if end < 0 {
			return "", errors.New("unterminated single quote")
		}
		return s[1 : 1+end], trailing(s[2+end:])
	case '"':
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			switch c := s[i]; {
			case c == '"':
				return b.String(), trailing(s[i+1:])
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
		return "", errors.New("unterminated double quote")
	}
	// Unquoted: a # that follows a blank starts a comment.
	for i := 1; i < len(s); i++ {
		if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
			s = s[:i]
			break
		}
	}
	return strings.TrimRight(s, " \t"), nil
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
