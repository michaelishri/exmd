package session

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelishri/exmd/internal/doc"
)

// benchSnapshots writes n snapshots (5 blocks x 100 lines each) into a temp
// config home and returns the snapshot directory.
func benchSnapshots(b *testing.B, n int) {
	b.Helper()
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("saved output line %d", i)
	}
	for i := 0; i < n; i++ {
		d := &doc.Document{Path: filepath.Join("/tmp", fmt.Sprintf("doc-%d.md", i)), BodyLine: 1}
		s, err := New(d, "")
		if err != nil {
			b.Fatal(err)
		}
		s.UpdatedAt = time.Now().UTC()
		for j := 0; j < 5; j++ {
			s.Blocks = append(s.Blocks, BlockSnapshot{
				Key:   fmt.Sprintf("k%d", j),
				Index: j,
				Lines: lines,
			})
		}
		if err := Save(s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPruneOrphans200(b *testing.B) {
	benchSnapshots(b, 200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := PruneOrphans(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkList200(b *testing.B) {
	benchSnapshots(b, 200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := List(); err != nil {
			b.Fatal(err)
		}
	}
}
