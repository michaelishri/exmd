package tui

import (
	"path/filepath"
	"sort"

	"github.com/michaelishri/exmd/internal/statefile"
)

// WithState returns the model running against a state file: the variables
// blocks start with are the file's, and every change a block makes to one of
// them is written back to the file. The launcher has already created the file
// from its template and written any --set values into it.
func (m Model) WithState(path string, f *statefile.File) Model {
	m.statePath = path
	m.vars = f.Values()
	for name, v := range m.sets {
		m.vars[name] = v
	}
	m.known = f.Values()
	m.track = initialTrack(m.vars, m.sets)
	if m.snap != nil {
		if abs, err := filepath.Abs(path); err == nil {
			m.snap.StatePath = abs
		}
	}
	return m
}

// runVars is the set of variables the next engine session starts with.
func (m *Model) runVars() map[string]string {
	return cloneStringMap(m.vars)
}

// observeVarsDelta folds one run's variable snapshot into the viewer's
// variables. The snapshot is the run's full set, but only the names it
// changed since it launched (base) are applied: with several runs in
// flight, replacing the whole set would lose exports another run already
// merged back. A nil base (a snapshot fed straight to the viewer) applies
// every name in the snapshot. Origin tracking and the state file then see
// the merged set, exactly as a single run's harvest did before.
func (m *Model) observeVarsDelta(block int, base, snap map[string]string) {
	merged := cloneStringMap(m.vars)
	for name, v := range snap {
		if old, ok := base[name]; ok && old == v {
			continue
		}
		merged[name] = v
	}
	m.track.observe(block, merged)
	m.vars = merged
	m.syncState()
}

// syncState writes the variables a block changed back to the state file. The
// file is read again first and only the changed values are set, so comments,
// formatting, and anything edited in the file since the run began stay as they
// are. Failures are shown in the footer; the run goes on with the values it
// holds in memory.
func (m *Model) syncState() {
	if m.statePath == "" {
		return
	}
	var changed []string
	for name, v := range m.vars {
		if old, ok := m.known[name]; !ok || old != v {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return
	}
	f, err := statefile.Read(m.statePath)
	if err != nil {
		m.flash = "cannot update state file: " + err.Error()
		return
	}
	for _, name := range sortedNames(changed) {
		if err := f.Set(name, m.vars[name]); err != nil {
			m.flash = "cannot update state file: " + err.Error()
			return
		}
	}
	if err := f.Write(m.statePath); err != nil {
		m.flash = "cannot update state file: " + err.Error()
		return
	}
	for _, name := range changed {
		m.known[name] = m.vars[name]
	}
}

func sortedNames(names []string) []string {
	sort.Strings(names)
	return names
}

// rereadState reloads the variables from the state file, as when the reader
// presses r after editing it. It reports a problem without changing anything.
func (m *Model) rereadState() error {
	if m.statePath == "" {
		return nil
	}
	f, err := statefile.Read(m.statePath)
	if err != nil {
		return err
	}
	m.vars = f.Values()
	m.known = f.Values()
	m.track.adoptFile(m.vars)
	return nil
}
