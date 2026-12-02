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
	"github.com/michaelishri/exmd/internal/statefile"
)

const hostEnvDoc = "# Env\n\n" +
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
	return hostEnvViewerState(t, env, "")
}

// hostEnvViewerState is hostEnvViewer run against a state file with the given
// content (none when it is empty).
func hostEnvViewerState(t *testing.T, env []string, state string) (Model, string) {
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
	m := New(res, nil)
	if state != "" {
		m, _ = withState(t, m, state)
	}
	mm, _ := m.WithHostEnv(env).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return mm.(Model), path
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
	if got := blockText(m, 0); !strings.Contains(got, "bash [from-file] [] [unset]") {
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

// TestStateVariablesMaskTheEnvironment: a variable in the state file replaces
// the same name from the shell and from .env. A state variable with an empty
// value is set but empty, so it hides the others too.
func TestStateVariablesMaskTheEnvironment(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MASKED", "from-shell")
	m, _ := hostEnvViewerState(t, merged(t, "API_KEY=k\nMASKED=from-file\nBARE=from-file\n"), "MASKED=from-state\nBARE=\n")
	m = runBlockAt(t, m, 0)
	got := blockText(m, 0)
	if !strings.Contains(got, "bash [k] [from-state] []") {
		t.Errorf("output = %q; the state file must beat the shell and .env, even with an empty value", got)
	}
}

// TestPrecedenceShellEnvFileStateSet checks the whole order, lowest first.
func TestPrecedenceShellEnvFileStateSet(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, tc := range []struct {
		name   string
		shell  string
		env    string
		state  string
		sets   map[string]string
		want   string
		wantKV string // state file after the launcher writes --set
	}{
		{"shell only", "s", "", "", nil, "bash [s]", ""},
		{"env file beats shell", "s", "f", "", nil, "bash [f]", ""},
		{"state beats env file", "s", "f", "MASKED=st\n", nil, "bash [st]", ""},
		{"--set beats state", "s", "f", "MASKED=st\n", map[string]string{"MASKED": "set"}, "bash [set]", ""},
		{"--set without a state file", "s", "f", "", map[string]string{"MASKED": "set"}, "bash [set]", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MASKED", tc.shell)
			env := "API_KEY=k\n"
			if tc.env != "" {
				env += "MASKED=" + tc.env + "\n"
			}
			path := filepath.Join(t.TempDir(), "env.md")
			if err := os.WriteFile(path, []byte("```bash exec\necho \"bash [$MASKED]\"\n```\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			res, _ := doc.Load(path)
			m := New(res, tc.sets)
			if tc.state != "" {
				statePath := writeStateFile(t, tc.state)
				f, err := statefile.Read(statePath)
				if err != nil {
					t.Fatal(err)
				}
				for k, v := range tc.sets {
					_ = f.Set(k, v) // what the launcher does
				}
				m = m.WithState(statePath, f)
			}
			mm, _ := m.WithHostEnv(merged(t, env)).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			got := runBlockAt(t, mm.(Model), 0)
			if out := blockText(got, 0); !strings.Contains(out, tc.want) {
				t.Errorf("output = %q, want %q", out, tc.want)
			}
		})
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
// environment from the current process, so it sees the .env as it is now, and
// the saved session holds none of its values.
func TestResumedSessionGetsCurrentEnvFile(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)

	m, path := hostEnvViewer(t, merged(t, "API_KEY=first-secret-value\n"))
	m = runBlockAt(t, m, 2)
	if got := blockText(m, 2); !strings.Contains(got, "length 18") {
		t.Fatalf("first run output = %q", got)
	}

	snap, err := session.Load(path, "")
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
