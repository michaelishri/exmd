package dotenv

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func asMap(entries []Entry) map[string]string {
	m := map[string]string{}
	for _, e := range entries {
		m[e.Name] = e.Value
	}
	return m
}

func TestParseValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want map[string]string
	}{
		{"plain", "A=1\n", map[string]string{"A": "1"}},
		{"no trailing newline", "A=1", map[string]string{"A": "1"}},
		{"empty value", "A=\n", map[string]string{"A": ""}},
		{"empty value at eof", "A=", map[string]string{"A": ""}},
		{"equals inside value", "URL=http://h/?a=b&c=d\n", map[string]string{"URL": "http://h/?a=b&c=d"}},
		{"export prefix", "export A=1\n", map[string]string{"A": "1"}},
		{"export with tab", "export\tA=1\n", map[string]string{"A": "1"}},
		{"name starting with export", "exported=1\n", map[string]string{"exported": "1"}},
		{"name that is export", "export=1\n", map[string]string{"export": "1"}},
		{"spaces around equals", "A = 1\n", map[string]string{"A": "1"}},
		{"leading blanks", "   A=1\n", map[string]string{"A": "1"}},
		{"trailing blanks trimmed", "A=1   \n", map[string]string{"A": "1"}},
		{"inner blanks kept", "A=one two\n", map[string]string{"A": "one two"}},
		{"comment line", "# note\nA=1\n", map[string]string{"A": "1"}},
		{"indented comment line", "  # note\nA=1\n", map[string]string{"A": "1"}},
		{"blank lines", "\n\nA=1\n\n", map[string]string{"A": "1"}},
		{"trailing comment", "A=1 # note\n", map[string]string{"A": "1"}},
		{"trailing comment with tab", "A=1\t# note\n", map[string]string{"A": "1"}},
		{"hash without blank is literal", "A=a#b\n", map[string]string{"A": "a#b"}},
		{"value starting with hash is literal", "A=#fff\n", map[string]string{"A": "#fff"}},
		{"blank then hash is a comment", "A= #note\n", map[string]string{"A": ""}},
		{"double quoted", `A="hello world"` + "\n", map[string]string{"A": "hello world"}},
		{"double quoted keeps hash", `A="a # b"` + "\n", map[string]string{"A": "a # b"}},
		{"double quoted escapes", `A="l1\nl2\t\"q\"\\"` + "\n", map[string]string{"A": "l1\nl2\t\"q\"\\"}},
		{"double quoted cr escape", `A="x\ry"` + "\n", map[string]string{"A": "x\ry"}},
		{"double quoted unknown escape kept", `A="a\qb"` + "\n", map[string]string{"A": `a\qb`}},
		{"double quoted empty", `A=""` + "\n", map[string]string{"A": ""}},
		{"double quoted then comment", `A="x" # note` + "\n", map[string]string{"A": "x"}},
		{"single quoted literal", `A='a\nb $C'` + "\n", map[string]string{"A": `a\nb $C`}},
		{"single quoted keeps hash", `A='a # b'` + "\n", map[string]string{"A": "a # b"}},
		{"single quoted empty", "A=''\n", map[string]string{"A": ""}},
		{"single quote inside double", `A="it's"` + "\n", map[string]string{"A": "it's"}},
		{"no expansion", "A=$HOME ${B}\n", map[string]string{"A": "$HOME ${B}"}},
		{"crlf endings", "A=1\r\nB=\"two\"\r\n", map[string]string{"A": "1", "B": "two"}},
		{"bom", "\xef\xbb\xbfA=1\n", map[string]string{"A": "1"}},
		{"last duplicate wins", "A=1\nB=2\nA=3\n", map[string]string{"A": "3", "B": "2"}},
		{"underscore and digits in name", "_A1_b=x\n", map[string]string{"_A1_b": "x"}},
		{"unicode value", "A=héllo ✓\n", map[string]string{"A": "héllo ✓"}},
		{"empty file", "", map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries, err := Parse([]byte(tc.in))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got := asMap(entries); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseKeepsFileOrder(t *testing.T) {
	entries, err := Parse([]byte("B=1\nA=2\nB=3\nC=4\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{{"B", "3"}, {"A", "2"}, {"C", "4"}}
	if !reflect.DeepEqual(entries, want) {
		t.Errorf("got %v, want %v", entries, want)
	}
}

func TestParseErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		line int
		msg  string
	}{
		{"no equals", "A=1\nNOPE\n", 2, "expected NAME=VALUE"},
		{"empty name", "=1\n", 1, "invalid variable name"},
		{"name with space", "A B=1\n", 1, "invalid variable name"},
		{"name with dash", "A-B=1\n", 1, "invalid variable name"},
		{"name starting with digit", "1A=1\n", 1, "invalid variable name"},
		{"export alone", "export\n", 1, "expected NAME=VALUE"},
		{"unterminated double", "A=1\nB=\"oops\n", 2, "unterminated double quote"},
		{"unterminated single", "A='oops\n", 1, "unterminated single quote"},
		{"dangling escape", "A=\"oops\\\n", 1, "unterminated double quote"},
		{"text after double quote", "A=\"x\" y\n", 1, "unexpected text after closing quote"},
		{"text after single quote", "A='x'y\n", 1, "unexpected text after closing quote"},
		{"nul byte", "A=x\x00y\n", 1, "NUL"},
		{"line numbers count blanks and comments", "# c\n\n\nBAD\n", 4, "expected NAME=VALUE"},
		{"line numbers with crlf", "A=1\r\nBAD\r\n", 2, "expected NAME=VALUE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.in))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want *ParseError", err)
			}
			if pe.Line != tc.line {
				t.Errorf("line = %d, want %d", pe.Line, tc.line)
			}
			if !strings.Contains(pe.Msg, tc.msg) {
				t.Errorf("msg = %q, want it to contain %q", pe.Msg, tc.msg)
			}
		})
	}
}

// TestErrorsNeverLeakValues: a .env file holds secrets, so a parse error may
// name the line but must not echo any of its text.
func TestErrorsNeverLeakValues(t *testing.T) {
	for _, in := range []string{
		"TOKEN=\"hunter2-secret\n",
		"TOKEN='hunter2-secret\n",
		"TOKEN=\"hunter2-secret\" trailing-secret\n",
		"hunter2-secret\n",
		"BAD NAME=hunter2-secret\n",
		"TOKEN=hunter2\x00secret\n",
	} {
		_, err := Parse([]byte(in))
		if err == nil {
			t.Fatalf("Parse(%q) succeeded", in)
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error leaks the value: %v", err)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := Load(path)
	if err != nil || len(entries) != 1 || entries[0] != (Entry{"A", "1"}) {
		t.Fatalf("Load = %v, %v", entries, err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), ".env"))
	if !IsNotExist(err) {
		t.Fatalf("err = %v, want a not-exist error", err)
	}
}

func TestLoadDirectoryIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".env"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Load(filepath.Join(dir, ".env"))
	if err == nil || IsNotExist(err) {
		t.Fatalf("err = %v, want a real error for a directory", err)
	}
}

func TestLoadParseErrorNamesFileAndLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("A=1\nBAD\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load accepted a malformed file")
	}
	if want := path + ":2: expected NAME=VALUE"; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestMergeFileWins(t *testing.T) {
	res := Merge(
		[]string{"A=real", "Z=keep"},
		[]Entry{{"A", "file"}, {"B", "file-b"}},
	)
	want := []string{"A=file", "Z=keep", "B=file-b"}
	if !reflect.DeepEqual(res.Env, want) {
		t.Errorf("Env = %v, want %v", res.Env, want)
	}
	if res.Loaded != 2 {
		t.Errorf("Loaded = %d, want 2 (a replaced value counts)", res.Loaded)
	}
}

func TestMergeFileValueReplacesAnEmptyProcessValue(t *testing.T) {
	res := Merge([]string{"A="}, []Entry{{"A", "file"}})
	if !reflect.DeepEqual(res.Env, []string{"A=file"}) || res.Loaded != 1 {
		t.Errorf("the file must win over an empty real value: %+v", res)
	}
}

func TestMergeDuplicateProcessEntriesCollapse(t *testing.T) {
	res := Merge([]string{"A=1", "A=2"}, []Entry{{"A", "file"}})
	if !reflect.DeepEqual(res.Env, []string{"A=file"}) {
		t.Errorf("Env = %v", res.Env)
	}
}

func TestMergeDoesNotModifyInput(t *testing.T) {
	process := make([]string, 1, 8)
	process[0] = "A=1"
	Merge(process, []Entry{{"B", "2"}})
	if len(process) != 1 || process[0] != "A=1" || process[:2][1] != "" {
		t.Errorf("Merge changed its input: %v", process[:2])
	}
}

func TestMergeBlocksDangerousNames(t *testing.T) {
	res := Merge(nil, []Entry{
		{"PATH", "/evil"}, {"LD_PRELOAD", "x.so"}, {"DYLD_INSERT_LIBRARIES", "x"},
		{"BASH_ENV", "/f"}, {"BASH_FUNC_f%%", "() { :; }"}, {"PYTHONPATH", "/p"},
		{"__MDEXEC_ENVOUT", "/o"}, {"SAFE", "1"},
	})
	if !reflect.DeepEqual(res.Env, []string{"SAFE=1"}) || res.Loaded != 1 {
		t.Errorf("Env = %v, Loaded = %d", res.Env, res.Loaded)
	}
	want := []string{"BASH_ENV", "BASH_FUNC_f%%", "DYLD_INSERT_LIBRARIES", "LD_PRELOAD", "PATH", "PYTHONPATH", "__MDEXEC_ENVOUT"}
	if !reflect.DeepEqual(res.Blocked, want) {
		t.Errorf("Blocked = %v, want %v", res.Blocked, want)
	}
}

func TestBlockedIsNarrow(t *testing.T) {
	for _, name := range []string{"HOME", "API_KEY", "PATHS", "LDAP_URL", "MY_PATH", "ENVIRONMENT", "DATABASE_URL"} {
		if Blocked(name) {
			t.Errorf("%s must not be blocked", name)
		}
	}
}

func TestMergeReportsEveryEntryInFileOrder(t *testing.T) {
	res := Merge([]string{"SHELL=1"}, []Entry{
		{"B", "two"}, {"SHELL", "file"}, {"PATH", "/evil"}, {"A", ""},
	})
	want := []Report{
		{"B", "two", StatusLoaded},
		{"SHELL", "file", StatusOverrides},
		{"PATH", "/evil", StatusBlocked},
		{"A", "", StatusLoaded},
	}
	if !reflect.DeepEqual(res.Report, want) {
		t.Errorf("Report = %v, want %v", res.Report, want)
	}
}

func TestMergeEmptyInputsHaveEmptyReport(t *testing.T) {
	if res := Merge([]string{"A=1"}, nil); len(res.Report) != 0 || res.Loaded != 0 {
		t.Errorf("got %+v", res)
	}
}

// TestMergeRepeatedNamesLastWins guards callers that build entries by hand:
// Parse already removes repeats, but Merge must still give one answer.
func TestMergeRepeatedNamesLastWins(t *testing.T) {
	res := Merge(nil, []Entry{{"A", "1"}, {"A", "2"}})
	if !reflect.DeepEqual(res.Env, []string{"A=2"}) || res.Loaded != 1 {
		t.Errorf("Env = %v, Loaded = %d", res.Env, res.Loaded)
	}
	if len(res.Report) != 2 || res.Report[1].Status != StatusOverrides {
		t.Errorf("Report = %v", res.Report)
	}
}
