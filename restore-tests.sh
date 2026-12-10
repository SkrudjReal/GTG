#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")" && pwd)
target=${1:-.}
find "$root" \( -name '*_test.go' -o -path '*/testdata/*' \) -type f -not -path '*/.git/*' | while read -r file; do
	relative=${file#"$root"/}
	mkdir -p "$target/$(dirname "$relative")"
	cp "$file" "$target/$relative"
done
