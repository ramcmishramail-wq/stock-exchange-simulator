#!/bin/sh
# Builds the live view as a static site that needs no server: the simulator runs
# in the visitor's browser. Usage: scripts/build-site.sh [folder]
set -eu
cd "$(dirname "$0")/.."
out=${1:-site}
mkdir -p "$out"
cp web/static/app.js web/static/chart.js web/static/style.css "$out/"
cp web/browser/connect.js "$out/"
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/"
sed 's#<script type="module"#<script src="wasm_exec.js"></script>\n&#' web/static/index.html > "$out/index.html"
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$out/exchange.wasm" ./cmd/wasm
echo "Built $out. Serve it with any web server, for example: python3 -m http.server -d $out"
