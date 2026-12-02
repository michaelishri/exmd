package session

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// compatSnapshot is the snapshot stored in testdata/snapshot-yaml-v3.yaml, a
// file in the on-disk format of the YAML library exmd uses today. It pins the
// format: a change to a field name or type shows up here first.
var compatSnapshot = Snapshot{
	Version: FormatVersion, DocPath: "/docs/runbook.md", StatePath: "/runs/today.env",
	Next: 2, BlockSel: 1, BlockSelKey: "k2", Keys: []string{"k1", "k2"},
	Blocks: []BlockSnapshot{
		{Key: "k1", Index: 0, Lines: []string{"one", "  indented", "- dash", "# hash", "日本語"}, Done: true},
		{Key: "k2", Index: 1, Status: 3, Done: true, Err: "boom", Stale: true, Dropped: 7},
	},
	Runs:      []RunSnapshot{{Key: "k1"}},
	UpdatedAt: time.Date(2026, 11, 28, 11, 0, 0, 123456789, time.UTC),
}

// TestSnapshotFileFormat: the stored format still loads with every field
// intact.
func TestSnapshotFileFormat(t *testing.T) {
	data, err := os.ReadFile("testdata/snapshot-yaml-v3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got, err := decode(data, "snapshot-yaml-v3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, compatSnapshot) {
		t.Fatalf("decoded snapshot differs:\n got %+v\nwant %+v", *got, compatSnapshot)
	}
}

// TestSnapshotHoldsNoVariableValues: variable values live in the state file,
// so a snapshot never writes them down.
func TestSnapshotHoldsNoVariableValues(t *testing.T) {
	isolate(t)
	s := compatSnapshot
	if err := Save(&s); err != nil {
		t.Fatal(err)
	}
	path, _ := Path(s.DocPath, s.StatePath)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"globals", "absent", "overrides", "after"} {
		if strings.Contains(string(data), banned+":") {
			t.Errorf("snapshot has a %q entry:\n%s", banned, data)
		}
	}
}

// TestSnapshotRoundTrip: what Save writes, Load reads back unchanged.
func TestSnapshotRoundTrip(t *testing.T) {
	isolate(t)
	s := compatSnapshot
	if err := Save(&s); err != nil {
		t.Fatal(err)
	}
	got, err := Load(s.DocPath, s.StatePath)
	if err != nil || got == nil {
		t.Fatalf("Load: %v %v", got, err)
	}
	want := compatSnapshot
	want.UpdatedAt = s.UpdatedAt // Save stamps the time
	if !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Fatalf("updated_at %v, want %v", got.UpdatedAt, want.UpdatedAt)
	}
	got.UpdatedAt = want.UpdatedAt
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", *got, want)
	}
}
