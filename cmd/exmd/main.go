// Command exmd runs executable Markdown. Execution lives in the TUI;
// headless verbs read and validate documents and state files without ever
// running blocks.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/render"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/theme"
)

// version is the application version. Release builds stamp it with
// -ldflags "-X main.version=..." (docs/releasing.md), so a binary always
// reports the tag it was built from.
var version = "1.0.0"

const usage = `exmd — executable Markdown

Usage:
  exmd DOC [--state FILE [--from-state TEMPLATE] [--force]] [--set K=V]...
           [--theme NAME] [--no-session] [--no-env-file]
                                    open a document in the TUI (backtick selects blocks, enter runs, r reloads, c copies output, o shows all output, esc stops, , settings);
                                    --state keeps the run's variables in FILE; --no-session saves nothing
  exmd check DOC [--state FILE]  validate a document (and a state file); report every problem at once
  exmd check FILE.env            validate a state file or a template
  exmd list DOC                  enumerate executable blocks
  exmd state DOC [--state FILE] [--from-state TEMPLATE] [--set K=V]...
                                    show the run's variables and where each value comes from
  exmd print DOC [--width N] [--theme NAME]
                                    render the document to the terminal
  exmd version                   print the version

State files. A state file is a .env style file that holds the variables a run
may change:

  # deploy.env
  TARGET=staging
  DEPLOY_ID=

Run exmd DOC --state runs/today.env --from-state deploy.env to copy the
template to runs/today.env and use it. When a block exports one of the file's
variables, only that line's value is rewritten, so comments and formatting
stay; an unset leaves the line with an empty value. Run the same command again
and the file is used as it is, so a run carries on; add --force to copy the
template over it again. Without --from-state the file must already exist.
Exports of names that are not in the file are ignored with a warning. Press r
in the TUI to read an edited state file again.

--set KEY=VALUE gives a variable a value at launch. With --state it is
written into the file (an existing line changes, a new one is added at the
end); without it the value lasts for the run. --theme selects the palette for
the TUI and print. auto (the default) is dark when the terminal supports
color and notty otherwise. Other palettes:
  catppuccin-mocha, catppuccin-latte, one-dark, one-light, gruvbox-dark,
  gruvbox-light, dracula, tokyo-night, github-dark, github-light,
  solarized-dark, solarized-light, nord, nord-light, rose-pine,
  rose-pine-dawn, everforest-light, ayu-dark, ayu-light, dark, notty
Aliases: catppuccin, atom, atom-light, tokyonight, rosepine.

The TUI saves one session per document and state file once you run a block.
When a saved session exists for the document and state file you open, exmd
asks whether to resume it: its block outputs and selected block come back,
while the variables come from the state file. Sessions can hold secrets from
output: --no-session (or save_sessions: false in the config) turns saving
off. Edited executable blocks start fresh and later outputs are marked stale.
Press r in the TUI to reload an edited document.

Blocks inherit your environment plus the variables in ./.env (the directory
you run exmd from), which beats the same name in your environment; a state
file variable beats both. PATH, LD_*, DYLD_*, BASH_ENV and other names that
change how programs start are ignored when they come from .env.
--no-env-file, or load_env_file: false in the config, turns ./.env off.

Exit codes: 0 success · 1 execution failed · 2 usage error`

// errHelp marks a -h/--help request so every verb can answer it the same
// way: usage on stdout, exit 0.
var errHelp = errors.New("help")

// OpenCode-adjacent minimal styling: color only where it carries meaning.
// The colors come from the selected theme, never from the terminal's ANSI
// palette.
var (
	diagnosticPalette = diagnosticTheme()
	styleErr          lipgloss.Style
	styleWarn         lipgloss.Style
	styleDim          lipgloss.Style
)

func init() { setDiagnosticTheme(diagnosticPalette) }

// diagnosticTheme supplies the default diagnostics palette. On a terminal
// without color support every token is empty, so styles render as plain text.
func diagnosticTheme() theme.Theme {
	if !colorSupported() {
		return theme.Notty
	}
	return theme.Dark
}

// setDiagnosticTheme points diagnostics at the palette selected for this
// invocation, so headless output agrees with the TUI and print.
func setDiagnosticTheme(th theme.Theme) {
	diagnosticPalette = th
	styleErr = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.Error)))
	styleWarn = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.Warning)))
	styleDim = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.TextMuted)))
}

// printThemeLine writes a line with the same canvas rule as the TUI and
// print, so headless output never falls back to the terminal's palette.
func printThemeLine(s string) {
	fmt.Fprintln(stdout, render.PaintCanvas(s, lipgloss.Width(s), diagnosticPalette))
}

// stdout and stderr reduce styled output to what the terminal can show:
// true color passes through, 256- and 16-color terminals get the nearest
// colors, and a pipe or NO_COLOR gets plain text. They are bound to the
// process's streams at the start of every run.
var stdout, stderr io.Writer = os.Stdout, os.Stderr

func bindOutput() {
	stdout = colorprofile.NewWriter(os.Stdout, os.Environ())
	stderr = colorprofile.NewWriter(os.Stderr, os.Environ())
}

func main() {
	os.Exit(run(os.Args[1:]))
}

// colorSupported reports whether the terminal can display color.
func colorSupported() bool {
	return colorprofile.Detect(os.Stdout, os.Environ()) > colorprofile.ASCII
}

// parseFlag extracts every occurrence of a flag in any position, accepting
// --name VALUE, --name=VALUE and their single-dash forms. Repeated flags
// append to values; callers decide which one wins.
func parseFlag(args []string, long, short string) (values, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--"+long || a == "-"+short:
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("--%s requires a value", long)
			}
			i++
			values = append(values, args[i])
		case strings.HasPrefix(a, "--"+long+"="):
			values = append(values, strings.TrimPrefix(a, "--"+long+"="))
		case strings.HasPrefix(a, "-"+short+"="):
			values = append(values, strings.TrimPrefix(a, "-"+short+"="))
		default:
			rest = append(rest, a)
		}
	}
	return values, rest, nil
}

// extractHelp removes -h/--help from args and reports whether it was present.
func extractHelp(args []string) (rest []string, help bool) {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			help = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, help
}

// extractBool removes a stand-alone boolean flag from args and reports
// whether it appeared. Flags may appear in any position.
func extractBool(args []string, flag string) (rest []string, found bool) {
	for _, a := range args {
		if a == flag {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, found
}

// parseTheme extracts --theme NAME from args in any position. A repeated
// flag wins; the empty result means "auto".
func parseTheme(args []string) (string, []string, error) {
	values, rest, err := parseFlag(args, "theme", "theme")
	if err != nil {
		return "", nil, err
	}
	name := ""
	if len(values) > 0 {
		name = values[len(values)-1]
	}
	return name, rest, nil
}

// resolveTheme turns a parsed --theme value into a Theme for the terminal.
func resolveTheme(name string) (theme.Theme, error) {
	return theme.Resolve(name, colorSupported())
}

// resolveInvocationTheme applies theme precedence: an explicit --theme flag
// wins, then the saved preference, then the default. A bad saved name is
// reported and ignored rather than failing the command.
func resolveInvocationTheme(flagName string) (theme.Theme, error) {
	if flagName != "" {
		return resolveTheme(flagName)
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
	}
	if cfg.Theme != "" {
		if th, err := theme.Resolve(cfg.Theme, colorSupported()); err == nil {
			return th, nil
		} else {
			fmt.Fprintf(os.Stderr, "exmd: ignoring saved theme %q: %v\n", cfg.Theme, err)
		}
	}
	return resolveTheme("")
}

// hasResumeFlag reports whether the removed --resume flag is present anywhere
// in args. It is rejected as an unknown flag rather than silently ignored or
// turned into a stray positional argument.
func hasResumeFlag(args []string) bool {
	for _, a := range args {
		if a == "--resume" || a == "-resume" || strings.HasPrefix(a, "--resume=") || strings.HasPrefix(a, "-resume=") {
			return true
		}
	}
	return false
}

func run(args []string) int {
	// Verbs without --theme use the default diagnostics palette. Commands
	// that accept --theme override it after parsing their flags.
	bindOutput()
	setDiagnosticTheme(diagnosticTheme())
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	// --resume is gone: the viewer asks about a saved session when it opens.
	// In every position and for every command it is now an unknown flag.
	if hasResumeFlag(args) {
		fmt.Fprintf(os.Stderr, "unknown flag or command %q\n\n", "--resume")
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "check":
		return cmdCheck(args[1:])
	case "list":
		return cmdList(args[1:])
	case "state":
		return cmdState(args[1:])
	case "print":
		return cmdPrint(args[1:])
	case "--help", "-h", "help":
		fmt.Println(usage)
		return 0
	case "--version", "-v", "version":
		fmt.Printf("exmd version %s\n", version)
		return 0
	default:
		if strings.HasPrefix(args[0], "-") && !isViewerFlag(args[0]) {
			fmt.Fprintf(os.Stderr, "unknown flag or command %q\n\n", args[0])
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
		return cmdTUI(args)
	}
}

// isViewerFlag reports whether arg is a viewer flag, which may come before
// the document like every other flag.
func isViewerFlag(arg string) bool {
	name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	switch name {
	case "set", "theme", "no-session", "no-env-file", "state", "from-state", "force":
		return true
	}
	return false
}

// isVerb reports whether arg names a headless command or a help/version
// request rather than a document.
func isVerb(arg string) bool {
	switch arg {
	case "check", "list", "state", "print", "help", "--help", "-h", "version", "--version", "-v":
		return true
	}
	return false
}

// loadDoc is the shared load step for CLI verbs: I/O errors exit 2, all
// document diagnostics are collected and reported together.
func loadDoc(path string) (*doc.Result, int) {
	res, err := doc.Load(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %v\n", err)
		return nil, 2
	}
	return res, 0
}

// printDiagnostics reports every diagnostic in compiler style:
//
//	path:line: error: block N: message
func printDiagnostics(res *doc.Result) {
	path := styleDim.Render(termsafe.Visible(res.Doc.Path))
	for _, d := range res.Diagnostics {
		sev := styleErr.Render("error")
		if d.Severity == doc.SeverityWarning {
			sev = styleWarn.Render("warning")
		}
		msg := termsafe.Visible(d.Detail())
		if d.Line > 0 {
			printThemeLine(fmt.Sprintf("%s:%d: %s: %s", path, d.Line, sev, msg))
		} else {
			printThemeLine(fmt.Sprintf("%s: %s: %s", path, sev, msg))
		}
	}
}

// printTable prints tab-aligned rows with a header.
func printTable(headers []string, rows [][]string) {
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(headers, "\t"))
	for _, row := range rows {
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	w.Flush()
}

func printSummary(errs, warns int) {
	if errs == 0 && warns == 0 {
		return
	}
	printThemeLine(styleDim.Render(fmt.Sprintf("%d error(s), %d warning(s)", errs, warns)))
}
