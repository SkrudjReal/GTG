#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
TARGETS="${TARGETS:-linux/amd64 linux/arm64 linux/386 windows/amd64 windows/arm64 windows/386}"
GTG_BLA_HARDEN="${GTG_BLA_HARDEN:-1}"
if ! command -v garble >/dev/null 2>&1; then
	printf 'garble not found; install with: go install mvdan.cc/garble@v0.18.0\n' >&2
	exit 1
fi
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
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOTOOLCHAIN=local GOGC=${GOGC:-10} GOMEMLIMIT=${GOMEMLIMIT:-700MiB} GOMAXPROCS=${GOMAXPROCS:-1} garble -literals build -trimpath -ldflags='-s -w' -o "$name" "./cmd/$cmd"
	done
done
if [ "$GTG_BLA_HARDEN" != "0" ]; then
	sh scripts/harden-bla.sh "$OUT"
fi
(cd "$OUT" && sums=$(find . -maxdepth 1 -type f ! -name SHA256SUMS -printf '%f\0' | sort -z | xargs -0 sha256sum) && printf '%s\n' "$sums" > SHA256SUMS)
printf 'done: %s\n' "$OUT"
