package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/picker"
	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/termsafe"
)

const resumeUsage = `usage: exmd resume [--theme NAME]

List the saved sessions, pick one with j/k or the arrow keys and press enter
to open it with its output restored. d deletes a session, q quits. Without a
terminal the same list is printed as a table and nothing is opened.`

// cmdResume lists the saved sessions and opens the one the user picks. It
// takes no document: the sessions on disk are the list.
func cmdResume(args []string) int {
	args, help := extractHelp(args)
	if help {
		fmt.Println(resumeUsage)
		return 0
	}
	themeName, args, err := parseTheme(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return 2
	}
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, resumeUsage)
		return 2
	}
	th, code := applyInvocationTheme(themeName)
	if code != 0 {
		return code
	}

	items, snaps, err := sessionItems()
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", termsafe.Visible(err.Error()))
		return 2
	}
	if len(items) == 0 {
		fmt.Println("no saved sessions")
		return 0
	}
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		printSessionTable(items)
		return 0
	}

	final, err := tea.NewProgram(picker.New(items, th, removeSessionFile)).Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", termsafe.Visible(err.Error()))
		return 2
	}
	m, ok := final.(picker.Model)
	if !ok {
		return 2
	}
	chosen, ok := m.Chosen()
	if !ok {
		return 0 // cancelled: nothing is opened
	}
	return openSession(snaps[chosen.File])
}

// sessionItems turns the snapshots on disk into the rows of the list, newest
// first. Nothing is removed: a session whose document is gone stays listed
// so it can be deleted from here.
// The second result maps a row's file to the snapshot behind it, so opening
// a chosen row never has to read the directory again.
func sessionItems() ([]picker.Item, map[string]*session.Snapshot, error) {
	entries, err := session.List()
	if err != nil {
		return nil, nil, err
	}
	items := make([]picker.Item, 0, len(entries))
	snaps := make(map[string]*session.Snapshot, len(entries))
	for _, e := range entries {
		// File stays exactly as it is on disk: it identifies the session
		// when it is deleted or opened. Only what is drawn is cleaned.
		it := picker.Item{File: e.File}
		if e.Err != nil {
			it.Command = termsafe.Visible(shortenHome(e.File))
			it.Problem = termsafe.Visible(session.Problem(e.Err))
			items = append(items, it)
			continue
		}
		s := e.Snapshot
		snaps[it.File] = s
		it.Command = sessionCommand(s.DocPath, s.StatePath)
		it.SavedAt = s.UpdatedAt
		it.Cursor = s.BlockSel + 1
		for _, b := range s.Blocks {
			if len(b.Lines) > 0 {
				it.WithOutput++
			}
		}
		switch {
		case missing(s.DocPath):
			it.Problem = "document no longer exists"
		case s.StatePath != "" && missing(s.StatePath):
			it.Problem = "state file no longer exists"
		}
		items = append(items, it)
	}
	return items, snaps, nil
}

// sessionCommand is the command line that reopens a session.
func sessionCommand(docPath, statePath string) string {
	cmd := "exmd " + shellQuote(shortenHome(termsafe.Visible(docPath)))
	if statePath != "" {
		cmd += " --state " + shellQuote(shortenHome(termsafe.Visible(statePath)))
	}
	return cmd
}

// shortenHome shows a path under the user's home directory as ~/...
func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}

// shellQuote quotes a path for a shell only when it needs it.
func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+=:,@%~", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// missing reports whether a path is known not to exist. A path that cannot
// be checked counts as present, so nothing is refused by a guess.
func missing(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

// removeSessionFile deletes one snapshot file.
func removeSessionFile(file string) error {
	err := os.Remove(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// printSessionTable prints the same rows for a pipe or a script.
func printSessionTable(items []picker.Item) {
	var rows [][]string
	for _, it := range items {
		var details string
		switch {
		case it.Problem != "":
			details = it.Problem
		default:
			details = fmt.Sprintf("%d block(s) with output", it.WithOutput)
			if it.Cursor > 0 {
				details += fmt.Sprintf(", cursor at block %d", it.Cursor)
			}
		}
		saved := "—"
		if !it.SavedAt.IsZero() {
			saved = it.SavedAt.Local().Format("2006-01-02 15:04")
		}
		rows = append(rows, []string{termsafe.Visible(it.Command), saved, termsafe.Visible(details)})
	}
	printTable([]string{"COMMAND", "SAVED", "DETAILS"}, rows)
}

// prepareResume checks a chosen session against what is on disk and loads
// its document, before anything is opened or written. It returns the loaded
// document, or an error to show, or neither with an exit code when the
// document's own diagnostics were already printed.
func prepareResume(snap *session.Snapshot) (*doc.Result, int, error) {
	if snap == nil {
		return nil, 2, errors.New("that session cannot be read; run `exmd resume` again")
	}
	if snap.StatePath != "" && missing(snap.StatePath) {
		return nil, 2, fmt.Errorf("the state file %s no longer exists", snap.StatePath)
	}
	res, code := loadForViewer(snap.DocPath)
	if res == nil {
		return nil, code, nil
	}
	if _, err := snap.Plan(res.Doc); err != nil {
		return nil, 2, fmt.Errorf("cannot resume %s: %s", snap.DocPath, session.Cause(err))
	}
	return res, 0, nil
}

// openSession opens the document and state file of the chosen session with
// its output already restored.
func openSession(snap *session.Snapshot) int {
	res, code, err := prepareResume(snap)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %s\n", termsafe.Visible(err.Error()))
		return code
	}
	if res == nil {
		return code
	}
	he, code := loadHostEnv(envFileOpts{})
	if code != 0 {
		return code
	}
	return launchTUIWith(res, nil, stateOpts{path: snap.StatePath}, snap, true, he)
}
