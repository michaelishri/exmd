package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/michaelishri/exmd/internal/doc"
)

// Benchmark fixtures mirror docs/performance.md: generated documents sized
// like the audit (200-section prose, 300 executable blocks), laid out at
// 140x40 in true colour so the colour paths are the ones measured.

func benchDocPath(b *testing.B, name, source string) string {
	b.Helper()
	path := filepath.Join(b.TempDir(), name)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		b.Fatal(err)
	}
	return path
}

func benchBigProse(b *testing.B) string {
	var sb strings.Builder
	sb.WriteString("# Big document\n")
	for s := 0; s < 200; s++ {
		fmt.Fprintf(&sb, "\n## Section %d heading text here\n", s)
		for para := 0; para < 10; para++ {
			fmt.Fprintf(&sb, "\nParagraph %d with **bold**, *italic*, `code`, [link](https://example.com/%d/%d) and enough prose to wrap over several terminal lines when the renderer lays it out at eighty columns wide plus extra words.\n", para, s, para)
		}
		sb.WriteString("\n```python\ndef f(x):\n    return x * 2  # comment\nprint(f(21))\n```\n")
	}
	return benchDocPath(b, "big-prose.md", sb.String())
}

func benchManyBlocks(b *testing.B) string {
	var sb strings.Builder
	sb.WriteString("# Many blocks\n")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&sb, "\n## Block section %d\n\nSome prose before block %d.\n", i, i)
		fmt.Fprintf(&sb, "\n```bash exec\nX%d=value%d\necho hello %d\n```\n", i, i, i)
	}
	return benchDocPath(b, "many-blocks.md", sb.String())
}

func benchModel(b *testing.B, path string) Model {
	b.Helper()
	defer useProfile(colorprofile.TrueColor)()
	res, err := doc.Load(path)
	if err != nil {
		b.Fatal(err)
	}
	mm, _ := New(res, nil).Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	return mm.(Model)
}

func BenchmarkViewBigProse(b *testing.B) {
	m := benchModel(b, benchBigProse(b))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

func BenchmarkViewManyBlocks(b *testing.B) {
	m := benchModel(b, benchManyBlocks(b))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

func BenchmarkSetContentBigProse(b *testing.B) {
	m := benchModel(b, benchBigProse(b))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.setContent()
	}
}

func BenchmarkRelayoutManyBlocks(b *testing.B) {
	m := benchModel(b, benchManyBlocks(b))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.relayout()
	}
}

func BenchmarkSaveSessionManyBlocks(b *testing.B) {
	m := benchModel(b, benchManyBlocks(b))
	m.sessionStarted = true
	for i := 0; i < len(m.doc.Blocks); i++ {
		st := m.stateFor(i)
		st.done = true
		var sb strings.Builder
		for j := 0; j < 20; j++ {
			fmt.Fprintf(&sb, "output line %d from block %d with some text\n", j, i)
		}
		st.write([]byte(sb.String()))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.saveSession()
	}
}

// BenchmarkSaveSessionThrottledManyBlocks measures the streaming path:
// capture + enqueue to the background writer (the write itself finishes
// off the clock; flushSessionWriter after the loop settles it).
func BenchmarkSaveSessionThrottledManyBlocks(b *testing.B) {
	m := benchModel(b, benchManyBlocks(b))
	m.sessionStarted = true
	for i := 0; i < len(m.doc.Blocks); i++ {
		st := m.stateFor(i)
		st.done = true
		var sb strings.Builder
		for j := 0; j < 20; j++ {
			fmt.Fprintf(&sb, "output line %d from block %d with some text\n", j, i)
		}
		st.write([]byte(sb.String()))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.lastSave = time.Time{} // force the throttled write each round
		m.saveSessionThrottled()
	}
	m.flushSessionWriter()
}
