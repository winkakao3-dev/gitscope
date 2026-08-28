#!/usr/bin/env bash
# GitScope — puerta de verificación completa.
# Uso:  ./scripts/verify.sh
# Sale con código != 0 si algo falla.
set -euo pipefail

cd "$(dirname "$0")/.."

echo "== gofmt =="
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  echo "FAIL: archivos sin formatear:"
  echo "$unformatted"
  exit 1
fi
echo "ok"

echo "== go vet =="
go vet ./...
echo "ok"

echo "== go test =="
go test ./... -count=1
echo "ok"

echo "== build =="
BIN=$(mktemp -d)/gitscope
go build -o "$BIN" ./cmd/gitscope
echo "ok -> $BIN"

echo "== smoke: autoanálisis =="
OUT=$(mktemp -d)
"$BIN" . -f all -o "$OUT/self" -q
for ext in json html; do
  [ -s "$OUT/self.$ext" ] || { echo "FAIL: no se generó self.$ext"; exit 1; }
done
echo "ok -> $OUT/self.html"

echo
echo "Todo verde."
