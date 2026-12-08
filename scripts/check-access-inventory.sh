#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
mkdir -p "$root/tmp"
work=$(mktemp -d "$root/tmp/access-inventory.XXXXXX")
trap 'rm -rf "$work"' EXIT
(cd "$root/services/core" && go run ./cmd/access-routes) > "$work/actual.tsv"
awk -F '[|]' '/^\| (core|bot-internal|html-preview) \|/ {
    for (i=2; i<=4; i++) gsub(/[[:space:]`]/, "", $i)
    printf "%s\t%s\t%s\n", $2, $3, $4
}' "$root/docs/P0_ACCESS_MATRIX.md" | LC_ALL=C sort > "$work/documented.tsv"
diff -u "$work/documented.tsv" "$work/actual.tsv"
