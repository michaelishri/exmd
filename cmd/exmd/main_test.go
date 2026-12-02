package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/theme"
)

const demo = "../../examples/demo/demo.md"

func TestParseFlag(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		want   []string
		rest   []string
		hasErr bool
	}{
		{"long separate", []string{"--width", "40", "doc"}, []string{"40"}, []string{"doc"}, false},
		{"long equals", []string{"--width=40", "doc"}, []string{"40"}, []string{"doc"}, false},
		{"short separate", []string{"-width", "40", "doc"}, []string{"40"}, []string{"doc"}, false},
		{"short equals", []string{"-width=40", "doc"}, []string{"40"}, []string{"doc"}, false},
		{"repeated", []string{"--width=40", "-width=80"}, []string{"40", "80"}, nil, false},
		{"missing value", []string{"doc", "--width"}, nil, nil, true},
		{"unknown flag is positional", []string{"--other", "doc"}, nil, []string{"--other", "doc"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values, rest, err := parseFlag(tt.args, "width", "width")
			if tt.hasErr {
				if err == nil {
					t.Fatal("want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseFlag: %v", err)
			}
			if !reflect.DeepEqual(values, tt.want) {
				t.Errorf("values = %v, want %v", values, tt.want)
			}
			if !reflect.DeepEqual(rest, tt.rest) {
				t.Errorf("rest = %v, want %v", rest, tt.rest)
			}
		})
	}
}

func TestParseSetArgs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantKeys []string
		wantPos  []string
		wantErr  error
		hasErr   bool
	}{
		{"long", []string{"doc", "--set", "A=1"}, []string{"A"}, []string{"doc"}, nil, false},
		{"short", []string{"doc", "-set", "A=1"}, []string{"A"}, []string{"doc"}, nil, false},
		{"short equals", []string{"doc", "-set=A=1"}, []string{"A"}, []string{"doc"}, nil, false},
		{"many", []string{"--set=A=1", "doc", "-set", "B=2"}, []string{"A", "B"}, []string{"doc"}, nil, false},
		{"help", []string{"doc", "-h"}, nil, nil, errHelp, false},
		{"long help", []string{"doc", "--help"}, nil, nil, errHelp, false},
		{"missing value", []string{"doc", "--set"}, nil, nil, nil, true},
		{"bad value", []string{"doc", "--set", "BAD"}, nil, nil, nil, true},
		{"bad name", []string{"doc", "--set", "1X=y"}, nil, nil, nil, true},
		{"dashed name", []string{"doc", "--set", "A-B=y"}, nil, nil, nil, true},
		{"reserved name", []string{"doc", "--set", "PATH=/x"}, nil, nil, nil, true},
		{"shell variable", []string{"doc", "--set", "PWD=/x"}, nil, nil, nil, true},
		{"empty value is fine", []string{"doc", "--set", "A="}, []string{"A"}, []string{"doc"}, nil, false},
		{"value with equals", []string{"doc", "--set", "A=b=c"}, []string{"A"}, []string{"doc"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sets, pos, err := parseSetArgs(tt.args)
			if tt.hasErr {
				if err == nil {
					t.Fatal("want error")
				}
				return
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && err != nil {
				t.Fatalf("parseSetArgs: %v", err)
			}
			var keys []string
			for _, kv := range sets {
				keys = append(keys, kv.key)
			}
			if !reflect.DeepEqual(keys, tt.wantKeys) {
				t.Errorf("keys = %v, want %v", keys, tt.wantKeys)
			}
			if !reflect.DeepEqual(pos, tt.wantPos) {
				t.Errorf("positional = %v, want %v", pos, tt.wantPos)
			}
		})
	}
}

func TestParsePrintArgs(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantWidth int
		wantTheme string
		hasErr    error
		fails     bool
	}{
		{"no flags", []string{"doc"}, 0, "", nil, false},
		{"long width", []string{"--width", "40", "doc"}, 40, "", nil, false},
		{"short equals width", []string{"-width=40", "doc"}, 40, "", nil, false},
		{"theme", []string{"--theme=dark", "doc"}, 0, "dark", nil, false},
		{"both", []string{"doc", "-width=80", "-theme=notty"}, 80, "notty", nil, false},
		{"last width wins", []string{"--width=40", "-width=80", "doc"}, 80, "", nil, false},
		{"help", []string{"doc", "-h"}, 0, "", errHelp, false},
		{"zero width", []string{"--width=0", "doc"}, 0, "", nil, true},
		{"negative width", []string{"--width=-1", "doc"}, 0, "", nil, true},
		{"bad width", []string{"--width=x", "doc"}, 0, "", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			themeName, width, pos, err := parsePrintArgs(tt.args)
			if tt.fails {
				if err == nil {
					t.Fatal("want error")
				}
				return
			}
			if tt.hasErr != nil && !errors.Is(err, tt.hasErr) {
				t.Fatalf("err = %v, want %v", err, tt.hasErr)
			}
			if tt.hasErr == nil && err != nil {
				t.Fatalf("parsePrintArgs: %v", err)
			}
			if width != tt.wantWidth || themeName != tt.wantTheme {
				t.Errorf("got width=%d theme=%q, want %d/%q", width, themeName, tt.wantWidth, tt.wantTheme)
			}
			if tt.hasErr == nil && len(pos) != 1 {
				t.Errorf("positional = %v, want one document", pos)
			}
		})
	}
}

// TestUsageListsThemes keeps the help text in step with the theme registry.
func TestUsageListsThemes(t *testing.T) {
	for _, name := range theme.Names() {
		if !strings.Contains(usage, name) {
			t.Errorf("usage does not list theme %q", name)
		}
	}
}

// TestResolveInvocationTheme checks flag-over-config-over-default precedence.
func TestResolveInvocationTheme(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	wantDefault, err := resolveTheme("")
	if err != nil {
		t.Fatal(err)
	}

	if got, err := resolveInvocationTheme(""); err != nil || got.Name != wantDefault.Name {
		t.Fatalf("default = %q, %v; want %q", got.Name, err, wantDefault.Name)
	}

	if err := config.Save(config.Config{Theme: "catppuccin-mocha"}); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveInvocationTheme(""); err != nil || got.Name != "catppuccin-mocha" {
		t.Fatalf("saved theme = %q, %v", got.Name, err)
	}
	if got, err := resolveInvocationTheme("one-dark"); err != nil || got.Name != "one-dark" {
		t.Fatalf("flag override = %q, %v", got.Name, err)
	}

	if err := config.Save(config.Config{Theme: "no-such-theme"}); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveInvocationTheme(""); err != nil || got.Name != wantDefault.Name {
		t.Fatalf("invalid saved theme = %q, %v; want default %q",
			got.Name, err, wantDefault.Name)
	}
}

// TestDiagnosticThemeFollowsSelection checks that warnings printed before
// the TUI use the palette chosen with --theme.
func TestDiagnosticThemeFollowsSelection(t *testing.T) {
	prev := diagnosticPalette
	defer setDiagnosticTheme(prev)

	setDiagnosticTheme(theme.CatppuccinLatte)
	want := lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(theme.CatppuccinLatte.Error))).Render("x")
	if got := styleErr.Render("x"); got != want {
		t.Errorf("diagnostic style = %q, want %q", got, want)
	}
}

func TestRunExitCodes(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"no args", nil, 2},
		{"help", []string{"--help"}, 0},
		{"version", []string{"version"}, 0},
		{"check valid", []string{"check", demo}, 0},
		{"check missing", []string{"check", "does-not-exist.md"}, 2},
		{"list valid", []string{"list", demo}, 0},
		{"state without a state file", []string{"state", demo}, 0},
		{"state with --set", []string{"state", demo, "--set", "JOB_NAME=prod"}, 0},
		{"state bad --set", []string{"state", demo, "--set", "BAD"}, 2},
		{"state bad --set name", []string{"state", demo, "--set", "1X=y"}, 2},
		{"state reserved --set name", []string{"state", demo, "--set", "PATH=/x"}, 2},
		{"state needs a document", []string{"state"}, 2},
		{"state help", []string{"state", "--help"}, 0},
		{"globals is gone", []string{"globals", demo}, 2},
		{"print short width", []string{"print", demo, "-width=40"}, 0},
		{"print dark", []string{"print", demo, "--theme=dark"}, 0},
		{"print preset", []string{"print", demo, "--theme=catppuccin-mocha"}, 0},
		{"print alias", []string{"print", demo, "--theme=atom"}, 0},
		{"print notty", []string{"print", demo, "--theme=notty"}, 0},
		{"print bad theme", []string{"print", demo, "--theme=bogus"}, 2},
		{"tui bad theme", []string{demo, "--theme=bogus"}, 2},
		{"print help", []string{"print", demo, "-h"}, 0},
		{"unknown command", []string{"frobnicate"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := run(tt.args); got != tt.want {
				t.Errorf("run(%v) = %d, want %d", tt.args, got, tt.want)
			}
		})
	}
}
