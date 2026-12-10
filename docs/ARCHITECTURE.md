# ARCHITECTURE — слои GTG и потоки данных (next-r7)

GTG separates low-level cryptographic primitives from protocol encoding, transport helpers, bounded client state, and application-oriented helpers.

1. `core` owns low-level cryptographic primitives and packet helpers.
2. `tl` owns dynamic schema construction and bounded encoding and decoding.
3. `internal/tlgen` owns generated schema declarations and typed wrappers.
4. `client`, `updates`, `entities`, `auth`, and `api` provide constrained higher-level foundations.

The package graph is intentionally layered. Callers should use package-specific APIs rather than reaching into internal packages.

## Пакеты (по слоям, зависимости только вниз)

| Слой | Пакеты | Роль |
|---|---|---|
| Крипто | `core` | AES-IGE/GCM, MTProto-KDF, DH/хендшейк, SHA-256, SRP-6a (`BuildSRPProof` + валидаторы групп), обфускация |
| Кодек | `tl` | динамические `Dynamic`-значения, bounded encode/decode, флаги/векторы/лимиты, `Unknown` для неизвестных cid |
| Схема | `schema` | fetch/валидация/парсинг TL (desktop + TDLib), `BuildSchema`, режимы pinned/track/offline, diff слоёв |
| Генерация | `internal/tlgen` | зафиксированная схема (Layer 233) + typed-биндинги |
| Транспорт | `internal/bootstrap` | TCP/intermediate, req_pq/res_req_pq хендшейк, `CreateAuthKey(DC)`, `DialExistingAuth`, encrypted exchange, фейк-сервер |
| Клиент | `client` | `Invoke` (name→схема→encode), `Call`, ретраи/flood/migrate, DC-migration, `SetSchema` (slot), login flow (`SendCode`/`SignIn`/`CheckPassword`), `ConfigFromAccount` |
| Состояние | `session` | шифрованные vault-файлы (KDF/машина), аккаунты bot/user, `PendingLogin`, `UpdateFile` (атомарно под локом), импорт StringSession |
| Высокоуровневое | `updates`, `entities`, `auth`, `api`, `botapi` | чекпоинты апдейтов, кэш сущностей, ограниченные фасады, Bot API поверх HTTP |
| Приложения | `cmd/gtg-live`, `cmd/gtg`, `cmd/mtclean`, `cmd/tlgen` | живая матрица шагов, CLI, очистка тестовых сообщений, генератор схемы |

## Ключевые потоки

### RPC (динамический)
`Invoke(ctx, "method", Params{…})` → lookup в `client.schema` (SetSchema) →
`prepareParams` (обязательные поля/флаги/векторы по декларации) → encode →
encrypted exchange → decode результата → `tl.Dynamic`; ошибки RPC → типизированный
`*RPCError` (код/сообщение/flood/migrate). Неизвестный метод/конструктор —
явная ошибка или `(*Unknown)`, не паника.

### Живой шаг (`cmd/gtg-live`)
`-steps S1,U1,U2,L1…L13` + действия `-import-stringsession`, `-login-*`,
`-send-file`. Каждый шаг: отчёт `rep.add(step, sub, status, detail, took)` →
`== SUMMARY ==`. Креды только из окружения (`with-env.sh`/`.env`), печать
запрещена. Целевые чаты: приват владельца; группа/канал — только под
`-chat-type` + `-confirm-chat`.

### Vault и сессии
- `~/.gtg/live-vault.bin` — бот (основной рабочий);
- `~/.gtg/user-vault.bin` — импорт StringSession (владелец), U1;
- `~/.gtg/login-vault.bin` — НОВАЯ сессия логина (никогда не перезаписывает
  остальные vault-файлы; разделение покрыто тестом).
Все записи через `session.UpdateFile` (temp+rename под файловым локом);
аккаунт валидируется (`validAccount`): Kind, DCID, AuthKey=256, DCs, BotToken.

### Login flow (A9)
`auth.sendCode` → сохранение `PendingLogin` (phone+code_hash) в login-vault →
`auth.signIn` → при `SESSION_PASSWORD_NEEDED`: `account.getPassword` →
SRP-доказательство (`core.BuildSRPProof`, PBKDF2-HMAC-SHA512×100000) →
`auth.checkPassword` → `users.getUsers(inputUserSelf)` → аккаунт сохраняется,
`PendingLogin` очищается. Resume: повторный запуск с `-login-code`
использует сохранённый `code_hash` вместо повторной отправки кода.

### Схема
См. `docs/SCHEMA.md` (источники с commit/SHA-256/layer, пайплайн, аудит
хардкода).

## Отказоустойчивость

- контекст-менеджмент шагов; ретраи на flood (WithRetry, FLOOD_WAIT-retry в
  mtclean); миграция DC через `*RPCError.MigrateDC`;
- soak (L11) — форс-разрывы сокетов + память/горутины; fuzz — codec и
  dynamic-decode; кросс-сборка включая GOARCH=386.
