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

Press **`,`** in the TUI to open the settings panel in the sidebar. Select
**Theme** to scroll the full palette list; the whole reader repaints as you
move the cursor. **Enter** saves the highlighted theme, **Esc** cancels and
restores the previous one.

The choice is saved to `$XDG_CONFIG_HOME/exmd/config.yaml` (or
`~/.config/exmd/config.yaml`) as `theme: NAME`. An explicit `--theme` flag
always overrides the saved value.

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
