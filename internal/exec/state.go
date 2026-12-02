package exec

import (
	"fmt"
	"os"

	"github.com/michaelishri/exmd/internal/doc"
)

// Next is the index of the next block the session would run.
func (s *Session) Next() int { return s.next }

// NewSessionAt builds a Session that carries on from a block cursor, as when
// a saved viewer session is resumed. It is otherwise a fresh Session: all
// staging is recreated and the host environment is snapshotted from the
// current process. The variables come from opts, never from the saved run.
func NewSessionAt(d *doc.Document, opts Options, next int) (*Session, error) {
	if next < 0 || next > len(d.Blocks) {
		return nil, fmt.Errorf("resume: next block %d is outside the document", next)
	}
	s, err := newSession(d, opts)
	if err != nil {
		return nil, err
	}
	s.next = next
	// The initial variables observation already happened in the saved run.
	s.emittedInitial = true
	return s, nil
}

// newSession stages the harnesses and takes the run's variables.
func newSession(d *doc.Document, opts Options) (*Session, error) {
	hostEnv := opts.HostEnv
	if hostEnv == nil {
		hostEnv = os.Environ()
	}
	vars := make(map[string]string, len(opts.Vars))
	managed := make(map[string]struct{}, len(opts.Vars))
	for name, value := range opts.Vars {
		vars[name] = value
		managed[name] = struct{}{}
	}

	tmpDir, err := os.MkdirTemp("", "mdexec-")
	if err != nil {
		return nil, fmt.Errorf("temp dir: %w", err)
	}
	if err := writeHarnesses(tmpDir); err != nil {
		os.RemoveAll(tmpDir)
		return nil, err
	}

	return &Session{
		d:       d,
		opts:    opts,
		managed: managed,
		vars:    vars,
		hostEnv: hostEnv,
		tmpDir:  tmpDir,
	}, nil
}
