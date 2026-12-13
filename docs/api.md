# High-level API

The high-level API supplies restricted convenience helpers on top of
caller-owned client state. It is not a replacement for complete
authorization, transport, update, media, or callback workflows.

## API stability policy

GTG is pre-1.0 foundation software. The policy applies to exported Go
identifiers in released tags.

### v0.0.1 contract

For a published `v0.0.x` tag, package paths and exported identifiers
documented in package documentation are stable for source-compatible use
within the `v0.0.x` line. Additive identifiers are permitted. A removal,
signature change, behavioral tightening, or change to exported serialized
data requires a new pre-1.0 release and a migration note.

The following are intentionally outside that promise:

- all `internal` packages and generated implementation naming;
- unexported fields, binary layout, timing, allocation counts, and
  assembly dispatch choice;
- network behavior that is marked unverified in `docs/live.md`,
  `docs/session.md`, or `docs/limitations.md`;
- schema-dependent Telegram constructors, which change only through the
  checked schema-update workflow and its lock-file review;
- `tl.Schema.BuildMethod` results and Bot API calls made by method name:
  the dynamic surface follows the live schema and Telegram's servers, not
  this module's release cadence.

### Compatibility review

Before release, maintainers must run `go vet`, the test and race suites,
the local examples proof, schema regeneration checks, and a public API
diff review against the prior tag. A migration section is required for
any exported API removal or semantic change. Deprecated entry points
remain available for one pre-1.0 line unless a security correction
requires earlier removal.

Examples are executable documentation. Their output is checked locally by
`scripts/check-examples.sh` and in CI. They do not use a Telegram account
or network service.

### Versioning and generated surface

The module follows semantic import versioning. Until `v1.0.0`, a release
may contain breaking changes with a migration note. Schema snapshots are
reproducible from the lock file; a lock or snapshot change is reviewed as
an API-affecting change even where the Go compiler cannot identify it
automatically.
