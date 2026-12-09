# Migrating to arch-v2 (v0.0.x)

Status: draft (stage 2). Public API is allowed to break; this file will
track every break once consumers are ported.

## For consumers

- `telegram/typed/...` packages will **not exist** after stage 5. Code
  importing `typed.Value`, `typed/auth`, `typed/users`, … must switch to
  `tlpack` dynamic objects or `views`.
- Constructing requests by hand: use `tlpack` builder helpers or, for the
  common calls, the `views.*` constructors (MessageSendText, UsersGetUsers,
  …) which replace the hand-coded call sites found in Stage 0.
- Event handling: a single `runtime.Event` replaces per-kind structs that
  reach into generated types; fields via methods (lazy).
- `typed.Registry`, `typed.NewRegistry`, `typed.Limits` are replaced by the
  atomic registry inside `schema` and `tlpack.Limits`.

## Internal

- Generated tables deleted; `tlgen` retained only for (a) optional user view
  generation and (b) schema integrity verification.
- `botapi`: dynamic Bot API calls (snake_case/camelCase as today), result
  objects stay dynamic; generated catalog replaced by schema-derived plans
  at load time.
- `cmd/tlgen`, `cmd/botapigen` keep working against snapshots.
