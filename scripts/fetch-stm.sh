#!/bin/sh
# Download the pinned stm (v0.4.0) for the lint worker.
# The portal must not reimplement the palette allowlist; it shells out to this.
set -eu

PIN="${STM_PIN_VERSION:-0.4.0}"
DEST="${1:-.vendor/stm}"
URL="https://raw.githubusercontent.com/noomz/sketchybar-theme-manager/v${PIN}/bin/stm"

mkdir -p "$(dirname "$DEST")"
curl -fsSL "$URL" -o "$DEST"
chmod +x "$DEST"

got="$("$DEST" version | awk '{print $2}')"
if [ "$got" != "$PIN" ]; then
  echo "stm pin mismatch: want $PIN, got $got" >&2
  exit 1
fi
echo "pinned stm $got -> $DEST"
