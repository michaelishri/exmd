# exmd

> Executable Markdown: ordinary `.md` files that run.

A document is an ordinary Markdown file whose ```` ```bash exec ```` and
```` ```python3 exec ```` fenced blocks run in order. Each block is a fresh
process, and values pass from one block to the next through environment
variables. Documents stay fully valid Markdown — readable, renderable, and
diffable everywhere — and a plain ```` ```bash ```` block never runs.

````markdown
# Deploy the API

## Build

```bash exec
docker build -t "ghcr.io/acme/api:$IMAGE_TAG" .
```

## Register

```python3 exec
os.environ["DEPLOY_ID"] = register_deployment()
```
````

The variables a run may read and change live in a **state file**, a `.env` style
file you keep next to the document:

```sh
# deploy.env — template for deploy.md
TARGET=staging
IMAGE_TAG=latest
DEPLOY_ID=
```

```sh
exmd deploy.md --state runs/2026-12-02.env --from-state deploy.env
```

That copies the template to `runs/2026-12-02.env` and opens the document. When a
block exports `DEPLOY_ID`, exmd writes the new value into that line of the file.
See [State files](#state-files).

## Install with Homebrew

On macOS or Linux with an ARM64 or x86-64 processor, install from the
[Homebrew tap](https://github.com/michaelishri/homebrew-tap).

```sh
brew install michaelishri/tap/exmd
exmd --version
```

## The tool

**Execution is a TUI experience.** Headless commands are utilities that read and
validate documents and state files — they never execute blocks:

- `exmd check DOC [--state FILE]` — validate the document (fence grammar,
  adapters and interpreters) and, with `--state`, a state file; reports every
  problem at once
- `exmd check FILE.env` — validate a state file or a template: syntax, repeated
  names, and names that may not be state variables
- `exmd print DOC [--width N] [--theme NAME]` — render the document to the
  terminal
- `exmd list DOC` — enumerate executable blocks: index, language, line number,
  attributes
- `exmd state DOC [--state FILE] [--from-state TEMPLATE] [--set KEY=VALUE]...` —
  show the variables a run would start with and where each value comes from. It
  changes nothing: a state file that does not exist yet is read from its
  template instead of being created.

A path ending in `.md` is a document; `check` treats any other path as a state
file.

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

### Ticks

Press **`space`** to tick the heading the sidebar cursor is on. A green ✓ appears
in the gutter at the left of its row, beside the heading; on the highlighted row
it takes the highlight's text colour on the highlight itself, so it blends into
the row. The cursor follows your position in the document, so the key works
whether you are reading or moving in the sidebar. Press **`X`** twice to clear
every tick in the document.
The sidebar needs a terminal at least 90 columns wide; on a narrower one it is
hidden, and so are the ticks.

Ticks are yours to set: nothing sets or clears them by itself. They belong to the
document rather than to a run, so they survive starting fresh, deleting a saved
session and `--no-session`, and they stay put under two different state files.
They are kept in `$XDG_CONFIG_HOME/exmd/progress/` (or
`~/.config/exmd/progress/`), one small file per document.

A tick follows its heading when prose or other headings move around it, and is
lost if the heading's text or level changes. Only headings can be ticked; the
blocks tab shows what ran, not what you have done.

### Settings

Press **`,`** in the TUI to open the settings panel in the sidebar. It has five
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

The fourth row, **Multiple runs**, chooses whether several blocks may run at
the same time. Off (the default) runs one block at a time; on lets **Enter**
start another block while one is still running — never a second copy of the
same block. **Enter** flips it and saves it as `allow_parallel_runs: true|false`.
The change applies at once: blocks already running keep going either way.
Each run starts with the variables as they are when you press **Enter**, so
blocks started together do not see each other's exports; as each one
finishes, its exports merge back (the last to finish wins a shared name),
and blocks started after that see them. With multiple runs on, **Esc** stops
only the selected block.

The fifth row, **Theme**, scrolls the full palette list; the whole reader
repaints as you move the cursor. **Enter** saves the highlighted theme, **Esc**
cancels and restores the previous one. The choice is saved to
`$XDG_CONFIG_HOME/exmd/config.yaml` (or `~/.config/exmd/config.yaml`) as
`theme: NAME`. An explicit `--theme` flag always overrides the saved value.

In the TUI, highlight a heading in the outline and press **`\``** to select the
code blocks in its section; **Enter** runs the highlighted block *in place*, with
its output streaming into the document beneath it. Arrows walk between blocks,
**`c`** copies the focused block's output to the clipboard as plain text (via
OSC 52), **Esc** stops a running block (press it again to leave block
selection; with [Multiple runs](#settings) on, it stops only the selected
block), and **`r`** reloads the document from disk. The selected block is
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
hints for the viewer: they never change how a block runs, and exmd warns
(without refusing the document) about ones it does not know. Drag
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

### State files

A state file is a `.env` style file that holds the variables a run may change.
It is the whole contract: a block can only keep a variable that is in the file.

```sh
# deploy.env
TARGET=staging              # which environment
IMAGE_TAG=latest
DEPLOY_ID=
NOTES="two words"
```

Syntax is the same as a [`.env` file](#environment-files): `NAME=value`, an
optional `export` prefix, `#` comments, and single or double quotes. Names must
be valid, unique, and not one the shell sets itself (`PWD`, `OLDPWD`, `SHLVL`,
`_`) or one a [`.env` file](#environment-files) may not set because it changes
how programs start (`PATH`, `ENV`, `BASH_ENV`, `LD_*`, and a few others).
`exmd check FILE.env` finds every problem at once.

**Starting a run.** One template, many runs:

| You run | What happens |
|---|---|
| `exmd DOC --state RUN.env --from-state TEMPLATE.env` and `RUN.env` is new | The template is copied to `RUN.env` (folders are created) and used |
| the same command again | `RUN.env` is used as it is; the footer says `continuing from RUN.env`. Nothing is overwritten |
| the same command with `--force` | The template is copied over `RUN.env` again: the run starts over |
| `exmd DOC --state RUN.env` and `RUN.env` exists | It is used as it is |
| `exmd DOC --state RUN.env` and `RUN.env` is new | An error that says to pass `--from-state` |
| `--from-state` or `--force` without `--state` | A usage error |

Nothing is created until the viewer can open, so a launch that fails leaves no
file behind. Without `--state` the run has no state file: blocks see your
environment and `.env`, and anything they export is ignored with a warning.

**What gets written.** When a block finishes, every variable it changed is
written to the file, and only the **value** part of the line changes. Comments,
blank lines, order, `export` prefixes, spacing and quote style stay as you wrote
them. A value that needs it is quoted (a newline becomes `\n`). The file is read
again before each write, so edits you make by hand while a run is open are kept.
A block that fails still writes what it changed first.

- **Only names in the file are kept.** A block that exports anything else is
  ignored, and the footer says so (`block 4: exported NOT_LISTED is not in the
  state file (ignored)`). The block itself still sees its own export.
- **`unset` empties a variable.** `unset DEPLOY_ID` in bash, or
  `del os.environ["DEPLOY_ID"]` in Python, rewrites the line as `DEPLOY_ID=`.
  The line stays; remove it by hand if you want it gone. Later blocks see the
  variable set but empty.
- **A state variable beats everything else.** A name in the file replaces the
  same name from your shell and from `.env`, even when its value is empty.
- **If a write fails** (the file was deleted, or you left it half-edited) the
  footer says so and the run goes on with the values in memory. The next
  successful write includes everything that changed in the meantime.

**`--set KEY=VALUE`** gives a variable a value at launch. With `--state` it is
written into the file first: an existing line changes its value, a new name is
added at the end of the file, and blocks may then export it. Without `--state`
the value lasts for the run and is never written anywhere. A repeated name keeps
its last value.

Press **`r`** to read an edited state file again together with the document. A
file that no longer parses stops the reload and says where.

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
- **Where a value comes from,** lowest to highest: your environment, `./.env`,
  the [state file](#state-files), then `--set`. A later source replaces an
  earlier one, and blocks can change a state variable afterwards as usual.
- **Syntax:** `NAME=value`, an optional `export` prefix, `#` comments, and
  single (literal) or double (`\n \t \" \\` escapes) quotes. Values are single
  line and never expanded (`$HOME` stays `$HOME`). A malformed line stops exmd
  before anything runs and names the file and line, never the value.
- **Safe names only.** `PATH`, `IFS`, `BASH_ENV`, `ENV`, `PYTHONPATH`,
  `PYTHONSTARTUP`, `PYTHONHOME`, `LD_*`, `DYLD_*` and a few others change how
  programs start, so a file in the working directory cannot set them; exmd
  ignores them and says so.
- **Opt out.** `--no-env-file` skips `./.env`. Set `load_env_file: false` in
  `config.yaml`, or use the settings panel, to turn it off by default.
- **Only the viewer loads it.** `check`, `list`, `state` and `print` never read
  the file. A missing `./.env` is fine and silent.
- **Secrets belong here.** `.env` is for configuration that stays the same
  between runs, secrets included. State files are shown and saved in plain text.

The footer reports `loaded N variable(s) from .env` when the viewer opens, and the
settings [Environment viewer](#environment-viewer) shows each variable and its
fate. `.env` values are never saved with a session. A `.env` file often holds
secrets, so keep it out of version control. A block that prints a variable still
puts its value in the block's saved output.

### Environment viewer

When a block can't see a variable, or sees the wrong value, press **`,`** and
open **Environment** in the settings panel. It lists two things:

- **The `.env` file.** Every variable in it, sorted by name, with what happened
  to it: `loaded` (blocks see it), `overrides shell` (it replaced a value from
  your environment), `state wins` (a variable of the run has the same name and
  beats it), or `ignored` (a name like `PATH` that a file may not set). When
  nothing was loaded it says why: no file, turned off in settings,
  `--no-env-file`, or an empty file.
- **The state.** The run's variables, headed by the state file's name, each with
  its current value and where it came from: `state file`, `--set`, `block N`
  (exported at runtime) or `unset by block N`. The list updates as blocks
  finish, even while the page is open. Without a state file it shows the
  `--set` values, if any.

`.env` values are **hidden by default** (shown as `••••••••`, whatever their
length); press **`s`** to show or hide them all at once. They are hidden again
whenever you reopen the page. State values are always shown, since a state file
is not meant to hold secrets. The selected variable's whole value, wrapped, is
shown at the bottom. **`j`/`k`** or the arrows move, **`c`** copies the selected
value (the real value, even while hidden; the footer names the variable and
never prints it), **Tab** goes back to the menu and **Esc** closes the panel.

The page shows what exmd loaded at startup, so turning `.env` loading on or off
in settings adds a note that it applies next launch. Exports of names that are
not in the state file are ignored by the engine and are not listed.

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

Once you run a block, the TUI saves one session per document and state file as
you work: when a block starts, while its output streams, when it finishes, and
when you quit. Opening a document and quitting without running anything leaves
the saved session alone.

Open the document the way you did before, with the same `--state`:

```sh
exmd DOC --state runs/today.env
```

When a session was saved for that document **and** that state file, exmd asks
what to do with it before anything runs:

- **Resume** restores each block's output and status and the highlighted block.
- **Start fresh** opens the document empty. The saved session is kept until you
  run a block, which replaces it. With saving off (`--no-session`) nothing ever
  replaces it, so the question returns on every launch until you delete it.
- **Delete saved session** removes it now.

**`j`/`k`** or the arrows move, **`enter`** chooses, **`esc`** starts fresh and
**`q`** quits without touching the saved session. While the question is open
every other key is ignored, so nothing behind it can run.

#### Picking a saved session

`exmd resume` lists every saved session, newest first, without opening a
document:

```sh
exmd resume
```

Each row shows the command that reopens the session, when it was saved (with
its age), how many blocks kept output and which block the cursor was on. A
session whose document or state file is gone, or whose snapshot cannot be
read, is marked with the reason and cannot be opened (an unreadable snapshot
has no date, so none is shown).

**`j`/`k`** or the arrows move, **`enter`** opens the highlighted session with
its output restored — there is no second question — **`d`** twice deletes it
(the first press asks, any other key withdraws it) and **`q`** quits. Without a terminal the same rows are printed as a table and
nothing is opened.

A document run against two state files keeps two sessions, and each is offered
only with its own `--state`. A resumed session's **variables are not part of
it**: they come from the state file as it is now, so values you edited while the
viewer was closed are picked up. It does **not** restore a live process, the
host environment, or the scroll position: a run that was still active comes back
stopped, with its partial output kept and ready to re-run. Without `--state`,
nothing but `--set` values is remembered between launches.

**Editing a document is supported.** Executable blocks are identified by
content, not by line number. Prose changes restore everything; unchanged blocks
keep their output; a changed or new block starts fresh; and outputs produced
after a changed block are kept but marked **stale**. Press **`r`** in the TUI to
reload an edited document without restarting.

Snapshots live in `$XDG_CONFIG_HOME/exmd/sessions/` (or
`~/.config/exmd/sessions/`), readable only by you. They hold block output,
which can contain secrets. When the viewer starts it quietly removes the
snapshots of documents that no longer exist and that have not been saved for
30 days (a document on an unmounted drive, or on another branch, may be back);
it never removes one it cannot read. Pass `--no-session` to work without saving, or turn
saving off for good with `save_sessions: false` in `config.yaml`. A snapshot in
an older format, a malformed one, or one that belongs to another document cannot
be restored: exmd says why and offers **Start fresh** or **Delete saved
session** instead.

No shell, working directory, function, or import survives a resume: every block
starts in a fresh process with the variables from the state file.

Headings that don't already start with a number are numbered automatically in
both the viewer and `exmd print` — `1.`, `1.1.`, and so on. A document whose
headings already carry numbers (like `demo.md`) is displayed exactly as
written.

## Docs

- [`docs/cli-design-principles.md`](docs/cli-design-principles.md) —
  CLI design principles shaping the tool's UX
- [`docs/releasing.md`](docs/releasing.md) — how to build and publish a GitHub release
- [`docs/performance.md`](docs/performance.md) — benchmark fixtures, recorded
  baselines, and where the remaining costs sit
