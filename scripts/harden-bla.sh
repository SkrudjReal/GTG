#!/bin/sh
# Post-build Counter-REA binary hardening using BLA (bla-agents).
# Applies only to compiled release binaries (never Go source files).
#
# Usage: sh scripts/harden-bla.sh [target_dir]
# Env:
#   GTG_BLA_VERSION    Pinned bla-agents npm version (default: 3.9.1)
#   GTG_BLA_INTENSITY  stealth | balanced | maximum | bankrupt (default: bankrupt)
#   GTG_BLA_VERIFY     1 to run bla verify after protect (default: 1)
#   GTG_BLA_MASK       1 to mask .enclave/BLA fingerprint markers after verify (default: 1)
#   GTG_BLA_SEED       Optional deterministic seed for bla protect
#   GTG_BLA_DRY_RUN    1 to print planned targets without modifying binaries (default: 0)
set -eu

TARGET_DIR="${1:-dist}"
BLA_VERSION="${GTG_BLA_VERSION:-3.9.1}"
INTENSITY="${GTG_BLA_INTENSITY:-bankrupt}"
VERIFY="${GTG_BLA_VERIFY:-1}"
MASK="${GTG_BLA_MASK:-1}"
SEED="${GTG_BLA_SEED:-}"
DRY_RUN="${GTG_BLA_DRY_RUN:-0}"
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)

die() {
	printf 'harden-bla: %s\n' "$1" >&2
	exit 1
}

case "$INTENSITY" in
	stealth|balanced|maximum|bankrupt) ;;
	*) die "invalid GTG_BLA_INTENSITY '$INTENSITY' (expected stealth|balanced|maximum|bankrupt)" ;;
esac

[ -d "$TARGET_DIR" ] || die "target directory '$TARGET_DIR' not found"

if ! command -v node >/dev/null 2>&1 || ! command -v npx >/dev/null 2>&1; then
	die "node (>=22) and npx are required for default BLA hardening (set GTG_BLA_HARDEN=0 to skip)"
fi

NODE_VER=$(node -v 2>/dev/null || true)
NODE_MAJOR=$(printf '%s' "$NODE_VER" | sed -n 's/^v*\([0-9][0-9]*\)\..*/\1/p')
if [ -z "$NODE_MAJOR" ] || [ "$NODE_MAJOR" -lt 22 ]; then
	die "Node.js >= 22 is required for bla-agents (found '${NODE_VER:-unknown}'; set GTG_BLA_HARDEN=0 to skip)"
fi

COUNT=0
for bin in "$TARGET_DIR"/*; do
	[ -f "$bin" ] || continue
	base=$(basename "$bin")
	case "$base" in
		SHA256SUMS|*.sha256|*.json|*.txt|*.md|*.sig|*.asc) continue ;;
	esac
	COUNT=$((COUNT + 1))
	if [ "$DRY_RUN" = "1" ]; then
		printf 'harden-bla [dry-run]: %s (bla-agents@%s, intensity=%s)\n' "$bin" "$BLA_VERSION" "$INTENSITY"
		continue
	fi
	printf 'hardening %s (bla-agents@%s, intensity=%s)\n' "$bin" "$BLA_VERSION" "$INTENSITY"
	if [ -n "$SEED" ]; then
		npx -y "bla-agents@$BLA_VERSION" protect "$bin" --in-place --intensity "$INTENSITY" --seed "$SEED" >/dev/null
	else
		npx -y "bla-agents@$BLA_VERSION" protect "$bin" --in-place --intensity "$INTENSITY" >/dev/null
	fi
	if [ "$VERIFY" = "1" ]; then
		npx -y "bla-agents@$BLA_VERSION" verify "$bin" >/dev/null
	fi
	if [ "$MASK" = "1" ]; then
		node "$SCRIPT_DIR/mask-bla.mjs" "$bin"
	fi
done

if [ "$COUNT" -eq 0 ]; then
	die "no compiled binaries found in '$TARGET_DIR'"
fi

printf 'harden-bla: processed %d binary artifact(s) in %s\n' "$COUNT" "$TARGET_DIR"
