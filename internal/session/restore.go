package session

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"github.com/michaelishri/exmd/internal/doc"
)

// BlockKeys returns a stable content identity for every executable block:
// its language and its source. Prose, line numbers and document position are
// deliberately excluded.
func BlockKeys(d *doc.Document) []string {
	counts := make(map[string]int)
	keys := make([]string, len(d.Blocks))
	for i, b := range d.Blocks {
		h := sha256.New()
		writePart(h, []byte(b.Lang))
		writePart(h, []byte(b.Body))
		base := hex.EncodeToString(h.Sum(nil))
		counts[base]++
		// Identical blocks need distinct identities; the occurrence keeps
		// them stable when unrelated blocks are inserted.
		keys[i] = fmt.Sprintf("%s-%d", base[:16], counts[base])
	}
	return keys
}

// Plan matches a snapshot against a possibly edited document. It returns the
// cursor to restore and per-block presentation. Outputs whose runs came after
// the first invalid block are marked stale.
func (s *Snapshot) Plan(d *doc.Document) (*RestorePlan, error) {
	if err := s.Validate(d); err != nil {
		return nil, err
	}
	keys := BlockKeys(d)
	validKeys := make(map[string]bool, len(keys))
	for _, key := range keys {
		validKeys[key] = true
	}

	oldByKey := make(map[string]BlockSnapshot, len(s.Blocks))
	for _, bs := range s.Blocks {
		if bs.Key != "" {
			oldByKey[bs.Key] = bs
		}
	}

	// Find the first completed run whose block no longer exists.
	cut := -1
	for i, run := range s.Runs {
		if !validKeys[run.Key] {
			cut = i
			break
		}
	}

	validRunKeys := make(map[string]bool)
	for i, run := range s.Runs {
		if cut >= 0 && i >= cut {
			break
		}
		validRunKeys[run.Key] = true
	}
	next := len(keys)
	for i, key := range keys {
		if !validRunKeys[key] {
			next = i
			break
		}
	}

	staleKeys := make(map[string]bool)
	if cut >= 0 {
		for _, run := range s.Runs[cut:] {
			staleKeys[run.Key] = true
		}
	}

	plan := &RestorePlan{
		Next:   next,
		Blocks: make(map[int]BlockRestore),
	}
	for i, key := range keys {
		bs, ok := oldByKey[key]
		if !ok {
			continue
		}
		plan.Blocks[i] = BlockRestore{
			Lines:   append([]string(nil), bs.Lines...),
			Dropped: bs.Dropped,
			Status:  bs.Status,
			Done:    bs.Done,
			Active:  bs.Active,
			Err:     bs.Err,
			Stale:   staleKeys[key],
		}
	}

	oldKeys := s.Keys
	if len(oldKeys) == 0 {
		for key := range oldByKey {
			oldKeys = append(oldKeys, key)
		}
	}
	newKeys := make(map[string]bool, len(keys))
	for _, key := range keys {
		newKeys[key] = true
	}
	for _, key := range oldKeys {
		if key != "" && !newKeys[key] {
			plan.Changed = append(plan.Changed, key)
		}
	}
	for key := range staleKeys {
		if newKeys[key] {
			plan.Stale = append(plan.Stale, key)
		}
	}
	sort.Strings(plan.Changed)
	sort.Strings(plan.Stale)

	plan.BlockSel = -1
	for i, key := range keys {
		if key == s.BlockSelKey {
			plan.BlockSel = i
			break
		}
	}
	if plan.BlockSel < 0 && s.BlockSelKey == "" && s.BlockSel >= 0 && s.BlockSel < len(keys) {
		plan.BlockSel = s.BlockSel
	}
	return plan, nil
}

// TruncateRunsAt removes the named run and everything after it, returning the
// keys of the discarded runs so the caller can mark their outputs stale.
func (s *Snapshot) TruncateRunsAt(key string) []string {
	var stale []string
	for i, run := range s.Runs {
		if run.Key != key {
			continue
		}
		for _, later := range s.Runs[i:] {
			stale = append(stale, later.Key)
		}
		s.Runs = s.Runs[:i]
		break
	}
	return stale
}

// RecordRun appends a completed run checkpoint and moves the cursor.
func (s *Snapshot) RecordRun(key string, next int) {
	s.Runs = append(s.Runs, RunSnapshot{Key: key})
	s.Next = next
}
