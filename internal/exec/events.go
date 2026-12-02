// Package exec implements the execution engine: blocks run in fresh
// processes with the composed environment, state flows forward through the
// environment-delta harvest, and the world is closed over the variables the
// run manages (the ones in its state file, plus any set at launch).
//
// Events make execution observable so interfaces — the TUI today, stream
// runners later — can attribute every line of output to its block and show
// state as it evolves.
package exec

import (
	"fmt"

	"github.com/michaelishri/exmd/internal/doc"
)

// Stream identifies a block's output streams.
type Stream int

const (
	// StreamStdout is the block's standard output.
	StreamStdout Stream = iota
	// StreamStderr is the block's standard error.
	StreamStderr
)

// EventKind classifies engine events.
type EventKind int

const (
	// EventBlockStart precedes a block's execution.
	EventBlockStart EventKind = iota
	// EventOutput carries a chunk of a block's output. Data is copied.
	EventOutput
	// EventBlockEnd follows a block's execution; Status is its exit status.
	// The harvest delta has already been applied.
	EventBlockEnd
	// EventWarning reports a closed-world violation: an export of a name
	// the run does not manage was ignored.
	EventWarning
	// EventVars carries a Vars snapshot: emitted once before the first
	// block and after each block's harvest, so interfaces can show state
	// evolving.
	EventVars
)

func (k EventKind) String() string {
	switch k {
	case EventBlockStart:
		return "start"
	case EventOutput:
		return "output"
	case EventBlockEnd:
		return "end"
	case EventWarning:
		return "warning"
	case EventVars:
		return "vars"
	default:
		return fmt.Sprintf("EventKind(%d)", k)
	}
}

// Event is one observation from a run.
type Event struct {
	Kind    EventKind
	Block   *doc.Block
	Stream  Stream
	Data    []byte
	Status  int
	Message string
	Vars    map[string]string // EventVars snapshot; treat as read-only
}
