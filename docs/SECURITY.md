# GTG Security

## Threat model

GTG assumes the process can be compromised: a CVE in the media stack, a
malicious or compromised Telegram server, or a hostile network path. The
library exists so that even after a compromise the attacker is forced to
reverse the binary first. That buys the user precious time to react.

## Binary obfuscation

gtg-live ships obfuscated (garble: identifier renaming, literal encryption,
control-flow mangling of the stdlib). What this gives, stated honestly:

- Strings are a very common attack path (API hash, endpoints, phone
  numbers, message texts). Obfuscation raises the cost of recovering them
  from a raw binary dump to a dedicated reverse-engineering session.
- It is a threshold for mass analysis, not a proof. A determined analyst
  with a debugger will eventually recover semantics. Obfuscation is one
  layer of the defense, not the whole of it.

## Fundamental limit

A debugger run with sufficient privileges over the live process is a
fundamental boundary for any userspace software: keys, plaintext and
tokens are in memory by design while the app works. No obfuscation
changes that. Users who face a local privileged adversary need OS-level
protections, not a Go library.

## 2FA and passwords

Two-factor authentication is not a facade in GTG: SRP uses the full
PBKDF2-HMAC-SHA512 / HMAC-SHA256-Ex / ModExp (2048-bit) chain from the
specification, with a fixed validation of the peer prime and a
verification of the shared secret.

## Vault

Local secrets live in an encrypted vault (GTC1). Session data is never
written to disk unencrypted.

## Measurements (2026-12-10, go1.27.5, garble v0.18.0)

| artifact | size (bytes) |
| --- | --- |
| gtg-live normal (pristine) | 13,783,491 |
| gtg-live obfuscated (garble -literals) | 36,106,467 |
| gtg-live obfuscated + BLA hardened | 37,278,102 |

String recovery from the shipped binary (grep/strings counts):

| pattern | normal | obfuscated + hardened |
| --- | --- | --- |
| api.telegram.org | 1 | 0 |
| GTG_LIVE | 3 | 0 |
| i-execute | 1993 | 0 |
| github.com/i-execute/GTG paths | 1969 | 0 |

Live smoke of the obfuscated and hardened binary: L1 PASS (getMe,
send/edit/delete, document round-trip with sha256 match, getUpdates),
L2/L5/L7 PASS (initConnection layer=236, handshake, getState with
updates.differenceEmpty after restart).

Reproduce: sh scripts/build-obfuscated.sh /tmp/gtg-dist then
sh scripts/check-obfuscated.sh /tmp/gtg-dist. BLA hardening needs
Node.js >= 22 (GTG_BLA_HARDEN=0 to skip).

## Re-verification after stream merge (2026-12-11)

The merged tree (zero-codegen core + MTProto 2 transport and low-level
optimizations) was re-obfuscated and re-smoked end to end.

| artifact | size (bytes) |
| --- | --- |
| gtg-live normal (merged) | 13,868,010 |
| gtg-live obfuscated (garble -literals -s -w) | 36,409,468 |
| gtg-live obfuscated + BLA hardened | 37,581,103 |

String recovery from the shipped binary: api.telegram.org 0,
GTG_LIVE 0, i-execute 0, github.com/i-execute/GTG paths 0.

Live smoke of the obfuscated and hardened merged binary: L1, L2, L5,
L7 PASS (bot 9029278199, own chats). Full merged-tree live battery on
the normal binary: L1/L2/L5/L7/L8/L13 PASS, turbo lanes L12 PASS
(60 MiB upload survived a forced socket break, sha256 matched),
group/channel send-file PASS (both targets, own messages deleted).

Build recipe: CGO_ENABLED=0 GOTOOLCHAIN=local GOGC=10
GOMEMLIMIT=700MiB GOMAXPROCS=1 garble -literals build -trimpath
-ldflags='-s -w', then scripts/harden-bla.sh (bla-agents 3.9.1,
intensity=bankrupt, Node 22). The -tiny flag remains forbidden.
