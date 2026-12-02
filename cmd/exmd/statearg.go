package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/michaelishri/exmd/internal/statefile"
	"github.com/michaelishri/exmd/internal/termsafe"
)

// stateOpts is how one invocation asked for a state file.
type stateOpts struct {
	path  string // --state
	from  string // --from-state
	force bool   // --force
}

// parseStateFlags removes --state PATH, --from-state PATH and --force from
// args. --from-state and --force only mean something with --state.
func parseStateFlags(args []string) ([]string, stateOpts, error) {
	var o stateOpts
	args, o.force = extractBool(args, "--force")
	var err error
	if o.path, args, err = stateFlag(args, "state"); err != nil {
		return nil, o, err
	}
	if o.from, args, err = stateFlag(args, "from-state"); err != nil {
		return nil, o, err
	}
	if o.path == "" {
		switch {
		case o.from != "":
			return nil, o, errors.New("--from-state needs --state: say where the new state file goes")
		case o.force:
			return nil, o, errors.New("--force needs --state and --from-state")
		}
	}
	return args, o, nil
}

// stateFlag reads one path flag. Giving it twice is an error: which one wins
// is not something to guess.
func stateFlag(args []string, name string) (string, []string, error) {
	values, rest, err := parseFlag(args, name, name)
	if err != nil {
		return "", nil, err
	}
	for _, v := range values {
		if v == "" {
			return "", nil, fmt.Errorf("--%s requires a path", name)
		}
	}
	if len(values) > 1 {
		return "", nil, fmt.Errorf("--%s given more than once", name)
	}
	if len(values) == 1 {
		return values[0], rest, nil
	}
	return "", rest, nil
}

// runState is a state file prepared for a run: created or continued, with
// any --set values already in it.
type runState struct {
	path   string
	file   *statefile.File
	notice string // shown in the footer when the viewer opens
}

// prepareState opens the state file of a run (creating it from the template
// when it is new, replacing it with --force) and writes the --set values into
// it: a name already in the file changes its value, a new one is added at the
// end. It returns nil when the run has no state file.
func prepareState(o stateOpts, sets setList) (*runState, error) {
	if o.path == "" {
		return nil, nil
	}
	f, outcome, err := statefile.Open(o.path, o.from, o.force)
	if err != nil {
		return nil, err
	}
	before := string(f.Bytes())
	for _, e := range sets {
		if err := f.Set(e.key, e.val); err != nil {
			return nil, fmt.Errorf("--set %s: %w", e.key, err)
		}
	}
	if string(f.Bytes()) != before {
		if err := f.Write(o.path); err != nil {
			return nil, err
		}
	}

	path := termsafe.Visible(o.path)
	var notice string
	switch outcome {
	case statefile.Created:
		notice = fmt.Sprintf("created %s from %s", path, termsafe.Visible(o.from))
	case statefile.Restarted:
		notice = fmt.Sprintf("started over: %s replaced from %s", path, termsafe.Visible(o.from))
	default:
		notice = "continuing from " + path
		if o.from != "" {
			notice += " — --force starts over"
		}
	}
	return &runState{path: o.path, file: f, notice: notice}, nil
}

// isDocumentPath reports whether a path names a Markdown document rather than
// a state file.
func isDocumentPath(path string) bool {
	switch filepath.Ext(path) {
	case ".md", ".markdown", ".mdown", ".mkd":
		return true
	}
	return false
}
