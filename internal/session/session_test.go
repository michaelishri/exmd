package session

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelishri/exmd/internal/doc"
)

const flowSource = `## one

` + "```bash exec\n" + `export GREETING="hello world"
echo one
` + "```\n" + `
## two

` + "```bash exec\n" + `echo "[$GREETING] [$TOKEN]"
` + "```\n"

func writeDoc(t *testing.T, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runbook.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func load(t *testing.T, path string) *doc.Document {
	t.Helper()
	res, err := doc.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if res.HasErrors() {
		t.Fatalf("fixture errors: %v", res.Diagnostics)
	}
	return res.Doc
}

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func TestPathStablePerDocumentAndStateFile(t *testing.T) {
	isolate(t)
	path := func(doc, state string) string {
		t.Helper()
		p, err := Path(doc, state)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := path("/tmp/one.md", "")
	if a != path("/tmp/one.md", "") {
		t.Fatal("path is not stable")
	}
	if a == path("/tmp/two.md", "") {
		t.Fatal("two documents share a snapshot path")
	}
	withState := path("/tmp/one.md", "/tmp/runs/a.env")
	if withState == a {
		t.Fatal("a state file does not change the snapshot path")
	}
	if withState == path("/tmp/one.md", "/tmp/runs/b.env") {
		t.Fatal("two state files share a snapshot path")
	}
	if withState != path("/tmp/one.md", "/tmp/runs/a.env") {
		t.Fatal("a state file path is not stable")
	}
	// The document and the state file cannot be confused with each other.
	if path("/tmp/a", "/tmp/b") == path("/tmp/a/tmp/b", "") || path("/tmp/ab", "") == path("/tmp/a", "b") {
		t.Fatal("the document and state file parts can collide")
	}
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a, dir+string(os.PathSeparator)) {
		t.Fatalf("snapshot %s is outside %s", a, dir)
	}
}

func TestPathResolvesRelativePaths(t *testing.T) {
	isolate(t)
	rel, err := Path("doc.md", "run.env")
	if err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	abs, err := Path(filepath.Join(wd, "doc.md"), filepath.Join(wd, "run.env"))
	if err != nil {
		t.Fatal(err)
	}
	if rel != abs {
		t.Fatal("a relative path and its absolute form name different sessions")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	isolate(t)
	d := load(t, writeDoc(t, flowSource))
	state := filepath.Join(t.TempDir(), "run.env")
	s, err := New(d, state)
	if err != nil {
		t.Fatal(err)
	}
	keys := BlockKeys(d)
	s.Next = 1
	s.BlockSel = 0
	s.BlockSelKey = keys[0]
	s.Blocks = []BlockSnapshot{{
		Key: keys[0], Index: 0, Lines: []string{"one"}, Status: 0, Done: true,
	}}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	path, err := Path(d.Path, state)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot mode = %o, want 600", info.Mode().Perm())
	}
	got, err := Load(d.Path, state)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("snapshot not loaded")
	}
	if got.Version != FormatVersion || got.Next != 1 || got.BlockSel != 0 || got.StatePath != state {
		t.Fatalf("wrong header: %+v", got)
	}
	if len(got.Blocks) != 1 || !reflect.DeepEqual(got.Blocks[0].Lines, []string{"one"}) {
		t.Fatalf("wrong blocks: %+v", got.Blocks)
	}
	if got.UpdatedAt.IsZero() {
		t.Fatal("updated_at not set")
	}
	if other, err := Load(d.Path, ""); err != nil || other != nil {
		t.Fatalf("the session of a state file was found without it: %+v %v", other, err)
	}
}

func TestTwoStateFilesKeepTwoSessions(t *testing.T) {
	isolate(t)
	d := load(t, writeDoc(t, flowSource))
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.env"), filepath.Join(dir, "b.env")
	for i, state := range []string{a, b, ""} {
		s, err := New(d, state)
		if err != nil {
			t.Fatal(err)
		}
		s.Next = i
		if err := Save(s); err != nil {
			t.Fatal(err)
		}
	}
	for i, state := range []string{a, b, ""} {
		got, err := Load(d.Path, state)
		if err != nil || got == nil || got.Next != i {
			t.Fatalf("session for %q: %+v, %v", state, got, err)
		}
	}
	if err := Delete(d.Path, a); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(d.Path, a); got != nil {
		t.Fatal("Delete left the session")
	}
	if got, _ := Load(d.Path, b); got == nil {
		t.Fatal("Delete removed another state file's session")
	}
}

func TestLoadMissing(t *testing.T) {
	isolate(t)
	got, err := Load(writeDoc(t, flowSource), "")
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("missing snapshot = %+v, want nil", got)
	}
}

func TestLoadRejectsMalformedAndOldVersions(t *testing.T) {
	isolate(t)
	path := writeDoc(t, flowSource)
	snapPath, err := Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body, want string
	}{
		{"garbage", "not: [valid", "parse"},
		{"old version", "version: 0\ndoc_path: x\n", "unsupported snapshot version"},
		{"version 2", "version: 2\ndoc_path: x\nglobals:\n  A: b\n", "unsupported snapshot version 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(snapPath, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestUnusableSnapshotSaysHowToRecover: every error that refuses a snapshot
// names the way out, since no command clears one any more.
func TestUnusableSnapshotSaysHowToRecover(t *testing.T) {
	isolate(t)
	path := writeDoc(t, flowSource)
	snapPath, err := Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapPath, []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Load(path, "")
	if err == nil || !strings.Contains(err.Error(), "Delete saved session") || !strings.Contains(err.Error(), snapPath) {
		t.Fatalf("corrupt snapshot error = %v, want the recovery hint and the file", err)
	}

	d := load(t, path)
	s, err := New(d, "")
	if err != nil {
		t.Fatal(err)
	}
	old := *s
	old.Version = 2
	if err := old.Validate(d); err == nil || !strings.Contains(err.Error(), "Delete saved session") {
		t.Fatalf("old snapshot error = %v, want the recovery hint", err)
	}
}

func TestValidate(t *testing.T) {
	isolate(t)
	path := writeDoc(t, flowSource)
	d := load(t, path)
	s, err := New(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(d); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	bad := *s
	bad.Next = 99
	if err := bad.Validate(d); err != nil {
		t.Fatalf("out-of-range cursor should be clamped: %v", err)
	}
	bad = *s
	bad.Blocks = []BlockSnapshot{{Index: 42}}
	if err := bad.Validate(d); err != nil {
		t.Fatalf("block indices are informational: %v", err)
	}

	if err := os.WriteFile(path, []byte(flowSource+"\nedited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changed := load(t, path)
	if err := s.Validate(changed); err != nil {
		t.Fatalf("edited document should be accepted: %v", err)
	}

	old := *s
	old.Version = 2
	if err := old.Validate(d); err == nil || !strings.Contains(err.Error(), "unsupported snapshot version") {
		t.Fatalf("old snapshot: %v", err)
	}

	other := load(t, writeDoc(t, flowSource))
	if err := s.Validate(other); err == nil || !strings.Contains(err.Error(), "another document") {
		t.Fatalf("a snapshot of another document: %v", err)
	}
}

func TestDelete(t *testing.T) {
	isolate(t)
	paths := []string{writeDoc(t, flowSource), writeDoc(t, flowSource)}
	for _, p := range paths {
		s, err := New(load(t, p), "")
		if err != nil {
			t.Fatal(err)
		}
		if err := Save(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := Delete(paths[0], ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(paths[0], ""); got != nil {
		t.Fatalf("Delete left the session: %+v", got)
	}
	if got, _ := Load(paths[1], ""); got == nil {
		t.Fatal("Delete removed another document's session")
	}
	if err := Delete(paths[0], ""); err != nil {
		t.Fatalf("deleting a missing snapshot: %v", err)
	}
}

// TestSnapshotDirIsPrivate: snapshots can hold secrets, so the directory is
// created (or tightened) to 0700 and files are 0600.
func TestSnapshotDirIsPrivate(t *testing.T) {
	isolate(t)
	dir, _ := Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := writeDoc(t, flowSource)
	s, err := New(load(t, p), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("dir mode = %o, want 700", perm)
	}
	file, _ := Path(p, "")
	if info, err = os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %v (%v), want 600", info.Mode().Perm(), err)
	}
}

func TestCauseDropsTheRecoveryHint(t *testing.T) {
	isolate(t)
	path := writeDoc(t, flowSource)
	snapPath, err := Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapPath, []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Load(path, "")
	if err == nil {
		t.Fatal("corrupt snapshot loaded")
	}
	if !strings.Contains(err.Error(), "Delete saved session") {
		t.Fatalf("the full error lost its hint: %v", err)
	}
	cause := Cause(err)
	if !strings.HasPrefix(cause, "parse "+snapPath) || strings.Contains(cause, "Delete saved session") {
		t.Fatalf("Cause = %q, want the reason without the hint", cause)
	}

	d := load(t, path)
	s, _ := New(d, "")
	old := *s
	old.Version = 2
	if c := Cause(old.Validate(d)); !strings.HasPrefix(c, "unsupported snapshot version 2") || strings.Contains(c, "Delete") {
		t.Fatalf("Cause of an old snapshot = %q", c)
	}
	if got := Cause(os.ErrPermission); got != os.ErrPermission.Error() {
		t.Fatalf("Cause of a plain error = %q", got)
	}
}

func savedFor(t *testing.T, p, state string) string {
	t.Helper()
	s, err := New(load(t, p), state)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	file, _ := Path(p, state)
	return file
}

// clockAhead makes PruneOrphans see the time d from now.
func clockAhead(t *testing.T, d time.Duration) {
	t.Helper()
	prev := now
	now = func() time.Time { return time.Now().Add(d) }
	t.Cleanup(func() { now = prev })
}

func TestPruneOrphansRemovesOnlyMissingDocuments(t *testing.T) {
	isolate(t)
	clockAhead(t, orphanGrace+time.Hour)
	keep, gone := writeDoc(t, flowSource), writeDoc(t, flowSource)
	keepFile := savedFor(t, keep, "")
	goneFile := savedFor(t, gone, "")
	goneStateFile := savedFor(t, gone, filepath.Join(t.TempDir(), "a.env"))
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	dir, _ := Dir()
	corrupt := filepath.Join(dir, "corrupt.yaml")
	old := filepath.Join(dir, "old.yaml")
	other := filepath.Join(dir, "notes.txt")
	for file, body := range map[string]string{
		corrupt: "version: [",
		old:     "version: 1\ndoc_path: /does/not/exist.md\n",
		other:   "not a snapshot",
	} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	n, err := PruneOrphans()
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("removed %d, want 2", n)
	}
	for _, f := range []string{goneFile, goneStateFile} {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was kept", f)
		}
	}
	for _, f := range []string{keepFile, corrupt, old, other} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s was removed: %v", f, err)
		}
	}
}

func TestPruneOrphansKeepsWhatItCannotCheck(t *testing.T) {
	isolate(t)
	clockAhead(t, orphanGrace+time.Hour)
	if os.Geteuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	// The document sits in a directory that cannot be searched, so Stat
	// fails with a permission error, not "does not exist".
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(locked, "runbook.md")
	if err := os.WriteFile(p, []byte(flowSource), 0o600); err != nil {
		t.Fatal(err)
	}
	file := savedFor(t, p, "")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	n, err := PruneOrphans()
	if err != nil || n != 0 {
		t.Fatalf("PruneOrphans = %d, %v; want nothing removed", n, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the snapshot was removed: %v", err)
	}
}

func TestPruneOrphansWithoutADirectory(t *testing.T) {
	isolate(t)
	if n, err := PruneOrphans(); n != 0 || err != nil {
		t.Fatalf("PruneOrphans = %d, %v", n, err)
	}
}

// TestPruneOrphansWaitsOutTheGracePeriod: a missing document may only be on
// an unmounted drive or another branch, so a recent snapshot of it stays.
func TestPruneOrphansWaitsOutTheGracePeriod(t *testing.T) {
	for _, tc := range []struct {
		name    string
		age     time.Duration
		removed int
	}{
		{"saved just now", 0, 0},
		{"a day old", 24 * time.Hour, 0},
		{"29 days old", 29 * 24 * time.Hour, 0},
		{"31 days old", 31 * 24 * time.Hour, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			p := writeDoc(t, flowSource)
			file := savedFor(t, p, "")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			clockAhead(t, tc.age)
			n, err := PruneOrphans()
			if err != nil || n != tc.removed {
				t.Fatalf("PruneOrphans = %d, %v; want %d", n, err, tc.removed)
			}
			_, statErr := os.Stat(file)
			if kept := statErr == nil; kept != (tc.removed == 0) {
				t.Fatalf("snapshot kept = %v, want %v", kept, tc.removed == 0)
			}
		})
	}
}

// TestPruneOrphansKeepsOldSnapshotsOfExistingDocuments: age alone never
// removes anything.
func TestPruneOrphansKeepsOldSnapshotsOfExistingDocuments(t *testing.T) {
	isolate(t)
	p := writeDoc(t, flowSource)
	file := savedFor(t, p, "")
	clockAhead(t, 365*24*time.Hour)
	if n, err := PruneOrphans(); err != nil || n != 0 {
		t.Fatalf("PruneOrphans = %d, %v", n, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("snapshot removed: %v", err)
	}
}

// TestPruneOrphansKeepsUnreadableFilesWhateverTheirAge: files the viewer
// has to explain are never tidied away.
func TestPruneOrphansKeepsUnreadableFilesWhateverTheirAge(t *testing.T) {
	isolate(t)
	clockAhead(t, 365*24*time.Hour)
	dir, _ := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "corrupt.yaml")
	if err := os.WriteFile(file, []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := PruneOrphans(); err != nil || n != 0 {
		t.Fatalf("PruneOrphans = %d, %v", n, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("corrupt snapshot removed: %v", err)
	}
}

// TestListNewestFirstThenUnreadable: one corrupt file never hides the rest,
// and it is listed last with its error.
func TestListNewestFirstThenUnreadable(t *testing.T) {
	isolate(t)
	older := writeDoc(t, flowSource)
	newer := writeDoc(t, flowSource)
	saveAt(t, older, "", time.Now().Add(-2*time.Hour))
	saveAt(t, newer, "", time.Now())

	dir, _ := Dir()
	if err := os.WriteFile(filepath.Join(dir, "aaa-corrupt.yaml"), []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}

	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("List returned %d entries, want 3", len(list))
	}
	if list[0].Snapshot == nil || list[0].Snapshot.DocPath != newer {
		t.Fatalf("newest snapshot is not first: %+v", list[0])
	}
	if list[1].Snapshot == nil || list[1].Snapshot.DocPath != older {
		t.Fatalf("older snapshot is not second: %+v", list[1])
	}
	last := list[2]
	if last.Err == nil || last.Snapshot != nil || !strings.Contains(Cause(last.Err), "parse") {
		t.Fatalf("unreadable entry = %+v, want its error and no snapshot", last)
	}
}

func TestListWithoutADirectory(t *testing.T) {
	isolate(t)
	if list, err := List(); list != nil || err != nil {
		t.Fatalf("List = %v, %v", list, err)
	}
}

// TestListRemovesNothing: listing is read-only.
func TestListRemovesNothing(t *testing.T) {
	isolate(t)
	p := writeDoc(t, flowSource)
	file := savedFor(t, p, "")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, err := List(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("List removed a snapshot: %v", err)
	}
}

// saveAt saves an empty session for a document with a chosen saved-at time.
func saveAt(t *testing.T, p, state string, at time.Time) {
	t.Helper()
	s, err := New(load(t, p), state)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	file, _ := Path(p, state)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "updated_at:") {
			lines[i] = "updated_at: " + at.UTC().Format(time.RFC3339Nano)
		}
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestProblemLeavesOutTheFileName(t *testing.T) {
	isolate(t)
	path := writeDoc(t, flowSource)
	snapPath, _ := Path(path, "")
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o700); err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]string{
		"version: [":                    "yaml:",
		"version: 1\ndoc_path: /x.md\n": "unsupported snapshot version 1",
	} {
		if err := os.WriteFile(snapPath, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path, "")
		if err == nil {
			t.Fatalf("%q loaded", body)
		}
		got := Problem(err)
		if !strings.Contains(got, want) || strings.Contains(got, snapPath) {
			t.Errorf("Problem = %q, want %q without the path", got, want)
		}
		if !strings.Contains(Cause(err), snapPath) {
			t.Errorf("Cause lost the path: %q", Cause(err))
		}
	}
	if got := Problem(os.ErrPermission); got != os.ErrPermission.Error() {
		t.Errorf("Problem of a plain error = %q", got)
	}
}
