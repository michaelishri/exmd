---
title: exmd feature tour
tags: demo,reference    # frontmatter other than title is ignored
---

# exmd feature tour

This document exercises every feature of exmd safely: it only writes inside a
scratch workspace it creates for itself. The variables it may change live in
the state file template `demo.env`. Start a run from it, and provide `JOB_NAME`
with `--set`:

```bash
exmd examples/demo/demo.md --state runs/demo.env --from-state examples/demo/demo.env --set JOB_NAME=nightly
```

## 1. Preflight and point-of-use guards

```bash exec
: "${JOB_NAME:?provide JOB_NAME with --set (e.g. --set JOB_NAME=nightly)}"
echo "author:  $AUTHOR"
echo "note:    $NOTE"
```

## 2. Isolation: `cd` does not leak

Blocks run in fresh processes — working-directory changes do not survive a
block:

```bash exec
cd /tmp && echo "inside this block: $(pwd)"
```

```bash exec
echo "in the next block:   $(pwd)"
```

## 3. Set a variable from bash

`export` is the whole API. Only names in the state file are kept, and the
value is written back to that line of the file:

```bash exec
WORK="$(mktemp -d)"
export WORK
echo "workspace: $WORK"
```

## 4. Set a variable from Python (alias adapter)

`python` maps to the `python3` adapter. `os.environ` writes are harvested
exactly like bash `export`:

```python exec
import os
os.environ["DEPLOY_ID"] = "dpl-" + os.environ["JOB_NAME"]
print("registered:", os.environ["DEPLOY_ID"])
```

## 5. Calling a script

Blocks run in *this document's directory*, so a script beside the runbook is an
ordinary call. `source` it to keep its exported state; a plain invocation runs
it as its own command.

### 5.1 From bash

```bash exec
source scripts/prepare.sh
```

### 5.2 From Python

```python exec
import runpy
runpy.run_path("scripts/register.py")
```

## 6. Closed world and value fidelity

### 6.1 Only exported state is harvested

```bash exec
INVISIBLE="set but not exported"   # invisible to later blocks
export NOT_IN_STATE_X="unlisted"   # not in the state file → warning: ignored
false || echo "survived: || true is the failure escape hatch"
```

### 6.2 What you should see next

```bash exec
echo "INVISIBLE is: ${INVISIBLE:-<absent — unexported state did not survive>}"
echo "--- LOG_LINES (a multiline value, harvested losslessly) ---"
echo "$LOG_LINES"
echo "--- end ---"
```

## 7. Cleanup: unsetting a variable

An unset empties the variable; its line stays in the state file with an empty
value:

```bash exec
unset WORK
echo "WORK unset"
```

```bash exec
echo "WORK is now: ${WORK:-<empty — the unset propagated>}"
```

## 8. Display-only fences

Fences without the `exec` word never execute:

```bash
# This block is inert — it renders, it does not run.
echo "just showing code"
```

## 9. Where we ended up

```bash exec
echo "run by $AUTHOR for job $JOB_NAME"
echo "deploy id: $DEPLOY_ID"
echo "workspace: ${WORK:-<unset>}"
```
