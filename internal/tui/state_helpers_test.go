package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/statefile"
)

// resumeState is the state file template the resume fixture is run with:
// GREETING is filled in by block one, TOKEN starts with a value.
const resumeState = "GREETING=\nTOKEN=default\n"

// writeStateFile writes a state file in a fresh directory and returns its path.
func writeStateFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.env")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// withState returns m running against a new state file with the given
// content, and the file's path.
func withState(t *testing.T, m Model, content string) (Model, string) {
	t.Helper()
	path := writeStateFile(t, content)
	// Like the launcher: --set values go into the file before the run starts.
	if len(m.sets) > 0 {
		f, err := statefile.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range sortedNames(keysOf(m.sets)) {
			if err := f.Set(name, m.sets[name]); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.Write(path); err != nil {
			t.Fatal(err)
		}
	}
	return withStateAt(t, m, path), path
}

func keysOf(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// withStateAt returns m running against the existing state file at path.
func withStateAt(t *testing.T, m Model, path string) Model {
	t.Helper()
	f, err := statefile.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return m.WithState(path, f)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustLoadDoc(t *testing.T, path string) *doc.Result {
	t.Helper()
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
