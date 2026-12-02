package tui

import (
	"fmt"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/exec"
)

type originKind int

const (
	originDefault  originKind = iota // the frontmatter default
	originOverride                   // a launch-time --set
	originBlock                      // exported by a block
	originUnset                      // removed by a block
	originSession                    // restored from a saved session
	originEnv                        // the shell, a .env file or an --env-file
)

// origin says where a global's current value, or its absence, came from.
type origin struct {
	kind  originKind
	block int    // 1-based block number for originBlock and originUnset
	from  string // the environment layer for originEnv
}

func (o origin) String() string {
	switch o.kind {
	case originDefault:
		return "default"
	case originOverride:
		return "--set"
	case originBlock:
		return fmt.Sprintf("block %d", o.block)
	case originUnset:
		return fmt.Sprintf("unset by block %d", o.block)
	case originSession:
		return "saved session"
	case originEnv:
		return "from " + o.from
	}
	return ""
}

// globalsTrack follows the document's global variables and remembers what
// last changed each one, so the Environment page can show where a value
// came from. It only ever reads engine events and restore plans, so it never
// touches a session a block may be running in.
type globalsTrack struct {
	values map[string]string // globals currently present
	src    map[string]origin // last change per name, including removals
}

// initialTrack is the state before any block runs (SPEC.md §2.2): frontmatter
// defaults, then the environment, then launch-time overrides.
func initialTrack(d *doc.Document, overrides map[string]string) globalsTrack {
	t := globalsTrack{values: map[string]string{}, src: map[string]origin{}}
	values, _ := d.ResolveGlobals(overrides)
	for name, v := range values {
		t.values[name] = v
		if _, ov := overrides[name]; ov {
			t.src[name] = origin{kind: originOverride}
		} else if seed, ok := d.EnvSeeds[name]; ok {
			t.src[name] = origin{kind: originEnv, from: seed.Source}
		} else {
			t.src[name] = origin{kind: originDefault}
		}
	}
	return t
}

// observe folds in the globals snapshot sent after block's harvest: names
// whose value changed were set by the block, names that vanished were unset.
func (t *globalsTrack) observe(block int, snap map[string]string) {
	if t.values == nil {
		t.values, t.src = map[string]string{}, map[string]origin{}
	}
	for name, v := range snap {
		if old, ok := t.values[name]; !ok || old != v {
			t.values[name] = v
			t.src[name] = origin{kind: originBlock, block: block}
		}
	}
	for name := range t.values {
		if _, ok := snap[name]; !ok {
			delete(t.values, name)
			t.src[name] = origin{kind: originUnset, block: block}
		}
	}
}

// adopt makes a restored state the tracked state. A value that did not change
// keeps its origin; one that differs from what was tracked came from the
// saved session.
func (t *globalsTrack) adopt(state exec.SessionState) {
	if t.values == nil {
		t.values, t.src = map[string]string{}, map[string]origin{}
	}
	for name := range t.values {
		if _, ok := state.Globals[name]; !ok {
			delete(t.values, name)
			if _, known := t.src[name]; !known {
				t.src[name] = origin{kind: originSession}
			}
		}
	}
	for name, v := range state.Globals {
		if old, ok := t.values[name]; ok && old == v {
			continue
		}
		t.values[name] = v
		t.src[name] = origin{kind: originSession}
	}
}
