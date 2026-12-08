package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/session"
)

// TestResumeWithoutSessions: nothing saved, nothing to pick.
func TestResumeWithoutSessions(t *testing.T) {
	stateSandbox(t)
	out, _, code := runCaptured(t, "resume")
	if code != 0 || !strings.Contains(out, "no saved sessions") {
		t.Fatalf("exit %d, out %q", code, out)
	}
}

// TestResumeTakesNoArguments: the sessions on disk are the list, so a
// document or a flag is a usage error.
func TestResumeTakesNoArguments(t *testing.T) {
	sb := stateSandbox(t)
	for _, args := range [][]string{
		{"resume", sb.doc},
		{"resume", "--state", sb.template},
		{"resume", "--no-session"},
	} {
		_, errOut, code := runCaptured(t, args...)
		if code != 2 || !strings.Contains(errOut, "usage: exmd resume") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

func TestResumeHelp(t *testing.T) {
	stateSandbox(t)
	out, _, code := runCaptured(t, "resume", "--help")
	if code != 0 || !strings.Contains(out, "usage: exmd resume") {
		t.Fatalf("exit %d, out %q", code, out)
	}
}

// TestResumeTableWithoutATerminal: a pipe gets the same rows as a table and
// nothing is opened.
func TestResumeTableWithoutATerminal(t *testing.T) {
	sb := stateSandbox(t)
	a := filepath.Join(sb.dir, "a.env")
	writeFile(t, a, "ID=\n")
	saveSessionFor(t, sb.doc, a)
	saveSessionFor(t, sb.doc, "")

	out, errOut, code := runCaptured(t, "resume")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"COMMAND", "SAVED", "DETAILS", "exmd " + sb.doc, "--state " + a} {
		if !strings.Contains(out, want) {
			t.Errorf("the table is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "needs an interactive terminal") {
		t.Error("the table path complained about the terminal")
	}
}

// TestResumeTableMarksWhatCannotBeOpened: a deleted document and an
// unreadable snapshot are listed with the reason, not hidden.
func TestResumeTableMarksWhatCannotBeOpened(t *testing.T) {
	sb := stateSandbox(t)
	gone := filepath.Join(sb.dir, "gone.md")
	writeFile(t, gone, "# G\n\n```bash exec\necho g\n```\n")
	saveSessionFor(t, gone, "")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	dir, _ := session.Dir()
	if err := os.WriteFile(filepath.Join(dir, "aaa-corrupt.yaml"), []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}

	out, _, code := runCaptured(t, "resume")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"document no longer exists", "yaml:"} {
		if !strings.Contains(out, want) {
			t.Errorf("the table is missing %q:\n%s", want, out)
		}
	}
}

func TestSessionCommandQuotesAndShortensHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, tc := range []struct{ doc, state, want string }{
		{"doc.md", "", "exmd doc.md"},
		{filepath.Join(home, "work", "run.md"), filepath.Join(home, "runs", "a.env"),
			"exmd ~/work/run.md --state ~/runs/a.env"},
		{filepath.Join(home, "my docs", "run.md"), "", "exmd '~/my docs/run.md'"},
		{"/tmp/it's.md", "", `exmd '/tmp/it'\''s.md'`},
	} {
		if got := sessionCommand(tc.doc, tc.state); got != tc.want {
			t.Errorf("sessionCommand(%q, %q) = %q, want %q", tc.doc, tc.state, got, tc.want)
		}
	}
}

// TestSessionItemsCountsProgress: the row says how far the session got.
func TestSessionItemsCountsProgress(t *testing.T) {
	sb := stateSandbox(t)
	s, err := session.New(mustLoad(t, sb.doc), "")
	if err != nil {
		t.Fatal(err)
	}
	s.BlockSel = 0
	s.Blocks = []session.BlockSnapshot{
		{Index: 0, Lines: []string{"one"}, Done: true},
		{Index: 1, Done: true},
	}
	if err := session.Save(s); err != nil {
		t.Fatal(err)
	}
	items, snaps, err := sessionItems()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || snaps[items[0].File] == nil {
		t.Fatalf("items = %d, snapshot for the row = %v", len(items), snaps[items[0].File])
		t.Fatalf("items = %d, want 1", len(items))
	}
	it := items[0]
	if it.WithOutput != 1 || it.Cursor != 1 || it.Problem != "" {
		t.Fatalf("item = %+v, want one block with output, cursor at block 1, no problem", it)
	}
	if !strings.HasPrefix(it.Command, "exmd ") {
		t.Fatalf("command = %q", it.Command)
	}
}

func TestMissingOnlyForPathsKnownToBeGone(t *testing.T) {
	sb := stateSandbox(t)
	if missing(sb.doc) {
		t.Error("an existing document reported missing")
	}
	if !missing(filepath.Join(sb.dir, "nope.md")) {
		t.Error("a deleted document did not report missing")
	}
}

// An unreadable snapshot has no saved time: the table says so instead of
// printing the zero date, and the reason does not repeat the file name.
func TestResumeTableForAnUnreadableSnapshot(t *testing.T) {
	stateSandbox(t)
	dir, _ := session.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code := runCaptured(t, "resume")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(out, "0001") {
		t.Fatalf("the zero date is printed:\n%s", out)
	}
	if !strings.Contains(out, "—") {
		t.Fatalf("no placeholder for the unknown time:\n%s", out)
	}
	if n := strings.Count(out, "bad.yaml"); n != 1 {
		t.Fatalf("the file name appears %d times, want once:\n%s", n, out)
	}
}

// TestSessionItemsKeepTheRealFile: what identifies a session is the path on
// disk, whatever is drawn.
func TestSessionItemsKeepTheRealFile(t *testing.T) {
	sb := stateSandbox(t)
	file := saveSessionFor(t, sb.doc, "")
	items, snaps, err := sessionItems()
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %d, %v", len(items), err)
	}
	if items[0].File != file {
		t.Fatalf("File = %q, want %q", items[0].File, file)
	}
	if snaps[file] == nil {
		t.Fatal("no snapshot is kept for the real file")
	}
}

func TestPrepareResumeRefusesWhatCannotBeOpened(t *testing.T) {
	sb := stateSandbox(t)

	if _, code, err := prepareResume(nil); err == nil || code != 2 {
		t.Fatalf("nil snapshot: %v, %d", err, code)
	}

	// A state file that is gone is refused before anything is written.
	state := filepath.Join(sb.dir, "gone.env")
	s, err := session.New(mustLoad(t, sb.doc), state)
	if err != nil {
		t.Fatal(err)
	}
	_, code, err := prepareResume(s)
	if err == nil || code != 2 || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("missing state file: %v, %d", err, code)
	}
	if exists(state) {
		t.Fatal("the state file was created")
	}

	// A snapshot of another document no longer validates.
	other := filepath.Join(sb.dir, "other.md")
	writeFile(t, other, "# O\n\n```bash exec\necho o\n```\n")
	foreign, _ := session.New(mustLoad(t, other), "")
	foreign.Version = 2
	if _, code, err := prepareResume(foreign); err == nil || code != 2 {
		t.Fatalf("unusable snapshot: %v, %d", err, code)
	}
}

func TestPrepareResumeReturnsTheDocument(t *testing.T) {
	sb := stateSandbox(t)
	s, err := session.New(mustLoad(t, sb.doc), sb.template)
	if err != nil {
		t.Fatal(err)
	}
	res, code, err := prepareResume(s)
	if err != nil || code != 0 || res == nil {
		t.Fatalf("res %v, code %d, err %v", res, code, err)
	}
	if res.Doc.Path != sb.doc {
		t.Fatalf("loaded %q, want %q", res.Doc.Path, sb.doc)
	}
}

// A document with errors is refused with its diagnostics and no error text
// of ours: the diagnostics were already printed.
func TestPrepareResumeReportsDocumentErrors(t *testing.T) {
	sb := stateSandbox(t)
	s, err := session.New(mustLoad(t, sb.doc), "")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, sb.doc, "# T\n\n```ruby exec\nputs 1\n```\n")
	res, code, err := prepareResume(s)
	if res != nil || code != 2 || err != nil {
		t.Fatalf("res %v, code %d, err %v; want nil, 2, nil", res, code, err)
	}
}
