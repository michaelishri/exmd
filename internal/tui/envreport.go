package tui

import (
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/dotenv"
)

// EnvReport is what the launcher learned about the .env file at startup, for
// the settings Environment page. It lives in memory only: .env values are
// secrets and are never saved with a session.
type EnvReport struct {
	// Source is the file named in the page header; empty when no file applies.
	Source string
	// Entries is what happened to each variable in the file, in file order.
	Entries []dotenv.Report
	// Note says why there is nothing to list, e.g. the file does not exist.
	Note string
	// PrefOff is true when startup skipped the file because the load_env_file
	// preference was off.
	PrefOff bool
	// Explicit is true when the file came from --env-file, which ignores the
	// preference.
	Explicit bool
}

// WithEnvLayers returns the model with the environment layers its document was
// seeded from. They are applied again whenever the document is reloaded.
func (m Model) WithEnvLayers(layers []doc.EnvLayer) Model {
	m.envLayers = layers
	return m
}

// WithEnvReport returns the model with the startup .env report the
// Environment page shows.
func (m Model) WithEnvReport(r EnvReport) Model {
	m.envReport = r
	return m
}
