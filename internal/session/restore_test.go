package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/exec"
)

const threeBlockSource = `---
type: runbook
globals: {A, B, C}
---

` + "```bash exec\n" + `export A=one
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

func TestPlanKeepsGlobalsAtChangedBlock(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	s, err := New(d, nil)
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
	state0 := exec.SessionState{Globals: map[string]string{"A": "one"}, Absent: []string{"B", "C"}, Next: 1}
	state1 := exec.SessionState{Globals: map[string]string{"A": "one", "B": "two"}, Absent: []string{"C"}, Next: 2}
	state2 := exec.SessionState{Globals: map[string]string{"A": "one", "B": "two", "C": "three"}, Next: 3}
	s.Runs = []RunSnapshot{
		{Key: keys[0], After: state0},
		{Key: keys[1], After: state1},
		{Key: keys[2], After: state2},
	}
	s.Globals = cloneMap(state2.Globals)
	s.Absent = append([]string(nil), state2.Absent...)
	s.Next = state2.Next

	edited := strings.Replace(threeBlockSource, "export B=two", "export B=changed", 1)
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := load(t, path)
	plan, err := s.Plan(changed, nil)
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range state2.Globals {
		if got := plan.State.Globals[name]; got != want {
			t.Fatalf("global %s = %q, want %q: editing a block must not undo earlier exports", name, got, want)
		}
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

func TestPlanWithoutChangesRestoresFinalState(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	s, err := New(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	keys := BlockKeys(d)
	s.Keys = keys
	final := exec.SessionState{
		Globals: map[string]string{"A": "one"},
		Absent:  []string{"B", "C"},
		Next:    3,
	}
	s.Runs = []RunSnapshot{{Key: keys[0], After: final}}
	s.Globals = cloneMap(final.Globals)
	s.Absent = append([]string(nil), final.Absent...)
	s.Next = final.Next

	plan, err := s.Plan(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.State.Globals["A"]; got != "one" {
		t.Fatalf("final state not restored: %q", got)
	}
	if len(plan.Changed) != 0 || len(plan.Stale) != 0 {
		t.Fatalf("unexpected invalidation: changed=%v stale=%v", plan.Changed, plan.Stale)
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
	src := "---\ntype: runbook\n---\n\n```bash exec\nsource helper.sh\n```\n"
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

func TestPlanDropsUndeclaredAndAddsNewGlobals(t *testing.T) {
	path := writeDoc(t, threeBlockSource)
	d := load(t, path)
	s, err := New(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Keys = BlockKeys(d)
	s.Globals = map[string]string{"A": "one", "GONE": "x"}
	s.Absent = []string{"B", "C"}
	s.Next = 1

	edited := strings.Replace(threeBlockSource, "globals: {A, B, C}", "globals: {A, B, C, NEWBIE: fresh}", 1)
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := s.Plan(load(t, path), nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.State.Globals["A"] != "one" {
		t.Fatalf("A lost: %v", plan.State.Globals)
	}
	if _, ok := plan.State.Globals["GONE"]; ok {
		t.Fatal("a name the document no longer declares survived")
	}
	if plan.State.Globals["NEWBIE"] != "fresh" {
		t.Fatalf("a newly declared global did not get its initial value: %v", plan.State.Globals)
	}
}
