// Package statefile reads and edits a state file: a .env style file that
// holds the variables a run may change. Editing changes only the value part
// of a line, so the comments, blank lines, order, "export" prefixes and
// quoting a person wrote stay as they are.
//
// A state file is never expected to hold secrets (those belong in .env), but
// error messages still never quote a value.
package statefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelishri/exmd/internal/dotenv"
)

const bom = "\xef\xbb\xbf"

// Reserved reports whether name cannot be a state variable, and why. The
// shell sets PWD, OLDPWD, SHLVL and _ itself, so a run never treats them as
// document state. The names .env files may not set (PATH, ENV, BASH_ENV, LD_*
// and the like change how programs start) are refused too: a state file
// follows the same rule.
func Reserved(name string) (reason string, reserved bool) {
	switch name {
	case "_", "OLDPWD", "PWD", "SHLVL":
		return "is set by the shell itself", true
	}
	if dotenv.Blocked(name) {
		return "changes how programs start", true
	}
	return "", false
}

// Var is one variable of a state file. Line is 1-based.
type Var struct {
	Name  string
	Value string
	Line  int
}

// Problem is something wrong with a state file, tied to a line. Its text
// never quotes a value.
type Problem struct {
	Line int
	Msg  string
}

func (p Problem) String() string { return fmt.Sprintf("line %d: %s", p.Line, p.Msg) }

// File is a parsed state file that can be edited and written back.
type File struct {
	bom   string
	lines []string // split on "\n"; joining with "\n" gives the file back
	vars  []entry
	index map[string]int
}

type entry struct {
	line int // 0-based index into lines
	asg  dotenv.Assignment
}

// Parse reads a state file. It reports every problem it finds, not just the
// first: a bad line, a repeated name, or a name .env files may not set (such
// names change how programs start). The File is nil when there are problems.
func Parse(data []byte) (*File, []Problem) {
	f := &File{index: map[string]int{}}
	text := string(data)
	if strings.HasPrefix(text, bom) {
		f.bom, text = bom, text[len(bom):]
	}
	f.lines = strings.Split(text, "\n")

	var problems []Problem
	for i, line := range f.lines {
		a, ok, err := dotenv.ParseAssignment(line)
		if err != nil {
			problems = append(problems, Problem{i + 1, err.Error()})
			continue
		}
		if !ok {
			continue
		}
		if why, bad := Reserved(a.Name); bad {
			problems = append(problems, Problem{i + 1, fmt.Sprintf("%s cannot be a state variable (it %s)", a.Name, why)})
			continue
		}
		if at, dup := f.index[a.Name]; dup {
			problems = append(problems, Problem{i + 1, fmt.Sprintf("%s is already set on line %d", a.Name, f.vars[at].line+1)})
			continue
		}
		f.index[a.Name] = len(f.vars)
		f.vars = append(f.vars, entry{line: i, asg: a})
	}
	if len(problems) > 0 {
		return nil, problems
	}
	return f, nil
}

// Error is a failure to use a state file, naming the file and the first
// problem.
type Error struct {
	Path     string
	Problems []Problem
}

func (e *Error) Error() string {
	first := e.Problems[0]
	msg := fmt.Sprintf("%s:%d: %s", e.Path, first.Line, first.Msg)
	if n := len(e.Problems) - 1; n > 0 {
		msg += fmt.Sprintf(" (and %d more)", n)
	}
	return msg
}

// Read reads and parses the file at path. A missing file is reported as an
// error wrapping fs.ErrNotExist.
func Read(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, problems := Parse(data)
	if len(problems) > 0 {
		return nil, &Error{Path: path, Problems: problems}
	}
	return f, nil
}

// Vars returns the variables in file order.
func (f *File) Vars() []Var {
	out := make([]Var, len(f.vars))
	for i, e := range f.vars {
		out[i] = Var{Name: e.asg.Name, Value: e.asg.Value, Line: e.line + 1}
	}
	return out
}

// Values returns the variables as a map.
func (f *File) Values() map[string]string {
	out := make(map[string]string, len(f.vars))
	for _, e := range f.vars {
		out[e.asg.Name] = e.asg.Value
	}
	return out
}

// Get returns a variable's value.
func (f *File) Get(name string) (string, bool) {
	i, ok := f.index[name]
	if !ok {
		return "", false
	}
	return f.vars[i].asg.Value, true
}

// Set gives a variable a value. A variable already in the file changes only
// its value; a new one is added as the last line.
func (f *File) Set(name, value string) error {
	if !dotenv.ValidName(name) {
		return fmt.Errorf("%q is not a valid variable name", name)
	}
	if why, bad := Reserved(name); bad {
		return fmt.Errorf("%s cannot be a state variable (it %s)", name, why)
	}
	if i, ok := f.index[name]; ok {
		return f.replace(i, value)
	}
	text, err := dotenv.Format(value, dotenv.Bare)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	// A file that does not end in a newline ends in its last line: start a
	// new one. Otherwise the final empty element takes the new line.
	if last := len(f.lines) - 1; f.lines[last] == "" {
		f.lines[last] = name + "=" + text
	} else {
		f.lines = append(f.lines, name+"="+text)
	}
	f.lines = append(f.lines, "")
	line := len(f.lines) - 2
	a, _, err := dotenv.ParseAssignment(f.lines[line])
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	f.index[name] = len(f.vars)
	f.vars = append(f.vars, entry{line: line, asg: a})
	return nil
}

func (f *File) replace(i int, value string) error {
	e := f.vars[i]
	if e.asg.Value == value {
		return nil
	}
	text, err := dotenv.Format(value, e.asg.Quote)
	if err != nil {
		return fmt.Errorf("%s: %w", e.asg.Name, err)
	}
	line := f.lines[e.line]
	head, tail := line[:e.asg.ValueStart], line[e.asg.ValueEnd:]
	// An empty value followed by a comment (KEY= # note): keep a blank
	// between the new value and the comment so it stays a comment.
	if e.asg.ValueStart == e.asg.ValueEnd && strings.TrimRight(tail, "\r") != "" {
		text += " "
	}
	f.lines[e.line] = head + text + tail
	a, _, err := dotenv.ParseAssignment(f.lines[e.line])
	if err != nil || a.Value != value {
		f.lines[e.line] = line // never write something that reads back differently
		return fmt.Errorf("%s: cannot store this value", e.asg.Name)
	}
	f.vars[i].asg = a
	return nil
}

// Bytes returns the file as it should be written.
func (f *File) Bytes() []byte {
	return []byte(f.bom + strings.Join(f.lines, "\n"))
}

// Write saves the file to path in one step: the content goes to a temporary
// file next to it, which then replaces it, so a crash cannot leave a
// half-written file.
func (f *File) Write(path string) error { return WriteFile(path, f.Bytes()) }

// WriteFile writes data to path in one step, creating folders as needed. An
// existing file keeps its permissions.
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Outcome says what Open did.
type Outcome int

const (
	// Continued means the state file already existed and was used as it is.
	Continued Outcome = iota
	// Created means the state file did not exist and was copied from the
	// template.
	Created
	// Restarted means --force replaced an existing state file with the
	// template.
	Restarted
)

// Open prepares the state file of a run.
//
//   - It exists and force is off: it is used as it is.
//   - It does not exist: it is copied from the template, which is required.
//   - It exists and force is on: the template replaces it. The template is
//     required.
//
// The template is checked before anything is written, and it is copied
// byte for byte so its comments come along.
func Open(path, template string, force bool) (*File, Outcome, error) {
	if path == "" {
		return nil, 0, errors.New("no state file given")
	}
	if force && template == "" {
		return nil, 0, errors.New("--force needs --from-state: there is nothing to start over from")
	}
	_, statErr := os.Stat(path)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, 0, statErr
	}

	if exists && !force {
		f, err := Read(path)
		return f, Continued, err
	}
	if template == "" {
		return nil, 0, fmt.Errorf("%s does not exist — pass --from-state TEMPLATE to create it", path)
	}
	if sameFile(path, template) {
		return nil, 0, errors.New("the state file and the template are the same file")
	}
	data, err := os.ReadFile(template)
	if err != nil {
		return nil, 0, fmt.Errorf("template: %w", err)
	}
	f, problems := Parse(data)
	if len(problems) > 0 {
		return nil, 0, fmt.Errorf("template: %w", &Error{Path: template, Problems: problems})
	}
	if err := WriteFile(path, data); err != nil {
		return nil, 0, err
	}
	if exists {
		return f, Restarted, nil
	}
	return f, Created, nil
}

func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	pa, _ := filepath.Abs(a)
	pb, _ := filepath.Abs(b)
	return pa == pb
}
