package tui

import (
	"reflect"
	"testing"
)

func TestInitialTrackMarksStateAndSets(t *testing.T) {
	tr := initialTrack(map[string]string{"GREETING": "", "TOKEN": "default"}, nil)
	if !reflect.DeepEqual(tr.values, map[string]string{"GREETING": "", "TOKEN": "default"}) {
		t.Fatalf("values = %v", tr.values)
	}
	for _, name := range []string{"GREETING", "TOKEN"} {
		if tr.src[name] != (origin{kind: originState}) || tr.src[name].String() != "state file" {
			t.Errorf("%s origin = %v", name, tr.src[name])
		}
	}

	sets := map[string]string{"TOKEN": "x", "NEW": "y"}
	tr = initialTrack(map[string]string{"GREETING": "", "TOKEN": "x", "NEW": "y"}, sets)
	if tr.src["GREETING"].String() != "state file" {
		t.Errorf("GREETING origin = %v", tr.src["GREETING"])
	}
	for _, name := range []string{"TOKEN", "NEW"} {
		if tr.src[name].String() != "--set" {
			t.Errorf("%s origin = %v, want --set", name, tr.src[name])
		}
	}
}

func TestObserveAttributesChangesToBlocks(t *testing.T) {
	tr := initialTrack(map[string]string{"GREETING": "", "TOKEN": "default"}, nil)

	tr.observe(1, map[string]string{"TOKEN": "default", "GREETING": "hello"})
	if got := tr.src["GREETING"].String(); got != "block 1" {
		t.Errorf("GREETING origin = %q", got)
	}
	if got := tr.src["TOKEN"].String(); got != "state file" {
		t.Errorf("an unchanged value kept its origin: TOKEN = %q", got)
	}

	tr.observe(3, map[string]string{"TOKEN": "changed", "GREETING": "hello"})
	if got := tr.src["TOKEN"].String(); got != "block 3" {
		t.Errorf("TOKEN origin = %q", got)
	}
	if got := tr.src["GREETING"].String(); got != "block 1" {
		t.Errorf("setting the same value again must not claim it: %q", got)
	}

	// An unset leaves the name with an empty value.
	tr.observe(4, map[string]string{"TOKEN": "changed", "GREETING": ""})
	if v, present := tr.values["GREETING"]; !present || v != "" {
		t.Fatalf("GREETING should be present and empty: %q %v", v, present)
	}
	if got := tr.src["GREETING"].String(); got != "unset by block 4" {
		t.Errorf("GREETING origin = %q", got)
	}

	tr.observe(5, map[string]string{"TOKEN": "changed", "GREETING": "again"})
	if got := tr.src["GREETING"].String(); got != "block 5" {
		t.Errorf("GREETING origin = %q", got)
	}
}

func TestObserveEmptyValueFromTheStartIsNotAnUnset(t *testing.T) {
	tr := initialTrack(map[string]string{"A": "x"}, nil)
	tr.observe(2, map[string]string{"A": "x", "B": ""})
	if got := tr.src["B"].String(); got != "block 2" {
		t.Errorf("a new name set empty = %q", got)
	}
}

func TestAdoptFileKeepsUnchangedOrigins(t *testing.T) {
	tr := initialTrack(map[string]string{"TOKEN": "x", "GREETING": ""}, map[string]string{"TOKEN": "x"})
	tr.observe(1, map[string]string{"TOKEN": "x", "GREETING": "hi"})

	tr.adoptFile(map[string]string{"TOKEN": "x", "GREETING": "hi", "ADDED": "1"})
	if got := tr.src["TOKEN"].String(); got != "--set" {
		t.Errorf("TOKEN origin = %q", got)
	}
	if got := tr.src["GREETING"].String(); got != "block 1" {
		t.Errorf("GREETING origin = %q: the file agrees with the block, nothing changed", got)
	}
	if got := tr.src["ADDED"].String(); got != "state file" {
		t.Errorf("ADDED origin = %q", got)
	}

	tr.adoptFile(map[string]string{"TOKEN": "other"})
	if tr.src["TOKEN"].String() != "state file" || tr.values["TOKEN"] != "other" {
		t.Errorf("a differing value now comes from the file: %v %v", tr.src["TOKEN"], tr.values["TOKEN"])
	}
	for _, gone := range []string{"GREETING", "ADDED"} {
		if _, present := tr.values[gone]; present {
			t.Errorf("%s was removed from the file but is still tracked", gone)
		}
	}
}

func TestViewerTracksRuntimeExports(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, _ := withState(t, resumeViewer(t, map[string]string{"TOKEN": "from-flag"}), resumeState)
	if got := m.track.src["TOKEN"].String(); got != "--set" {
		t.Fatalf("before any run, TOKEN origin = %q", got)
	}
	if got := m.track.src["GREETING"].String(); got != "state file" {
		t.Fatalf("before any run, GREETING origin = %q", got)
	}
	m = runBlockAt(t, m, 0)
	if m.track.values["GREETING"] != "hello from one" || m.track.src["GREETING"].String() != "block 1" {
		t.Errorf("GREETING = %q from %v", m.track.values["GREETING"], m.track.src["GREETING"])
	}
	if got := m.track.src["TOKEN"].String(); got != "--set" {
		t.Errorf("a block that did not touch TOKEN changed its origin to %q", got)
	}
}
