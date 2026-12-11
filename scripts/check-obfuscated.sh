#!/bin/sh
set -u
dist=${1:-/tmp/gtg-dist}
root=$(cd "$(dirname "$0")/.." && pwd)
normal=$dist/gtg-live-normal
obf=$dist/gtg-live
echo "== sizes =="
ls -l "$normal" "$obf" | awk '{print $5, $9}'
echo "== sensitive strings (must be 0 in obfuscated) =="
fail=0
for pattern in 'api.telegram.org' '4ff9248ea6d2be566e492cc797e9a6ab' 'GTG_LIVE' 'i-execute' 'BEGIN RSA PRIVATE' 'messages.sendMessage' 'messages.setTyping#' 'resPQ#' 'auth.sentCode' '.enclave' 'ENCLAVE_HANDSHAKE' 'enclave_guard.rs' 'bla-agents'; do
	normalCount=$(grep -c "$pattern" "$normal" 2>/dev/null || true)
	obfCount=$(grep -c "$pattern" "$obf" 2>/dev/null || true)
	echo "$pattern: normal=$normalCount obfuscated=$obfCount"
	if [ "$obfCount" != "0" ]; then
		fail=1
	fi
done
echo "== symbol sanity (go symbols should shrink) =="
for binary in "$normal" "$obf"; do
	count=$(strings "$binary" | grep -c '^github.com/i-execute/GTG' 2>/dev/null || true)
	echo "$binary: GTG path strings=$count"
done
if [ "$fail" != "0" ]; then
	echo "check-obfuscated: leaked plaintext markers in obfuscated binary" >&2
	exit 1
fi
