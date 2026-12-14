// Package session stores resumable snapshots of the viewer.
//
// A snapshot is not a persistent shell: it records the block cursor plus the
// viewer's own output boxes and selection. It holds no variable values; those
// live in the run's state file. Resuming starts a fresh exec.Session at the
// saved cursor, so no live process, working directory, function, or import
// survives.
package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
)

// FormatVersion is the on-disk snapshot format. Unknown versions are refused
// rather than interpreted.
const FormatVersion = 3

// Snapshot is one saved viewer session. Files are keyed by the absolute
// document path and the absolute state file path (when there is one), so a
// document run against two state files keeps two sessions.
type Snapshot struct {
	Version   int    `yaml:"version"`
	DocPath   string `yaml:"doc_path"`
	StatePath string `yaml:"state_path,omitempty"`

	Next        int             `yaml:"next"`
	BlockSel    int             `yaml:"block_sel"`
	BlockSelKey string          `yaml:"block_sel_key,omitempty"`
	Keys        []string        `yaml:"keys,omitempty"`
	Blocks      []BlockSnapshot `yaml:"blocks,omitempty"`
	Runs        []RunSnapshot   `yaml:"runs,omitempty"`

	UpdatedAt time.Time `yaml:"updated_at"`
}

// BlockSnapshot is one block's visible output and status. Key identifies the
// executable block by content, so it survives insertions and renumbering.
type BlockSnapshot struct {
	Key     string   `yaml:"key"`
	Index   int      `yaml:"index"`
	Lines   []string `yaml:"lines,omitempty"`
	Dropped int      `yaml:"dropped,omitempty"` // earlier lines not kept
	Status  int      `yaml:"status,omitempty"`
	Done    bool     `yaml:"done,omitempty"`
	Active  bool     `yaml:"active,omitempty"`
	Err     string   `yaml:"err,omitempty"`
	Stale   bool     `yaml:"stale,omitempty"`
}

// RunSnapshot is one completed execution, recorded in execution order, so a
// modified document can tell which outputs came after a changed block.
type RunSnapshot struct {
	Key string `yaml:"key"`
}

// RestorePlan is the result of matching a snapshot against a possibly edited
// document. It is built by Snapshot.Plan and applied by the TUI.
type RestorePlan struct {
	Next     int // index of the next block to run
	Blocks   map[int]BlockRestore
	BlockSel int
	Changed  []string
	Stale    []string
}

// BlockRestore is one block's restored presentation state.
type BlockRestore struct {
	Lines   []string
	Dropped int
	Status  int
	Done    bool
	Active  bool
	Err     string
	Stale   bool
}

// Dir is the directory holding session snapshots, alongside the tool's
// other on-disk state (config.Dir).
func Dir() (string, error) {
	base, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "sessions"), nil
}

// Path returns the snapshot file for a document and its state file; statePath
// is empty when the run has none.
func Path(docPath, statePath string) (string, error) {
	abs, err := filepath.Abs(docPath)
	if err != nil {
		return "", err
	}
	absState, err := absOrEmpty(statePath)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	writePart(h, []byte(abs))
	writePart(h, []byte(absState))
	sum := h.Sum(nil)
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hex.EncodeToString(sum)+".yaml"), nil
}

// writePart length-prefixes a chunk so distinct inputs cannot collide.
func writePart(w io.Writer, data []byte) {
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(data)))
	_, _ = w.Write(n[:])
	_, _ = w.Write(data)
}

// absOrEmpty makes a path absolute; an empty path stays empty.
func absOrEmpty(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	return filepath.Abs(path)
}

// New builds an initial snapshot for a document and its state file (empty
// when the run has none).
func New(d *doc.Document, statePath string) (*Snapshot, error) {
	abs, err := filepath.Abs(d.Path)
	if err != nil {
		return nil, err
	}
	absState, err := absOrEmpty(statePath)
	if err != nil {
		return nil, err
	}
	return &Snapshot{
		Version:   FormatVersion,
		DocPath:   abs,
		StatePath: absState,
		BlockSel:  -1,
		Keys:      BlockKeys(d),
		UpdatedAt: time.Now().UTC(),
	}, nil
}

// Load reads the snapshot for a document and state file. A missing file is
// not an error.
func Load(docPath, statePath string) (*Snapshot, error) {
	path, err := Path(docPath, statePath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return decode(data, path)
}

// UnusableError reports a snapshot that exists but cannot be restored. Reason
// says what is wrong; Hint says how to get rid of it. Error joins the two for
// messages shown outside the viewer; the viewer's own prompt already offers
// the way out, so it shows only the reason (see Cause).
type UnusableError struct {
	Reason string
	// Problem is the Reason without the snapshot's file name, for places
	// that already show the file.
	Problem string
	Hint    string
	Err     error
}

func (e *UnusableError) Error() string { return e.Reason + "; " + e.Hint }

func (e *UnusableError) Unwrap() error { return e.Err }

// Cause is the short reason a snapshot error carries, without the recovery
// hint. Any other error is reported as it is.
func Cause(err error) string {
	var u *UnusableError
	if errors.As(err, &u) {
		return u.Reason
	}
	return err.Error()
}

// Problem is what is wrong with an unusable snapshot, without its file name.
// Any other error is reported as it is.
func Problem(err error) string {
	var u *UnusableError
	if errors.As(err, &u) {
		return u.Problem
	}
	return err.Error()
}

// recoveryHint tells the user how to get rid of a snapshot that cannot be
// used: the viewer offers it when it opens the document, and the file can
// always be removed by hand.
func recoveryHint(path string) string {
	return fmt.Sprintf("open the document and choose Delete saved session, or remove %s", path)
}

func decode(data []byte, path string) (*Snapshot, error) {
	var s Snapshot
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, &UnusableError{
			Reason:  fmt.Sprintf("parse %s: %v", path, err),
			Problem: err.Error(),
			Hint:    recoveryHint(path),
			Err:     err,
		}
	}
	if s.Version != FormatVersion {
		problem := fmt.Sprintf("unsupported snapshot version %d (expected %d)", s.Version, FormatVersion)
		return nil, &UnusableError{
			Reason:  fmt.Sprintf("parse %s: %s", path, problem),
			Problem: problem,
			Hint:    recoveryHint(path),
		}
	}
	return &s, nil
}

// Save writes a snapshot atomically: a temporary file in the same directory
// is renamed into place, so a crash cannot leave a half-written snapshot.
func Save(s *Snapshot) error {
	path, err := Path(s.DocPath, s.StatePath)
	if err != nil {
		return err
	}
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	s.UpdatedAt = time.Now().UTC()
	data, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".snapshot-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Delete removes the snapshot of a document and state file. Deleting a
// missing one is a no-op.
func Delete(docPath, statePath string) error {
	path, err := Path(docPath, statePath)
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Entry is one snapshot file found by List. Err is set, and Snapshot nil,
// when the file cannot be read or parsed; one bad file never hides the rest.
type Entry struct {
	File     string // absolute path of the snapshot file
	Snapshot *Snapshot
	Err      error
}

// List returns every saved snapshot file: readable ones newest first, then
// unreadable ones by file name. It removes nothing, so a caller can show
// everything that is on disk.
func List() ([]Entry, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		file := filepath.Join(dir, e.Name())
		ent := Entry{File: file}
		data, err := os.ReadFile(file)
		if err == nil {
			ent.Snapshot, err = decode(data, file)
		}
		ent.Err = err
		out = append(out, ent)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Snapshot, out[j].Snapshot
		switch {
		case a == nil || b == nil:
			if (a == nil) != (b == nil) {
				return a != nil
			}
			return out[i].File < out[j].File
		case a.UpdatedAt.Equal(b.UpdatedAt):
			return a.DocPath < b.DocPath
		default:
			return a.UpdatedAt.After(b.UpdatedAt)
		}
	})
	return out, nil
}

// orphanGrace is how long a snapshot of a missing document is kept. A
// document can be missing for a while without being gone: it may sit on a
// drive or share that is not mounted, or exist only on another branch.
const orphanGrace = 30 * 24 * time.Hour

// now is the clock PruneOrphans measures the grace period with.
var now = time.Now

// PruneOrphans removes the snapshots of documents that no longer exist and
// reports how many it removed. It is deliberately cautious: only a snapshot
// that reads cleanly, whose document is known to be gone and that has not
// been saved for orphanGrace is removed. Unreadable or unsupported files
// stay, so the viewer can explain them, and so does a snapshot whose
// document cannot be checked for any reason other than not existing (a
// permission or I/O error). Other files in the directory are never touched.
func PruneOrphans() (int, error) {
	dir, err := Dir()
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
			continue
		}
		file := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		// Cheap age check without decoding: a snapshot saved within the
		// grace period can never be pruned, and updated_at is a plain
		// top-level timestamp Save always emits, so scanning for it
		// spares a full decode of every snapshot on every launch. Files
		// whose timestamp cannot be read this way fall through to the
		// cautious full decode below, exactly as before.
		if ts, ok := snapshotUpdatedAt(data); ok && now().Sub(ts) < orphanGrace {
			continue
		}
		s, err := decode(data, file)
		if err != nil || s.DocPath == "" {
			continue
		}
		if !s.UpdatedAt.IsZero() && now().Sub(s.UpdatedAt) < orphanGrace {
			continue
		}
		if _, err := os.Stat(s.DocPath); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// snapshotUpdatedAt extracts the top-level updated_at timestamp from a
// snapshot file without decoding it. Save emits it as the last field, a
// plain RFC3339Nano scalar starting in column zero; saved block output
// cannot imitate that (output lines are indented list items under
// blocks:). The last column-zero occurrence wins, which is the field
// itself. ok is false when no parseable timestamp is found.
func snapshotUpdatedAt(data []byte) (time.Time, bool) {
	needle := []byte("\nupdated_at:")
	i := bytes.LastIndex(data, needle)
	var val []byte
	switch {
	case i >= 0:
		val = data[i+len(needle):]
	case bytes.HasPrefix(data, needle[1:]):
		val = data[len(needle)-1:]
	default:
		return time.Time{}, false
	}
	val = bytes.TrimSpace(val)
	if nl := bytes.IndexByte(val, '\n'); nl >= 0 {
		val = val[:nl]
	}
	val = bytes.TrimSpace(val)
	if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
		val = val[1 : len(val)-1]
	}
	ts, err := time.Parse(time.RFC3339Nano, string(val))
	return ts, err == nil
}

// ensureDir creates the snapshot directory private to the user. Snapshots
// hold block output, which can include secrets, so an existing directory
// with wider permissions is tightened too.
func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// Validate checks that a snapshot can be safely replayed against the current
// document. Errors include the action the user can take to recover.
func (s *Snapshot) Validate(d *doc.Document) error {
	hint := "open the document and choose Delete saved session to start a new one"
	if s.Version != FormatVersion {
		reason := fmt.Sprintf("unsupported snapshot version %d (expected %d)", s.Version, FormatVersion)
		return &UnusableError{Reason: reason, Problem: reason, Hint: hint}
	}
	abs, err := filepath.Abs(d.Path)
	if err != nil {
		return err
	}
	if s.DocPath != abs {
		reason := fmt.Sprintf("snapshot belongs to another document (%s)", s.DocPath)
		return &UnusableError{Reason: reason, Problem: reason, Hint: hint}
	}
	// Edited executable blocks are matched by content key and rolled back
	// by Plan instead of rejecting the whole snapshot. Block indices and
	// selection are informational: documents can shrink or be reordered, and
	// Plan remaps selection by content key.
	return nil
}
