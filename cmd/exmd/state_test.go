package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/statefile"
)

// sandbox is a document, a state file template and a folder for state files.
type sandbox struct {
	doc, template, dir string
}

// stateSandbox gives a test an empty config dir and a sandbox, and makes the
// sandbox folder the working directory.
func stateSandbox(t *testing.T) sandbox {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	sb := sandbox{
		doc:      filepath.Join(dir, "doc.md"),
		template: filepath.Join(dir, "template.env"),
		dir:      dir,
	}
	writeFile(t, sb.doc, "# T\n\n```bash exec\nexport ID=7\n```\n")
	writeFile(t, sb.template, "# Deploy\nTARGET=staging  # where\nID=\n")
	return sb
}

func mustLoad(t *testing.T, path string) *doc.Document {
	t.Helper()
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return res.Doc
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestParseStateFlags(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantRest []string
		want     stateOpts
		wantErr  string
	}{
		{"none", []string{"doc"}, []string{"doc"}, stateOpts{}, ""},
		{"state separate", []string{"doc", "--state", "a.env"}, []string{"doc"}, stateOpts{path: "a.env"}, ""},
		{"state equals", []string{"--state=a.env", "doc"}, []string{"doc"}, stateOpts{path: "a.env"}, ""},
		{"state single dash", []string{"-state", "a.env", "doc"}, []string{"doc"}, stateOpts{path: "a.env"}, ""},
		{"all three", []string{"doc", "--state", "a.env", "--from-state", "t.env", "--force"}, []string{"doc"},
			stateOpts{path: "a.env", from: "t.env", force: true}, ""},
		{"flags before the document", []string{"--force", "--from-state=t.env", "--state=a.env", "doc"}, []string{"doc"},
			stateOpts{path: "a.env", from: "t.env", force: true}, ""},
		{"other flags stay", []string{"--set", "A=1", "doc", "--state", "a.env", "--theme", "nord"},
			[]string{"--set", "A=1", "doc", "--theme", "nord"}, stateOpts{path: "a.env"}, ""},
		{"from-state needs state", []string{"doc", "--from-state", "t.env"}, nil, stateOpts{}, "--from-state needs --state"},
		{"force needs state", []string{"doc", "--force"}, nil, stateOpts{}, "--force needs --state"},
		{"missing value", []string{"doc", "--state"}, nil, stateOpts{}, "requires a value"},
		{"empty value", []string{"doc", "--state="}, nil, stateOpts{}, "requires a path"},
		{"empty from", []string{"doc", "--state", "a", "--from-state="}, nil, stateOpts{}, "requires a path"},
		{"state twice", []string{"--state", "a", "--state", "b", "doc"}, nil, stateOpts{}, "more than once"},
		{"from-state twice", []string{"--state", "a", "--from-state", "t", "--from-state=u"}, nil, stateOpts{}, "more than once"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rest, got, err := parseStateFlags(tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("opts = %+v, want %+v", got, tc.want)
			}
			if !reflect.DeepEqual(rest, tc.wantRest) {
				t.Errorf("rest = %v, want %v", rest, tc.wantRest)
			}
		})
	}
}

func TestStateFlagsDoNotCollideWithEachOther(t *testing.T) {
	// "--state" must not swallow "--from-state=x" or the other way round.
	rest, o, err := parseStateFlags([]string{"--from-state=t.env", "--state=a.env"})
	if err != nil || len(rest) != 0 || o.path != "a.env" || o.from != "t.env" {
		t.Fatalf("rest %v, opts %+v, err %v", rest, o, err)
	}
}

func TestIsDocumentPath(t *testing.T) {
	for path, want := range map[string]bool{
		"a.md": true, "dir/a.md": true, "a.markdown": true, "a.mdown": true, "a.mkd": true,
		"a.env": false, ".env": false, "template.env": false, "run": false, "a.md.env": false, "deploy.state": false,
		"A.MD": false, // extensions are matched as written
	} {
		if got := isDocumentPath(path); got != want {
			t.Errorf("isDocumentPath(%q) = %v, want %v", path, got, want)
		}
	}
}

// --- prepareState: the rules for creating and continuing a state file ---

func TestPrepareStateWithoutAFileDoesNothing(t *testing.T) {
	stateSandbox(t)
	rs, err := prepareState(stateOpts{}, setList{{"A", "1"}})
	if rs != nil || err != nil {
		t.Fatalf("got %+v, %v", rs, err)
	}
}

func TestPrepareStateCreatesFromTheTemplate(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "runs", "2026", "today.env")
	rs, err := prepareState(stateOpts{path: state, from: sb.template}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, state) != readFile(t, sb.template) {
		t.Fatalf("the state file is not a copy of the template:\n%s", readFile(t, state))
	}
	if want := "created " + state + " from " + sb.template; rs.notice != want {
		t.Errorf("notice = %q, want %q", rs.notice, want)
	}
	if v, _ := rs.file.Get("TARGET"); v != "staging" {
		t.Errorf("TARGET = %q", v)
	}
}

func TestPrepareStateContinuesAnExistingFileWithoutTouchingIt(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "# mine\nTARGET=prod\nID=42\n")

	for _, from := range []string{sb.template, ""} {
		rs, err := prepareState(stateOpts{path: state, from: from}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, state); got != "# mine\nTARGET=prod\nID=42\n" {
			t.Fatalf("an existing state file was changed: %q", got)
		}
		if v, _ := rs.file.Get("ID"); v != "42" {
			t.Errorf("ID = %q", v)
		}
		want := "continuing from " + state
		if from != "" {
			want += " — --force starts over"
		}
		if rs.notice != want {
			t.Errorf("notice = %q, want %q", rs.notice, want)
		}
	}
}

func TestPrepareStateForceStartsOver(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "TARGET=prod\nID=42\nEXTRA=x\n")
	rs, err := prepareState(stateOpts{path: state, from: sb.template, force: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, state) != readFile(t, sb.template) {
		t.Fatalf("--force did not copy the template: %q", readFile(t, state))
	}
	if !strings.HasPrefix(rs.notice, "started over") {
		t.Errorf("notice = %q", rs.notice)
	}
}

func TestPrepareStateErrors(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")

	if _, err := prepareState(stateOpts{path: state}, nil); err == nil ||
		!strings.Contains(err.Error(), "does not exist — pass --from-state TEMPLATE to create it") {
		t.Errorf("missing state file and no template: %v", err)
	}
	if exists(state) {
		t.Error("the state file was created")
	}
	if _, err := prepareState(stateOpts{path: state, from: filepath.Join(sb.dir, "nope.env")}, nil); err == nil ||
		!strings.Contains(err.Error(), "template") {
		t.Errorf("missing template: %v", err)
	}
	if exists(state) {
		t.Error("the state file was created from a missing template")
	}
	writeFile(t, state, "ID=1\nnot a line\n")
	if _, err := prepareState(stateOpts{path: state}, nil); err == nil || !strings.Contains(err.Error(), "today.env:2") {
		t.Errorf("a broken state file: %v", err)
	}
}

// --- --set with a state file ---

func TestPrepareStateSetUpdatesAnExistingVariableInPlace(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	rs, err := prepareState(stateOpts{path: state, from: sb.template}, setList{{"TARGET", "prod"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, state), "# Deploy\nTARGET=prod  # where\nID=\n"; got != want {
		t.Fatalf("state file = %q, want %q", got, want)
	}
	if v, _ := rs.file.Get("TARGET"); v != "prod" {
		t.Errorf("TARGET = %q", v)
	}
}

func TestPrepareStateSetAppendsANewVariable(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	rs, err := prepareState(stateOpts{path: state, from: sb.template}, setList{{"JOB", "nightly build"}, {"EMPTY", ""}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, state), "# Deploy\nTARGET=staging  # where\nID=\nJOB=nightly build\nEMPTY=\n"; got != want {
		t.Fatalf("state file = %q, want %q", got, want)
	}
	if v, ok := rs.file.Get("JOB"); !ok || v != "nightly build" {
		t.Errorf("JOB = %q, %v", v, ok)
	}
}

func TestPrepareStateSetLastValueWins(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	if _, err := prepareState(stateOpts{path: state, from: sb.template}, setList{{"TARGET", "a"}, {"TARGET", "b"}}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, state); !strings.Contains(got, "TARGET=b  # where") || strings.Contains(got, "TARGET=a") {
		t.Fatalf("state file = %q", got)
	}
}

func TestPrepareStateSetOnAContinuedRunOverwritesTheStoredValue(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "TARGET=prod\nID=42\n")
	if _, err := prepareState(stateOpts{path: state, from: sb.template}, setList{{"ID", "99"}}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, state); got != "TARGET=prod\nID=99\n" {
		t.Fatalf("state file = %q", got)
	}
}

func TestPrepareStateSetWithAwkwardValues(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	sets := setList{
		{"TARGET", "has # hash"}, {"NEW1", "two\nlines"}, {"NEW2", " padded "}, {"NEW3", `say "hi"`}, {"NEW4", "日本語"},
	}
	rs, err := prepareState(stateOpts{path: state, from: sb.template}, sets)
	if err != nil {
		t.Fatal(err)
	}
	again, err := statefile.Read(state)
	if err != nil {
		t.Fatalf("the written file does not read back: %v\n%s", err, readFile(t, state))
	}
	for _, e := range sets {
		if got, _ := again.Get(e.key); got != e.val {
			t.Errorf("%s reads back as %q, want %q", e.key, got, e.val)
		}
		if got, _ := rs.file.Get(e.key); got != e.val {
			t.Errorf("%s in memory is %q, want %q", e.key, got, e.val)
		}
	}
}

func TestPrepareStateSetThatChangesNothingLeavesTheFileAlone(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "TARGET   =   staging   # c\n")
	before := readFile(t, state)
	if _, err := prepareState(stateOpts{path: state}, setList{{"TARGET", "staging"}}); err != nil {
		t.Fatal(err)
	}
	if readFile(t, state) != before {
		t.Fatalf("file rewritten: %q", readFile(t, state))
	}
}

func TestSetWithoutAStateFileWritesNothing(t *testing.T) {
	sb := stateSandbox(t)
	before, _ := os.ReadDir(sb.dir)
	if rs, err := prepareState(stateOpts{}, setList{{"A", "1"}}); rs != nil || err != nil {
		t.Fatalf("got %+v, %v", rs, err)
	}
	after, _ := os.ReadDir(sb.dir)
	if len(after) != len(before) {
		t.Fatal("files appeared")
	}
}

// --- the command ---

// A launch that cannot start (no terminal here) must create nothing: the
// state file is only prepared once the viewer can actually open.
func TestOpenWithoutATerminalCreatesNoStateFile(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "runs", "today.env")
	_, errOut, code := runCaptured(t, sb.doc, "--state", state, "--from-state", sb.template, "--set", "ID=1")
	if code != 2 || !strings.Contains(errOut, needsTerminal) {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if exists(state) || exists(filepath.Dir(state)) {
		t.Fatal("a state file or its folder was created before the viewer opened")
	}
}

func TestOpenUsageErrors(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	for name, args := range map[string][]string{
		"from-state without state": {sb.doc, "--from-state", sb.template},
		"force without state":      {sb.doc, "--force"},
		"state twice":              {sb.doc, "--state", state, "--state", state},
		"state without a value":    {sb.doc, "--state"},
		"two documents":            {sb.doc, sb.doc, "--state", state},
	} {
		_, errOut, code := runCaptured(t, args...)
		if code != 2 || strings.Contains(errOut, needsTerminal) {
			t.Errorf("%s: exit %d, stderr %q; want a usage error before the viewer", name, code, errOut)
		}
	}
}

func TestStateFlagsMayPrecedeTheDocument(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	for _, args := range [][]string{
		{"--state", state, "--from-state", sb.template, sb.doc},
		{"--state=" + state, "--force", "--from-state=" + sb.template, sb.doc},
		{sb.doc, "--no-session", "--state", state, "--from-state", sb.template},
	} {
		_, errOut, code := runCaptured(t, args...)
		if code != 2 || !strings.Contains(errOut, needsTerminal) {
			t.Errorf("%v: exit %d, stderr %q; want to reach the terminal check", args, code, errOut)
		}
	}
}

func TestOpenWithMissingStateFileExplainsTheFix(t *testing.T) {
	// Reaching prepareState needs a terminal, so check it through the helper
	// the command uses and the usage text it prints.
	sb := stateSandbox(t)
	_, err := prepareState(stateOpts{path: filepath.Join(sb.dir, "none.env")}, nil)
	if err == nil || !strings.Contains(err.Error(), "--from-state") {
		t.Fatalf("err = %v", err)
	}
}

// --- exmd state ---

func TestStateCommandShowsValuesAndWhereTheyCameFrom(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "TARGET=prod\nID=42\n")
	t.Setenv("TARGET", "from-shell")
	writeFile(t, filepath.Join(sb.dir, ".env"), "ID=from-dotenv\nOTHER=1\n")

	out, errOut, code := runCaptured(t, "state", sb.doc, "--state", state, "--set", "NEW=x", "--set", "ID=99")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	rows := map[string][]string{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 3 && f[0] != "NAME" {
			rows[f[0]] = f
		}
	}
	if got := rows["TARGET"]; len(got) < 4 || got[1] != "prod" || got[2] != "state" || got[3] != "file" {
		t.Errorf("TARGET row = %v\n%s", got, out)
	}
	if got := rows["ID"]; len(got) < 3 || got[1] != "99" || got[2] != "--set" {
		t.Errorf("ID row = %v (a --set beats the state file)\n%s", got, out)
	}
	if got := rows["NEW"]; len(got) < 3 || got[1] != "x" || got[2] != "--set" {
		t.Errorf("NEW row = %v", got)
	}
	// The REPLACES column says which other sources this value hides.
	if !strings.Contains(out, "shell") || !strings.Contains(out, ".env") {
		t.Errorf("the REPLACES column should name the shell and .env:\n%s", out)
	}
	if !strings.Contains(out, "3 variable(s)") {
		t.Errorf("missing the summary:\n%s", out)
	}
	if readFile(t, state) != "TARGET=prod\nID=42\n" {
		t.Error("exmd state changed the file")
	}
}

func TestStateCommandReadsTheTemplateWhenTheFileIsNew(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "runs", "today.env")
	out, errOut, code := runCaptured(t, "state", sb.doc, "--state", state, "--from-state", sb.template)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "staging") || !strings.Contains(out, "template") {
		t.Errorf("template values and source missing:\n%s", out)
	}
	if exists(state) || exists(filepath.Dir(state)) {
		t.Fatal("exmd state created the state file")
	}
}

func TestStateCommandPrefersAnExistingFileOverTheTemplate(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "TARGET=prod\n")
	out, _, code := runCaptured(t, "state", sb.doc, "--state", state, "--from-state", sb.template)
	if code != 0 || !strings.Contains(out, "prod") || strings.Contains(out, "staging") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestStateCommandErrors(t *testing.T) {
	sb := stateSandbox(t)
	missing := filepath.Join(sb.dir, "none.env")
	broken := filepath.Join(sb.dir, "broken.env")
	writeFile(t, broken, "A=1\nA=2\n")
	for name, args := range map[string][]string{
		"missing, no template": {"state", sb.doc, "--state", missing},
		"broken state file":    {"state", sb.doc, "--state", broken},
		"missing template":     {"state", sb.doc, "--state", missing, "--from-state", missing},
		"force":                {"state", sb.doc, "--state", missing, "--from-state", sb.template, "--force"},
		"missing document":     {"state", filepath.Join(sb.dir, "none.md")},
		"from-state alone":     {"state", sb.doc, "--from-state", sb.template},
	} {
		_, errOut, code := runCaptured(t, args...)
		if code != 2 {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut)
		}
	}
}

func TestStateCommandWithNothingToShow(t *testing.T) {
	sb := stateSandbox(t)
	out, _, code := runCaptured(t, "state", sb.doc)
	if code != 0 || !strings.Contains(out, "no variables") || !strings.Contains(out, "--state") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	empty := filepath.Join(sb.dir, "empty.env")
	writeFile(t, empty, "# nothing yet\n")
	out, _, code = runCaptured(t, "state", sb.doc, "--state", empty)
	if code != 0 || !strings.Contains(out, "no variables") || strings.Contains(out, "give --state") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestStateCommandShowsEmptyAndMultilineValues(t *testing.T) {
	sb := stateSandbox(t)
	state := filepath.Join(sb.dir, "today.env")
	writeFile(t, state, "EMPTY=\nMULTI=\"a\\nb\"\n")
	out, _, _ := runCaptured(t, "state", sb.doc, "--state", state)
	if !strings.Contains(out, "(empty)") || !strings.Contains(out, "a⏎b") {
		t.Errorf("output:\n%s", out)
	}
}

// --- exmd check on state files ---

func TestCheckValidatesAStateFile(t *testing.T) {
	sb := stateSandbox(t)
	out, _, code := runCaptured(t, "check", sb.template)
	if code != 0 || !strings.Contains(out, "no issues") || !strings.Contains(out, "2 variable(s)") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	// Any name works for a state file, as long as it is not a document.
	for _, name := range []string{"deploy.state", ".env", "run"} {
		p := filepath.Join(sb.dir, name)
		writeFile(t, p, "A=1\n")
		if _, _, code := runCaptured(t, "check", p); code != 0 {
			t.Errorf("check %s: exit %d", name, code)
		}
	}
}

func TestCheckReportsEveryProblemInAStateFile(t *testing.T) {
	sb := stateSandbox(t)
	bad := filepath.Join(sb.dir, "bad.env")
	writeFile(t, bad, "A=1\nnot a line\nA=2\nPATH=/bin\n1X=y\nPWD=/x\nSECRET=\"hunter2\n")
	out, _, code := runCaptured(t, "check", bad)
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{":2:", ":3:", ":4:", ":5:", ":6:", ":7:", "already set on line 1", "PATH cannot be a state variable", "set by the shell", "6 error(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "hunter2") {
		t.Errorf("a value leaked:\n%s", out)
	}
}

func TestCheckStateFileMissing(t *testing.T) {
	sb := stateSandbox(t)
	_, errOut, code := runCaptured(t, "check", filepath.Join(sb.dir, "none.env"))
	if code != 2 || !strings.Contains(errOut, "does not exist") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestCheckADocumentAndItsStateFile(t *testing.T) {
	sb := stateSandbox(t)
	good := filepath.Join(sb.dir, "good.env")
	bad := filepath.Join(sb.dir, "bad.env")
	writeFile(t, good, "A=1\n")
	writeFile(t, bad, "A=1\nA=2\n")

	out, _, code := runCaptured(t, "check", sb.doc, "--state", good)
	if code != 0 || !strings.Contains(out, "1 executable block(s)") || !strings.Contains(out, "1 variable(s)") {
		t.Errorf("good pair: exit %d\n%s", code, out)
	}
	if _, _, code := runCaptured(t, "check", sb.doc, "--state", bad); code != 2 {
		t.Errorf("a bad state file next to a good document: exit %d, want 2", code)
	}
	// Both are reported even when the document is the broken one.
	brokenDoc := filepath.Join(sb.dir, "broken.md")
	writeFile(t, brokenDoc, "```ruby exec\nputs 1\n```\n")
	out, _, code = runCaptured(t, "check", brokenDoc, "--state", bad)
	if code != 2 || !strings.Contains(out, "no adapter for language `ruby`") || !strings.Contains(out, "already set") {
		t.Errorf("both problems should be reported: exit %d\n%s", code, out)
	}
}

func TestCheckStateFlagMisuse(t *testing.T) {
	sb := stateSandbox(t)
	for name, args := range map[string][]string{
		"--state with a state file":  {"check", sb.template, "--state", sb.template},
		"--from-state":               {"check", sb.doc, "--state", sb.template, "--from-state", sb.template},
		"--force":                    {"check", sb.doc, "--state", sb.template, "--force"},
		"nothing to check":           {"check"},
		"two files":                  {"check", sb.doc, sb.template},
		"--state without a document": {"check", "--state", sb.template},
	} {
		if _, _, code := runCaptured(t, args...); code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
}

func TestCheckHasNoSideEffects(t *testing.T) {
	sb := stateSandbox(t)
	before := readFile(t, sb.template)
	runCaptured(t, "check", sb.template)
	runCaptured(t, "check", sb.doc, "--state", sb.template)
	if readFile(t, sb.template) != before {
		t.Fatal("check changed the file")
	}
}

// --- sessions are per state file ---

func TestResumeFindsTheSessionOfTheStateFile(t *testing.T) {
	sb := stateSandbox(t)
	a, b := filepath.Join(sb.dir, "a.env"), filepath.Join(sb.dir, "b.env")
	writeFile(t, a, "ID=\n")
	writeFile(t, b, "ID=\n")
	res := mustLoad(t, sb.doc)
	for _, state := range []string{a, ""} {
		s, err := session.New(res, state)
		if err != nil {
			t.Fatal(err)
		}
		if err := session.Save(s); err != nil {
			t.Fatal(err)
		}
	}

	// a.env and no state file have sessions; b.env has none.
	for _, tc := range []struct {
		state string
		want  string // a message in stderr
	}{
		{a, needsTerminal},
		{"", needsTerminal},
		{b, "no saved session"},
	} {
		args := []string{sb.doc, "--resume"}
		if tc.state != "" {
			args = append(args, "--state", tc.state)
		}
		_, errOut, code := runCaptured(t, args...)
		if code != 2 || !strings.Contains(errOut, tc.want) {
			t.Errorf("state %q: exit %d, stderr %q; want %q", tc.state, code, errOut, tc.want)
		}
	}
	// The hint names the command that would start such a session.
	_, errOut, _ := runCaptured(t, sb.doc, "--resume", "--state", b)
	if !strings.Contains(errOut, "--state "+b) {
		t.Errorf("the hint should repeat --state: %q", errOut)
	}
}

func TestResumeClearIsPerStateFile(t *testing.T) {
	sb := stateSandbox(t)
	a := filepath.Join(sb.dir, "a.env")
	writeFile(t, a, "ID=\n")
	res := mustLoad(t, sb.doc)
	for _, state := range []string{a, ""} {
		s, _ := session.New(res, state)
		if err := session.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, code := runCaptured(t, sb.doc, "--resume", "--clear", "--state", a); code != 0 {
		t.Fatalf("clear exit %d", code)
	}
	if s, _ := session.Load(sb.doc, a); s != nil {
		t.Error("the state file's session survived --clear")
	}
	if s, _ := session.Load(sb.doc, ""); s == nil {
		t.Error("--clear --state removed the session that has no state file")
	}
}

func TestResumeListShowsTheStateFile(t *testing.T) {
	sb := stateSandbox(t)
	a := filepath.Join(sb.dir, "a.env")
	writeFile(t, a, "ID=\n")
	res := mustLoad(t, sb.doc)
	for _, state := range []string{a, ""} {
		s, _ := session.New(res, state)
		if err := session.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	out, _, code := runCaptured(t, "--resume", "--list")
	if code != 0 || !strings.Contains(out, "STATE FILE") || !strings.Contains(out, a) {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if n := strings.Count(out, sb.doc); n != 2 {
		t.Errorf("the document should be listed once per state file, got %d:\n%s", n, out)
	}
}

func TestResumeCommandQuotesOnlyWhenNeeded(t *testing.T) {
	for _, tc := range []struct{ doc, state, want string }{
		{"doc.md", "", "exmd doc.md --resume"},
		{"dir/doc.md", "runs/today.env", "exmd dir/doc.md --state runs/today.env --resume"},
		{"my doc.md", "my runs/a.env", "exmd 'my doc.md' --state 'my runs/a.env' --resume"},
		{"it's.md", "", `exmd 'it'\''s.md' --resume`},
	} {
		if got := resumeCommand(tc.doc, tc.state); got != tc.want {
			t.Errorf("resumeCommand(%q, %q) = %q, want %q", tc.doc, tc.state, got, tc.want)
		}
	}
}

func TestUsageDescribesStateFiles(t *testing.T) {
	for _, want := range []string{"--state FILE", "--from-state TEMPLATE", "--force", "exmd state DOC", "exmd check FILE.env", "unset"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage is missing %q", want)
		}
	}
	for _, gone := range []string{"globals", "SPEC.md", "spec v1", "frontmatter", "runbook"} {
		if strings.Contains(usage, gone) {
			t.Errorf("usage still mentions %q", gone)
		}
	}
	if !strings.Contains(resumeUsage, "--state FILE") {
		t.Error("resume usage does not mention --state")
	}
}

func TestVersionHasNoSpecVersion(t *testing.T) {
	out, _, code := runCaptured(t, "version")
	if code != 0 || !strings.HasPrefix(out, "exmd version ") || strings.Contains(out, "spec") {
		t.Fatalf("exit %d: %q", code, out)
	}
}
