package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/tui"
)

// defaultEnvFile is read from the directory exmd is run in, not from the
// document's directory: that is where people expect a .env to live.
const defaultEnvFile = ".env"

// envFileOpts is how one invocation asked for env files to be handled.
type envFileOpts struct {
	paths    []string // --env-file PATH, in the order given
	disabled bool     // --no-env-file
}

// parseEnvFileFlags removes every --env-file PATH and --no-env-file from args.
// The two cannot be combined.
func parseEnvFileFlags(args []string) ([]string, envFileOpts, error) {
	var o envFileOpts
	args, o.disabled = extractBool(args, "--no-env-file")
	values, rest, err := parseFlag(args, "env-file", "env-file")
	if err != nil {
		return nil, o, err
	}
	for _, v := range values {
		if v == "" {
			return nil, o, errors.New("--env-file requires a path")
		}
	}
	o.paths = values
	if o.disabled && len(values) > 0 {
		return nil, o, errors.New("--env-file and --no-env-file cannot be used together")
	}
	return rest, o, nil
}

// hostEnv is the environment the blocks of a run inherit, plus a short
// message about where it came from. A nil env means the plain process
// environment.
type hostEnv struct {
	env    []string
	notice string
	report tui.EnvReport
	// layers seed the document's globals (doc.ApplyEnv): the shell, then
	// ./.env, then each --env-file in order.
	layers []doc.EnvLayer
}

// sameFile reports whether two paths name the same file, falling back to
// comparing the cleaned paths when one cannot be resolved.
func sameFile(a, b string) bool {
	if pa, err := filepath.Abs(a); err == nil {
		a = pa
	}
	if pb, err := filepath.Abs(b); err == nil {
		b = pb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func envVars(environ []string) []doc.EnvVar {
	vars := make([]doc.EnvVar, 0, len(environ))
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		vars = append(vars, doc.EnvVar{Name: name, Value: value})
	}
	return vars
}

// resolveHostEnv reads the .env files and builds the environment, lowest
// priority first (SPEC.md §4.2): the process environment, then ./.env, then
// each --env-file in order. A later source replaces an earlier one.
//
// ./.env is optional and follows the load_env_file preference. Naming it with
// --env-file makes it required and ignores the preference. Every other
// --env-file must exist, and its variables become globals of the run.
func resolveHostEnv(o envFileOpts, environ []string) (hostEnv, error) {
	if o.disabled {
		return hostEnv{layers: []doc.EnvLayer{{Source: "shell", Vars: envVars(environ)}},
			report: tui.EnvReport{Note: "turned off by --no-env-file"}}, nil
	}
	layers := []doc.EnvLayer{{Source: "shell", Vars: envVars(environ)}}

	var files []string
	dotExplicit := false
	for _, p := range o.paths {
		if sameFile(p, defaultEnvFile) {
			dotExplicit = true
			continue
		}
		files = append(files, p)
	}

	var (
		env    []string
		parts  []string
		report tui.EnvReport
	)
	note := func(path string, res dotenv.Result) {
		if res.Loaded > 0 {
			parts = append(parts, fmt.Sprintf("loaded %d variable(s) from %s", res.Loaded, termsafe.Visible(path)))
		}
		if len(res.Blocked) > 0 {
			parts = append(parts, "ignored "+strings.Join(res.Blocked, ", ")+" (not allowed from a .env file)")
		}
	}

	prefOff := false
	if !dotExplicit {
		if cfg, err := config.Load(); err == nil && !cfg.EnvFileEnabled() {
			prefOff = true
		}
	}
	switch {
	case prefOff:
		report = tui.EnvReport{Note: "turned off in settings", PrefOff: true}
	default:
		entries, err := dotenv.Load(defaultEnvFile)
		switch {
		case dotenv.IsNotExist(err) && !dotExplicit:
			report = tui.EnvReport{Source: defaultEnvFile, Note: "no .env file in the current directory"}
		case err != nil:
			return hostEnv{}, err
		default:
			res := dotenv.Merge(environ, entries)
			env = res.Env
			note(defaultEnvFile, res)
			report = tui.EnvReport{Source: defaultEnvFile, Entries: res.Report, Explicit: dotExplicit}
			if len(res.Report) == 0 {
				report.Note = "the file has no variables"
			}
			layers = append(layers, doc.EnvLayer{Source: defaultEnvFile, Vars: allowedVars(res.Report)})
		}
	}

	for _, path := range files {
		entries, err := dotenv.Load(path)
		if err != nil {
			return hostEnv{}, err
		}
		res := dotenv.Merge(nil, entries)
		note(path, res)
		layers = append(layers, doc.EnvLayer{Source: path, Declare: true, Vars: allowedVars(res.Report)})
	}
	return hostEnv{env: env, notice: strings.Join(parts, " — "), report: report, layers: layers}, nil
}

// allowedVars is the usable variables of a merge report: everything except
// the names that were blocked.
func allowedVars(report []dotenv.Report) []doc.EnvVar {
	var vars []doc.EnvVar
	for _, r := range report {
		if r.Status != dotenv.StatusBlocked {
			vars = append(vars, doc.EnvVar{Name: r.Name, Value: r.Value})
		}
	}
	return vars
}

// loadHostEnv is resolveHostEnv for the real process, reporting failures the
// way every command does. It returns a non-zero exit code on failure.
func loadHostEnv(o envFileOpts) (hostEnv, int) {
	he, err := resolveHostEnv(o, os.Environ())
	if err != nil {
		fmt.Fprintf(os.Stderr, "exmd: %s\n", termsafe.Visible(err.Error()))
		return hostEnv{}, 2
	}
	return he, 0
}
