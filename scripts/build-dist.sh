#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
TARGETS="${TARGETS:-linux/amd64 linux/386 windows/amd64}"
OUT=dist
rm -rf "$OUT"
mkdir -p "$OUT"
for target in $TARGETS; do
	os=${target%/*}
	arch=${target#*/}
	ext=""
	if [ "$os" = "windows" ]; then
		ext=".exe"
	fi
	for cmd in gtg gtg-live; do
		name="$OUT/$cmd-$os-$arch$ext"
		printf 'building %s\n' "$name"
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags='-s -w' -o "$name" "./cmd/$cmd"
	done
done
(cd "$OUT" && find . -maxdepth 1 -type f ! -name SHA256SUMS -printf '%f\0' | sort -z | xargs -0 sha256sum > SHA256SUMS)
printf 'done: %s\n' "$OUT"
