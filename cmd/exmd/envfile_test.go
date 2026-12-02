package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/session"
)

const envDocSource = "# T\n\n```bash exec\necho hi\n```\n"

// envSandbox gives a test an empty config dir, a document in its own
// directory, and a separate working directory to run from. Returns both.
func envSandbox(t *testing.T) (docPath, cwd string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	docDir := t.TempDir()
	docPath = filepath.Join(docDir, "runbook.md")
	if err := os.WriteFile(docPath, []byte(envDocSource), 0o600); err != nil {
		t.Fatal(err)
	}
	cwd = t.TempDir()
	t.Chdir(cwd)
	return docPath, cwd
}

func writeEnvFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setLoadEnvFile(t *testing.T, on bool) {
	t.Helper()
	if err := config.Save(config.Config{LoadEnvFile: &on}); err != nil {
		t.Fatal(err)
	}
}

func TestParseEnvFileFlags(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantRest []string
		want     envFileOpts
	}{
		{"none", []string{"doc"}, []string{"doc"}, envFileOpts{}},
		{"no-env-file", []string{"doc", "--no-env-file"}, []string{"doc"}, envFileOpts{disabled: true}},
		{"no-env-file first", []string{"--no-env-file", "doc"}, []string{"doc"}, envFileOpts{disabled: true}},
		{"mixed with other flags", []string{"--set", "A=1", "doc", "--no-env-file", "--theme", "nord"}, []string{"--set", "A=1", "doc", "--theme", "nord"}, envFileOpts{disabled: true}},
		// --env-file is gone: it is left for the caller to reject as unknown.
		{"env-file is not a flag", []string{"doc", "--env-file", "x.env"}, []string{"doc", "--env-file", "x.env"}, envFileOpts{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rest, got := parseEnvFileFlags(tc.args)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("opts = %+v, want %+v", got, tc.want)
			}
			if !reflect.DeepEqual(rest, tc.wantRest) {
				t.Errorf("rest = %v, want %v", rest, tc.wantRest)
			}
		})
	}
}

func TestResolveHostEnvLoadsCurrentDirectory(t *testing.T) {
	_, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "API_KEY=abc\nREGION=eu\n")

	he, err := resolveHostEnv(envFileOpts{}, []string{"HOME=/h"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"HOME=/h", "API_KEY=abc", "REGION=eu"}
	if !reflect.DeepEqual(he.env, want) {
		t.Errorf("env = %v, want %v", he.env, want)
	}
	if he.notice != "loaded 2 variable(s) from .env" {
		t.Errorf("notice = %q", he.notice)
	}
}

func TestResolveHostEnvMissingDefaultIsQuiet(t *testing.T) {
	envSandbox(t)
	he, err := resolveHostEnv(envFileOpts{}, []string{"A=1"})
	if err != nil || he.env != nil || he.notice != "" {
		t.Fatalf("got %+v, %v; want nothing and no error", he, err)
	}
}

func TestResolveHostEnvFileWinsOverProcess(t *testing.T) {
	_, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "A=file\nB=file\n")
	he, err := resolveHostEnv(envFileOpts{}, []string{"A=real"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(he.env, []string{"A=file", "B=file"}) {
		t.Errorf("env = %v", he.env)
	}
	if he.notice != "loaded 2 variable(s) from .env" {
		t.Errorf("notice = %q", he.notice)
	}
}

func TestResolveHostEnvIgnoresBlockedNames(t *testing.T) {
	_, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "PATH=/evil\nLD_PRELOAD=x.so\nOK=1\n")
	he, err := resolveHostEnv(envFileOpts{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(he.env, []string{"OK=1"}) {
		t.Errorf("env = %v", he.env)
	}
	for _, want := range []string{"loaded 1 variable(s)", "ignored LD_PRELOAD, PATH"} {
		if !strings.Contains(he.notice, want) {
			t.Errorf("notice %q is missing %q", he.notice, want)
		}
	}
	if strings.Contains(he.notice, "evil") || strings.Contains(he.notice, "x.so") {
		t.Errorf("notice leaks a value: %q", he.notice)
	}
}

func TestResolveHostEnvNoticeNeverShowsValues(t *testing.T) {
	_, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "TOKEN=hunter2-secret\n")
	he, err := resolveHostEnv(envFileOpts{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(he.notice, "hunter2") {
		t.Errorf("notice leaks a value: %q", he.notice)
	}
}

func TestResolveHostEnvOptOut(t *testing.T) {
	t.Run("flag", func(t *testing.T) {
		_, cwd := envSandbox(t)
		writeEnvFile(t, cwd, ".env", "NOT A VALID LINE\n")
		he, err := resolveHostEnv(envFileOpts{disabled: true}, nil)
		if err != nil || he.env != nil {
			t.Fatalf("got %+v, %v; the file must not be read", he, err)
		}
	})
	t.Run("config off", func(t *testing.T) {
		_, cwd := envSandbox(t)
		setLoadEnvFile(t, false)
		writeEnvFile(t, cwd, ".env", "NOT A VALID LINE\n")
		he, err := resolveHostEnv(envFileOpts{}, nil)
		if err != nil || he.env != nil {
			t.Fatalf("got %+v, %v; the file must not be read", he, err)
		}
	})
	t.Run("config on", func(t *testing.T) {
		_, cwd := envSandbox(t)
		setLoadEnvFile(t, true)
		writeEnvFile(t, cwd, ".env", "A=1\n")
		he, err := resolveHostEnv(envFileOpts{}, nil)
		if err != nil || !reflect.DeepEqual(he.env, []string{"A=1"}) {
			t.Fatalf("got %+v, %v", he, err)
		}
	})
}

func TestResolveHostEnvErrors(t *testing.T) {
	t.Run("malformed names the line, not the value", func(t *testing.T) {
		_, cwd := envSandbox(t)
		writeEnvFile(t, cwd, ".env", "OK=1\nTOKEN=\"hunter2-secret\n")
		_, err := resolveHostEnv(envFileOpts{}, nil)
		if err == nil || !strings.HasPrefix(err.Error(), ".env:2: ") {
			t.Fatalf("err = %v, want it to start with .env:2:", err)
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error leaks a value: %v", err)
		}
	})
	t.Run("directory", func(t *testing.T) {
		_, cwd := envSandbox(t)
		if err := os.Mkdir(filepath.Join(cwd, ".env"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := resolveHostEnv(envFileOpts{}, nil); err == nil {
			t.Fatal("a directory named .env must be an error")
		}
	})
}

func TestResolveHostEnvReadsCwdNotDocDir(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, filepath.Dir(docPath), ".env", "FROM=docdir\n")
	he, err := resolveHostEnv(envFileOpts{}, nil)
	if err != nil || he.env != nil {
		t.Fatalf("got %+v, %v; a .env next to the document must not be read", he, err)
	}
	writeEnvFile(t, cwd, ".env", "FROM=cwd\n")
	he, err = resolveHostEnv(envFileOpts{}, nil)
	if err != nil || !reflect.DeepEqual(he.env, []string{"FROM=cwd"}) {
		t.Fatalf("got %+v, %v", he, err)
	}
}

// The tests below drive the real command. Without a terminal the viewer stops
// at "needs an interactive terminal", so reaching that message proves the
// .env step succeeded and stopping earlier proves it failed.

const needsTerminal = "needs an interactive terminal"

func TestOpenWithGoodEnvFileReachesViewer(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "A=1\n")
	_, errOut, code := runCaptured(t, docPath)
	if code != 2 || !strings.Contains(errOut, needsTerminal) {
		t.Errorf("exit %d, stderr %q; want to reach the terminal check", code, errOut)
	}
}

func TestMalformedEnvFileStopsBeforeViewer(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "A=1\nBROKEN\n")

	for _, args := range [][]string{{docPath}, {docPath, "--resume"}} {
		if len(args) == 2 {
			snap := &session.Snapshot{Version: session.FormatVersion, DocPath: docPath, BlockSel: -1}
			if err := session.Save(snap); err != nil {
				t.Fatal(err)
			}
		}
		_, errOut, code := runCaptured(t, args...)
		if code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
		if !strings.Contains(errOut, ".env:2: expected NAME=VALUE") {
			t.Errorf("%v: stderr %q; want the file and line", args, errOut)
		}
		if strings.Contains(errOut, needsTerminal) {
			t.Errorf("%v: reached the viewer with a broken .env", args)
		}
	}
}

func TestEnvFileOptOutsSkipMalformedFile(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "BROKEN\n")

	_, errOut, code := runCaptured(t, docPath, "--no-env-file")
	if code != 2 || !strings.Contains(errOut, needsTerminal) {
		t.Errorf("--no-env-file: exit %d, stderr %q", code, errOut)
	}

	setLoadEnvFile(t, false)
	_, errOut, code = runCaptured(t, docPath)
	if code != 2 || !strings.Contains(errOut, needsTerminal) {
		t.Errorf("load_env_file: false: exit %d, stderr %q", code, errOut)
	}
}

// --env-file no longer exists: a state file takes its place.
func TestEnvFileFlagIsGone(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, cwd, "x.env", "A=1\n")
	for _, args := range [][]string{
		{docPath, "--env-file", "x.env"},
		{"--env-file", "x.env", docPath},
		{docPath, "--env-file=x.env"},
	} {
		_, errOut, code := runCaptured(t, args...)
		if code != 2 || strings.Contains(errOut, needsTerminal) {
			t.Errorf("%v: exit %d, stderr %q; want a usage error", args, code, errOut)
		}
	}
	if strings.Contains(usage, "--env-file") || strings.Contains(resumeUsage, "--env-file") {
		t.Error("the help still mentions --env-file")
	}
}

func TestFlagsMayPrecedeDocument(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "BROKEN\n")
	_, errOut, code := runCaptured(t, "--no-env-file", docPath)
	if code != 2 || !strings.Contains(errOut, needsTerminal) {
		t.Errorf("--no-env-file first: exit %d, stderr %q", code, errOut)
	}
}

// TestHeadlessVerbsNeverReadEnvFile: only commands that run blocks load a
// .env, so a broken one cannot affect reading a document.
func TestHeadlessVerbsNeverReadEnvFile(t *testing.T) {
	docPath, cwd := envSandbox(t)
	writeEnvFile(t, cwd, ".env", "BROKEN\n")
	for _, args := range [][]string{
		{"check", docPath},
		{"list", docPath},
		{"print", docPath, "--width", "60"},
	} {
		out, errOut, code := runCaptured(t, args...)
		if code != 0 {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
		if strings.Contains(out+errOut, ".env") {
			t.Errorf("%v: mentions .env:\n%s%s", args, out, errOut)
		}
	}
}

func TestUsageMentionsEnvFile(t *testing.T) {
	for _, want := range []string{"--no-env-file", "./.env", "load_env_file"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage is missing %q", want)
		}
	}
	if !strings.Contains(resumeUsage, "--no-env-file") {
		t.Error("resume usage is missing --no-env-file")
	}
}

func TestResolveHostEnvReport(t *testing.T) {
	t.Run("loaded", func(t *testing.T) {
		_, cwd := envSandbox(t)
		writeEnvFile(t, cwd, ".env", "A=file\nB=file\nPATH=/evil\n")
		he, err := resolveHostEnv(envFileOpts{}, []string{"A=real"})
		if err != nil {
			t.Fatal(err)
		}
		r := he.report
		if r.Source != ".env" || r.Note != "" || r.PrefOff {
			t.Errorf("report = %+v", r)
		}
		got := map[string]dotenv.Status{}
		for _, e := range r.Entries {
			got[e.Name] = e.Status
		}
		want := map[string]dotenv.Status{"A": dotenv.StatusOverrides, "B": dotenv.StatusLoaded, "PATH": dotenv.StatusBlocked}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("statuses = %v, want %v", got, want)
		}
	})
	t.Run("missing default", func(t *testing.T) {
		envSandbox(t)
		he, _ := resolveHostEnv(envFileOpts{}, nil)
		if he.report.Note != "no .env file in the current directory" || len(he.report.Entries) != 0 || he.env != nil {
			t.Errorf("report = %+v", he.report)
		}
	})
	t.Run("empty file", func(t *testing.T) {
		_, cwd := envSandbox(t)
		writeEnvFile(t, cwd, ".env", "# nothing here\n")
		he, _ := resolveHostEnv(envFileOpts{}, nil)
		if he.report.Note != "the file has no variables" || he.report.Source != ".env" {
			t.Errorf("report = %+v", he.report)
		}
	})
	t.Run("flag off", func(t *testing.T) {
		envSandbox(t)
		he, _ := resolveHostEnv(envFileOpts{disabled: true}, nil)
		if he.report.Note != "turned off by --no-env-file" || he.report.PrefOff || he.env != nil {
			t.Errorf("report = %+v", he.report)
		}
	})
	t.Run("preference off", func(t *testing.T) {
		envSandbox(t)
		setLoadEnvFile(t, false)
		he, _ := resolveHostEnv(envFileOpts{}, nil)
		if he.report.Note != "turned off in settings" || !he.report.PrefOff || he.env != nil {
			t.Errorf("report = %+v", he.report)
		}
	})
}
