#!/usr/bin/env bash
# Called with `source scripts/prepare.sh` from a bash block, so the exported
# state is harvested like any other export (spec §4.3).

mkdir -p "$WORK/staging"
printf 'artifact\n' > "$WORK/staging/artifact.txt"

# Multiline value: exercises lossless harvesting (spec §4.3)
export LOG_LINES=$'first line\nsecond line\nthird line'
echo "prepared $WORK/staging"
