#!/bin/sh
set -eu

hledger_bin=${1:-hledger}
fixtures=$(dirname "$0")
report=$(mktemp)
trap 'rm -f "$report"' EXIT

export LANG=C.UTF-8
"$hledger_bin" -n -f "$fixtures/main.journal" check accounts commodities
"$hledger_bin" -n -f "$fixtures/main.journal" balance -O csv > "$report"
diff -u "$fixtures/balance.csv" "$report"
