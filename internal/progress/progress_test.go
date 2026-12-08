package progress

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
)

const src = "# Title\n\nintro\n\n## One\n\ntext\n\n### Deep\n\n## One\n\n## Two\n"

func writeDoc(t *testing.T, body string) *doc.Document {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runbook.md")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if res.HasErrors() {
		t.Fatalf("fixture errors: %v", res.Diagnostics)
	}
	return res.Doc
}

func isolate(t *testing.T) { t.Helper(); t.Setenv("XDG_CONFIG_HOME", t.TempDir()) }

func TestKeysAreStableAndDistinct(t *testing.T) {
	d := writeDoc(t, src)
	keys := Keys(d)
	if len(keys) != len(d.Headings) {
		t.Fatalf("%d keys for %d headings", len(keys), len(d.Headings))
	}
	if keys[1] == keys[3] {
		t.Fatal("two headings with the same text share a key")
	}
	if keys[1] == keys[2] {
		t.Fatal("headings of different levels share a key")
	}

	// Prose edits and a new heading before them keep every other key.
	edited := writeDoc(t, "# Title\n\nintro\n\n## New\n\n## One\n\ntext\n\n### Deep\n\n## One\n\n## Two\n")
	got := Keys(edited)
	// "## One" (first), "### Deep", "## One" (second), "## Two" keep their keys.
	if got[2] != keys[1] || got[3] != keys[2] || got[4] != keys[3] || got[5] != keys[4] {
		t.Fatalf("keys moved after an edit:\n%v\n%v", keys, got)
	}

	// Renaming a heading gives it a new key.
	renamed := writeDoc(t, strings.Replace(src, "## Two", "## Three", 1))
	if Keys(renamed)[4] == keys[4] {
		t.Fatal("a renamed heading kept its key")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	isolate(t)
	d := writeDoc(t, src)
	keys := Keys(d)
	set := Set{}
	set.Toggle(keys[1])
	set.Toggle(keys[4])
	if err := Save(d.Path, set, keys); err != nil {
		t.Fatal(err)
	}
	got, err := Load(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Has(keys[1]) || !got.Has(keys[4]) || got.Len() != 2 {
		t.Fatalf("loaded %v", got)
	}
	if got.Has(keys[2]) {
		t.Fatal("an unticked heading came back ticked")
	}
}

func TestSaveIsPrivate(t *testing.T) {
	isolate(t)
	d := writeDoc(t, src)
	if err := Save(d.Path, Set{Keys(d)[0]: true}, Keys(d)); err != nil {
		t.Fatal(err)
	}
	path, _ := Path(d.Path)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %v (%v), want 600", info, err)
	}
	dir, _ := Dir()
	if info, err = os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %v (%v), want 700", info, err)
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	isolate(t)
	d := writeDoc(t, src)
	set, err := Load(d.Path)
	if err != nil || set.Len() != 0 {
		t.Fatalf("set %v, err %v", set, err)
	}
}

func TestLoadRefusesWhatItCannotRead(t *testing.T) {
	isolate(t)
	d := writeDoc(t, src)
	path, _ := Path(d.Path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"garbage": "keys: [",
		"old":     "version: 99\ndoc_path: x\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		set, err := Load(d.Path)
		if err == nil || set.Len() != 0 {
			t.Fatalf("%s: set %v, err %v", name, set, err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Fatalf("%s: error does not name the file: %v", name, err)
		}
	}
}

// Ticks of headings that no longer exist are not written back.
func TestSaveDropsKeysOfRemovedHeadings(t *testing.T) {
	isolate(t)
	d := writeDoc(t, src)
	keys := Keys(d)
	set := Set{keys[1]: true, "deadbeef-1": true}
	if err := Save(d.Path, set, keys); err != nil {
		t.Fatal(err)
	}
	got, err := Load(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Len() != 1 || !got.Has(keys[1]) {
		t.Fatalf("loaded %v", got)
	}
}

func TestToggleAndLen(t *testing.T) {
	var nilSet Set
	if nilSet.Toggle("k") || nilSet.Has("k") {
		t.Fatal("a nil set toggled")
	}
	s := Set{}
	if !s.Toggle("k") || !s.Has("k") || s.Len() != 1 {
		t.Fatalf("after toggle on: %v", s)
	}
	if s.Toggle("k") || s.Has("k") || s.Len() != 0 {
		t.Fatalf("after toggle off: %v", s)
	}
	if s.Toggle("") {
		t.Fatal("an empty key was ticked")
	}
}

func TestPathIsPerDocument(t *testing.T) {
	isolate(t)
	a, _ := Path("/tmp/one.md")
	b, _ := Path("/tmp/two.md")
	if a == b {
		t.Fatal("two documents share a tick file")
	}
	if a != mustPath(t, "/tmp/one.md") {
		t.Fatal("the path is not stable")
	}
	rel, _ := Path("doc.md")
	wd, _ := os.Getwd()
	abs, _ := Path(filepath.Join(wd, "doc.md"))
	if rel != abs {
		t.Fatal("a relative path names another file")
	}
}

func mustPath(t *testing.T, p string) string {
	t.Helper()
	got, err := Path(p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
