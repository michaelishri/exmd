package tui

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/session"
)

const hostEnvDoc = "---\n" +
	"type: runbook\n" +
	"globals: {MASKED: \"from-doc\", BARE}\n" +
	"---\n" +
	"# Env\n\n" +
	"```bash exec\n" +
	"echo \"bash [$API_KEY] [$MASKED] [${BARE-unset}]\"\n" +
	"```\n\n" +
	"```python exec\n" +
	"import os\n" +
	"print(\"py [\" + os.environ.get(\"API_KEY\", \"\") + \"]\")\n" +
	"```\n\n" +
	"```bash exec\n" +
	"echo \"length ${#API_KEY}\"\n" +
	"```\n"

func hostEnvViewer(t *testing.T, env []string) (Model, string) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	path := filepath.Join(t.TempDir(), "env.md")
	if err := os.WriteFile(path, []byte(hostEnvDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if res.HasErrors() {
		t.Fatalf("fixture has errors: %v", res.Diagnostics)
	}
	m, _ := New(res, nil).WithHostEnv(env).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m.(Model), path
}

func blockText(m Model, index int) string {
	return strings.Join(m.inline[index].lines, "\n")
}

func merged(t *testing.T, source string) []string {
	t.Helper()
	entries, err := dotenv.Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return dotenv.Merge(os.Environ(), entries).Env
}

// TestBlocksSeeEnvFileVariables is the feature: variables from a .env file
// are visible inside executable blocks, in every language.
func TestBlocksSeeEnvFileVariables(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := hostEnvViewer(t, merged(t, "API_KEY=from-file\n"))

	m = runBlockAt(t, m, 0)
	if got := blockText(m, 0); !strings.Contains(got, "bash [from-file] [from-doc] [unset]") {
		t.Errorf("bash block output = %q", got)
	}
	m = runBlockAt(t, m, 1)
	if got := blockText(m, 1); !strings.Contains(got, "py [from-file]") {
		t.Errorf("python block output = %q", got)
	}
}

func TestEnvFileBeatsRealEnvironment(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("API_KEY", "from-shell")
	m, _ := hostEnvViewer(t, merged(t, "API_KEY=from-file\n"))
	m = runBlockAt(t, m, 0)
	if got := blockText(m, 0); !strings.Contains(got, "[from-file]") || strings.Contains(got, "from-shell") {
		t.Errorf("output = %q, want the .env value", got)
	}
}

// TestDeclaredGlobalsMaskHostEnvironment: masking (SPEC.md §2.2) hides the
// host copy of a declared name, whatever the .env file says. The file reaches
// a global only through doc.ApplyEnv (see envseed_test.go).
func TestDeclaredGlobalsMaskHostEnvironment(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := hostEnvViewer(t, merged(t, "API_KEY=k\nMASKED=from-file\nBARE=from-file\n"))
	m = runBlockAt(t, m, 0)
	got := blockText(m, 0)
	if !strings.Contains(got, "bash [k] [from-doc] [unset]") {
		t.Errorf("output = %q; the default must shadow .env and a bare global must mask it", got)
	}
}

func TestBlockedNamesNeverReachBlocks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("API_KEY", "")
	entries, err := dotenv.Parse([]byte("API_KEY=k\nBASH_ENV=/nonexistent/evil\n"))
	if err != nil {
		t.Fatal(err)
	}
	res := dotenv.Merge(os.Environ(), entries)
	if len(res.Blocked) != 1 || res.Blocked[0] != "BASH_ENV" {
		t.Fatalf("Blocked = %v", res.Blocked)
	}
	m, _ := hostEnvViewer(t, res.Env)
	m = runBlockAt(t, m, 0)
	if got := blockText(m, 0); strings.Contains(got, "evil") || m.inline[0].err != nil {
		t.Errorf("output = %q, err = %v", got, m.inline[0].err)
	}
}

// TestNilHostEnvKeepsProcessEnvironment: without a .env the viewer behaves
// exactly as before.
func TestNilHostEnvKeepsProcessEnvironment(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("API_KEY", "from-process")
	m, _ := hostEnvViewer(t, nil)
	m = runBlockAt(t, m, 0)
	if got := blockText(m, 0); !strings.Contains(got, "[from-process]") {
		t.Errorf("output = %q", got)
	}
}

// TestResumedSessionGetsCurrentEnvFile: a resume snapshots the host
// environment from the current process (SPEC.md §4.2), so it sees the .env as
// it is now, and the saved session holds none of its values.
func TestResumedSessionGetsCurrentEnvFile(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)

	m, path := hostEnvViewer(t, merged(t, "API_KEY=first-secret-value\n"))
	m = runBlockAt(t, m, 2)
	if got := blockText(m, 2); !strings.Contains(got, "length 18") {
		t.Fatalf("first run output = %q", got)
	}

	snap, err := session.Load(path)
	if err != nil || snap == nil {
		t.Fatalf("no snapshot saved: %v", err)
	}
	files := 0
	err = filepath.WalkDir(filepath.Join(configDir, "exmd"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "first-secret-value") {
			t.Errorf("%s holds a .env value", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no saved files were checked")
	}

	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// The file changed between sessions: the resume must see the new value.
	resumed, _ := NewWithSnapshot(res, nil, snap).
		WithHostEnv(merged(t, "API_KEY=second\n")).
		Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = runBlockAt(t, resumed.(Model), 2)
	if got := blockText(m, 2); !strings.Contains(got, "length 6") {
		t.Errorf("resumed output = %q, want the current .env value", got)
	}
}
