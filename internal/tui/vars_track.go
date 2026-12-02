package tui

import "fmt"

type originKind int

const (
	originState    originKind = iota // the state file
	originOverride                   // a launch-time --set
	originBlock                      // exported by a block
	originUnset                      // emptied by a block (unset)
)

// origin says where a variable's current value came from.
type origin struct {
	kind  originKind
	block int // 1-based block number for originBlock and originUnset
}

func (o origin) String() string {
	switch o.kind {
	case originState:
		return "state file"
	case originOverride:
		return "--set"
	case originBlock:
		return fmt.Sprintf("block %d", o.block)
	case originUnset:
		return fmt.Sprintf("unset by block %d", o.block)
	}
	return ""
}

// varsTrack follows the run's variables and remembers what last changed each
// one, so the Environment page can show where a value came from. It only
// ever reads engine events and the state file, so it never touches a session
// a block may be running in.
type varsTrack struct {
	values map[string]string
	src    map[string]origin
}

// initialTrack is the state before any block runs: the values the run starts
// with, each from the state file unless --set gave it.
func initialTrack(vars map[string]string, sets map[string]string) varsTrack {
	t := varsTrack{values: map[string]string{}, src: map[string]origin{}}
	for name, v := range vars {
		t.values[name] = v
		if _, ov := sets[name]; ov {
			t.src[name] = origin{kind: originOverride}
		} else {
			t.src[name] = origin{kind: originState}
		}
	}
	return t
}

// observe folds in the variables snapshot sent after block's harvest: names
// whose value changed were set by the block. A name that became empty was
// unset by it when it had a value before.
func (t *varsTrack) observe(block int, snap map[string]string) {
	if t.values == nil {
		t.values, t.src = map[string]string{}, map[string]origin{}
	}
	for name, v := range snap {
		old, known := t.values[name]
		if known && old == v {
			continue
		}
		t.values[name] = v
		if v == "" && known {
			t.src[name] = origin{kind: originUnset, block: block}
		} else {
			t.src[name] = origin{kind: originBlock, block: block}
		}
	}
}

// adoptFile makes the state file as just re-read the tracked state. A value
// that did not change keeps its origin; a changed, added or removed one now
// comes from the state file.
func (t *varsTrack) adoptFile(vars map[string]string) {
	if t.values == nil {
		t.values, t.src = map[string]string{}, map[string]origin{}
	}
	for name := range t.values {
		if _, ok := vars[name]; !ok {
			delete(t.values, name)
			delete(t.src, name)
		}
	}
	for name, v := range vars {
		if old, ok := t.values[name]; ok && old == v {
			continue
		}
		t.values[name] = v
		t.src[name] = origin{kind: originState}
	}
}
