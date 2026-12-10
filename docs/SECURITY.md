# Security model

Honest scope: this library is designed to be patched quickly when (not if)
something in it breaks. It is not "unbreakable", nothing here "prevents CVEs",
and a mathematical break of a primitive is not something code can prevent.
Obfuscation and memory encryption raise the cost of mass automated analysis
and casual reversing; they do not protect a running process from whoever
controls the machine it runs on.

## What each mechanism protects

| mechanism | protects against | does NOT protect against |
|-----------|------------------|--------------------------|
| zeroization (secret.Box, clear after use) | leftover secrets in freed buffers, swap, crash dumps, simple memory greps | a debugger attached while the secret is in use; cold-boot on live RAM |
| masked storage (XOR with separate runtime mask) | scanning a dump for plaintext keys; accidental log/format leaks | an attacker who can read both buffers at the same time |
| mlock (Unix) | secrets being paged out to disk | any local privileged reader; Windows has no equivalent here (VirtualLock not wired; documented limitation) |
| hybrid KEM (ml-kem-768 + x25519, see crypto/) | "harvest now, decrypt later" of recorded traffic IF the PQ primitive holds | a break of either component's assumptions; traffic analysis; endpoint compromise |
| vault format v3 with algorithm IDs | silent downgrade; unreadable old data after algorithm swap | someone with the password/key |
| garble -literals obfuscation | casual reversing, signature/string scanning, mass unpacking scripts | targeted reverse engineering with time and motivation; dynamic tracing; the code must execute in the clear on the CPU eventually |

## Пределы защиты / Protection limits

An actively running process is NOT protected from a local privileged
attacker by any of the mechanisms above. Any program that decrypts data must
present it to the CPU in plaintext at some point; whoever controls the machine
(debugger, dynamic tracing, memory dump at the right moment, hypervisor) can
see it. This is a fundamental property of running code, not an implementation
flaw, and no amount of obfuscation changes it. The honest promise of this
library is narrower: raise the bar for mass automated analysis and script
kiddies, keep secrets out of accidental leaks (swap, dumps, logs), and stay
replaceable when a primitive weakens (docs/CRYPTO-AGILITY.md).

## Threat model summary

In scope: stolen laptop at rest (vault encrypted, keys zeroized), leaked
crash dump or swap file, passive traffic recording today against tomorrow's
cryptanalysis (hybrid PQ mode), automated binary triage.

Out of scope: the machine owner, malware running as the same user with a
debugger, a compromised Telegram account, side channels of the CPU, and
breaks of the underlying primitives themselves.

## Secret handling rules for contributors

- Secrets (auth keys, passwords, salts, tokens) live in []byte or secret.Box,
  never in string; zero after use; minimize copies (pass slices, not values).
- No secret values in errors, logs, or test golden files.
- The MTProto protocol primitives (SHA-1/SHA-256 inside the protocol) are
  fixed by Telegram and must not be swapped (see CRYPTO-AGILITY.md).
