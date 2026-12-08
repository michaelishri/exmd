package main

import (
	"errors"
	"fmt"
	"os"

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
// ./.env from being read. Flags may come in any position. A session saved for
// the document and state file is offered for resuming when the viewer opens.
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
	return launchTUI(res, sets, stateOpt, !noSession, he)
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

// launchTUI opens the viewer. When a session was saved for this document and
// state file, the viewer asks whether to resume it; a snapshot that cannot be
// read at all is passed on as the reason it cannot be restored. The
// underlying exec.Session is always created fresh. saveSessions is false for
// --no-session; the save_sessions preference can also turn saving off. he is
// the environment the blocks inherit. The state file is prepared here, after
// the terminal check, so a launch that cannot start creates nothing.
func launchTUI(res *doc.Result, sets setList, so stateOpts, saveSessions bool, he hostEnv) int {
	return launchTUIWith(res, sets, so, nil, saveSessions, he)
}

// launchTUIWith is launchTUI for a session that was already chosen, as
// `exmd resume` does: snap is restored at once and no question is asked.
func launchTUIWith(res *doc.Result, sets setList, so stateOpts, snap *session.Snapshot, saveSessions bool, he hostEnv) int {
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

	model := tui.New(res, sets.toMap())
	// The state file's message comes first: it is the one that says what the
	// run is using, and the footer cuts long text at the end.
	if rs != nil {
		model = model.WithState(rs.path, rs.file).AddNotice(rs.notice)
	}
	if snap != nil {
		model = model.WithResumedSession(snap)
	} else {
		found, reason := findSession(res.Doc.Path, so.path)
		model = model.WithResumePrompt(found, reason)
	}
	if !saveSessions {
		model = model.WithoutSessionSaving()
	}
	model = model.WithHostEnv(he.env).WithEnvReport(he.report)
	if he.notice != "" {
		model = model.AddNotice(he.notice)
	}
	if _, err := tea.NewProgram(model).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return 2
	}
	return 0
}

// findSession looks for the session saved for this document and state file.
// Snapshots of documents that no longer exist are tidied away first, quietly:
// a failure there must never get in the way of opening the document. It
// returns the snapshot to offer, or, when one exists but cannot be read,
// the short reason it cannot be restored. With nothing saved both are empty.
// The recovery advice in the error is left out: the viewer's prompt already
// offers to delete the session.
func findSession(docPath, statePath string) (*session.Snapshot, string) {
	_, _ = session.PruneOrphans()
	snap, err := session.Load(docPath, statePath)
	if err != nil {
		return nil, session.Cause(err)
	}
	return snap, ""
}
