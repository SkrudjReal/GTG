# Changelog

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
