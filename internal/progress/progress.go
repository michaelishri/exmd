// Package progress stores which headings of a document the reader has
// ticked off.
//
// Ticks belong to the document, not to a run: they are kept in their own
// small file per document, so they survive starting fresh, deleting the
// session and turning session saving off. A heading is identified by its
// level and text plus an occurrence number, so ticks follow their heading
// when prose or other headings move around it.
package progress

import (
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

// FormatVersion is the on-disk format. A file in another version is refused
// rather than interpreted.
const FormatVersion = 1

// file is what is written to disk.
type file struct {
	Version   int       `yaml:"version"`
	DocPath   string    `yaml:"doc_path"`
	Keys      []string  `yaml:"keys,omitempty"`
	UpdatedAt time.Time `yaml:"updated_at"`
}

// Set is the ticked headings of one document, by key.
type Set map[string]bool

// Has reports whether a heading is ticked.
func (s Set) Has(key string) bool { return s != nil && s[key] }

// Len counts the ticked headings.
func (s Set) Len() int {
	n := 0
	for _, on := range s {
		if on {
			n++
		}
	}
	return n
}

// Toggle flips a heading's tick and reports the new state.
func (s Set) Toggle(key string) bool {
	if s == nil || key == "" {
		return false
	}
	if s[key] {
		delete(s, key)
		return false
	}
	s[key] = true
	return true
}

// Keys returns a stable identity for every heading of a document: its level
// and its text, plus an occurrence number so identical headings stay apart.
// Prose, line numbers and position are deliberately excluded.
func Keys(d *doc.Document) []string {
	counts := make(map[string]int)
	keys := make([]string, len(d.Headings))
	for i, h := range d.Headings {
		hash := sha256.New()
		writePart(hash, []byte{byte(h.Level)})
		writePart(hash, []byte(h.Text))
		base := hex.EncodeToString(hash.Sum(nil))
		counts[base]++
		keys[i] = fmt.Sprintf("%s-%d", base[:16], counts[base])
	}
	return keys
}

// Dir is the directory holding the tick files, alongside the tool's other
// on-disk state.
func Dir() (string, error) {
	base, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "progress"), nil
}

// Path returns the tick file of a document.
func Path(docPath string) (string, error) {
	abs, err := filepath.Abs(docPath)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	writePart(hash, []byte(abs))
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hex.EncodeToString(hash.Sum(nil))+".yaml"), nil
}

// writePart length-prefixes a chunk so distinct inputs cannot collide.
func writePart(w io.Writer, data []byte) {
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(data)))
	_, _ = w.Write(n[:])
	_, _ = w.Write(data)
}

// Load reads the ticks of a document. A missing file is an empty set and no
// error. A file that cannot be read, or is in another format version, is an
// empty set and an error: the caller shows the error and carries on.
func Load(docPath string) (Set, error) {
	path, err := Path(docPath)
	if err != nil {
		return Set{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Set{}, nil
	}
	if err != nil {
		return Set{}, fmt.Errorf("read %s: %w", path, err)
	}
	var f file
	if err := yaml.Unmarshal(data, &f); err != nil {
		return Set{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if f.Version != FormatVersion {
		return Set{}, fmt.Errorf("parse %s: unsupported version %d (expected %d)", path, f.Version, FormatVersion)
	}
	set := Set{}
	for _, k := range f.Keys {
		if k != "" {
			set[k] = true
		}
	}
	return set, nil
}

// Save writes the ticks of a document atomically: a temporary file in the
// same directory is renamed into place, so a crash cannot leave half a file.
// Only keys that still belong to a heading of the document are written.
func Save(docPath string, set Set, keys []string) error {
	path, err := Path(docPath)
	if err != nil {
		return err
	}
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	abs, err := filepath.Abs(docPath)
	if err != nil {
		return err
	}
	live := make(map[string]bool, len(keys))
	for _, k := range keys {
		live[k] = true
	}
	var kept []string
	for k, on := range set {
		if on && live[k] {
			kept = append(kept, k)
		}
	}
	sort.Strings(kept)
	data, err := yaml.Marshal(file{
		Version:   FormatVersion,
		DocPath:   abs,
		Keys:      kept,
		UpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ticks-*")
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

// ensureDir creates the directory private to the user, tightening an
// existing one with wider permissions.
func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}
