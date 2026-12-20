#!/bin/sh
# Compiles the simulator for the page and for sim.mjs.
set -e
cd "$(dirname "$0")"
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o web/deussim.wasm ./cmd/deuswasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/
gzip -9 -n -f web/deussim.wasm
ls -l web/deussim.wasm.gz
