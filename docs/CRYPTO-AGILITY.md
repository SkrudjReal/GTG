# Crypto agility

Goal: when (not if) an algorithm in this library is weakened, the replacement
is a new file plus one registration line — not a rewrite. Nothing here claims
to be unbreakable; a break of the underlying primitive is not something this
library can prevent. The value is replaceability, a recorded algorithm
version, and a forced migration path.

## What is replaceable

| concern | interface | built-ins (registry IDs) |
|---------|-----------|--------------------------|
| vault AEAD | `crypto.AEAD` (Seal/Open) | `aes-256-gcm` v1 |
| vault KDF | `crypto.KDF` (Derive) | `argon2id` v1, `pbkdf2-sha256` v1 |
| hybrid KEM (stage 4S) | `crypto.KEM` (Encapsulate/Decapsulate) | none yet |
| hashes | `crypto.Hash` (Sum) | `sha-256` v1, `sha-1` v1 |

## What is NOT replaceable

MTProto protocol primitives are fixed by Telegram: SHA-1 and SHA-256 inside
the MTProto key/message-key derivation, and the protocol's own constructions.
They are registered for completeness but swapping them would break wire
compatibility with Telegram; the rule is: protocol primitives never change.

## How to add or swap an implementation

1. Implement the interface in a new file under `crypto/`.
2. In `init()` (or at startup): `crypto.RegisterAEAD("aes-256-gcm-siv", 1, factory)`.
3. To make it the writer default: `crypto.SetDefaultAEAD("aes-256-gcm-siv")`.

No other code changes: the vault (`session`) resolves algorithms through the
registry, and every store header records the algorithm IDs it was written
with (container format version 3, same version byte the vault already had;
version 2 files without IDs open as `aes-256-gcm` + `argon2id` — the
compatibility path is tested in `TestLegacyStoreVersionReadable`).

## Versioning and downgrade

Each registered implementation carries an algorithm version. The container
header (`crypto.Header`) records the format version plus the algorithm IDs.
Reading never refuses an older version — old data must stay readable.
Writing an older format version than `crypto.FormatVersion` is refused with
`ErrDowngrade` unless `Options{AllowDowngrade: true}` is set explicitly.
An unknown algorithm ID in a header fails with `ErrUnknownAlgorithm`, never a
panic (fuzzed in `FuzzParseHeader`).

## Migration path (documented requirement)

Old vault (v2, implicit algorithms) -> open with any tool version that has
the registry entries for `aes-256-gcm`/`argon2id` -> next save writes v3 with
explicit IDs. Changing the default algorithm affects only new writes; old
files keep opening through the IDs they carry. A weakened algorithm is
retired by registering a replacement and flipping the default; already
written files are opened with the old implementation until they are
re-saved, or read through `Options{AllowDowngrade}` tooling.

## Runtime substitution (tested)

`TestRegistryRuntimeSwap` registers new AEAD+KDF at runtime and round-trips.
`TestOldEnvelopeSurvivesDefaultSwap` seals with the default, switches the
default at runtime, and the old envelope still opens via its recorded IDs.
`TestDowngradeRefusedWithoutFlag` proves the downgrade refusal.
`FuzzParseHeader` (12 s smoke) proves clean errors on hostile headers.

## Post-quantum KEM and hybrid mode (stage 4S)

Implementations registered through the same KEM registry:

| ID | kind | notes |
|----|------|-------|
| `ml-kem-768` | post-quantum KEM | circl (Cloudflare, BSD-3), FIPS-203 ML-KEM |
| `x25519` | classical KEM | ephemeral ECDH, stdlib crypto/ecdh |
| `hybrid-mlkem768-x25519` | hybrid | shared = SHA-256("gtg/hybrid-kem/v1" || pq || classical); both halves must agree |

Hybrid policy: the classical path is mandatory and always works alone; the
post-quantum half is added on top through the KDF and the result requires
BOTH. A break of one component does not hand over the session by itself
(classical-only privacy stays until both are broken in the same era).
The hybrid is NOT the default: existing users keep their current envelopes.
Migration path: enable by registering/setting the KEM in the vault header
(v3 carries the ID); old containers open without any KEM; when the default
ever changes, readers keep resolving the recorded ID, so nothing breaks and
nothing downgrades silently (ErrDowngrade covers writers).

Round-trips for all three, tamper checks and header integration are tested
in crypto/kem_test.go; hybrid is opt-in, no default change.
