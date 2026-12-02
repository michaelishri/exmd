package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// TestInlineOutputAppearsWhileBlockRuns drives a real Python block that
// prints, then waits for a marker file. The marker is written only after the
// TUI has shown the first line, so held-back output would time the block out.
func TestInlineOutputAppearsWhileBlockRuns(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	src := "---\ntype: runbook\n---\n\n# Stream\n\n```python3 exec\n" +
		"import os, time\nprint('first')\n" +
		"for _ in range(100):\n    if os.path.exists(" + "'" + marker + "'" + "):\n        break\n    time.sleep(0.05)\n" +
		"print('second')\n```\n"
	path := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, path, nil)
	m = enterBlockModeFromFirstHeading(t, m)

	mm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mm.(Model)
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("expected a batch of commands")
	}
	msgs := make(chan tea.Msg, 16)
	for _, c := range batch {
		go func() {
			if msg := c(); msg != nil {
				if _, tick := msg.(spinTickMsg); !tick {
					msgs <- msg
				}
			}
		}()
	}

	sawFirstWhileRunning := false
	deadline := time.After(20 * time.Second)
	for !m.inline[0].done {
		select {
		case msg := <-msgs:
			nm, next := m.Update(msg)
			m = nm.(Model)
			st := m.inline[0]
			if !sawFirstWhileRunning && st.active && strings.Contains(strings.Join(st.lines, "\n"), "first") {
				sawFirstWhileRunning = true
				if err := os.WriteFile(marker, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if next != nil {
				go func() {
					if msg := next(); msg != nil {
						if _, tick := msg.(spinTickMsg); !tick {
							msgs <- msg
						}
					}
				}()
			}
		case <-deadline:
			t.Fatal("run did not finish")
		}
	}
	if !sawFirstWhileRunning {
		t.Fatal("first line was not shown while the block was still running")
	}
	if got := strings.Join(m.inline[0].lines, "|"); got != "first|second" {
		t.Fatalf("output = %q", got)
	}
}
