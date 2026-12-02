package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/michaelishri/exmd/internal/statefile"
	"github.com/michaelishri/exmd/internal/termsafe"
)

const checkUsage = `usage: exmd check DOC [--state FILE]
       exmd check FILE.env

Checks a document, a state file, or a template for one. A path ending in .md
is a document; any other path is a state file. With --state, the document and
that state file are both checked.`

// cmdCheck validates a document, a state file, or both. All problems are
// reported together; any error exits 2 with zero side effects.
func cmdCheck(args []string) int {
	args, help := extractHelp(args)
	if help {
		fmt.Println(checkUsage)
		return 0
	}
	args, so, err := parseStateFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd check: %v\n", err)
		return 2
	}
	if so.from != "" || so.force {
		fmt.Fprintln(os.Stderr, "exmd check: --from-state and --force have no meaning here: check changes nothing")
		return 2
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, checkUsage)
		return 2
	}
	path := args[0]

	if !isDocumentPath(path) {
		if so.path != "" {
			fmt.Fprintf(os.Stderr, "exmd check: %s is a state file; --state goes with a document\n", termsafe.Visible(path))
			return 2
		}
		return checkStateFile(path)
	}

	code := checkDocument(path)
	if so.path != "" {
		if c := checkStateFile(so.path); c > code {
			code = c
		}
	}
	return code
}

// checkDocument reports a document's diagnostics and returns the exit code.
func checkDocument(path string) int {
	res, code := loadDoc(path)
	if res == nil {
		return code
	}
	res.Preflight()
	res.Sort()
	printDiagnostics(res)

	errs, warns := res.Counts()
	printSummary(errs, warns)
	if errs > 0 {
		return 2
	}
	if warns == 0 {
		printThemeLine(styleDim.Render(fmt.Sprintf("no issues · %d executable block(s)", len(res.Doc.Blocks))))
	}
	return 0
}

// checkStateFile reports every problem in a state file or template and
// returns the exit code.
func checkStateFile(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "exmd: %s does not exist\n", termsafe.Visible(path))
		} else {
			fmt.Fprintf(os.Stderr, "exmd: %s\n", termsafe.Visible(err.Error()))
		}
		return 2
	}
	f, problems := statefile.Parse(data)
	if len(problems) == 0 {
		printThemeLine(styleDim.Render(fmt.Sprintf("%s: no issues · %d variable(s)", termsafe.Visible(path), len(f.Vars()))))
		return 0
	}
	dim := styleDim.Render(termsafe.Visible(path))
	for _, p := range problems {
		printThemeLine(fmt.Sprintf("%s:%d: %s: %s", dim, p.Line, styleErr.Render("error"), termsafe.Visible(p.Msg)))
	}
	printSummary(len(problems), 0)
	return 2
}
