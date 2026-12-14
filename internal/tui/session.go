package tui

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/michaelishri/exmd/internal/session"
)

// saveInterval bounds how often streaming output touches the disk. State
// transitions (run start, run end, quit) save immediately; output chunks and
// cursor movement are coalesced to this interval.
const saveInterval = 250 * time.Millisecond

// writeSession is a seam for tests that do not want to touch the disk.
var writeSession = session.Save

// saveSession writes the current viewer state to the document's snapshot.
// Save failures are reported in the footer but never disrupt the session.
// Nothing is written until the session has started (see Model.sessionStarted).
// This is the synchronous path, used at state transitions (run start/end,
// quit, reload) where the snapshot must be on disk before anything else
// happens; frequent saves during streaming go through saveSessionThrottled
// and are written by the background sessionWriter instead. A synchronous
// save first flushes any queued background save so the two can never
// write out of order.
func (m *Model) saveSession() {
	if !m.saveEnabled || !m.sessionStarted {
		return
	}
	m.flushSessionWriter()
	m.captureSnapshot()
	if m.snap == nil {
		return
	}
	if err := writeSession(m.snap); err != nil {
		m.flash = "cannot save session: " + err.Error()
		return
	}
	m.lastSave = time.Now()
	m.saved = true
}

// sessionWriter writes snapshots on a background goroutine. Marshaling and
// writing a whole-session snapshot takes milliseconds on the Update
// goroutine — enough to drop frames while output streams — so throttled
// saves are handed over here and coalesced: when several saves queue up
// behind a slow write, only the newest is written. The goroutine starts
// lazily on first use and lives for the process; snapshots are values
// (captureSnapshot rebuilds every slice it assigns), so a queued copy is
// never mutated by later captures.
type sessionWriter struct {
	ch      chan sessionSaveMsg
	started atomic.Bool
	once    sync.Once

	mu      sync.Mutex
	lastErr error
}

type sessionSaveMsg struct {
	snap *session.Snapshot // nil for a flush barrier
	ack  chan error        // non-nil only for a flush barrier
}

func newSessionWriter() *sessionWriter {
	w := &sessionWriter{ch: make(chan sessionSaveMsg, 16)}
	registerSessionWriter(w)
	return w
}

// Live writers, for tests: a production process has exactly one model,
// but tests build many and change XDG_CONFIG_HOME between them, so a
// queued background save from an earlier model must be flushed before
// its file can land in a later test's directory (session.Save resolves
// the destination from the environment at write time).
var (
	sessionWritersMu sync.Mutex
	sessionWriters   []*sessionWriter
)

func registerSessionWriter(w *sessionWriter) {
	sessionWritersMu.Lock()
	sessionWriters = append(sessionWriters, w)
	sessionWritersMu.Unlock()
}

func flushAllSessionWriters() {
	sessionWritersMu.Lock()
	writers := append([]*sessionWriter(nil), sessionWriters...)
	sessionWritersMu.Unlock()
	for _, w := range writers {
		_ = w.flush()
	}
}

func (w *sessionWriter) ensureStarted() {
	w.once.Do(func() {
		w.started.Store(true)
		go w.run()
	})
}

// enqueue hands the writer a snapshot to write. It blocks only if the
// queue is full, which the throttle (one save per saveInterval) and the
// coalescing loop make unreachable in practice.
func (w *sessionWriter) enqueue(snap *session.Snapshot) {
	w.ensureStarted()
	w.ch <- sessionSaveMsg{snap: snap}
}

// flush waits until every save queued so far has been written, and
// returns the most recent write error. Flushing a writer that never
// started is a no-op.
func (w *sessionWriter) flush() error {
	if !w.started.Load() {
		return nil
	}
	ack := make(chan error, 1)
	w.ch <- sessionSaveMsg{ack: ack}
	return <-ack
}

func (w *sessionWriter) run() {
	for first := range w.ch {
		latest := first.snap
		var acks []chan error
		if first.ack != nil {
			acks = append(acks, first.ack)
		}
		// Coalesce: drain everything already queued, keeping only the
		// newest snapshot. Flush barriers collected along the way are
		// answered once that snapshot (or the previous error, when the
		// batch held no snapshot) is settled.
	drain:
		for {
			select {
			case req := <-w.ch:
				if req.snap != nil {
					latest = req.snap
				}
				if req.ack != nil {
					acks = append(acks, req.ack)
				}
			default:
				break drain
			}
		}
		if latest != nil {
			w.setErr(writeSession(latest))
		}
		for _, ack := range acks {
			ack <- w.err()
		}
	}
}

func (w *sessionWriter) setErr(err error) {
	w.mu.Lock()
	w.lastErr = err
	w.mu.Unlock()
}

func (w *sessionWriter) err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lastErr
}

// takeErr returns and clears the most recent background write error, so
// the footer reports it once.
func (w *sessionWriter) takeErr() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	err := w.lastErr
	w.lastErr = nil
	return err
}

// invalidateRunsFor drops the saved checkpoint for this block and everything
// after it. Their outputs stay visible but become stale, because a rerun can
// change the variables they were produced with.
func (m *Model) invalidateRunsFor(index int) {
	if m.snap == nil || index < 0 || index >= len(m.blockKeys) {
		return
	}
	stale := m.snap.TruncateRunsAt(m.blockKeys[index])
	set := make(map[string]bool, len(stale))
	for _, key := range stale {
		set[key] = true
	}
	for i, key := range m.blockKeys {
		if i == index || !set[key] {
			continue
		}
		if st := m.inline[i]; st != nil {
			st.stale = true
		}
	}
}

// recordRun appends the state observed after a completed run. Each run
// has its own session, so the cursor after this block is simply the next
// block in the document; restore re-derives the cursor from the runs.
func (m *Model) recordRun(index int) {
	if m.snap == nil ||
		index < 0 || index >= len(m.blockKeys) {
		return
	}
	m.snap.RecordRun(m.blockKeys[index], index+1)
}

// saveSessionThrottled coalesces frequent changes into at most one write per
// saveInterval, handed to the background writer so the marshal and disk
// write never stall the Update loop. The snapshot is copied before
// enqueueing: captureSnapshot rebuilds the slices it assigns, so the copy
// is stable while later captures proceed.
func (m *Model) saveSessionThrottled() {
	if !m.saveEnabled || !m.sessionStarted {
		return
	}
	if m.sessWriter != nil {
		if err := m.sessWriter.takeErr(); err != nil {
			m.flash = "cannot save session: " + err.Error()
		}
	}
	if time.Since(m.lastSave) < saveInterval {
		return
	}
	m.captureSnapshot()
	if m.snap == nil || m.sessWriter == nil {
		return
	}
	snap := *m.snap
	m.sessWriter.enqueue(&snap)
	m.lastSave = time.Now()
	m.saved = true
}

// flushSessionWriter waits for queued background saves to reach disk. The
// synchronous save path calls it before writing newer state; tests call
// it (via pump) to make saved snapshots observable immediately.
func (m *Model) flushSessionWriter() {
	if m.sessWriter == nil {
		return
	}
	if err := m.sessWriter.flush(); err != nil && m.flash == "" {
		m.flash = "cannot save session: " + err.Error()
	}
}

// captureSnapshot folds the live model state into the snapshot that will be
// written. It runs only on the Update goroutine, never from engine callbacks:
// exec.Session is not safe for concurrent use.
func (m *Model) captureSnapshot() {
	if m.snap == nil {
		s, err := session.New(m.doc, m.statePath)
		if err != nil {
			return
		}
		m.snap = s
	}
	s := m.snap
	s.BlockSel = m.blockSel
	s.Keys = append([]string(nil), m.blockKeys...)
	if m.blockSel >= 0 && m.blockSel < len(m.blockKeys) {
		s.BlockSelKey = m.blockKeys[m.blockSel]
	} else {
		s.BlockSelKey = ""
	}

	// s.Next is left alone here: recordRun moves it as runs finish, and
	// engine sessions are owned by their run goroutines, never read here.

	var blocks []session.BlockSnapshot
	for index, st := range m.inline {
		if st == nil {
			continue
		}
		bs := session.BlockSnapshot{
			Index:   index,
			Lines:   append([]string(nil), st.lines...),
			Dropped: st.dropped,
			Status:  st.status,
			Done:    st.done,
			Active:  st.active,
			Stale:   st.stale,
		}
		if index < len(m.blockKeys) {
			bs.Key = m.blockKeys[index]
		}
		if st.err != nil {
			bs.Err = st.err.Error()
		}
		blocks = append(blocks, bs)
	}
	sort.Slice(blocks, func(i, j int) bool { return blocks[i].Index < blocks[j].Index })
	s.Blocks = blocks
}
