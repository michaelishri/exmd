package doc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadFixture(t *testing.T, name string, preflight bool) *Result {
	t.Helper()
	res, err := Load(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if preflight {
		res.Preflight()
	}
	return res
}

func allMessages(res *Result) string {
	var sb strings.Builder
	for _, d := range res.Diagnostics {
		sb.WriteString(d.Message)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func TestLoadValid(t *testing.T) {
	tests := []struct {
		name       string
		file       string
		wantBlocks int
		wantHeads  int
		wantTitle  string
	}{
		{"frontmatter title", "valid-flow.md", 2, 2, "Flow"},
		{"display only", "valid-display-only.md", 0, 0, "Display only"},
		{"no frontmatter at all", "valid-no-frontmatter.md", 1, 1, ""},
		{"list items", "valid-list-items.md", 2, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := loadFixture(t, tt.file, false)
			if res.HasErrors() {
				t.Fatalf("unexpected errors:\n%s", allMessages(res))
			}
			if got := len(res.Doc.Blocks); got != tt.wantBlocks {
				t.Fatalf("blocks = %d, want %d", got, tt.wantBlocks)
			}
			if got := len(res.Doc.Headings); got != tt.wantHeads {
				t.Fatalf("headings = %d, want %d", got, tt.wantHeads)
			}
			if res.Doc.Title != tt.wantTitle {
				t.Fatalf("title = %q, want %q", res.Doc.Title, tt.wantTitle)
			}
			if len(res.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics:\n%s", allMessages(res))
			}
		})
	}
}

func TestLoadInvalid(t *testing.T) {
	tests := []struct {
		name      string
		file      string
		preflight bool
		contains  []string // substrings that must appear across diagnostics
	}{
		{"kitchen sink", "invalid-many.md", true, []string{
			"no adapter for language `ruby`",
			"unknown block attribute `name` (ignored)",
			"malformed block attribute `verbose`",
			"block attribute `tail` is set more than once",
			"block attribute `tail=` ignored",
			"empty executable block",
		}},
		{"bad yaml", "invalid-bad-yaml.md", false, []string{"invalid frontmatter YAML"}},
		{"malformed attribute", "invalid-malformed-attribute.md", false, []string{"malformed block attribute `verbose`"}},
		{"empty body", "invalid-empty-body.md", false, []string{"empty executable block"}},
		{"unclosed frontmatter", "invalid-unclosed-frontmatter.md", false, []string{"frontmatter is not closed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := loadFixture(t, tt.file, tt.preflight)
			if !res.HasErrors() {
				t.Fatalf("expected errors, got none")
			}
			msgs := allMessages(res)
			for _, want := range tt.contains {
				if !strings.Contains(msgs, want) {
					t.Errorf("diagnostics missing %q;\n%s", want, msgs)
				}
			}
		})
	}
}

func TestLoadCRLEndings(t *testing.T) {
	res := loadFixture(t, "valid-crlf.md", false)
	if res.HasErrors() {
		t.Fatalf("unexpected errors:\n%s", allMessages(res))
	}
	if got := len(res.Doc.Blocks); got != 1 {
		t.Fatalf("blocks = %d, want 1", got)
	}
	b := res.Doc.Blocks[0]
	if strings.Contains(b.Body, "\r") {
		t.Fatalf("body not normalized: %q", b.Body)
	}
}

func TestBlockEndLine(t *testing.T) {
	tests := []struct {
		name  string
		file  string
		want  []int // expected EndLine per block, in document order
		lines []int // expected Line per block
	}{
		{"after frontmatter", "valid-flow.md", []int{9, 15}, []int{7, 13}},
		{"list items", "valid-list-items.md", []int{5, 11}, []int{3, 9}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := loadFixture(t, tt.file, false)
			if res.HasErrors() {
				t.Fatalf("unexpected errors:\n%s", allMessages(res))
			}
			if len(res.Doc.Blocks) != len(tt.want) {
				t.Fatalf("blocks = %d, want %d", len(res.Doc.Blocks), len(tt.want))
			}
			for i, b := range res.Doc.Blocks {
				if b.Line != tt.lines[i] || b.EndLine != tt.want[i] {
					t.Errorf("block %d: line/end = %d/%d, want %d/%d", i, b.Line, b.EndLine, tt.lines[i], tt.want[i])
				}
			}
		})
	}
}

// An `@path` body is ordinary code now: script references are gone, so the
// block keeps its body verbatim and loads without diagnostics.
func TestAtPathBodyIsOrdinaryCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	src := "```bash exec\n@helper.sh\n```\n\nMy text.\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	res, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", res.Diagnostics)
	}
	if b := res.Doc.Blocks[0]; b.Body != "@helper.sh" || b.Line != 1 || b.EndLine != 3 {
		t.Fatalf("block body/line/end = %q/%d/%d", b.Body, b.Line, b.EndLine)
	}
}

func TestBlockEndLineWithTrailingBlankBody(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	src := "```bash exec\necho hi\n\n```\n\nMy text.\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	res, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(res.Doc.Blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(res.Doc.Blocks))
	}
	if b := res.Doc.Blocks[0]; b.Line != 1 || b.BodyLine != 2 || b.EndLine != 4 {
		t.Fatalf("block line/body/end = %d/%d/%d, want 1/2/4", b.Line, b.BodyLine, b.EndLine)
	}
}

func TestValidListItemsOrder(t *testing.T) {
	res := loadFixture(t, "valid-list-items.md", false)
	if len(res.Doc.Blocks) != 2 {
		t.Fatalf("blocks = %d", len(res.Doc.Blocks))
	}
	if res.Doc.Blocks[0].Index != 1 || res.Doc.Blocks[1].Index != 2 {
		t.Fatalf("indices not assigned: %d, %d", res.Doc.Blocks[0].Index, res.Doc.Blocks[1].Index)
	}
	if res.Doc.Blocks[0].Line >= res.Doc.Blocks[1].Line {
		t.Fatalf("blocks out of document order: %d then %d", res.Doc.Blocks[0].Line, res.Doc.Blocks[1].Line)
	}
}

// Frontmatter is optional and only `title` means anything. Keys that used to
// matter (type, spec, globals) are just metadata now: they change nothing and
// raise no warning.
func TestFrontmatterOnlyTitleMatters(t *testing.T) {
	for _, src := range []string{
		"---\ntitle: T\n---\n\n```bash exec\necho hi\n```\n",
		"---\ntitle: T\ntype: runbook\nspec: 2\nglobals: {A: 1, bad-name: x}\nlayout: post\ntags: [a, b]\n---\n\n```bash exec\necho hi\n```\n",
		"---\ntype: notes\n---\n\n```bash exec\necho hi\n```\n",
		"---\n---\n\n```bash exec\necho hi\n```\n",
		"```bash exec\necho hi\n```\n",
	} {
		path := filepath.Join(t.TempDir(), "doc.md")
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Diagnostics) != 0 {
			t.Errorf("%q: unexpected diagnostics: %+v", src, res.Diagnostics)
		}
		if len(res.Doc.Blocks) != 1 {
			t.Errorf("%q: blocks = %d, want 1", src, len(res.Doc.Blocks))
		}
	}
}

func TestFrontmatterTitleMustBeAString(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte("---\ntitle: [a, b]\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, _ := Load(path)
	if !res.HasErrors() || !strings.Contains(allMessages(res), "`title` must be a string") {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
}

func TestFrontmatterMustBeAMapping(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte("---\n- a\n- b\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, _ := Load(path)
	if !res.HasErrors() || !strings.Contains(allMessages(res), "must be a YAML mapping") {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
}

// A called script is the block's own business: pre-flight only checks the
// document, never the files its code refers to.
func TestPreflightIgnoresCalledFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	src := "```bash exec\nsource scripts/does-not-exist.sh\n```\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	res.Preflight()
	if res.HasErrors() {
		t.Fatalf("a called file must not be a load error: %+v", res.Diagnostics)
	}
}

// TestHeadingLines covers the source span of each heading form, and keeps
// headings inside containers out of the document outline.
func TestHeadingLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.md")
	src := "# ATX\n\nSetext\n======\n\nTwo\nlines\n---\n\n#\n\n> ## Quoted\n\n- ## Listed\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Heading{
		{Level: 1, Text: "ATX", Line: 1, EndLine: 1},
		{Level: 1, Text: "Setext", Line: 3, EndLine: 4},
		{Level: 2, Text: "Two lines", Line: 6, EndLine: 8},
		{Level: 1, Text: "", Line: 10, EndLine: 10},
	}
	if len(res.Doc.Headings) != len(want) {
		t.Fatalf("headings = %d, want %d", len(res.Doc.Headings), len(want))
	}
	for i, h := range res.Doc.Headings {
		if *h != want[i] {
			t.Errorf("heading %d = %+v, want %+v", i, *h, want[i])
		}
	}
}

// TestFrontmatterYAMLErrors pins how YAML problems are reported: on the file
// line the parser points at, without its frontmatter-relative "line N:".
func TestFrontmatterYAMLErrors(t *testing.T) {
	for _, tc := range []struct {
		name, yaml string
		wantLine   int
		wantMsg    string
	}{
		{"unclosed flow sequence", "type: [runbook", 3, "did not find expected ',' or ']'"},
		{"tab indentation", "title: x\n\tbad: tab", 3, "found a tab character that violates indentation"},
		{"two values on one key", "title: x\nkey: value: other", 3, "mapping values are not allowed in this context"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "doc.md")
			if err := os.WriteFile(path, []byte("---\n"+tc.yaml+"\n---\n# T\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			res, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			var found bool
			for _, d := range res.Diagnostics {
				if strings.Contains(d.Message, tc.wantMsg) {
					found = true
					if d.Line != tc.wantLine {
						t.Errorf("line = %d, want %d (%s)", d.Line, tc.wantLine, d.Message)
					}
					if yamlLineRE.MatchString(d.Message) {
						t.Errorf("message keeps the parser's relative line: %q", d.Message)
					}
				}
			}
			if !found {
				t.Fatalf("no diagnostic containing %q: %+v", tc.wantMsg, res.Diagnostics)
			}
		})
	}
}

// TestBlockAttributeDiagnostics: attribute syntax is checked (errors), while
// which attributes exist is exmd's business (warnings that never stop a
// document).
func TestBlockAttributeDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, fence string
		severity    Severity
		want        string
	}{
		{"unknown with suggestion", "bash exec tial=6", SeverityWarning, "unknown block attribute `tial` (ignored; did you mean `tail`?)"},
		{"unknown", "bash exec name=deploy", SeverityWarning, "unknown block attribute `name` (ignored)"},
		{"bad tail", "bash exec tail=zero", SeverityWarning, "block attribute `tail=zero` ignored: expected a whole number of lines, 1 or more"},
		{"zero tail", "bash exec tail=0", SeverityWarning, "`tail=0` ignored"},
		{"repeated", "bash exec tail=2 tail=3", SeverityError, "block attribute `tail` is set more than once"},
		{"malformed", "bash exec verbose", SeverityError, "malformed block attribute `verbose` (expected key=value)"},
		{"unterminated", `bash exec title="open`, SeverityError, "unterminated quote in block attribute `title=\"open`"},
		{"old syntax", "bash:exec", SeverityError, "`bash:exec` is the old fence syntax; write `bash exec`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := loadSource(t, "```"+tc.fence+"\necho hi\n```\n")
			var found *Diagnostic
			for i, d := range res.Diagnostics {
				if strings.Contains(d.Message, tc.want) {
					found = &res.Diagnostics[i]
				}
			}
			if found == nil {
				t.Fatalf("no diagnostic containing %q: %+v", tc.want, res.Diagnostics)
			}
			if found.Severity != tc.severity {
				t.Fatalf("severity = %v, want %v", found.Severity, tc.severity)
			}
			if found.Line != 1 || found.Block != 1 {
				t.Fatalf("diagnostic at line %d block %d, want line 1 block 1", found.Line, found.Block)
			}
			if tc.severity == SeverityWarning && res.HasErrors() {
				t.Fatalf("a warning-only attribute made the document fail: %+v", res.Diagnostics)
			}
		})
	}
}

// TestTailAttribute: a valid tail=N is clean and readable from the block.
func TestTailAttribute(t *testing.T) {
	res := loadSource(t, "```bash exec tail=6\necho hi\n```\n\n```bash exec\necho\n```\n")
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", res.Diagnostics)
	}
	if got := res.Doc.Blocks[0].Tail(); got != 6 {
		t.Fatalf("Tail() = %d, want 6", got)
	}
	if got := res.Doc.Blocks[1].Tail(); got != 0 {
		t.Fatalf("untailed block Tail() = %d, want 0", got)
	}
}

// loadSource loads a document written to a temporary file.
func loadSource(t *testing.T, src string) *Result {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
