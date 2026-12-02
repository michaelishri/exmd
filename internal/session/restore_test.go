package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const threeBlockSource = "```bash exec\n" + `export A=one
` + "```\n" + `
` + "```bash exec\n" + `export B=two
` + "```\n" + `
` + "```bash exec\n" + `export C=three
` + "```\n"

func TestBlockKeysIgnoreProseButTrackCode(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	keys := BlockKeys(d)

	prosePath := writeDoc(t, threeBlockSource+"\nextra prose\n")
	proseDoc := load(t, prosePath)
	proseKeys := BlockKeys(proseDoc)
	if !reflect.DeepEqual(keys, proseKeys) {
		t.Fatalf("prose edit changed block keys: %v -> %v", keys, proseKeys)
	}

	edited := strings.Replace(threeBlockSource, "export B=two", "export B=changed", 1)
	codePath := writeDoc(t, edited)
	codeDoc := load(t, codePath)
	codeKeys := BlockKeys(codeDoc)
	if reflect.DeepEqual(keys, codeKeys) {
		t.Fatal("editing a block did not change its key")
	}
}

func TestPlanMarksOutputsAfterAChangedBlockStale(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	s, err := New(d, "")
	if err != nil {
		t.Fatal(err)
	}
	keys := BlockKeys(d)
	s.Keys = keys

	s.Blocks = []BlockSnapshot{
		{Key: keys[0], Index: 0, Lines: []string{"one"}, Done: true},
		{Key: keys[1], Index: 1, Lines: []string{"two"}, Done: true},
		{Key: keys[2], Index: 2, Lines: []string{"three"}, Done: true},
	}
	s.Runs = []RunSnapshot{{Key: keys[0]}, {Key: keys[1]}, {Key: keys[2]}}
	s.Next = 3

	edited := strings.Replace(threeBlockSource, "export B=two", "export B=changed", 1)
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := load(t, path)
	plan, err := s.Plan(changed)
	if err != nil {
		t.Fatal(err)
	}

	if plan.Next != 1 {
		t.Fatalf("the cursor should stop at the changed block: Next = %d, want 1", plan.Next)
	}
	first := plan.Blocks[0]
	if first.Stale || strings.Join(first.Lines, "\n") != "one" {
		t.Fatalf("unchanged block was not restored: %+v", first)
	}
	if _, ok := plan.Blocks[1]; ok {
		t.Fatal("changed block kept its old output")
	}
	third := plan.Blocks[2]
	if !third.Stale || strings.Join(third.Lines, "\n") != "three" {
		t.Fatalf("later output was not marked stale: %+v", third)
	}
	if len(plan.Changed) != 1 || len(plan.Stale) != 1 {
		t.Fatalf("changed=%v stale=%v", plan.Changed, plan.Stale)
	}
}

func TestPlanWithoutChangesRestoresTheCursor(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	s, err := New(d, "")
	if err != nil {
		t.Fatal(err)
	}
	keys := BlockKeys(d)
	s.Keys = keys
	s.Runs = []RunSnapshot{{Key: keys[0]}, {Key: keys[1]}}
	s.Blocks = []BlockSnapshot{{Key: keys[0], Lines: []string{"one"}, Done: true}}
	s.Next = 2

	plan, err := s.Plan(d)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Next != 2 {
		t.Fatalf("cursor = %d, want 2", plan.Next)
	}
	if len(plan.Changed) != 0 || len(plan.Stale) != 0 {
		t.Fatalf("unexpected invalidation: changed=%v stale=%v", plan.Changed, plan.Stale)
	}
}

func TestPlanCursorStopsAtTheFirstBlockWithoutARun(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	s, err := New(d, "")
	if err != nil {
		t.Fatal(err)
	}
	keys := BlockKeys(d)
	s.Keys = keys
	s.Runs = nil
	plan, err := s.Plan(d)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Next != 0 {
		t.Fatalf("cursor = %d, want 0", plan.Next)
	}
	s.Runs = []RunSnapshot{{Key: keys[0]}, {Key: keys[1]}, {Key: keys[2]}}
	plan, _ = s.Plan(d)
	if plan.Next != 3 {
		t.Fatalf("cursor = %d, want the end of the document", plan.Next)
	}
}

func TestRecordRunAppendsAndMovesTheCursor(t *testing.T) {
	s := &Snapshot{}
	s.RecordRun("a", 1)
	s.RecordRun("b", 2)
	if len(s.Runs) != 2 || s.Runs[1].Key != "b" || s.Next != 2 {
		t.Fatalf("snapshot = %+v", s)
	}
	stale := s.TruncateRunsAt("a")
	if len(s.Runs) != 0 || len(stale) != 2 {
		t.Fatalf("after truncate: runs %v, stale %v", s.Runs, stale)
	}
}

// A block's identity is its own source: files its code calls are outside the
// document, so editing one never changes a block key.
func TestBlockKeysIgnoreCalledFiles(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "helper.sh")
	if err := os.WriteFile(script, []byte("echo old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "runbook.md")
	src := "```bash exec\nsource helper.sh\n```\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	d := load(t, path)
	before := BlockKeys(d)
	if err := os.WriteFile(script, []byte("echo new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if after := BlockKeys(d); !reflect.DeepEqual(before, after) {
		t.Fatalf("script edit changed block keys: %v -> %v", before, after)
	}
}
