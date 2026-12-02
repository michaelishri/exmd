package exec

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michaelishri/exmd/internal/doc"
)

// runDoc loads a testdata document and runs it with buffers for output and
// a collected event log.
func runDoc(t *testing.T, name string, tune func(*Options)) (*RunResult, *bytes.Buffer, *bytes.Buffer, []Event) {
	return runDocCtx(t, context.Background(), name, tune)
}

func runDocCtx(t *testing.T, ctx context.Context, name string, tune func(*Options)) (*RunResult, *bytes.Buffer, *bytes.Buffer, []Event) {
	t.Helper()
	res, err := doc.Load(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	res.Preflight()
	if res.HasErrors() {
		t.Fatalf("fixture has errors:\n%s", diagText(res))
	}

	var outBuf, errBuf bytes.Buffer
	var events []Event
	opts := Options{
		Stdout: &outBuf,
		Stderr: &errBuf,
		Events: func(ev Event) { events = append(events, ev) },
	}
	if tune != nil {
		tune(&opts)
	}

	result, err := Run(ctx, res.Doc, opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return result, &outBuf, &errBuf, events
}

func diagText(res *doc.Result) string {
	var sb strings.Builder
	for _, d := range res.Diagnostics {
		fmt.Fprintln(&sb, d.Message)
	}
	return sb.String()
}

// flowVars are the variables flow.md manages: the contents of its state file.
var flowVars = map[string]string{"GREETING": "", "DECLARED_CHECK": "declared default"}

func withVars(vars map[string]string) func(*Options) {
	return func(o *Options) { o.Vars = vars }
}

func TestBashExportFlow(t *testing.T) {
	result, out, _, events := runDoc(t, "flow.md", withVars(flowVars))

	if result.Failed != nil {
		t.Fatalf("unexpected failure: block %d status %d", result.Failed.Index, result.ExitStatus)
	}
	if result.BlocksRun != 4 {
		t.Fatalf("blocks run = %d, want 4", result.BlocksRun)
	}

	want := "hello from block 1\n[hello world]\n[absent]\n[absent]\n[absent]\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}

	foundWarning := false
	for _, w := range result.Warnings {
		if strings.Contains(w, "exported UNDECLARED is not in the state file (ignored)") {
			foundWarning = true
		}
	}
	if !foundWarning {
		t.Fatalf("missing warning for the export outside the state file: %v", result.Warnings)
	}
	// UNDECLARED must not have leaked into the variables.
	if _, leaked := result.Vars["UNDECLARED"]; leaked {
		t.Fatal("an export outside the state file leaked into the variables")
	}
	// The unset left GREETING in place, empty: the state file keeps the line.
	if v, ok := result.Vars["GREETING"]; !ok || v != "" {
		t.Fatalf("GREETING after unset = %q, present %v; want empty and present", v, ok)
	}

	// Events: 4 starts, 4 ends with status 0, at least one warning.
	var starts, ends int
	for _, ev := range events {
		switch ev.Kind {
		case EventBlockStart:
			starts++
		case EventBlockEnd:
			ends++
			if ev.Status != 0 {
				t.Fatalf("block %d ended with status %d", ev.Block.Index, ev.Status)
			}
		}
	}
	if starts != 4 || ends != 4 {
		t.Fatalf("events: %d starts, %d ends", starts, ends)
	}

	// Output must be attributable to its block: chunks are per-write,
	// so concatenate block 2's chunks before matching.
	var block2 strings.Builder
	for _, ev := range events {
		if ev.Kind == EventOutput && ev.Block.Index == 2 {
			block2.Write(ev.Data)
		}
	}
	if got := block2.String(); got != "[hello world]\n[absent]\n" {
		t.Fatalf("block 2 output = %q, want %q", got, "[hello world]\n[absent]\n")
	}
}

func TestMultilineHarvest(t *testing.T) {
	result, out, _, _ := runDoc(t, "multiline.md", withVars(map[string]string{"MULTI": ""}))
	if result.Failed != nil {
		t.Fatalf("unexpected failure: %v", result.ExitStatus)
	}
	want := "[p1\np2]\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}

func TestMasking(t *testing.T) {
	hostEnv := []string{"FROM_HOST=from-hostenv", "PATH=/usr/bin:/bin"}
	result, out, _, _ := runDoc(t, "masking.md", func(o *Options) {
		o.HostEnv = hostEnv
		o.Vars = map[string]string{"FROM_HOST": "from-default"}
	})
	if result.Failed != nil {
		t.Fatalf("unexpected failure: %v", result.ExitStatus)
	}
	want := "from-default\nchanged-by-block\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q (masking or harvest broken)", out.String(), want)
	}
}

func TestIsolation(t *testing.T) {
	result, out, _, _ := runDoc(t, "isolation.md", nil)
	if result.Failed != nil {
		t.Fatalf("unexpected failure: %v", result.ExitStatus)
	}
	// Block 2's pwd must be docdir — the `cd /` did not leak.
	dir := filepath.Join(mustPwd(t), "internal", "exec", "testdata")
	if !strings.HasSuffix(strings.TrimSpace(out.String()), filepath.Base(dir)) {
		t.Fatalf("pwd output = %q, want it to end in %q", out.String(), dir)
	}
}

func mustPwd(t *testing.T) string {
	t.Helper()
	wd, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(filepath.Dir(wd)) // package dir's parent is internal/
}

func TestFailureStopsAndStillHarvests(t *testing.T) {
	result, out, _, _ := runDoc(t, "fail.md", withVars(map[string]string{"BEFORE": ""}))

	if result.Failed == nil {
		t.Fatal("expected a failing block")
	}
	if result.Failed.Index != 2 || result.ExitStatus != 3 {
		t.Fatalf("failed = block %d status %d, want block 2 status 3", result.Failed.Index, result.ExitStatus)
	}
	if result.BlocksRun != 2 {
		t.Fatalf("blocks run = %d, want 2", result.BlocksRun)
	}
	if !strings.Contains(out.String(), "about to fail") {
		t.Fatalf("stdout missing pre-failure output: %q", out.String())
	}
	if strings.Contains(out.String(), "never runs") {
		t.Fatal("blocks ran after the failure")
	}
	// Harvest applies even on failure.
	if result.Vars["BEFORE"] != "survives" {
		t.Fatalf("harvest from failing block not applied: %v", result.Vars)
	}
}

func TestPythonExitCode(t *testing.T) {
	result, _, _, _ := runDoc(t, "pyexit.md", nil)
	if result.Failed == nil || result.Failed.Index != 1 || result.ExitStatus != 4 {
		t.Fatalf("failed = %+v status %d, want block 1 status 4", result.Failed, result.ExitStatus)
	}
	if result.BlocksRun != 1 {
		t.Fatalf("blocks run = %d, want 1", result.BlocksRun)
	}
}

func TestPythonAliasAndTraceback(t *testing.T) {
	result, _, errOut, _ := runDoc(t, "pyboom.md", nil)
	if result.Failed == nil || result.ExitStatus != 1 {
		t.Fatalf("failed = %+v status %d, want block 1 status 1", result.Failed, result.ExitStatus)
	}
	if !strings.Contains(errOut.String(), "RuntimeError: boom") {
		t.Fatalf("stderr missing traceback: %q", errOut.String())
	}
}

// TestCalledScripts: a block can call a script beside the document with
// plain code. `source` keeps the script's exports in the harness shell, and
// runpy.run_path keeps its os.environ writes in the block's process, so both
// are harvested like any other state change.
func TestCalledScripts(t *testing.T) {
	src := "```bash exec\nsource helper.sh\n```\n\n" +
		"```bash exec\necho \"[$SHVAL] [$PYVAL]\"\n```\n\n" +
		"```python exec\nimport runpy\nrunpy.run_path(\"helper.py\")\n```\n\n" +
		"```bash exec\necho \"[$PYVAL]\"\n```\n"
	files := map[string]string{
		"helper.sh": "export SHVAL=from-script\n",
		"helper.py": "import os\nos.environ[\"PYVAL\"] = \"py-changed\"\n",
	}
	result, out, errOut := runSourceVars(t, src, files, map[string]string{"SHVAL": "", "PYVAL": "pydefault"})
	if result.Failed != nil {
		t.Fatalf("unexpected failure: %v (stderr %q)", result.ExitStatus, errOut)
	}
	want := "[from-script] [pydefault]\n[py-changed]\n"
	if out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

// An `@path` body is ordinary code now, so the shell tries to run it as a
// command.
func TestAtPathBodyRunsAsCode(t *testing.T) {
	result, _, errOut := runSource(t,
		"```bash exec\n@helper.sh\n```\n", nil)
	if result.Failed == nil || result.ExitStatus != 127 {
		t.Fatalf("status = %d, want 127 (command not found)", result.ExitStatus)
	}
	if !strings.Contains(errOut, "command not found") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestStdinIsEmpty(t *testing.T) {
	result, out, _, _ := runDoc(t, "stdin.md", nil)
	if result.Failed != nil {
		t.Fatalf("unexpected failure: %v", result.ExitStatus)
	}
	if !strings.Contains(out.String(), "stdin was empty") {
		t.Fatalf("cat did not see an empty stdin: %q", out.String())
	}
}

func TestCancelInterruptsBlock(t *testing.T) {
	// The block sleeps for 5s; cancelling after 200ms must terminate the
	// process group quickly and stop the run there.
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(200*time.Millisecond, cancel)
	defer timer.Stop()

	start := time.Now()
	result, _, _, _ := runDocCtx(t, ctx, "sleep.md", nil)
	elapsed := time.Since(start)

	if result.Failed == nil || result.Failed.Index != 1 {
		t.Fatalf("failed = %+v, want block 1", result.Failed)
	}
	if !result.Interrupted {
		t.Fatal("expected Interrupted")
	}
	if result.BlocksRun != 1 {
		t.Fatalf("blocks run = %d, want 1", result.BlocksRun)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("cancellation took %v — the process group was not killed", elapsed)
	}
}

// TestRunBlockAt checks RunBlock: the block at the given index runs on the
// session's current state, the harvest applies to it, and the session
// continues after that block.
func TestRunBlockIsolation(t *testing.T) {
	res, err := doc.Load(filepath.Join("testdata", "flow.md"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(res.Doc, Options{Vars: flowVars})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Block 2 depends on the variable block 1 exports — on a fresh session
	// it is still empty.
	var events []Event
	emit := func(ev Event) { events = append(events, ev) }

	br := s.RunBlock(context.Background(), 1, emit)
	if br.Done || br.Block.Index != 2 {
		t.Fatalf("run block = %+v", br)
	}
	if br.Status != 0 {
		t.Fatalf("status = %d", br.Status)
	}
	// The session continues after the block.
	if s.Remaining() != len(res.Doc.Blocks)-2 {
		t.Fatalf("remaining = %d", s.Remaining())
	}

	// The events cover exactly the one block plus the initial snapshot.
	var starts, ends int
	for _, ev := range events {
		switch ev.Kind {
		case EventBlockStart:
			starts++
		case EventBlockEnd:
			ends++
		}
	}
	if starts != 1 || ends != 1 {
		t.Fatalf("events: %d starts, %d ends (want 1/1)", starts, ends)
	}
}

// TestCancelledBlockExitingZeroStopsRun covers a block that traps SIGTERM
// and exits 0: cancellation must still stop the run.
func TestCancelledBlockExitingZeroStopsRun(t *testing.T) {
	d := &doc.Document{
		Dir: t.TempDir(),
		Blocks: []*doc.Block{
			{Index: 1, Lang: "bash", Body: "trap 'exit 0' TERM\nsleep 5\n"},
			{Index: 2, Lang: "bash", Body: "echo second-block-ran\n"},
		},
	}
	s, err := NewSession(d, Options{Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(150*time.Millisecond, cancel)
	defer timer.Stop()

	var starts int
	s.RunNext(ctx, func(ev Event) {
		if ev.Kind == EventBlockStart {
			starts++
		}
	})
	if starts != 1 {
		t.Fatalf("block starts = %d, want 1 (run continued after cancellation)", starts)
	}
	res := s.Result()
	if !res.Interrupted || res.Failed == nil {
		t.Fatalf("result = %+v, want an interrupted run with a failed block", res)
	}
}

// TestEventsSerialized checks that stdout and stderr never invoke the event
// callback at the same time.
func TestEventsSerialized(t *testing.T) {
	d := &doc.Document{
		Dir: t.TempDir(),
		Blocks: []*doc.Block{
			{Index: 1, Lang: "bash", Body: "for i in $(seq 1 100); do echo out$i; echo err$i >&2; done\n"},
		},
	}
	var active atomic.Int32
	var overlapped atomic.Bool
	_, err := Run(context.Background(), d, Options{
		Stdout: io.Discard,
		Stderr: io.Discard,
		Events: func(Event) {
			if active.Add(1) > 1 {
				overlapped.Store(true)
			}
			time.Sleep(10 * time.Microsecond)
			active.Add(-1)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if overlapped.Load() {
		t.Fatal("event callbacks overlapped")
	}
}

func TestSessionStepping(t *testing.T) {
	res, err := doc.Load(filepath.Join("testdata", "flow.md"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(res.Doc, Options{Vars: flowVars})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Step through blocks one at a time; state carries between steps.
	var lastOut bytes.Buffer
	opts := s.opts // no output writers; capture via engine events instead
	_ = opts
	events := []Event{}
	emit := func(ev Event) { events = append(events, ev) }

	br := s.RunNext(context.Background(), emit)
	if br.Done || br.Block.Index != 1 {
		t.Fatalf("first step = %+v", br)
	}
	if s.Remaining() != 3 {
		t.Fatalf("remaining = %d, want 3", s.Remaining())
	}

	// After block 1 the exported variable is visible to the session state.
	if s.Vars()["GREETING"] != "hello world" {
		t.Fatalf("GREETING = %q", s.Vars()["GREETING"])
	}

	br = s.RunNext(context.Background(), emit)
	if br.Block.Index != 2 {
		t.Fatalf("second step = %+v", br)
	}

	// Run the rest.
	for {
		br = s.RunNext(context.Background(), emit)
		if br.Done {
			break
		}
	}
	if s.Result().BlocksRun != 4 {
		t.Fatalf("blocks run = %d", s.Result().BlocksRun)
	}

	// Events must include the initial variables snapshot and one per harvest.
	var snapshots int
	for _, ev := range events {
		if ev.Kind == EventVars {
			snapshots++
		}
	}
	if snapshots != 5 { // initial + one per block
		t.Fatalf("variable snapshots = %d, want 5", snapshots)
	}
	_ = lastOut
}
