package render

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/theme"
)

// The fixtures below are generated, not stored: they mirror the shapes that
// dominate rendering time (many small chunks, many executable blocks, and
// very large code blocks) at the sizes used when the baselines in
// docs/performance.md were recorded.

// bigProseSource is ~460 KB of prose with 200 sections, tables, lists,
// blockquotes and display code fences.
func bigProseSource() string {
	var sb strings.Builder
	sb.WriteString("# Big document\n")
	for s := 0; s < 200; s++ {
		fmt.Fprintf(&sb, "\n## Section %d heading text here\n", s)
		for para := 0; para < 10; para++ {
			fmt.Fprintf(&sb, "\nParagraph %d with **bold**, *italic*, `code`, [link](https://example.com/%d/%d) and enough prose to wrap over several terminal lines when the renderer lays it out at eighty columns wide plus extra words.\n", para, s, para)
		}
		sb.WriteString("\n| Col A | Col B | Col C |\n|---|---|---|\n| alpha | beta | gamma |\n| delta | epsilon | zeta |\n")
		sb.WriteString("\n- item one\n- item two with `code`\n  - nested item\n- item three\n")
		sb.WriteString("\n> A blockquote line with some quoted text in it here.\n")
		sb.WriteString("\n```python\ndef f(x):\n    return x * 2  # comment\nprint(f(21))\n```\n")
	}
	return sb.String()
}

// manyBlocksSource is ~29 KB with 300 executable blocks.
func manyBlocksSource() string {
	var sb strings.Builder
	sb.WriteString("# Many blocks\n")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&sb, "\n## Block section %d\n\nSome prose before block %d.\n", i, i)
		fmt.Fprintf(&sb, "\n```bash exec\nX%d=value%d\necho hello %d\n```\n", i, i, i)
	}
	return sb.String()
}

// hugeCodeSource is ~230 KB: one 5,000-line executable block and one
// 5,000-line display block.
func hugeCodeSource() string {
	var sb strings.Builder
	sb.WriteString("# Huge code\n\n```bash exec\n")
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&sb, "echo line %d with some text\n", i)
	}
	sb.WriteString("```\n\n```go\n")
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&sb, "var v%d = %d\n", i, i)
	}
	sb.WriteString("```\n")
	return sb.String()
}

func loadGenerated(b *testing.B, name, source string) *doc.Document {
	b.Helper()
	path := filepath.Join(b.TempDir(), name)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		b.Fatal(err)
	}
	res, err := doc.Load(path)
	if err != nil {
		b.Fatal(err)
	}
	if len(res.Diagnostics) > 0 {
		b.Fatalf("unexpected diagnostics: %v", res.Diagnostics)
	}
	return res.Doc
}

func BenchmarkRenderBigProseDark(b *testing.B) {
	d := loadGenerated(b, "big-prose.md", bigProseSource())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Render(d, 80, theme.Dark)
	}
}

func BenchmarkRenderBigProseNotty(b *testing.B) {
	d := loadGenerated(b, "big-prose.md", bigProseSource())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Render(d, 80, theme.Notty)
	}
}

func BenchmarkRenderManyBlocksDark(b *testing.B) {
	d := loadGenerated(b, "many-blocks.md", manyBlocksSource())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Render(d, 80, theme.Dark)
	}
}

func BenchmarkRenderHugeCodeDark(b *testing.B) {
	d := loadGenerated(b, "huge-code.md", hugeCodeSource())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Render(d, 80, theme.Dark)
	}
}

func BenchmarkPaintCanvasBigProse(b *testing.B) {
	d := loadGenerated(b, "big-prose.md", bigProseSource())
	joined := strings.Join(Render(d, 80, theme.Dark).Lines, "\n")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = PaintCanvas(joined, 80, theme.Dark)
	}
}

func BenchmarkLoadBigProse(b *testing.B) {
	path := filepath.Join(b.TempDir(), "big-prose.md")
	if err := os.WriteFile(path, []byte(bigProseSource()), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := doc.Load(path); err != nil {
			b.Fatal(err)
		}
	}
}
