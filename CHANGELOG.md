# Changelog

## v0.2.0 - zero-codegen dynamic TL core (arch v2)

First public release. The prototype tree is replaced by the dynamic-first,
codegen-free MTProto and Bot API library.

- zero-codegen TL core: the dynamic schema (layers 236/237) is pulled and
  compiled at runtime; new Telegram methods need no regeneration and no
  client rebuild
- MTProto 2.0 transport: packetBox/Stream framing, coalesced writes,
  writev descriptor reuse, race-safe WebSocket transport
- Bot API client: pooled JSON buffers, zero-reflection OK envelope,
  single-pass update dispatch
- hot paths: compact 56B tlpack.Value, zero-alloc EncodeTo/DecodeWithArena,
  AES-NI/SHA-NI crypto with L1D-tiled IGE
- crypto agility: ml-kem-768, x25519, hybrid-mlkem768-x25519; vault v3
  GTC1 with a post-quantum KEM and full SRP for 2FA
- turbo lanes: parallel file transfer up to 8 lanes with file-DC dialing
  and socket-break resilience
- obfuscated release artifacts (garble -literals + BLA hardening) with
  CI-verified string stripping
- tests live in the tests-archive branch; the audited corpus (143 tests
  plus 27 fixtures) gates every change

Measured versus the prototype: Go lines 297,182 to 53,695, packages 83
to 45, tracked tree 12.0 to 2.93 MiB, cold build peak RSS 902.6 to
389.6 MiB. Details: docs/FINAL-ARCH-V2-REPORT.md.

Known external blocker: user-session login is implemented, but the test
session was revoked server-side (PHONE_CODE_EXPIRED).

## v0.0.1 - prototype (squashed baseline)

No tag has been created. The repository history was squashed to a single
commit on 2026-12-08 by owner decision; this entry supersedes the earlier
"unreleased v0.2.0" planning notes. The code base is the same tree that was
prepared for v0.2.0; it is published as a prototype baseline, not as a
stable release.

### Added

- Prepared bounded live-check entry point with explicit unavailable-credential reporting.
- Local future-salt interval handling and guarded service request encoders.
- Reduced dynamic decoder fuzz target and a separately documented full-schema path.
- API stability, security review, and release-checklist documentation.
- Local-only executable proof for packet, vault, and two-sided fake-peer examples.

### Known limits

Live Telegram validation, complete service recovery and persistence, full-schema fuzzing on a larger host, and external timing results are not claimed by this unreleased entry.
