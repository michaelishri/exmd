package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/statefile"
	"github.com/michaelishri/exmd/internal/termsafe"
)

type kv struct{ key, val string }

type setList []kv

func (s *setList) Set(v string) error {
	key, val, found := strings.Cut(v, "=")
	if !found || key == "" {
		return fmt.Errorf("--set expects KEY=VALUE, got %q", v)
	}
	if !dotenv.ValidName(key) {
		return fmt.Errorf("--set: %q is not a valid variable name", key)
	}
	if why, bad := statefile.Reserved(key); bad {
		return fmt.Errorf("--set: %s cannot be set (it %s)", key, why)
	}
	*s = append(*s, kv{key, val})
	return nil
}

// toMap turns the --set values into a map; a repeated name keeps its last value.
func (s setList) toMap() map[string]string {
	out := make(map[string]string, len(s))
	for _, e := range s {
		out[e.key] = e.val
	}
	return out
}

// parseSetArgs accepts --set in any position relative to the document:
//
//	exmd state DOC --set KEY=VALUE
//	exmd state --set KEY=VALUE DOC --set KEY2=VALUE2
func parseSetArgs(args []string) (setList, []string, error) {
	args, help := extractHelp(args)
	if help {
		return nil, nil, errHelp
	}
	values, positional, err := parseFlag(args, "set", "set")
	if err != nil {
		return nil, nil, err
	}
	var sets setList
	for _, v := range values {
		if err := sets.Set(v); err != nil {
			return nil, nil, err
		}
	}
	return sets, positional, nil
}

const stateUsage = "usage: exmd state DOC [--state FILE] [--from-state TEMPLATE] [--set KEY=VALUE]... [--no-env-file]"

// cmdState shows the variables a run would start with and where each value
// comes from. It changes nothing: a state file that does not exist yet is
// read from its template instead of being created.
func cmdState(args []string) int {
	args, envOpts := parseEnvFileFlags(args)
	args, so, err := parseStateFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd state: %v\n", err)
		return 2
	}
	if so.force {
		fmt.Fprintln(os.Stderr, "exmd state: --force has no meaning here: this command changes nothing")
		return 2
	}
	sets, positional, err := parseSetArgs(args)
	if errors.Is(err, errHelp) {
		fmt.Println(stateUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd state: %v\n", err)
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, stateUsage)
		return 2
	}
	if _, code := loadDoc(positional[0]); code != 0 {
		return code
	}

	values, source, err := readRunState(so)
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd state: %s\n", termsafe.Visible(err.Error()))
		return 2
	}
	origin := map[string]string{}
	for name := range values {
		origin[name] = source
	}
	for _, e := range sets {
		values[e.key] = e.val
		origin[e.key] = "--set"
	}

	he, code := loadHostEnv(envOpts)
	if code != 0 {
		return code
	}
	dotenvNames := map[string]bool{}
	for _, r := range he.report.Entries {
		if r.Status != dotenv.StatusBlocked {
			dotenvNames[r.Name] = true
		}
	}

	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([][]string, 0, len(names))
	for _, name := range names {
		val := termsafe.Visible(strings.ReplaceAll(values[name], "\n", "⏎"))
		if val == "" {
			val = styleDim.Render("(empty)")
		}
		var hides []string
		if _, ok := os.LookupEnv(name); ok {
			hides = append(hides, "shell")
		}
		if dotenvNames[name] {
			hides = append(hides, ".env")
		}
		over := styleDim.Render("–")
		if len(hides) > 0 {
			over = strings.Join(hides, ", ")
		}
		rows = append(rows, []string{name, val, origin[name], over})
	}
	if len(rows) > 0 {
		printTable([]string{"NAME", "VALUE", "SOURCE", "REPLACES"}, rows)
	}

	note := fmt.Sprintf("%d variable(s)", len(names))
	if len(names) == 0 {
		note = "no variables: blocks run with your environment, and anything they export is ignored"
		if so.path == "" {
			note += " (give --state to keep it)"
		}
	}
	printThemeLine(styleDim.Render(note))
	return 0
}

// readRunState reads the variables a run would start with from the state
// file, or from its template when the file does not exist yet. source says
// which. It reads only; nothing is created.
func readRunState(o stateOpts) (map[string]string, string, error) {
	values := map[string]string{}
	if o.path == "" {
		return values, "", nil
	}
	if _, err := os.Stat(o.path); err == nil {
		f, err := statefile.Read(o.path)
		if err != nil {
			return nil, "", err
		}
		return f.Values(), "state file", nil
	}
	if o.from == "" {
		return nil, "", fmt.Errorf("%s does not exist — pass --from-state TEMPLATE to create it", o.path)
	}
	f, err := statefile.Read(o.from)
	if err != nil {
		return nil, "", fmt.Errorf("template: %w", err)
	}
	return f.Values(), "template", nil
}
