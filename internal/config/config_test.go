package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissing(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Theme != "" {
		t.Fatalf("Theme = %q, want empty", c.Theme)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := Save(Config{Theme: "catppuccin-mocha"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Theme != "catppuccin-mocha" {
		t.Fatalf("Theme = %q", c.Theme)
	}
	info, err := os.Stat(filepath.Join(dir, "exmd", "config.yaml"))
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestLoadMalformed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "exmd", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("theme: [not, a, string]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load accepted malformed YAML")
	}
}

func TestSessionsEnabled(t *testing.T) {
	off, on := false, true
	for _, tc := range []struct {
		yaml string
		want bool
	}{
		{"", true},
		{"theme: dark\n", true},
		{"save_sessions: true\n", true},
		{"save_sessions: false\n", false},
	} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		path := filepath.Join(dir, "exmd", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := c.SessionsEnabled(); got != tc.want {
			t.Errorf("%q: SessionsEnabled = %v, want %v", tc.yaml, got, tc.want)
		}
	}
	if !(Config{SaveSessions: &on}).SessionsEnabled() || (Config{SaveSessions: &off}).SessionsEnabled() {
		t.Error("explicit values not honoured")
	}
}

func TestEnvFileEnabled(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want bool
	}{
		{"", true},
		{"theme: dark\n", true},
		{"load_env_file: true\n", true},
		{"load_env_file: false\n", false},
		{"save_sessions: false\n", true},
	} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		path := filepath.Join(dir, "exmd", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := c.EnvFileEnabled(); got != tc.want {
			t.Errorf("%q: EnvFileEnabled = %v, want %v", tc.yaml, got, tc.want)
		}
	}
}

// TestLoadEnvFileRoundTrips: the preference survives a save and does not
// disturb the other preferences.
func TestLoadEnvFileRoundTrips(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	off := false
	if err := Save(Config{Theme: "nord", SaveSessions: &off, LoadEnvFile: &off}); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != "nord" || c.SessionsEnabled() || c.EnvFileEnabled() {
		t.Errorf("round trip lost a value: %+v", c)
	}
}

// TestWrapOutputDefaultsOffAndRoundTrips: wrapping is off unless saved on,
// and saving it leaves the other preferences alone.
func TestWrapOutputDefaultsOffAndRoundTrips(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if (Config{}).WrapOutputEnabled() {
		t.Fatal("wrapping must default to off")
	}
	on, off := true, false
	if err := Save(Config{Theme: "nord", LoadEnvFile: &off, WrapOutput: &on}); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.WrapOutputEnabled() || c.Theme != "nord" || c.EnvFileEnabled() {
		t.Errorf("round trip lost a value: %+v", c)
	}
	if err := Save(Config{WrapOutput: &off}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.WrapOutputEnabled() || c.WrapOutput == nil {
		t.Errorf("an explicit false must stay false: %+v", c)
	}
}

// TestParallelRunsDefaultsOffAndRoundTrips: running several blocks at
// once is off unless saved on, and saving it leaves the other
// preferences alone.
func TestParallelRunsDefaultsOffAndRoundTrips(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if (Config{}).ParallelRunsEnabled() {
		t.Fatal("parallel runs must default to off")
	}
	for yaml, want := range map[string]bool{
		"":                             false,
		"theme: dark\n":                false,
		"allow_parallel_runs: true\n":  true,
		"allow_parallel_runs: false\n": false,
		"wrap_output: true\n":          false,
	} {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		path := filepath.Join(dir, "exmd", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := c.ParallelRunsEnabled(); got != want {
			t.Errorf("%q: ParallelRunsEnabled = %v, want %v", yaml, got, want)
		}
	}

	on, off := true, false
	if err := Save(Config{Theme: "nord", WrapOutput: &on, AllowParallelRuns: &on}); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !c.ParallelRunsEnabled() || c.Theme != "nord" || !c.WrapOutputEnabled() || !c.EnvFileEnabled() {
		t.Errorf("round trip lost a value: %+v", c)
	}
	if err := Save(Config{AllowParallelRuns: &off}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.ParallelRunsEnabled() || c.AllowParallelRuns == nil {
		t.Errorf("an explicit false must stay false: %+v", c)
	}
}

// TestSaveIsAtomic: saving replaces the file in one step and leaves no
// temporary files behind.
func TestSaveIsAtomic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	for _, name := range []string{"dark", "nord"} {
		if err := Save(Config{Theme: name}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "exmd"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.yaml" {
		t.Fatalf("config dir holds %v, want only config.yaml", entries)
	}
	if c, _ := Load(); c.Theme != "nord" {
		t.Fatalf("theme = %q", c.Theme)
	}
	if d, _ := Dir(); d != filepath.Join(dir, "exmd") {
		t.Fatalf("Dir = %q", d)
	}
}
