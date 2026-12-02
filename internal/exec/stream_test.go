package exec

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelishri/exmd/internal/doc"
)

// streamRun runs one block that, after printing, waits for a marker file
// before finishing. The marker is created only when the first output event
// arrives, so output that is held back until exit makes the block time out
// and report it. No sleeps decide the outcome.
func streamRun(t *testing.T, lang, body, want string, stream Stream) (*RunResult, string, string, bool) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "go")
	body = strings.ReplaceAll(body, "MARKER", marker)
	src := fmt.Sprintf("```%s exec\n%s\n```\n", lang, body)
	path := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	res.Preflight()
	if res.HasErrors() {
		t.Fatalf("fixture has errors:\n%s", diagText(res))
	}

	var out, errOut bytes.Buffer
	live := false
	opts := Options{
		Stdout: &out,
		Stderr: &errOut,
		Events: func(ev Event) {
			if ev.Kind == EventOutput && ev.Stream == stream && strings.Contains(string(ev.Data), want) && !live {
				live = true
				_ = os.WriteFile(marker, nil, 0o600)
			}
		},
	}
	r, err := Run(context.Background(), res.Doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	return r, out.String(), errOut.String(), live
}

const pyWait = `import os, sys, time
def wait():
    for _ in range(100):
        if os.path.exists("MARKER"):
            return "released"
        time.sleep(0.05)
    return "timeout"
`

func TestPythonOutputStreamsBeforeExit(t *testing.T) {
	t.Run("stdout", func(t *testing.T) {
		r, out, _, live := streamRun(t, "python3", pyWait+"print('first')\nprint(wait())", "first", StreamStdout)
		if r.Failed != nil || !live || out != "first\nreleased\n" {
			t.Fatalf("failed=%v live=%v out=%q", r.Failed, live, out)
		}
	})
	t.Run("stderr", func(t *testing.T) {
		r, _, errOut, live := streamRun(t, "python3", pyWait+"print('first', file=sys.stderr)\nprint(wait(), file=sys.stderr)", "first", StreamStderr)
		if r.Failed != nil || !live || errOut != "first\nreleased\n" {
			t.Fatalf("failed=%v live=%v err=%q", r.Failed, live, errOut)
		}
	})
	t.Run("partial line", func(t *testing.T) {
		r, out, _, live := streamRun(t, "python3", pyWait+"print('10%', end='\\r')\nprint(wait())", "10%", StreamStdout)
		if r.Failed != nil || !live || out != "10%\rreleased\n" {
			t.Fatalf("failed=%v live=%v out=%q", r.Failed, live, out)
		}
	})
}

func TestBashOutputStillStreams(t *testing.T) {
	body := `echo first
for i in $(seq 100); do [ -e MARKER ] && break; sleep 0.05; done
if [ -e MARKER ]; then echo released; else echo timeout; fi`
	r, out, _, live := streamRun(t, "bash", body, "first", StreamStdout)
	if r.Failed != nil || !live || out != "first\nreleased\n" {
		t.Fatalf("failed=%v live=%v out=%q", r.Failed, live, out)
	}
}

// TestPythonUnbufferedKeepsSemantics: -u must not change the exit status,
// the output, or the harvested environment.
func TestPythonUnbufferedKeepsSemantics(t *testing.T) {
	t.Run("exit status", func(t *testing.T) {
		r, out, _ := runSource(t, "```python3 exec\nimport sys\nprint('x')\nsys.exit(3)\n```\n", nil)
		if r.Failed == nil || r.ExitStatus != 3 || out != "x\n" {
			t.Fatalf("failed=%v status=%d out=%q", r.Failed, r.ExitStatus, out)
		}
	})
	t.Run("uncaught exception", func(t *testing.T) {
		r, out, _ := runSource(t, "```python3 exec\nprint('x')\nraise SystemExit('boom')\n```\n", nil)
		if r.Failed == nil || r.ExitStatus != 1 || out != "x\n" {
			t.Fatalf("failed=%v status=%d out=%q", r.Failed, r.ExitStatus, out)
		}
	})
	t.Run("harvest and no extra variable", func(t *testing.T) {
		src := "```python3 exec\nimport os\nos.environ['A'] = '1'\n```\n\n```bash exec\necho \"A=$A U=${PYTHONUNBUFFERED-unset}\"\n```\n"
		r, out, _ := runSourceVars(t, src, nil, map[string]string{"A": ""})
		if r.Failed != nil || out != "A=1 U=unset\n" || len(r.Warnings) != 0 {
			t.Fatalf("failed=%v out=%q warnings=%v", r.Failed, out, r.Warnings)
		}
	})
}

// TestPythonCancelKeepsPartialOutput: output printed before a cancel has
// already been delivered, and the block is reported as interrupted. print
// writes the text and its newline separately, so a cancel on the first chunk
// may land before the newline; only the text is guaranteed.
func TestPythonCancelKeepsPartialOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.md")
	src := "```python3 exec\nimport time\nprint('partial')\ntime.sleep(60)\n```\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	res.Preflight()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	opts := Options{Stdout: &out, Events: func(ev Event) {
		if ev.Kind == EventOutput {
			cancel()
		}
	}}
	done := make(chan *RunResult, 1)
	go func() {
		r, _ := Run(ctx, res.Doc, opts)
		done <- r
	}()
	select {
	case r := <-done:
		if r == nil || r.Failed == nil || !r.Interrupted || !strings.HasPrefix(out.String(), "partial") {
			t.Fatalf("result=%+v out=%q", r, out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("cancel did not stop the block")
	}
}
