package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/theme"
	"github.com/michaelishri/exmd/internal/tui"
)

const tuiUsage = "usage: exmd DOC [--state FILE [--from-state TEMPLATE] [--force]] [--set KEY=VALUE]... [--theme NAME] [--no-session] [--no-env-file]"

// cmdTUI opens a document in the viewer. Execution lives here; headless
// verbs never run blocks. --state, --from-state and --force choose the state
// file; --set KEY=VALUE gives a variable a value at launch; --theme selects
// the palette; --no-session turns session saving off; --no-env-file stops
// ./.env from being read. Flags may come in any position.
func cmdTUI(args []string) int {
	args, noSession := extractBool(args, "--no-session")
	args, envOpts := parseEnvFileFlags(args)
	args, stateOpt, err := parseStateFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return 2
	}
	themeName, args, err := parseTheme(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return 2
	}
	sets, positional, err := parseSetArgs(args)
	if errors.Is(err, errHelp) {
		fmt.Println(usage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, tuiUsage)
		return 2
	}

	if _, code := applyInvocationTheme(themeName); code != 0 {
		return code
	}
	res, code := loadForViewer(positional[0])
	if res == nil {
		return code
	}
	he, code := loadHostEnv(envOpts)
	if code != 0 {
		return code
	}
	return launchTUI(res, sets, stateOpt, nil, !noSession, he)
}

// applyInvocationTheme resolves the theme once per invocation and points the
// viewer and the diagnostics at it.
func applyInvocationTheme(name string) (theme.Theme, int) {
	th, err := resolveInvocationTheme(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return th, 2
	}
	tui.SetTheme(th)
	setDiagnosticTheme(th)
	return th, 0
}

// loadForViewer loads a document and runs pre-flight before anything can
// execute. A document with errors is refused with all of
// them reported at once.
func loadForViewer(path string) (*doc.Result, int) {
	res, code := loadDoc(path)
	if res == nil {
		return nil, code
	}
	res.Preflight()
	res.Sort()
	printDiagnostics(res)
	if res.HasErrors() {
		fmt.Fprintln(stderr, styleDim.Render("fix the issues above; `exmd check` reports them all at once"))
		return nil, 2
	}
	return res, 0
}

// launchTUI is shared by fresh opens and resumes. A non-nil snapshot restores
// the saved viewer state; the underlying exec.Session is always created fresh.
// saveSessions is false for --no-session; the save_sessions preference can
// also turn saving off. he is the environment the blocks inherit. The state
// file is prepared here, after the terminal check, so a launch that cannot
// start creates nothing.
func launchTUI(res *doc.Result, sets setList, so stateOpts, snap *session.Snapshot, saveSessions bool, he hostEnv) int {
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Fprintf(os.Stderr, "exmd: the TUI needs an interactive terminal; try `exmd check %s`\n", termsafe.Visible(res.Doc.Path))
		return 2
	}
	if cfg, err := config.Load(); err == nil && !cfg.SessionsEnabled() {
		saveSessions = false
	}
	rs, err := prepareState(so, sets)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %s\n", termsafe.Visible(err.Error()))
		return 2
	}

	var model tui.Model
	if snap != nil {
		model = tui.NewWithSnapshot(res, sets.toMap(), snap)
	} else {
		model = tui.New(res, sets.toMap())
	}
	// The state file's message comes first: it is the one that says what the
	// run is using, and the footer cuts long text at the end.
	if rs != nil {
		model = model.WithState(rs.path, rs.file).AddNotice(rs.notice)
	}
	if snap == nil && saveSessions {
		if old, err := session.Load(res.Doc.Path, so.path); err == nil && old != nil {
			model = model.AddNotice("a saved session exists — quit and reopen with --resume to restore it; running a block replaces it")
		}
	}
	if !saveSessions {
		model = model.WithoutSessionSaving()
	}
	model = model.WithHostEnv(he.env).WithEnvReport(he.report)
	if he.notice != "" {
		model = model.AddNotice(he.notice)
	}
	final, err := tea.NewProgram(model).Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return 2
	}
	if m, ok := final.(tui.Model); ok && m.SessionSaved() && snap == nil {
		fmt.Printf("Session saved — resume with: %s\n", resumeCommand(res.Doc.Path, so.path))
	}
	return 0
}

// resumeCommand is the command line that reopens a saved session.
func resumeCommand(docPath, statePath string) string {
	cmd := "exmd " + shellQuote(termsafe.Visible(docPath))
	if statePath != "" {
		cmd += " --state " + shellQuote(termsafe.Visible(statePath))
	}
	return cmd + " --resume"
}

// shellQuote quotes a path for a shell only when it needs it.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+=:,@%", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
