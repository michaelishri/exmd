package exec

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
)

// runIndexed runs one block and returns its captured stdout.
func runIndexed(t *testing.T, s *Session, index int) string {
	t.Helper()
	var out strings.Builder
	res := s.RunBlock(context.Background(), index, func(ev Event) {
		if ev.Kind == EventOutput && ev.Stream == StreamStdout {
			out.Write(ev.Data)
		}
	})
	if res.Done {
		t.Fatalf("block %d did not run", index)
	}
	return out.String()
}

func loadFlow(t *testing.T) *doc.Document {
	t.Helper()
	res, err := doc.Load(filepath.Join("testdata", "flow.md"))
	if err != nil {
		t.Fatal(err)
	}
	res.Preflight()
	if res.HasErrors() {
		t.Fatalf("fixture errors: %v", res.Diagnostics)
	}
	return res.Doc
}

// A resumed session starts at the saved cursor with the variables it is
// given: they come from the state file, never from the saved run.
func TestNewSessionAtStartsAtTheCursorWithTheGivenVars(t *testing.T) {
	d := loadFlow(t)
	first, err := NewSession(d, Options{Vars: flowVars})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	out := runIndexed(t, first, 0)
	if !strings.Contains(out, "hello from block 1") {
		t.Fatalf("block 1 output: %q", out)
	}
	if first.Next() != 1 {
		t.Fatalf("cursor after block 1 = %d", first.Next())
	}
	vars := first.Vars()
	if vars["GREETING"] != "hello world" {
		t.Fatalf("harvested variable missing: %+v", vars)
	}

	restored, err := NewSessionAt(d, Options{Vars: vars}, first.Next())
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	defer restored.Close()
	if restored.Next() != 1 || restored.Remaining() != len(d.Blocks)-1 {
		t.Fatalf("restored cursor lost: Next %d, Remaining %d", restored.Next(), restored.Remaining())
	}
	out = runIndexed(t, restored, restored.Next())
	if !strings.Contains(out, "[hello world]") {
		t.Fatalf("restored session did not start with the variable: %q", out)
	}
	if !strings.Contains(out, "[absent]") {
		t.Fatalf("an unexported shell variable leaked across the restore: %q", out)
	}
}

func TestNewSessionAtDoesNotRepeatTheInitialSnapshot(t *testing.T) {
	d := loadFlow(t)
	s, err := NewSessionAt(d, Options{Vars: flowVars}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var snapshots int
	s.RunNext(context.Background(), func(ev Event) {
		if ev.Kind == EventVars {
			snapshots++
		}
	})
	if snapshots != 1 {
		t.Fatalf("snapshots = %d, want only the post-harvest one", snapshots)
	}
}

func TestNewSessionAtRejectsACursorOutsideTheDocument(t *testing.T) {
	d := loadFlow(t)
	for _, next := range []int{-1, len(d.Blocks) + 1, 99} {
		s, err := NewSessionAt(d, Options{}, next)
		if err == nil {
			s.Close()
			t.Fatalf("cursor %d accepted", next)
		}
	}
	// The end of the document is a valid place to be: everything has run.
	s, err := NewSessionAt(d, Options{}, len(d.Blocks))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Remaining() != 0 {
		t.Fatalf("Remaining = %d", s.Remaining())
	}
}

// An unset leaves the name set to an empty string: the state file keeps its
// line, and later blocks see the variable empty rather than gone.
func TestUnsetLeavesTheVariableEmpty(t *testing.T) {
	d := loadFlow(t)
	s, err := NewSession(d, Options{Vars: flowVars})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 3; i++ {
		runIndexed(t, s, i)
	}
	if v, ok := s.Vars()["GREETING"]; !ok || v != "" {
		t.Fatalf("GREETING after unset = %q, present %v", v, ok)
	}
	out := runIndexed(t, s, 3)
	if !strings.Contains(out, "[absent]") {
		t.Fatalf("an emptied variable reads as set: %q", out)
	}
}

func TestUnsetFromPythonLeavesTheVariableEmpty(t *testing.T) {
	src := "```python exec\nimport os\ndel os.environ['A']\n```\n\n```bash exec\necho \"[${A-gone}]\"\n```\n"
	r, out, _ := runSourceVars(t, src, nil, map[string]string{"A": "set"})
	if r.Failed != nil {
		t.Fatalf("failed: %+v", r.Failed)
	}
	if v, ok := r.Vars["A"]; !ok || v != "" {
		t.Fatalf("A = %q, present %v", v, ok)
	}
	if out != "[]\n" {
		t.Fatalf("a later block saw %q, want the variable set but empty", out)
	}
}

func TestFreshSessionStartsWithItsVars(t *testing.T) {
	d := loadFlow(t)
	s, err := NewSession(d, Options{Vars: flowVars})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.Vars()["DECLARED_CHECK"]; got != "declared default" {
		t.Fatalf("starting value = %q", got)
	}
	if s.Remaining() != len(d.Blocks) {
		t.Fatal("a fresh session changed the block cursor")
	}
}

func TestVarsAreCopiedNotShared(t *testing.T) {
	d := loadFlow(t)
	in := map[string]string{"GREETING": "x"}
	s, err := NewSession(d, Options{Vars: in})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	in["GREETING"] = "changed by the caller"
	if got := s.Vars()["GREETING"]; got != "x" {
		t.Fatalf("the session shares the caller's map: %q", got)
	}
	s.Vars()["GREETING"] = "changed by a snapshot reader"
	if got := s.Vars()["GREETING"]; got != "x" {
		t.Fatalf("Vars returns the live map: %q", got)
	}
}

// With no variables at all every export is ignored with a warning, which is
// what running without a state file means.
func TestNoVarsMeansEveryExportIsIgnored(t *testing.T) {
	r, out, _ := runSource(t, "```bash exec\nexport X=1\n```\n\n```bash exec\necho \"[${X-unset}]\"\n```\n", nil)
	if out != "[unset]\n" {
		t.Fatalf("out = %q", out)
	}
	if !hasWarning(r, "exported X is not in the state file (ignored)") {
		t.Fatalf("warnings = %v", r.Warnings)
	}
	if len(r.Vars) != 0 {
		t.Fatalf("vars = %v", r.Vars)
	}
}

// PWD, OLDPWD, SHLVL and _ are the shell's own: they never count as exports,
// and so never warn.
func TestShellVariablesNeverWarn(t *testing.T) {
	r, _, _ := runSource(t, "```bash exec\ncd / && cd /tmp\n```\n", nil)
	if len(r.Warnings) != 0 {
		t.Fatalf("warnings = %v", r.Warnings)
	}
}

// A variable of the run replaces the host environment's for the whole run.
func TestVarsMaskTheHostEnvironment(t *testing.T) {
	r, out, _ := runSourceHost(t, "```bash exec\necho \"[$MINE] [$OTHER]\"\n```\n",
		[]string{"MINE=from-host", "OTHER=from-host", "PATH=/usr/bin:/bin"}, map[string]string{"MINE": "from-state"})
	if r.Failed != nil {
		t.Fatal("failed")
	}
	if out != "[from-state] [from-host]\n" {
		t.Fatalf("out = %q", out)
	}
}
