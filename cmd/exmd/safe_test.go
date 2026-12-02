package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/session"
)

// runCaptured runs the CLI with stdout and stderr captured.
func runCaptured(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	var outBuf, errBuf bytes.Buffer
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(&outBuf, outR); done <- struct{}{} }()
	go func() { _, _ = io.Copy(&errBuf, errR); done <- struct{}{} }()

	code = run(args)

	os.Stdout, os.Stderr = oldOut, oldErr
	outW.Close()
	errW.Close()
	<-done
	<-done
	return outBuf.String(), errBuf.String(), code
}

var cliSGR = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// assertNoControl fails when anything but SGR styling, newlines and tabs
// reaches the terminal.
func assertNoControl(t *testing.T, label, s string) {
	t.Helper()
	for _, r := range cliSGR.ReplaceAllString(s, "") {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Fatalf("%s: control %U reached the terminal:\n%q", label, r, s)
		}
	}
}

// TestCLINeutralizesDocumentControlCharacters checks every headless verb
// against a document and a state file that carry escape sequences.
func TestCLINeutralizesDocumentControlCharacters(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	src := "---\ntitle: \"T\\e]0;x\\a\"\n---\n" +
		"# Head \x1b]0;title\x07\n\n" +
		"```bash exec\n@scr\x1b[1mipt.sh\n```\n\n" +
		"```bash exec bad\x1b[2Jattr\necho hi\n```\n"
	path := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	// A document that loads cleanly, so print goes on to draw its heading.
	clean := filepath.Join(dir, "clean.md")
	if err := os.WriteFile(clean, []byte("# Head \x1b]0;title\x07\n\ntext \x1b[2Jhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "run.env")
	if err := os.WriteFile(statePath, []byte("EVIL=x\x1b]52;c;aGk=\x07y\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"check", path},
		{"check", path, "--state", statePath},
		{"list", path},
		{"state", path, "--state", statePath},
		{"state", path, "--set", "EVIL=y\x1b]52;c;aGk=\x07"},
		{"print", path, "--width", "60"},
		{"print", clean, "--width", "60"},
	} {
		out, errOut, _ := runCaptured(t, args...)
		label := strings.Join(args[:1], " ")
		assertNoControl(t, label+" stdout", out)
		assertNoControl(t, label+" stderr", errOut)
		// check and print strip or report escapes in their own way; list and
		// state show them, made visible.
		if (args[0] == "list" || args[0] == "state") && !strings.Contains(out+errOut, "^[") {
			t.Errorf("%s: expected a visible ^[ marker, got:\n%s%s", label, out, errOut)
		}
	}
}

// TestOpenAndResumeRunPreflight: the viewer and --resume refuse a document
// whose script or interpreter is missing before anything can run, with the
// same diagnostics as `exmd check`.
func TestOpenAndResumeRunPreflight(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.md")
	src := "# T\n\n```ruby exec\nputs 1\n```\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{path}, {path, "--resume"}} {
		if len(args) == 2 {
			// A saved session must exist for --resume to reach the document.
			snap := &session.Snapshot{Version: session.FormatVersion, DocPath: path, BlockSel: -1}
			if err := session.Save(snap); err != nil {
				t.Fatal(err)
			}
		}
		out, errOut, code := runCaptured(t, args...)
		if code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
		if !strings.Contains(out+errOut, "no adapter for language `ruby`") {
			t.Errorf("%v: missing pre-flight diagnostic:\n%s%s", args, out, errOut)
		}
	}
}

// TestCLIFlagHandling pins small command-line behaviours: verbs answer
// --help, --resume does not take over a verb, and --no-session is accepted.
func TestCLIFlagHandling(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, verb := range []string{"check", "list"} {
		out, _, code := runCaptured(t, verb, "--help")
		if code != 0 || !strings.Contains(out, "usage: exmd "+verb) {
			t.Errorf("%s --help: exit %d, out %q", verb, code, out)
		}
	}

	_, errOut, code := runCaptured(t, "check", demo, "--resume")
	if code != 2 || !strings.Contains(errOut, "usage: exmd check") {
		t.Errorf("check DOC --resume: exit %d, stderr %q; want check's usage error", code, errOut)
	}

	for _, args := range [][]string{{demo, "--no-session"}, {"--no-session", demo, "--set", "JOB_NAME=x"}} {
		_, errOut, code = runCaptured(t, args...)
		if code != 2 || !strings.Contains(errOut, "needs an interactive terminal") {
			t.Errorf("%v: exit %d, stderr %q; want to reach the terminal check", args, code, errOut)
		}
	}
}

// TestListShowsAttributes: `exmd list` shows each block's attributes as
// written on its fence.
func TestListShowsAttributes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	src := "```bash exec tail=6 title=\"Deploy it\"\necho hi\n```\n\n```python exec\nprint(1)\n```\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code := runCaptured(t, "list", path)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"ATTRIBUTES", `tail=6 title="Deploy it"`, "—"} {
		if !strings.Contains(out, want) {
			t.Errorf("list output missing %q:\n%s", want, out)
		}
	}
}
