#!/usr/bin/env bash
# Builds the screen runtime for WebAssembly into uipreview/atom-ui.wasm, which Atom's server
# (previews for the API and MCP) and console (the Screen tab) run. Needs zig 0.14 on PATH, or
# ZIG pointing at it. Rerun after changing src/AtomUI*.cpp or AtomProtocol.cpp.
set -euo pipefail
cd "$(dirname "$0")/.."
ZIG="${ZIG:-zig}"
ARDUINOJSON="${ARDUINOJSON:-$HOME/.cache/atom-ui-assets/ArduinoJson-v7.4.2.h}"
if [ ! -f "$ARDUINOJSON" ]; then
	mkdir -p "$(dirname "$ARDUINOJSON")"
	curl -fsSL -o "$ARDUINOJSON" https://github.com/bblanchon/ArduinoJson/releases/download/v7.4.2/ArduinoJson-v7.4.2.h
fi
inc="$(mktemp -d)"
cp "$ARDUINOJSON" "$inc/ArduinoJson.h"
"$ZIG" c++ -target wasm32-wasi -mexec-model=reactor -Os -std=c++17 -fno-exceptions \
	-DARDUINOJSON_ENABLE_STD_STREAM=0 -I"$inc" -Isrc \
	src/AtomUI.cpp src/AtomUIPaint.cpp src/AtomUIAssets.cpp src/AtomProtocol.cpp preview/AtomUIPreview.cpp \
	-o ../../uipreview/atom-ui.wasm
rm -rf "$inc"
ls -l ../../uipreview/atom-ui.wasm
