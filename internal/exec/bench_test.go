package exec

import (
	"context"
	"testing"

	"github.com/michaelishri/exmd/internal/doc"
)

func benchExecDoc() *doc.Document {
	blk := &doc.Block{Index: 1, Lang: "bash", Body: "echo hello", Line: 3, BodyLine: 4, EndLine: 5}
	return &doc.Document{
		Path:     "bench.md",
		Dir:      ".",
		BodyLine: 1,
		Blocks:   []*doc.Block{blk},
	}
}

// BenchmarkNewSessionOnly isolates per-run staging (temp dir + harness
// files), which the TUI pays once per block run.
func BenchmarkNewSessionOnly(b *testing.B) {
	d := benchExecDoc()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := NewSession(d, Options{Vars: map[string]string{}})
		if err != nil {
			b.Fatal(err)
		}
		s.Close()
	}
}

func BenchmarkRunBlockEcho(b *testing.B) {
	d := benchExecDoc()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := NewSession(d, Options{Vars: map[string]string{}})
		if err != nil {
			b.Fatal(err)
		}
		_ = s.RunBlock(context.Background(), 0, func(Event) {})
		s.Close()
	}
}
