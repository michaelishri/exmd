package tui

import (
	"reflect"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/exec"
)

func trackDoc(t *testing.T) *doc.Document {
	t.Helper()
	res, err := doc.Load(resumeFixture)
	if err != nil {
		t.Fatal(err)
	}
	return res.Doc
}

func TestInitialTrackMarksDefaultsAndOverrides(t *testing.T) {
	d := trackDoc(t) // globals: {GREETING, TOKEN: "default"}
	tr := initialTrack(d, nil)
	if !reflect.DeepEqual(tr.values, map[string]string{"TOKEN": "default"}) {
		t.Fatalf("values = %v", tr.values)
	}
	if tr.src["TOKEN"] != (origin{kind: originDefault}) {
		t.Errorf("TOKEN origin = %v", tr.src["TOKEN"])
	}

	tr = initialTrack(d, map[string]string{"TOKEN": "x", "GREETING": "hi"})
	if tr.values["TOKEN"] != "x" || tr.values["GREETING"] != "hi" {
		t.Fatalf("values = %v", tr.values)
	}
	for _, name := range []string{"TOKEN", "GREETING"} {
		if tr.src[name].String() != "--set" {
			t.Errorf("%s origin = %v, want --set", name, tr.src[name])
		}
	}
}

func TestObserveAttributesChangesToBlocks(t *testing.T) {
	tr := initialTrack(trackDoc(t), nil)

	tr.observe(1, map[string]string{"TOKEN": "default", "GREETING": "hello"})
	if got := tr.src["GREETING"].String(); got != "block 1" {
		t.Errorf("GREETING origin = %q", got)
	}
	if got := tr.src["TOKEN"].String(); got != "default" {
		t.Errorf("an unchanged value kept its origin: TOKEN = %q", got)
	}

	tr.observe(3, map[string]string{"TOKEN": "changed", "GREETING": "hello"})
	if got := tr.src["TOKEN"].String(); got != "block 3" {
		t.Errorf("TOKEN origin = %q", got)
	}
	if got := tr.src["GREETING"].String(); got != "block 1" {
		t.Errorf("setting the same value again must not claim it: %q", got)
	}

	tr.observe(4, map[string]string{"TOKEN": "changed"})
	if _, present := tr.values["GREETING"]; present {
		t.Fatal("GREETING should be gone")
	}
	if got := tr.src["GREETING"].String(); got != "unset by block 4" {
		t.Errorf("GREETING origin = %q", got)
	}

	tr.observe(5, map[string]string{"TOKEN": "changed", "GREETING": ""})
	if got := tr.src["GREETING"].String(); got != "block 5" || tr.values["GREETING"] != "" {
		t.Errorf("an empty value is still a value: %q %q", got, tr.values["GREETING"])
	}
}

func TestAdoptKeepsUnchangedOrigins(t *testing.T) {
	tr := initialTrack(trackDoc(t), map[string]string{"TOKEN": "x"})
	tr.adopt(exec.SessionState{Globals: map[string]string{"TOKEN": "x", "GREETING": "saved"}})
	if got := tr.src["TOKEN"].String(); got != "--set" {
		t.Errorf("TOKEN origin = %q", got)
	}
	if got := tr.src["GREETING"].String(); got != "saved session" {
		t.Errorf("GREETING origin = %q", got)
	}

	tr.adopt(exec.SessionState{Globals: map[string]string{"TOKEN": "other"}})
	if tr.src["TOKEN"].String() != "saved session" || tr.values["TOKEN"] != "other" {
		t.Errorf("a differing value comes from the session: %v %v", tr.src["TOKEN"], tr.values["TOKEN"])
	}
	if _, present := tr.values["GREETING"]; present {
		t.Error("a name absent from the state must be dropped")
	}
}

func TestViewerTracksRuntimeExports(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := resumeViewer(t, map[string]string{"TOKEN": "from-flag"})
	if got := m.track.src["TOKEN"].String(); got != "--set" {
		t.Fatalf("before any run, TOKEN origin = %q", got)
	}
	m = runBlockAt(t, m, 0)
	if m.track.values["GREETING"] != "hello from one" || m.track.src["GREETING"].String() != "block 1" {
		t.Errorf("GREETING = %q from %v", m.track.values["GREETING"], m.track.src["GREETING"])
	}
	if got := m.track.src["TOKEN"].String(); got != "--set" {
		t.Errorf("a block that did not touch TOKEN changed its origin to %q", got)
	}
}

func TestResumedViewerTracksSavedGlobals(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := runBlockAt(t, resumeViewer(t, nil), 0)
	_ = m
	snap := savedSnapshot(t)
	res, err := doc.Load(resumeFixture)
	if err != nil {
		t.Fatal(err)
	}
	restored := NewWithSnapshot(res, nil, snap)
	if restored.track.values["GREETING"] != "hello from one" || restored.track.src["GREETING"].String() != "saved session" {
		t.Errorf("GREETING = %q from %v", restored.track.values["GREETING"], restored.track.src["GREETING"])
	}
	if restored.track.src["TOKEN"].String() != "default" {
		t.Errorf("TOKEN origin = %v", restored.track.src["TOKEN"])
	}
}

// TestReloadKeepsTrackedOrigins: a reload replays the session, and the
// Environment page must still say which block set a value.
func TestReloadKeepsTrackedOrigins(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, p := reloadViewer(t)
	m = runBlockAt(t, m, 0)
	if got := m.track.src["X"].String(); got != "block 1" || m.track.values["X"] != "hi" {
		t.Fatalf("before reload X = %q from %q", m.track.values["X"], got)
	}
	editDoc(t, p, reloadDoc+"\nmore prose\n")
	m.reloadDocument()
	if got := m.track.src["X"].String(); got != "block 1" || m.track.values["X"] != "hi" {
		t.Errorf("after reload X = %q from %q", m.track.values["X"], got)
	}
}
