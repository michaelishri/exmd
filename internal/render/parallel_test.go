package render

import (
	"reflect"
	"strings"
	"testing"

	"github.com/michaelishri/exmd/internal/theme"
)

// TestRenderParallelMatchesSequential renders a document with far more
// chunks than the parallel threshold twice — once forced sequential, once
// forced parallel — and requires byte-identical output: same lines, same
// heading marks, same block marks. Parallelism must never change what
// the reader sees.
func TestRenderParallelMatchesSequential(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Title\n")
	for i := 0; i < 40; i++ {
		sb.WriteString("\n## Section heading\n\nSome prose with `code` and a [link](https://example.com).\n")
		sb.WriteString("\n```bash exec\necho hi\n```\n\n```python\nprint('display')\n```\n")
	}
	d := loadSource(t, sb.String())

	prev := parallelMinChunks
	defer func() { parallelMinChunks = prev }()

	parallelMinChunks = 1 << 30
	seq := Render(d, 80, theme.Dark)
	seqNotty := Render(d, 80, theme.Notty)

	parallelMinChunks = 1
	par := Render(d, 80, theme.Dark)
	parNotty := Render(d, 80, theme.Notty)

	if !reflect.DeepEqual(seq.Lines, par.Lines) {
		t.Fatalf("dark lines differ between sequential and parallel render")
	}
	if !reflect.DeepEqual(seqNotty.Lines, parNotty.Lines) {
		t.Fatalf("notty lines differ between sequential and parallel render")
	}
	if !reflect.DeepEqual(seq.Headings, par.Headings) {
		t.Fatalf("heading marks differ:\n%v\n%v", seq.Headings, par.Headings)
	}
	if len(seq.Blocks) != len(par.Blocks) {
		t.Fatalf("block marks: %d sequential, %d parallel", len(seq.Blocks), len(par.Blocks))
	}
	for i := range seq.Blocks {
		a, b := seq.Blocks[i], par.Blocks[i]
		if a.Line != b.Line || a.End != b.End || a.Label != b.Label {
			t.Fatalf("block %d mark differs: %+v vs %+v", i, a, b)
		}
	}
}
