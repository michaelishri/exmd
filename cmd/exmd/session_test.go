package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelishri/exmd/internal/session"
)

// saveSessionFor saves an empty session for the document and state file.
func saveSessionFor(t *testing.T, docPath, statePath string) string {
	t.Helper()
	s, err := session.New(mustLoad(t, docPath), statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Save(s); err != nil {
		t.Fatal(err)
	}
	file, err := session.Path(docPath, statePath)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestFindSessionNothingSaved(t *testing.T) {
	sb := stateSandbox(t)
	if snap, reason := findSession(sb.doc, ""); snap != nil || reason != "" {
		t.Fatalf("got %v, %q; want nothing", snap, reason)
	}
}

// TestFindSessionMatchesDocumentAndStateFile: the session is offered only
// together with the state file it was saved under.
func TestFindSessionMatchesDocumentAndStateFile(t *testing.T) {
	sb := stateSandbox(t)
	a, b := filepath.Join(sb.dir, "a.env"), filepath.Join(sb.dir, "b.env")
	saveSessionFor(t, sb.doc, a)
	saveSessionFor(t, sb.doc, "")

	for _, tc := range []struct {
		state string
		want  bool
	}{{a, true}, {"", true}, {b, false}} {
		snap, reason := findSession(sb.doc, tc.state)
		if reason != "" {
			t.Errorf("state %q: reason %q", tc.state, reason)
		}
		if (snap != nil) != tc.want {
			t.Errorf("state %q: found = %v, want %v", tc.state, snap != nil, tc.want)
		}
	}
	// A relative spelling of the same state file finds the same session.
	if snap, _ := findSession("doc.md", "a.env"); snap == nil {
		t.Error("a relative path did not find the session")
	}
}

// TestFindSessionReportsAnUnreadableSnapshot: the reason names the file and
// the problem, and leaves the recovery advice to the prompt.
func TestFindSessionReportsAnUnreadableSnapshot(t *testing.T) {
	sb := stateSandbox(t)
	file := saveSessionFor(t, sb.doc, "")
	if err := os.WriteFile(file, []byte("version: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, reason := findSession(sb.doc, "")
	if snap != nil {
		t.Fatal("a corrupt snapshot was returned")
	}
	if !strings.HasPrefix(reason, "parse "+file) {
		t.Fatalf("reason = %q, want the parse error for %s", reason, file)
	}
	if strings.Contains(reason, "Delete saved session") {
		t.Fatalf("reason carries the recovery advice: %q", reason)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("an unreadable snapshot was removed by the cleanup: %v", err)
	}
}

// TestFindSessionTidiesOldOrphans: a snapshot of a deleted document goes once
// it is old; a recent one stays, since the document may only be somewhere
// else for now. The one being opened and other documents' snapshots stay.
func TestFindSessionTidiesOldOrphans(t *testing.T) {
	sb := stateSandbox(t)
	other := filepath.Join(sb.dir, "other.md")
	writeFile(t, other, "# O\n\n```bash exec\necho o\n```\n")
	gone := filepath.Join(sb.dir, "gone.md")
	writeFile(t, gone, "# G\n\n```bash exec\necho g\n```\n")

	mine := saveSessionFor(t, sb.doc, "")
	otherFile := saveSessionFor(t, other, "")
	goneFile := saveSessionFor(t, gone, "")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	// Recently saved: kept.
	if snap, reason := findSession(sb.doc, ""); snap == nil || reason != "" {
		t.Fatalf("got %v, %q; want this document's session", snap, reason)
	}
	if _, err := os.Stat(goneFile); err != nil {
		t.Fatalf("a recent snapshot of a missing document was removed: %v", err)
	}

	// Backdate the snapshot past the grace period by rewriting its time.
	backdate(t, goneFile, 60)
	if snap, reason := findSession(sb.doc, ""); snap == nil || reason != "" {
		t.Fatalf("got %v, %q; want this document's session", snap, reason)
	}
	if _, err := os.Stat(goneFile); !os.IsNotExist(err) {
		t.Error("an old snapshot of a deleted document was kept")
	}
	for _, f := range []string{mine, otherFile} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s was removed: %v", f, err)
		}
	}
}

// backdate rewrites a snapshot's saved-at time to days ago.
func backdate(t *testing.T, file string, days int) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339Nano)
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "updated_at:") {
			lines[i] = "updated_at: " + old
		}
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}
