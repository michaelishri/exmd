package exec

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/statefile"
)

// demoVars are the variables of the demo's state template, with extra values
// (what --set would give) on top.
func demoVars(t *testing.T, extra map[string]string) map[string]string {
	t.Helper()
	f, err := statefile.Read(filepath.Join("..", "..", "examples", "demo", "demo.env"))
	if err != nil {
		t.Fatal(err)
	}
	vars := f.Values()
	for name, value := range extra {
		vars[name] = value
	}
	return vars
}

// TestDemoPythonBlockStandalone checks that the "5.2 From Python" script
// block succeeds when run on its own, as the TUI's inline runner does —
// without WORK/LOG_LINES from the blocks that precede it.
func TestDemoPythonBlockStandalone(t *testing.T) {
	res, err := doc.Load(filepath.Join("..", "..", "examples", "demo", "demo.md"))
	if err != nil {
		t.Fatal(err)
	}
	index := -1
	for i, b := range res.Doc.Blocks {
		if strings.Contains(b.Body, "scripts/register.py") {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatal("demo has no register.py block")
	}

	for _, extra := range []map[string]string{
		{"JOB_NAME": "nightly"},
		{},
	} {
		var out bytes.Buffer
		s, err := NewSession(res.Doc, Options{Vars: demoVars(t, extra), Stdout: &out})
		if err != nil {
			t.Fatal(err)
		}
		br := s.RunBlock(context.Background(), index, nil)
		s.Close()
		if br.Status != 0 {
			t.Fatalf("standalone register.py failed with status %d (extra %v): %s",
				br.Status, extra, out.String())
		}
		if !strings.Contains(out.String(), "registered: dpl-") {
			t.Fatalf("missing harvest output: %q", out.String())
		}
	}
}

// TestDemoRunbook is the end-to-end anchor: the feature-tour document from
// examples/demo must execute cleanly through the engine and demonstrate its
// headline behaviors.
func TestDemoRunbook(t *testing.T) {
	res, err := doc.Load(filepath.Join("..", "..", "examples", "demo", "demo.md"))
	if err != nil {
		t.Fatalf("load demo: %v", err)
	}
	res.Preflight()
	if res.HasErrors() {
		t.Fatalf("demo has errors")
	}

	var out bytes.Buffer
	var warnings []string
	result, err := Run(context.Background(), res.Doc, Options{
		Vars:   demoVars(t, map[string]string{"JOB_NAME": "nightly"}),
		Stdout: &out,
		Events: func(ev Event) {
			if ev.Kind == EventWarning {
				warnings = append(warnings, ev.Message)
			}
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.Failed != nil {
		t.Fatalf("demo failed at block %d status %d", result.Failed.Index, result.ExitStatus)
	}
	if result.BlocksRun != len(res.Doc.Blocks) {
		t.Fatalf("blocks run = %d, want %d", result.BlocksRun, len(res.Doc.Blocks))
	}

	text := out.String()
	checks := []string{
		"in the next block:",             // isolation (pwd back at the document's directory)
		"registered: dpl-",               // python alias harvest (block 4)
		"prepared ",                      // sourced script (helper.sh ran)
		"first line\nsecond",             // lossless multiline (LOG_LINES)
		"<absent — unexported",           // unexported state invisible
		"<empty — the unset propagated>", // unset leaves the value empty
		"deploy id: dpl-",                // final state readable
	}
	for _, want := range checks {
		if !strings.Contains(text, want) {
			t.Errorf("demo output missing %q", want)
		}
	}

	var warned bool
	for _, w := range warnings {
		if strings.Contains(w, "exported NOT_IN_STATE_X is not in the state file") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("demo should warn about NOT_IN_STATE_X, got %v", warnings)
	}

	// Final state.
	if result.Vars["DEPLOY_ID"] == "" {
		t.Errorf("DEPLOY_ID not set: %v", result.Vars)
	}
	if v, present := result.Vars["WORK"]; !present || v != "" {
		t.Errorf("WORK should be empty after the cleanup unset: %q, present %v", v, present)
	}
}
