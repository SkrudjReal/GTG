# Migrating to arch-v2 (v0.0.x)

Status: **complete (2026-12-10)**. Public API has switched to dynamic-first
schema compilation (`tlpack` + `schema` + `views`).

## For consumers

- **`telegram/typed/...` and `internal/tlgen` are removed.** All TL encoding
  and decoding is driven at runtime by `tlpack.Registry`, compiled in ~20 ms
  from the embedded Layer 236 `.tl` snapshots in `schema/` or hot-swapped from
  an updated Telegram Desktop schema via `schema.Resolve` / `Client.SyncSchema`.
- **Constructing requests and peers:**
  - Use `views.*` schema-driven constructors (`views.InputPeerUser`,
    `views.InputUserSelf`, `views.MessagesSendMessage`,
    `views.MessagesEditMessage`, `views.MessagesDeleteMessages`,
    `views.UploadGetFile`, `views.AuthImportBotAuthorization`, etc.).
  - Or call any method directly by TL name with native Go maps/scalars via
    `client.InvokeAny(ctx, "messages.sendMessage", client.Params{...})` or
    `reg.BuildAny(name, params)` — methods added in newer Telegram layers work
    immediately after `SyncSchema` without regenerating Go code.
- **Reading responses:**
  - Use `client.ObjectAs[views.User](res)`, `views.MessageOf`, `views.ConfigOf`,
    `views.UpdatesDifferenceOf`, `views.UploadFileOf`, `views.ExportedAuthorizationOf`,
    or `res.At("users.0.username")` dotted paths.
- **Client lifecycle:**
  - `client.DialManaged` / `client.NewManaged` now support TCP, MTProxy, and
    WebSocket targets, eager `Connect(ctx)` with optional `Config.Schema`
    auto-sync, `CallObject` / `InvokeObject` / `InvokeAny`, `OnUpdate` push
    delivery, and `RunLifecycle(ctx, LifecycleOptions)` for keepalive +
    exponential reconnect backoff.
- **Parallel file transfers (turbo lanes):**
  - Use `client.TurboUpload` and `client.TurboDownload` / `client.TurboDownloadBytes`
    with `TransferOptions{Lanes: 4, PartSize: 512 * 1024, DCResolver: ...}` for
    multi-connection strided chunk transfer and automatic cross-DC
    `auth.exportAuthorization` / `auth.importAuthorization` on `FILE_MIGRATE_X`.
- **Root `gtg` facade:**
  - `gtg.NewBot` supports both `gtg.MTProto` (with `gtg.Caller`, satisfied by
    `*client.Client` and `*client.Managed`) and `gtg.BotAPI`.
  - `gtg.NewUser` wraps `gtg.Caller` with `GetMe`, `GetMeUser`, `Send`,
    `SendSaved`, `Call`, and `Invoke`.

## Internal

- Embedded `.tl` snapshots live in `schema/builtin_api.tl` (Layer 236),
  `schema/builtin_mtproto.tl`, and `schema/builtin_wire.tl`, exposed via
  `schema.Builtin()`, `schema.BuiltinRegistry()`, and `schema.BuiltinLayer()`.
- `.github/workflows/schema-update.yml` runs only on manual `workflow_dispatch`
  and refreshes the embedded `.tl` snapshots rather than generating Go packages.
- `botapi` keeps dynamic `botapi.Client.Call` / `botapi.Object` alongside its
  lightweight Bot API union helpers.
