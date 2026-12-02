# exmd

> Executable Markdown: ordinary `.md` files that run.

A **runbook** is a Markdown document whose fenced code blocks execute in order,
sharing state through environment variables. Documents stay fully valid Markdown —
readable, renderable, and diffable everywhere.

````markdown
---
type: runbook
title: Deploy the API
globals: {ENV: staging, IMAGE_TAG: latest, DEPLOY_ID}
---

## Build

```bash exec
docker build -t "ghcr.io/acme/api:$IMAGE_TAG" .
```

## Register

```python3 exec
os.environ["DEPLOY_ID"] = register_deployment()
```
````

## The spec and the tool are different things

This repo deliberately separates the two. Don't confuse them:

| | **The specification** | **The tool** |
|---|---|---|
| Lives in | `SPEC.md` | `exmd` — this repo's Go implementation |
| Defines | The document format and execution semantics: frontmatter schema, `globals`, `lang exec` fences, the env-harvest state rule, failure behavior | Everything about *using* the runner: the TUI, rendering, colors, progress views, keybindings |
| Normative? | Yes — a versioned contract (v1); any runner, in any language, can conform | No — one conforming implementation of the spec |
| Changes when | The format or semantics evolve (bump the `spec:` version) | Whenever the UX improves — no spec impact |

Rules of thumb:

- A change to what a **document** means, or how **blocks execute** → belongs in the spec.
- A change to how the **human** drives or watches the runner → tool only.
- The tool may add UX on top; it never weakens spec semantics (no interpolation, no
  persistent sessions — see SPEC.md §9).

## Install with Homebrew

On macOS or Linux with an ARM64 or x86-64 processor, install from the
[Homebrew tap](https://github.com/michaelishri/homebrew-tap).

```sh
brew install michaelishri/tap/exmd
exmd --version
```

## The tool

`exmd` is the reference implementation of the spec, written in Go. **Execution is a
TUI experience.** Headless commands are utilities that read and validate documents —
they never execute blocks:

- `exmd check DOC` — validate the document: frontmatter, fence grammar, adapters
  and interpreters; reports all diagnostics at once
- `exmd print DOC [--width N] [--theme NAME]` — render the document to the
  terminal
- `exmd list DOC` — enumerate executable blocks: index, language, line number,
  attributes
- `exmd globals DOC [--set KEY=VALUE]...` — show the document's parameter surface:
  declared globals, defaults, overrides, and what starts present vs absent

Themes are owned by the tool, not mixed with the terminal palette. Every
palette paints the whole canvas, so the reader looks the same in a light
terminal and a dark one. `auto` (the default) and `dark` select the original
dark palette; `--theme notty` emits no color at all, leaving the terminal's
own palette in charge.

| Dark themes | Light themes |
|---|---|
| `catppuccin-mocha` (alias `catppuccin`) | `catppuccin-latte` |
| `one-dark` (alias `atom`) | `one-light` (alias `atom-light`) |
| `gruvbox-dark` | `gruvbox-light` |
| `dracula` | `github-light` |
| `tokyo-night` (alias `tokyonight`) | `solarized-light` |
| `github-dark` | `nord-light` |
| `solarized-dark` | `rose-pine-dawn` |
| `nord` | `everforest-light` |
| `rose-pine` (alias `rosepine`) | `ayu-light` |
| `ayu-dark` | |

### Settings

Press **`,`** in the TUI to open the settings panel in the sidebar. It has four
rows.

The first row, **Environment**, opens a read-only viewer for troubleshooting
(see [Environment viewer](#environment-viewer)).

The second row, **Load .env file**, turns [`.env` loading](#environment-files)
on or off; **Enter** flips it and saves it as `load_env_file: true|false`. The
change applies the next time exmd starts.

The third row, **Wrap output**, chooses what happens to output lines wider than
the pane: off (the default) cuts them and lets you
[scroll sideways](#long-output-lines); on wraps them onto the next rows.
**Enter** flips it, saves it as `wrap_output: true|false`, and redraws every
output box at once.

The fourth row, **Theme**, scrolls the full palette list; the whole reader
repaints as you move the cursor. **Enter** saves the highlighted theme, **Esc**
cancels and restores the previous one. The choice is saved to
`$XDG_CONFIG_HOME/exmd/config.yaml` (or `~/.config/exmd/config.yaml`) as
`theme: NAME`. An explicit `--theme` flag always overrides the saved value.

In the TUI, highlight a heading in the outline and press **`\``** to select the
code blocks in its section; **Enter** runs the highlighted block *in place*, with
its output streaming into the document beneath it. Arrows walk between blocks,
**`c`** copies the focused block's output to the clipboard as plain text (via
OSC 52), **Esc** stops a running block (press it again to leave block
selection), and **`r`** reloads the document from disk. The selected block is
marked by a lighter background over its code and output (darker on light themes); with no color
support, a plain bar at the left edge marks it instead. Each executed block
keeps its output and a status bar at the left edge as you move through the document, and its label shows its state:
a spinner while it runs, `✓` when it succeeded, `✗ exit N` when it failed.
Running a block again clears its previous output first, so a rerun is visible
even when it prints the same thing.

Add `tail=N` to a block's fence to show only the last N lines of its output:

````markdown
```bash exec tail=6
./deploy.sh
```
````

The output box then ends with those lines, under a "… 42 earlier line(s) — o to
show all" row; with the block selected, **`o`** toggles between the last N lines
and everything. `c` always copies the full output. Attributes like `tail` are
tool hints, not part of the spec: they never change how a block runs, and exmd
warns (without refusing the document) about ones it does not know. Drag
with the mouse in
the text pane to select any on-screen text; releasing copies the selection to
the clipboard as plain text. When the focused block's output contains `http://`
or `https://` links, **`u`** copies a URL — pressing it again cycles through
the URLs in that output.

#### Long output lines

Output lines wider than the pane are cut at its edge, with a dim `›` showing
that the line goes on. With a block selected, **`→`** or **`l`** scrolls that
block's output sideways (8 columns a press) and **`←`** or **`h`** scrolls it
back; a `‹` marks a line scrolled past its start. Only the selected block's
output moves: the code, the prose and other blocks' output stay put, and
rerunning the block starts it at the left again. The keys do nothing when every
line fits, and `c` still copies the full output. To wrap long lines instead, turn
on **Wrap output** in the [settings](#settings).

### Environment files

Blocks inherit your environment plus the variables in a `.env` file in the
directory you run `exmd` from (not the document's directory):

```sh
# .env
API_KEY=abc123
REGION="eu-west-1"   # quotes and trailing comments work
export DEBUG=1
```

```bash exec
curl -H "Authorization: $API_KEY" "https://example.com/$REGION"
```

- **The file wins over your environment.** A `.env` variable replaces the same
  name in your shell, so what the file says is what blocks see.
- **A global starts from the first of these that has it,** lowest to highest:
  its frontmatter default, your environment, `./.env`, each `--env-file` in the
  order given, then `--set` (SPEC.md §2.2). Later sources replace earlier ones,
  and blocks can change the value afterwards as usual.
- **Syntax:** `NAME=value`, an optional `export` prefix, `#` comments, and
  single (literal) or double (`\n \t \" \\` escapes) quotes. Values are single
  line and never expanded (`$HOME` stays `$HOME`). A malformed line stops exmd
  before anything runs and names the file and line, never the value.
- **Safe names only.** `PATH`, `IFS`, `BASH_ENV`, `ENV`, `PYTHONPATH`,
  `PYTHONSTARTUP`, `PYTHONHOME`, `LD_*`, `DYLD_*` and a few others change how
  programs start, so a file in the working directory cannot set them; exmd
  ignores them and says so.
- **More files with `--env-file`.** `--env-file PATH` may be repeated; every
  file must exist and they load in the order given, on top of `./.env`. Unlike
  `./.env`, the variables of an `--env-file` are **globals of the run**, even
  when the document does not declare them: `--set` can change them and blocks can
  export them. Naming `./.env` itself (`--env-file .env`) loads it as the
  `./.env` file, even when loading is turned off.
- **Opt out.** `--no-env-file` skips `./.env` and every `--env-file`. Set
  `load_env_file: false` in `config.yaml`, or use the settings panel, to turn
  `./.env` off by default. The two flags cannot be combined.
- **Only the viewer loads them.** `check`, `list`, `globals` and `print` never
  read the files. A missing `./.env` is fine and silent.

The footer reports `loaded N variable(s) from .env` when the viewer opens, and the
settings [Environment viewer](#environment-viewer) shows each variable and its
fate. Values
from the environment or a file are never saved with a session: a resumed session
reads them again as they are now. A value a block changed is saved as usual.
A `.env` file often holds secrets, so keep it out of version control. A block
that prints a variable still puts its value in the block's saved output.

### Environment viewer

When a block can't see a variable, or sees the wrong value, press **`,`** and
open **Environment** in the settings panel. It lists two things:

- **The `.env` file.** Every variable in it, sorted by name, with what happened
  to it: `loaded` (blocks see it), `overrides shell` (it replaced a value from
  your environment), `sets global` (the document declares a global of that name,
  so the file gives it its starting value), `overridden by FILE` or
  `--set wins` (a later source replaced it), or `ignored` (a name like `PATH`
  that a file may not set). When nothing was loaded it says why: no file, turned
  off in settings, `--no-env-file`, or an empty file.
- **The document's globals.** Each global with its current value and where it
  came from: `default`, `from shell`, `from FILE` (an `--env-file`), `--set`,
  `block N` (exported at runtime), `unset by block N`, `saved session`, or
  `absent`. The list updates as blocks finish, even while the page is open.

`.env` values, and global values that came from your environment or a file, are
**hidden by default** (shown as `••••••••`, whatever their
length); press **`s`** to show or hide them all at once. They are hidden again
whenever you reopen the page. The selected variable's whole value, wrapped, is
shown at the bottom. **`j`/`k`** or the arrows move, **`c`** copies the selected
value (the real value, even while hidden; the footer names the variable and
never prints it), **Tab** goes back to the menu and **Esc** closes the panel.

Other global values are not hidden, since blocks put them in their output anyway. The
page shows what exmd loaded at startup, so turning `.env` loading on or off in
settings adds a note that it applies next launch. Exports of names the document
does not declare are ignored by the engine (SPEC.md §4.4) and are not listed.

### Output that arrives all at once

exmd shows output the moment a block writes it. Blocks run without a terminal, so
many programs hold their output back and write it in one go when they finish. exmd
cannot see output that has not been written yet.

- `python3` blocks run unbuffered, so `print` streams.
- In `bash` blocks, `echo` and `printf` stream. Other tools may not. Ask them to
  write each line at once: `grep --line-buffered`, `sed -u`, `awk '{ print; fflush() }'`,
  or `stdbuf -oL tool` (GNU coreutils, so Linux only).
- A Python script started from a `bash` block still buffers. Run it with
  `python3 -u script.py` or set `PYTHONUNBUFFERED=1` for that command.

### Sessions

Once you run a block, the TUI saves one session per document as you work: when
a block starts, while its output streams, when it finishes, and when you quit.
Opening a document and quitting without running anything leaves the saved
session alone (the footer tells you when one exists). Resume it with:

```sh
exmd DOC --resume
```

`exmd --resume --list` shows saved sessions; `exmd DOC --resume --clear`
discards one; `exmd --resume --prune` removes sessions that can no longer be
resumed (unreadable files, or documents that no longer exist). A resumed session restores the harvested globals, each block's
output and status, and the highlighted block. It does **not** restore a
live process, the host environment, or the scroll position: a run that was
still active comes back stopped, with its partial output kept and ready to
re-run.

**Editing a document is supported.** Executable blocks are identified by
content, not by line number. Prose changes restore everything; unchanged blocks
keep their output; a changed or new block starts fresh; and outputs produced
after a changed block are kept but marked **stale**. Saved globals are kept as
they were, even when a block that set them is edited; only names the document
no longer declares are dropped. Press **`r`** in the TUI to reload an edited
document without restarting, or relaunch with `--resume`.

Snapshots live in `$XDG_CONFIG_HOME/exmd/sessions/` (or
`~/.config/exmd/sessions/`), readable only by you. They hold globals —
including `--set` values — and block output, so they can contain secrets.
Pass `--no-session` to work without saving, or turn saving off for good with
`save_sessions: false` in `config.yaml`. They are refused when `--set` overrides differ,
when the snapshot is malformed, or when it uses the older v1 format — in each
case the error says how to recover.

This is tool-level UX, not a new execution semantic: saved globals are replayed
into a fresh run through the §4 state rules, so no shell, working directory,
function, or import survives a resume (SPEC.md §4.5, §9).

Headings that don't already start with a number are numbered automatically in
both the viewer and `exmd print` — `1.`, `1.1.`, and so on. A document whose
headings already carry numbers (like `demo.md`) is displayed exactly as
written.

Because the spec mandates no particular interface, nothing prevents other conforming
runners from executing runbooks headless (CI, pipelines) — the reference tool simply
optimizes for human use.

## Docs

- [`SPEC.md`](SPEC.md) — the specification (start here for format and semantics)
- [`docs/cli-design-principles.md`](docs/cli-design-principles.md) —
  CLI design principles shaping the tool's UX
- [`docs/releasing.md`](docs/releasing.md) — how to build and publish a GitHub release
