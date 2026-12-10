# GTG

GTG is a dynamic-first, pure-Go MIT-licensed library for Telegram MTProto and Bot API work. The module path is `github.com/i-execute/GTG`. It has no cgo dependency and compiles TL plans directly from embedded or live-synced `.tl` schemas at runtime without committed generated TL Go packages.

## Status

GTG is a foundation and is not production-ready. It provides tested low-level cryptographic and transport primitives, a locked TL schema with dynamic and generated typed surfaces, local encrypted storage, a bounded RPC lifecycle policy, update checkpoint mechanics, entity caching, and restricted high-level helpers.

The completed pieces are deliberately narrower than a complete client. See [docs/STATE.md](docs/STATE.md) and [docs/limitations.md](docs/limitations.md) before relying on any package.

## Five-minute echo bot

Bot side (Bot API polling, five lines):

```go
bot, _ := botapi.New(os.Getenv("BOT_TOKEN"))
router := runtime.NewRouter()
_, _ = router.Handle(0, 0, echo, runtime.Type(runtime.KindMessage)) // echo replies with update.Text
client, _ := runtime.NewClient(runtime.WithTransport(runtime.TransportBotAPI), runtime.WithBotAPI(bot), runtime.WithRouter(router), runtime.WithPolling(0, time.Second))
_ = client.Run(ctx)
```

User / MTProto side (dynamic-first, zero generated TL types):

```go
result, _ := client.CreateAuthKey(ctx, "149.154.167.50:443", client.Intermediate, false, 2) // or restore from vault
cfg := client.Config{
    Endpoint: result.Endpoint, Transport: client.Intermediate,
    AuthKey: result.AuthKey, ServerSalt: result.ServerSalt,
    APIID: apiID, APIHash: []byte(apiHash), DC: 2,
    DeviceModel: "gtg", SystemVersion: "go", AppVersion: "0.2", Language: "en",
    Schema: &schema.ResolveOptions{Mode: schema.ModeTrack, CacheDir: cacheDir, Fallback: true}, // optional auto-schema sync
}
managed, _ := client.DialManaged(cfg, client.DCMapResolver(nil, client.Intermediate, false), client.RetryPolicy{MaxAttempts: 3, Backoff: 100 * time.Millisecond, MaxFloodWait: 30 * time.Second})
_ = managed.Connect(ctx)
bot, _ := gtg.NewBot(gtg.WithTransport(gtg.MTProto), gtg.WithMTProto(managed), gtg.WithBotToken(token), gtg.WithAPI(apiID, apiHash))
_, _ = bot.Authorize(ctx) // then bot.Send(ctx, peer, runtime.Plain("hello")) or bot.Invoke(ctx, "help.getConfig", nil)
```

A complete runnable echo bot lives in `examples/echo-bot` and `cmd/gtg-live` (step L9).

## Capabilities

| Capability | Status |
| --- | --- |
| MTProto bootstrap, encrypted vault, restore without handshake | verified live (L2, L5) |
| MTProto reconnect, bad_server_salt recovery, keepalive | verified live (L6) |
| Bot API: getMe, send, edit, delete, getFile, polling | verified live (L1) |
| MTProto end-to-end: authorize, getConfig, getUsers, send/edit/delete, updates into router, vault restore | verified locally (A2 wire fake) |
| Service frames: acks, containers, gzip, duplicates, FLOOD_WAIT, DC migration, context cancel | verified locally (A3 wire fake) |
| Updates: getState/getDifference checkpointing | verified live (L7) |
| MTProto file upload/download with SHA-256 | verified live (L8) |
| Echo of every message kind, both transports | verified live (A6, docs/LIVE.md) |
| Contexts: edits, deletes, reactions, callback, inline, members, groups/channels | verified locally (fake matrix) |
| QR login flow (exportLoginToken/acceptLoginToken/loginTokenSuccess) | verified live (U2, 2026-12-08) into a separate login-vault |
| 2FA (SESSION_PASSWORD_NEEDED, SRP checkPassword) | verified live (U2, 2026-12-08) |
| Phone-code login (auth.sendCode/signIn) | planned; NOT verified live (PHONE_CODE_EXPIRED); fake-covered |
| Telethon StringSession import + user-session restore | verified live (U1, 6/6) |
| Pyrogram StringSession export (GTG) | verified locally (round-trip); live getMe BLOCKED — stored user auth key rejected by Telegram (AuthKeyUnregistered); KNOWN-ISSUES #9 |
| MTProxy ee | verified live (X3, 2026-12-08; four endpoints; wrong key rejected cleanly; SNI is camouflage, auth by key) |
| MTProxy dd | server limitation — one endpoint dials but upstream EOFs; not usable in 2026-12-08 runs; fake-covered |
| MTProxy plain | not verified live (no endpoint provided); fake-covered |
| WebSocket intermediate | verified live (W1, 2026-12-08: reconnect, send/edit/delete, getDifference) |
| WebSocket abridged | verified live (W1, 2026-12-08) |
| WebSocket padded | server limitation — /apiws resets padded frames; GTG rejects padded on WebSocket locally with ErrWSPadded; KNOWN-ISSUES #8 |
| Soak (≥30 min, two forced socket disconnects) and large transfers | verified live (soak30m; 12 MiB and 60 MiB with SHA-256) |
| Group/channel coverage | verified live (supergroup + channel; basic group + forum, 2026-12-05) |
| Authorization fingerprint anti-mistaken-revoke guard | verified locally (A2); never live-exercised by design |
| Service-frame loss/duplicate/reorder/persistence matrix | planned (release blocker) |
| Full generated-schema fuzz campaign | planned (release blocker) |

Honest limits: no claim is made for anything marked "not checked live"; the wire fake proves protocol handling, not production servers. See [docs/LIVE.md](docs/LIVE.md).

## Message kinds

One `runtime.Message` model for both transports: `Kind` plus typed accessors (`Photo()`, `Sticker()`, `Poll()`, `Forward`, `Reply`, entities, caption, grouped id, spoiler, silent). Unknown constructors stay `Kind Unknown` with the raw payload and no error.

| Kind | Status |
| --- | --- |
| text (with entities), reply, forward | live (Bot API + MTProto) |
| photo, video, animation, document | live (Bot API + MTProto) |
| sticker (static/animated/video/emoji), voice, video note, audio | live (Bot API + MTProto) |
| location (incl. live), venue, contact | live geotext/contact; venue locally |
| poll, dice | live (Bot API + MTProto) |
| game, story, web page | local (fake matrix) |
| service messages (pins, joins, ...) | local; live pins observed |
| album (grouped id), spoiler media | local (fake matrix) |
| unknown future kinds | local: Kind Unknown + raw payload |

Echo policy: `copyMessage` on Bot API, `messages.sendMedia` with the received media on MTProto, `sendMultiMedia` for albums, `forwardMessages` as the fallback; `FILE_REFERENCE_EXPIRED` refreshes and retries. See [docs/LIVE.md](docs/LIVE.md) for the live matrix.

Methods are schema-driven, never hand-written: generated constructors from the locked TDLib schema, Bot API calls by name through `botapi.Client.Call`, and `tl.Schema.BuildMethod` builds any schema function at runtime by name — a method Telegram adds tomorrow works without waiting for code generation.

## Build and test

Use Go 1.27.4 or the version declared by `go.mod`.

```text
gofmt -w .
go test -p 1 ./... -count=1
go vet -p 1 ./...
go test -p 1 -race ./... -count=1
go vet -asmdecl ./core
scripts/check-examples.sh
```

`-p 1` is suitable for constrained builders with the generated TL surface. It changes only package-build parallelism.

CI (`.github/workflows/ci.yml`) runs build/test/vet on ubuntu and windows, `-race`, examples, cross-compiles (linux and windows × amd64/arm64/386, `CGO_ENABLED=0`), gofmt, a secret-pattern scan, a weekly fuzz smoke, and a zero-trace scan (built-in patterns always; owner-specific denylist when the repository secret `GTG_TRACE_DENYLIST` is configured). Release artifacts are produced by `scripts/build-dist.sh` / `scripts/build-dist.ps1` (6 binaries + `SHA256SUMS`) and published by `.github/workflows/release.yml` on tag `v*` (a `v*-rc.*` tag is a prerelease) or from a `release-v*` branch (build + artifact only) or manually via `workflow_dispatch`; binaries are not kept in the repository tree — see the prototype note in [docs/RELEASE.md](docs/RELEASE.md).

## Schema layer

GTG embeds pinned Layer 236 Telegram API and MTProto `.tl` snapshots directly in `schema/` (`//go:embed`) and compiles compact encode/decode plans in `tlpack.Registry` at load time (~20 ms, zero generated TL Go code).

Clients can track newer Telegram Desktop layers at runtime without rebuilding (`schema.ModeTrack` with ETag caching, CRC32/structural validation, and rollback to cache or embedded builtin via `client.SyncSchema` / `Config.Schema`), or refresh local cache via the CLI:

```text
go run ./cmd/gtg schema fetch
go run ./cmd/gtg schema diff
go run ./cmd/gtg schema verify
```

Thin hand-written read views and schema-driven request constructors live in `views/`; arbitrary methods (including future Telegram methods) run directly via `client.InvokeAny` / `client.InvokeObject`. Parallel multi-lane MTProto file transfers (`client.TurboUpload`, `client.TurboDownload`) support strided chunks and automatic cross-DC authorization export/import.

## Telethon / Pyrogram StringSession compatibility

`session.ParseTelethon` parses a Telethon StringSession (IPv4 and IPv6 forms), `Telethon.String` exports one, and `session.StoreTelethon`/`LoadTelethon` persist it in the encrypted vault. `session.ParsePyrogram`/`Account.PyrogramString` translate the Pyrogram session-string layout; Telethon and Pyrogram strings are not interchangeable. Python Pyrogram was verified to open a GTG-exported string structurally (round-trip), and a Telethon string is rejected by Pyrogram (different layouts). See [docs/authorization.md](docs/authorization.md) and [docs/SESSION.md](docs/SESSION.md).

## Scope limits

Do not treat GTG as a complete Telegram client. Full session negotiation, autonomous receive/reconnect workers, authorization transfer, broad peer resolution, media flows, callback flows, and live end-to-end client interoperability remain outside the verified scope.

## Documentation

- [Project state](docs/STATE.md)
- [Architecture](docs/architecture.md)
- [Schema and codec](docs/schema.md)
- [Transport and lifecycle](docs/transport.md)
- [Updates](docs/updates.md)
- [Entities](docs/entities.md)
- [Authorization](docs/authorization.md)
- [High-level API](docs/api.md)
- [Bot API surface](docs/BOTAPI.md)
- [API stability](docs/API-STABILITY.md)
- [Security model](docs/SECURITY.md)
- [Release notes for the v0.0.1 prototype](docs/RELEASE.md)
- [Limitations](docs/limitations.md)
