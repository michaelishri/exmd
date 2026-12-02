package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/tui"
)

// defaultEnvFile is read from the directory exmd is run in, not from the
// document's directory: that is where people expect a .env to live.
const defaultEnvFile = ".env"

// envFileOpts is how one invocation asked for the .env file to be handled.
type envFileOpts struct {
	disabled bool // --no-env-file
}

// parseEnvFileFlags removes --no-env-file from args.
func parseEnvFileFlags(args []string) ([]string, envFileOpts) {
	var o envFileOpts
	args, o.disabled = extractBool(args, "--no-env-file")
	return args, o
}

// hostEnv is the environment the blocks of a run inherit, plus a short
// message about where it came from. A nil env means the plain process
// environment.
type hostEnv struct {
	env    []string
	notice string
	report tui.EnvReport
}

// resolveHostEnv reads ./.env and builds the environment: the process
// environment with the file's variables on top. The file is optional and
// follows the load_env_file preference.
func resolveHostEnv(o envFileOpts, environ []string) (hostEnv, error) {
	if o.disabled {
		return hostEnv{report: tui.EnvReport{Note: "turned off by --no-env-file"}}, nil
	}
	if cfg, err := config.Load(); err == nil && !cfg.EnvFileEnabled() {
		return hostEnv{report: tui.EnvReport{Note: "turned off in settings", PrefOff: true}}, nil
	}
	entries, err := dotenv.Load(defaultEnvFile)
	if dotenv.IsNotExist(err) {
		return hostEnv{report: tui.EnvReport{Source: defaultEnvFile, Note: "no .env file in the current directory"}}, nil
	}
	if err != nil {
		return hostEnv{}, err
	}
	res := dotenv.Merge(environ, entries)
	var parts []string
	if res.Loaded > 0 {
		parts = append(parts, fmt.Sprintf("loaded %d variable(s) from %s", res.Loaded, termsafe.Visible(defaultEnvFile)))
	}
	if len(res.Blocked) > 0 {
		parts = append(parts, "ignored "+strings.Join(res.Blocked, ", ")+" (not allowed from a .env file)")
	}
	report := tui.EnvReport{Source: defaultEnvFile, Entries: res.Report}
	if len(res.Report) == 0 {
		report.Note = "the file has no variables"
	}
	return hostEnv{env: res.Env, notice: strings.Join(parts, " — "), report: report}, nil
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
