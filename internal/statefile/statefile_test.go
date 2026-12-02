package statefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string) *File {
	t.Helper()
	f, problems := Parse([]byte(src))
	if len(problems) > 0 {
		t.Fatalf("parse %q: %v", src, problems)
	}
	return f
}

func TestParseReadsVariablesInOrder(t *testing.T) {
	f := mustParse(t, "# header\nB=2\n\nexport A = 'one two' # note\nC=\"x\\ny\"\nD=\n")
	got := f.Vars()
	want := []Var{{"B", "2", 2}, {"A", "one two", 4}, {"C", "x\ny", 5}, {"D", "", 6}}
	if len(got) != len(want) {
		t.Fatalf("vars = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("var %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if v, ok := f.Get("A"); !ok || v != "one two" {
		t.Errorf("Get(A) = %q, %v", v, ok)
	}
	if _, ok := f.Get("missing"); ok {
		t.Error("Get found a name that is not there")
	}
}

func TestParseAcceptsEmptyAndCommentOnlyFiles(t *testing.T) {
	for _, src := range []string{"", "\n", "# only a comment\n", "\n\n  \n"} {
		f := mustParse(t, src)
		if len(f.Vars()) != 0 {
			t.Errorf("%q has variables", src)
		}
		if string(f.Bytes()) != src {
			t.Errorf("%q does not round trip: %q", src, f.Bytes())
		}
	}
}

func TestParseReportsEveryProblem(t *testing.T) {
	src := "A=1\nnot a line\nA=2\nPATH=/bin\n1BAD=x\nB=\"open\nLD_PRELOAD=x\n"
	f, problems := Parse([]byte(src))
	if f != nil {
		t.Fatal("a file with problems must not parse")
	}
	wantLines := []int{2, 3, 4, 5, 6, 7}
	if len(problems) != len(wantLines) {
		t.Fatalf("problems = %v", problems)
	}
	for i, l := range wantLines {
		if problems[i].Line != l {
			t.Errorf("problem %d on line %d, want %d (%s)", i, problems[i].Line, l, problems[i].Msg)
		}
	}
	if !strings.Contains(problems[1].Msg, "already set on line 1") {
		t.Errorf("duplicate message = %q", problems[1].Msg)
	}
	if !strings.Contains(problems[2].Msg, "PATH") {
		t.Errorf("blocked message = %q", problems[2].Msg)
	}
}

func TestProblemsNeverQuoteValues(t *testing.T) {
	for _, src := range []string{"SECRET=\"hunter2\n", "SECRET='hunter2\n", "SECRET=\"hunter2\" junk\n", "SECRET=a\x00b\n"} {
		_, problems := Parse([]byte(src))
		if len(problems) == 0 {
			t.Fatalf("%q should not parse", src)
		}
		for _, p := range problems {
			if strings.Contains(p.Msg, "hunter2") {
				t.Errorf("message leaks the value: %q", p.Msg)
			}
		}
	}
}

func TestSetChangesOnlyTheValue(t *testing.T) {
	src := "# Deploy template\n\nTARGET=staging   # which environment\nexport TAG = latest\nNAME=\"old\"  # quoted\nQ='single'\nEMPTY=\n\n# trailing comment\n"
	f := mustParse(t, src)
	for name, value := range map[string]string{"TARGET": "prod", "TAG": "v2", "NAME": "new", "Q": "other", "EMPTY": "filled"} {
		if err := f.Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	want := "# Deploy template\n\nTARGET=prod   # which environment\nexport TAG = v2\nNAME=\"new\"  # quoted\nQ='other'\nEMPTY=filled\n\n# trailing comment\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetKeepsCommentsAfterAnEmptyValue(t *testing.T) {
	f := mustParse(t, "A= # note\nB=#notacomment\n")
	if err := f.Set("A", "x"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set("B", "y"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(f.Bytes()), "A= x # note\nB=y\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	again := mustParse(t, string(f.Bytes()))
	if v, _ := again.Get("A"); v != "x" {
		t.Errorf("A reads back as %q", v)
	}
}

func TestSetAppendsNewVariablesAtTheEnd(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"newline at end", "A=1\n", "A=1\nB=2\n"},
		{"no newline at end", "A=1", "A=1\nB=2\n"},
		{"empty file", "", "B=2\n"},
		{"comments only", "# hi\n", "# hi\nB=2\n"},
		{"blank lines at end", "A=1\n\n\n", "A=1\n\n\nB=2\n"},
	} {
		f := mustParse(t, tc.src)
		if err := f.Set("B", "2"); err != nil {
			t.Fatal(err)
		}
		if got := string(f.Bytes()); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
		if v, ok := f.Get("B"); !ok || v != "2" {
			t.Errorf("%s: Get(B) = %q, %v", tc.name, v, ok)
		}
		// A second change to an appended variable edits it in place.
		if err := f.Set("B", "3"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(f.Bytes()), "B="); got != 1 {
			t.Errorf("%s: B appears %d times", tc.name, got)
		}
	}
}

func TestStateFilesRefuseTheSameNamesAsDotEnv(t *testing.T) {
	for _, name := range []string{"ENV", "PATH", "IFS", "BASH_ENV", "PYTHONPATH", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES"} {
		if _, problems := Parse([]byte(name + "=x\n")); len(problems) != 1 || !strings.Contains(problems[0].Msg, name+" cannot be a state variable") {
			t.Errorf("%s: problems = %v", name, problems)
		}
		if err := mustParse(t, "A=1\n").Set(name, "x"); err == nil {
			t.Errorf("Set(%s) should fail", name)
		}
		if _, bad := Reserved(name); !bad {
			t.Errorf("Reserved(%s) = false", name)
		}
	}
	for _, name := range []string{"TARGET", "ENVIRONMENT", "MY_ENV", "PATHS", "LD", "HOME"} {
		if _, bad := Reserved(name); bad {
			t.Errorf("Reserved(%s) = true", name)
		}
	}
}

func TestParseRefusesShellManagedNames(t *testing.T) {
	_, problems := Parse([]byte("PWD=/x\n"))
	if len(problems) != 1 || !strings.Contains(problems[0].Msg, "set by the shell") {
		t.Fatalf("problems = %v", problems)
	}
}

func TestSetRefusesBadNamesAndBlockedNames(t *testing.T) {
	f := mustParse(t, "A=1\n")
	for _, name := range []string{"", "1A", "A-B", "A B", "PATH", "LD_PRELOAD", "BASH_ENV", "PWD", "OLDPWD", "SHLVL", "_", "__MDEXEC_BLOCK"} {
		if err := f.Set(name, "x"); err == nil {
			t.Errorf("Set(%q) should fail", name)
		}
	}
	if got := string(f.Bytes()); got != "A=1\n" {
		t.Errorf("a refused Set changed the file: %q", got)
	}
}

// Every value must read back exactly as it was set, whatever quoting the line
// started with.
func TestSetRoundTripsAwkwardValues(t *testing.T) {
	values := []string{
		"", " ", "  lead", "trail  ", "a b", "a\tb", "tab\t", "\tlead",
		"line1\nline2", "cr\rlf", "crlf\r\n", "\n", "trailing newline\n",
		"#hash", "a #hash", "a\t#hash", "a#b", "'quoted'", `"quoted"`, `it's`, `say "hi"`,
		`back\slash`, `trailing\`, `\n literal`, `\\`, `\"`, "=equals", "a=b", "$HOME", "`cmd`", "$(cmd)",
		"日本語", "🙂 emoji", "é", "x\u0000y"[:1], strings.Repeat("long ", 500),
		"export A=1", "# not a comment", "KEY=value", "a\\nb",
	}
	starts := []string{"A=old\n", "A='old'\n", "A=\"old\"\n", "A=\n", "A= \n", "export A = old # c\n", "A='old' # c\n", "A=\"old\" # c\n", "A= # c\n", "A=old\r\n"}
	for _, start := range starts {
		for _, v := range values {
			f := mustParse(t, start)
			if err := f.Set("A", v); err != nil {
				t.Errorf("start %q value %q: %v", start, v, err)
				continue
			}
			again, problems := Parse(f.Bytes())
			if len(problems) > 0 {
				t.Errorf("start %q value %q: wrote an unreadable file %q: %v", start, v, f.Bytes(), problems)
				continue
			}
			if got, _ := again.Get("A"); got != v {
				t.Errorf("start %q value %q reads back as %q (file %q)", start, v, got, f.Bytes())
			}
			if got, _ := f.Get("A"); got != v {
				t.Errorf("start %q value %q: Get says %q", start, v, got)
			}
			if strings.HasSuffix(start, "\r\n") && !strings.HasSuffix(string(f.Bytes()), "\r\n") {
				t.Errorf("start %q value %q lost the CRLF line ending: %q", start, v, f.Bytes())
			}
		}
	}
}

func TestSetRefusesNULBytes(t *testing.T) {
	f := mustParse(t, "A=1\n")
	if err := f.Set("A", "a\x00b"); err == nil {
		t.Fatal("a NUL byte cannot be stored")
	}
	if err := f.Set("NEW", "a\x00b"); err == nil {
		t.Fatal("a NUL byte cannot be stored in a new variable")
	}
	if got := string(f.Bytes()); got != "A=1\n" {
		t.Errorf("a refused Set changed the file: %q", got)
	}
}

func TestSetKeepsQuoteStyleWhenItCanHoldTheValue(t *testing.T) {
	f := mustParse(t, "S='a'\nD=\"a\"\nB=a\n")
	for _, name := range []string{"S", "D", "B"} {
		if err := f.Set(name, "plain"); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := string(f.Bytes()), "S='plain'\nD=\"plain\"\nB=plain\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// A single-quoted value cannot hold a quote or a newline: it falls back.
	if err := f.Set("S", "it's"); err != nil {
		t.Fatal(err)
	}
	if got := string(f.Bytes()); !strings.Contains(got, `S="it's"`) {
		t.Fatalf("got %q", got)
	}
}

func TestSetKeepsTheBOMAndCRLF(t *testing.T) {
	f := mustParse(t, "\xef\xbb\xbfA=1\r\nB=2\r\n")
	if err := f.Set("A", "9"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(f.Bytes()), "\xef\xbb\xbfA=9\r\nB=2\r\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSettingTheSameValueChangesNothing(t *testing.T) {
	src := "A = 1 # c\nB=\"x\"\n"
	f := mustParse(t, src)
	_ = f.Set("A", "1")
	_ = f.Set("B", "x")
	if string(f.Bytes()) != src {
		t.Fatalf("got %q", f.Bytes())
	}
}

func TestWriteReplacesTheFileInOneStep(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "run.env")
	f := mustParse(t, "A=1\n")
	if err := f.Write(path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "A=1\n" {
		t.Fatalf("file = %q", data)
	}
	_ = f.Set("A", "2")
	if err := f.Write(path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "A=2\n" {
		t.Fatalf("file = %q", data)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "sub"))
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestWriteKeepsPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.env")
	if err := os.WriteFile(path, []byte("A=1\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	f := mustParse(t, "A=2\n")
	if err := f.Write(path); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
}

func TestReadReportsMissingAndBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := Read(filepath.Join(dir, "none.env")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
	bad := filepath.Join(dir, "bad.env")
	_ = os.WriteFile(bad, []byte("A=1\nnope\nA=2\n"), 0o600)
	_, err := Read(bad)
	var se *Error
	if !errors.As(err, &se) || len(se.Problems) != 2 {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), bad+":2:") || !strings.Contains(err.Error(), "and 1 more") {
		t.Fatalf("message = %q", err.Error())
	}
}

// --- Open ---

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestOpenCreatesFromTemplateWithItsComments(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "template.env")
	state := filepath.Join(dir, "runs", "2026", "run.env")
	write(t, tpl, "# Deploy\nTARGET=staging # where\nID=\n")

	f, outcome, err := Open(state, tpl, false)
	if err != nil || outcome != Created {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	if read(t, state) != read(t, tpl) {
		t.Fatalf("state is not a byte for byte copy:\n%s", read(t, state))
	}
	if v, _ := f.Get("TARGET"); v != "staging" {
		t.Errorf("TARGET = %q", v)
	}
}

func TestOpenContinuesAnExistingStateFile(t *testing.T) {
	dir := t.TempDir()
	tpl, state := filepath.Join(dir, "t.env"), filepath.Join(dir, "s.env")
	write(t, tpl, "A=template\n")
	write(t, state, "A=mine\n# kept\n")

	for _, template := range []string{tpl, ""} {
		f, outcome, err := Open(state, template, false)
		if err != nil || outcome != Continued {
			t.Fatalf("template %q: outcome %v, err %v", template, outcome, err)
		}
		if v, _ := f.Get("A"); v != "mine" {
			t.Errorf("A = %q: an existing state file must not be overwritten", v)
		}
		if read(t, state) != "A=mine\n# kept\n" {
			t.Fatal("the state file changed")
		}
	}
}

func TestOpenForceStartsOverFromTheTemplate(t *testing.T) {
	dir := t.TempDir()
	tpl, state := filepath.Join(dir, "t.env"), filepath.Join(dir, "s.env")
	write(t, tpl, "A=template\n")
	write(t, state, "A=mine\nEXTRA=1\n")

	f, outcome, err := Open(state, tpl, true)
	if err != nil || outcome != Restarted {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	if read(t, state) != "A=template\n" {
		t.Fatalf("state = %q", read(t, state))
	}
	if v, _ := f.Get("A"); v != "template" {
		t.Errorf("A = %q", v)
	}
}

func TestOpenForceWhenTheStateFileIsNew(t *testing.T) {
	dir := t.TempDir()
	tpl, state := filepath.Join(dir, "t.env"), filepath.Join(dir, "s.env")
	write(t, tpl, "A=1\n")
	if _, outcome, err := Open(state, tpl, true); err != nil || outcome != Created {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
}

func TestOpenErrors(t *testing.T) {
	dir := t.TempDir()
	tpl, state := filepath.Join(dir, "t.env"), filepath.Join(dir, "s.env")
	write(t, tpl, "A=1\n")

	for _, tc := range []struct {
		name, path, template string
		force                bool
		want                 string
		leaves               string // file that must not exist afterwards
	}{
		{"no file, no template", state, "", false, "does not exist — pass --from-state", state},
		{"force without template", state, "", true, "--force needs --from-state", state},
		{"template missing", state, filepath.Join(dir, "none.env"), false, "template:", state},
		{"same file", tpl, tpl, true, "same file", ""},
		{"no path", "", tpl, false, "no state file", ""},
	} {
		_, _, err := Open(tc.path, tc.template, tc.force)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
		if tc.leaves != "" {
			if _, statErr := os.Stat(tc.leaves); statErr == nil {
				t.Errorf("%s: %s was created", tc.name, tc.leaves)
			}
		}
	}
}

func TestOpenRefusesABrokenTemplateBeforeWritingAnything(t *testing.T) {
	dir := t.TempDir()
	tpl, state := filepath.Join(dir, "t.env"), filepath.Join(dir, "s.env")
	write(t, tpl, "A=1\nA=2\nPATH=x\n")
	write(t, state, "A=mine\n")

	_, _, err := Open(state, tpl, true)
	if err == nil || !strings.Contains(err.Error(), "template:") || !strings.Contains(err.Error(), "already set") {
		t.Fatalf("err = %v", err)
	}
	if read(t, state) != "A=mine\n" {
		t.Fatal("a broken template overwrote the state file")
	}
}

func TestOpenRefusesABrokenExistingStateFile(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "s.env")
	write(t, state, "A=1\nnope\n")
	if _, _, err := Open(state, "", false); err == nil || !strings.Contains(err.Error(), "s.env:2") {
		t.Fatalf("err = %v", err)
	}
}
