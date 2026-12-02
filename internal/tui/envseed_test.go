package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/session"
)

const seedDoc = "---\n" +
	"type: runbook\n" +
	"globals: {TOKEN: \"default\", BARE}\n" +
	"---\n" +
	"# Seeds\n\n" +
	"```bash exec\n" +
	"echo \"show [$TOKEN] [${BARE-unset}] [${EXTRA-unset}] [${PLAIN-unset}]\"\n" +
	"```\n\n" +
	"```bash exec\n" +
	"export TOKEN=changed-by-block\n" +
	"```\n"

func layer(source string, declare bool, kv ...string) doc.EnvLayer {
	l := doc.EnvLayer{Source: source, Declare: declare}
	for i := 0; i+1 < len(kv); i += 2 {
		l.Vars = append(l.Vars, doc.EnvVar{Name: kv[i], Value: kv[i+1]})
	}
	return l
}

func seedViewer(t *testing.T, overrides map[string]string, host []string, layers ...doc.EnvLayer) (Model, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seed.md")
	if err := os.WriteFile(path, []byte(seedDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	res.Doc.ApplyEnv(layers)
	m, _ := New(res, overrides).WithHostEnv(host).WithEnvLayers(layers).
		Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m.(Model), path
}

func TestGlobalPrecedenceInBlocks(t *testing.T) {
	for _, tc := range []struct {
		name      string
		overrides map[string]string
		layers    []doc.EnvLayer
		want      string
	}{
		{"default only", nil, nil, "show [default] [unset] [unset] [unset]"},
		{"shell beats default", nil,
			[]doc.EnvLayer{layer("shell", false, "TOKEN", "shell", "BARE", "b-shell")},
			"show [shell] [b-shell] [unset] [unset]"},
		{".env beats shell", nil,
			[]doc.EnvLayer{layer("shell", false, "TOKEN", "shell"), layer(".env", false, "TOKEN", "dot")},
			"show [dot] [unset] [unset] [unset]"},
		{"env-file beats .env", nil,
			[]doc.EnvLayer{layer("shell", false, "TOKEN", "shell"), layer(".env", false, "TOKEN", "dot"), layer("a.env", true, "TOKEN", "a")},
			"show [a] [unset] [unset] [unset]"},
		{"later env-file beats earlier", nil,
			[]doc.EnvLayer{layer("a.env", true, "TOKEN", "a"), layer("b.env", true, "TOKEN", "b")},
			"show [b] [unset] [unset] [unset]"},
		{"--set beats everything", map[string]string{"TOKEN": "set"},
			[]doc.EnvLayer{layer("shell", false, "TOKEN", "shell"), layer("a.env", true, "TOKEN", "a")},
			"show [set] [unset] [unset] [unset]"},
		{"env-file declares a new global", nil,
			[]doc.EnvLayer{layer("a.env", true, "EXTRA", "x")},
			"show [default] [unset] [x] [unset]"},
		{".env does not declare globals", nil,
			[]doc.EnvLayer{layer(".env", false, "EXTRA", "x")},
			"show [default] [unset] [unset] [unset]"},
		{"shell does not declare globals", nil,
			[]doc.EnvLayer{layer("shell", false, "EXTRA", "x")},
			"show [default] [unset] [unset] [unset]"},
		{"--set can target an env-file global", map[string]string{"EXTRA": "set"},
			[]doc.EnvLayer{layer("a.env", true, "EXTRA", "x")},
			"show [default] [unset] [set] [unset]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			m, _ := seedViewer(t, tc.overrides, nil, tc.layers...)
			m = runBlockAt(t, m, 0)
			if got := blockText(m, 0); !strings.Contains(got, tc.want) {
				t.Errorf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestHostEnvironmentOfADeclaredNameIsMasked: a plain environment variable of
// a declared name never reaches a block on its own, only through the global.
func TestHostEnvironmentOfADeclaredNameIsMasked(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := seedViewer(t, nil, []string{"TOKEN=host", "BARE=host", "PLAIN=kept"})
	m = runBlockAt(t, m, 0)
	if got := blockText(m, 0); !strings.Contains(got, "show [default] [unset] [unset] [kept]") {
		t.Errorf("output = %q", got)
	}
}

func TestEnvPageLabelsGlobalOrigins(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := seedViewer(t, map[string]string{"BARE": "typed"}, nil,
		layer("shell", false, "TOKEN", "s", "BARE", "s"),
		layer("prod.env", true, "EXTRA", "x"))
	got := map[string]string{}
	for _, r := range m.envRows() {
		if r.kind == envRowVar && r.name != "API_KEY" {
			got[r.name] = r.label
		}
	}
	for name, want := range map[string]string{
		"TOKEN": "from shell",
		"BARE":  "--set",
		"EXTRA": "from prod.env",
	} {
		if got[name] != want {
			t.Errorf("%s: label = %q, want %q", name, got[name], want)
		}
	}
	if !strings.Contains(strings.Join(envNames(m, "Globals"), ","), "EXTRA") {
		t.Errorf("env-file globals are missing from the Globals section: %v", envNames(m, "Globals"))
	}
}

func TestEnvStatusLabelsForLaterSources(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	report := EnvReport{Source: ".env", Entries: sampleReport().Entries}
	layers := []doc.EnvLayer{layer(".env", false, "TOKEN", "file-token"), layer("prod.env", true, "TOKEN", "prod")}
	m, _ := seedViewer(t, nil, nil, layers...)
	m = m.WithEnvReport(report)
	if got := m.envStatus(report.Entries[2]); got != "overridden by prod.env" {
		t.Errorf("label = %q", got)
	}
	m.overrides = map[string]string{"TOKEN": "typed"}
	if got := m.envStatus(report.Entries[2]); got != "--set wins" {
		t.Errorf("label = %q", got)
	}
}

// TestSeededValuesAreNotSaved: values from the environment are secrets; the
// saved globals never hold them, but values a block changed are kept.
// (Block output is saved as before; see --no-session.)
func TestSeededValuesAreNotSaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	layers := []doc.EnvLayer{
		layer(".env", false, "TOKEN", "dot-secret-1"),
		layer("p.env", true, "BARE", "file-secret-2", "EXTRA", "file-secret-3"),
	}
	m, path := seedViewer(t, nil, nil, layers...)
	m = runBlockAt(t, m, 0)

	snap, err := session.Load(path)
	if err != nil || snap == nil {
		t.Fatalf("no snapshot: %v", err)
	}
	if len(snap.Globals) != 0 {
		t.Errorf("saved globals = %v, want none", snap.Globals)
	}
	if len(snap.Absent) != 0 {
		t.Errorf("saved absent = %v", snap.Absent)
	}

	runBlockAt(t, m, 1)
	snap, _ = session.Load(path)
	if snap.Globals["TOKEN"] != "changed-by-block" || len(snap.Globals) != 1 {
		t.Errorf("saved globals = %v, want only the block's change", snap.Globals)
	}
	for _, run := range snap.Runs {
		for name := range run.After.Globals {
			if name != "TOKEN" {
				t.Errorf("checkpoint holds %s", name)
			}
		}
	}
}

// TestResumeRefillsSeededGlobalsFromTheCurrentEnvironment: what the
// environment gave a global is read again on resume.
func TestResumeRefillsSeededGlobalsFromTheCurrentEnvironment(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	first := []doc.EnvLayer{layer("p.env", true, "EXTRA", "one", "BARE", "b-one")}
	m, path := seedViewer(t, nil, nil, first...)
	runBlockAt(t, m, 0)

	snap, err := session.Load(path)
	if err != nil || snap == nil {
		t.Fatalf("no snapshot: %v", err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	second := []doc.EnvLayer{layer("p.env", true, "EXTRA", "two", "BARE", "b-two")}
	res.Doc.ApplyEnv(second)
	resumed, _ := NewWithSnapshot(res, nil, snap).WithEnvLayers(second).
		Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = runBlockAt(t, resumed.(Model), 0)
	if got := blockText(m, 0); !strings.Contains(got, "show [default] [b-two] [two] [unset]") {
		t.Errorf("output = %q", got)
	}
}

func TestResumeKeepsAChangeABlockMade(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	layers := []doc.EnvLayer{layer("shell", false, "TOKEN", "env-token")}
	m, path := seedViewer(t, nil, nil, layers...)
	runBlockAt(t, m, 1)

	snap, _ := session.Load(path)
	res, _ := doc.Load(path)
	res.Doc.ApplyEnv(layers)
	resumed, _ := NewWithSnapshot(res, nil, snap).WithEnvLayers(layers).
		Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = runBlockAt(t, resumed.(Model), 0)
	if got := blockText(m, 0); !strings.Contains(got, "show [changed-by-block]") {
		t.Errorf("output = %q; the block's change must beat the environment", got)
	}
}

// TestReloadKeepsEnvFileGlobals: the document is read again from disk, but
// the variables that came from --env-file are not part of it.
func TestReloadKeepsEnvFileGlobals(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := seedViewer(t, nil, nil, layer("p.env", true, "EXTRA", "kept"))
	m = runBlockAt(t, m, 0)
	m.reloadDocument()
	if strings.HasPrefix(m.flash, "reload failed") {
		t.Fatal(m.flash)
	}
	if _, ok := m.doc.Globals["EXTRA"]; !ok {
		t.Fatal("EXTRA vanished from the globals after a reload")
	}
	m = runBlockAt(t, m, 0)
	if got := blockText(m, 0); !strings.Contains(got, "[kept]") {
		t.Errorf("output after reload = %q", got)
	}
}

// TestEnvironmentSeededGlobalsAreHiddenUntilShown: a value from the shell or
// an env file can be a secret; a default or a typed --set is not.
func TestEnvironmentSeededGlobalsAreHiddenUntilShown(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := seedViewer(t, map[string]string{"BARE": "typed-value"}, nil,
		layer("shell", false, "TOKEN", "shell-secret"),
		layer("p.env", true, "EXTRA", "file-secret"))
	m = gotoEnvPage(m)
	view := screen(m)
	for _, secret := range []string{"shell-secret", "file-secret"} {
		if strings.Contains(view, secret) {
			t.Errorf("%s is visible before it was asked for", secret)
		}
	}
	if !strings.Contains(view, "typed-value") {
		t.Error("a --set value is not a secret and should show")
	}
	m = pressKey(m, runeKey('s'))
	view = screen(m)
	for _, secret := range []string{"shell-secret", "file-secret"} {
		if !strings.Contains(view, secret) {
			t.Errorf("%s is missing after s", secret)
		}
	}
}

// TestBlockChangeMakesAGlobalVisibleAgain: once a block sets the value it is
// no longer what the environment gave.
func TestBlockChangeMakesAGlobalVisibleAgain(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := seedViewer(t, nil, nil, layer("shell", false, "TOKEN", "shell-secret"))
	m = runBlockAt(t, m, 1)
	for _, r := range m.envRows() {
		if r.kind == envRowVar && r.name == "TOKEN" && r.secret {
			t.Error("TOKEN is still hidden after a block set it")
		}
	}
}
