# SCHEMA — динамическая TL-схема: источники, пайплайн, режимы, аудит хардкода

The checked-in schema lock pins an exact TDLib source commit, its TDLib-derived protocol layer, and SHA-256 digests for both the Telegram API and MTProto schemas. Generation verifies every input against the lock digests and rejects mismatches.

`cmd/tlgen -layer latest` resolves the current `tdlib/td` HEAD commit (or `-layer <commit>` pins one), downloads both schemas from the official TDLib repository, reads `td/telegram/Version.h` for the layer, updates the lock, and regenerates deterministically. Offline generation from local schema inputs remains available via `cmd/tlgen -input …` and `scripts/update-schema.sh`.

The scheduled GitHub workflow runs the update and opens a proposed schema-update pull request whenever the locked schema changes, using only the default `GITHUB_TOKEN`.

`tl` provides dynamic values with explicit decode limits. `internal/tlgen` stores the generated declaration registry and generated typed constructors. `telegram` exposes the public typed facade.

Документ фиксирует, откуда берётся схема, как она применяется в рантайме и
что именно (по пунктам) остаётся хардкодом. Актуально для ветки `next-r7`.

## Источники и пиннинг (commit SHA + SHA-256 + layer)

Два независимых источника, оба сверяются по SHA-256 перед использованием:

1. **telegramdesktop/tdesktop** (основной, режимы `pinned`/`track`/`offline`,
   загрузчик `schema/desktop.go`, кэш `~/.gtg/schema-cache/`):
   - ветка `dev`, путь `Telegram/SourceFiles/mtproto/scheme/{api.tl,mtproto.tl}`;
   - commit: **`69d6e8cecd1ce6f8c8064e7805009fdf9c8bbd03`** (записан в
     `schema-cache/meta.json` вместе со временем fetch);
   - **layer 236** (из `api.tl`, строка `LAYER`);
   - `api.tl`: SHA-256 **`8a1c4c46f42ec4dc4ce837284494a98b019ae6e8cbcfcf710a39fccdb21dcf41`**
     (308803 байт);
   - `mtproto.tl`: SHA-256 **`40c10255afb6cfcbcfc190a457a53b66ec9e410f6418cd97cc4c276709a739a9`**
     (5663 байт);
   - зеркало на случай недоступности primary: jsDelivr `cdn.jsdelivr.net/gh/telegramdesktop/tdesktop@dev/…`;
   - соседний слой **237** сохранён в `schema/testdata/desktop_api_layer237.tl`
     для проверки отката/соседей.
2. **tdlib/td** (встроенный, лок `schema/telegram.lock.json`):
   - commit **`03220f6b3043c6fd7785fbf0901d63f19ad19974`**, **layer 233**
     (`internal/tlgen.Layer = 233`);
   - `telegram_api.tl`: SHA-256 `89bf71464239646c233f0a2a3d77512c9be08e4a63eab362afba0b721f69a26d`;
   - `mtproto_api.tl`: SHA-256 `bde4942be06dc112dfc655e2a8aa5163a4e3aa0d859d7840cfc76ec3a00654c4`.

Регенерация: `cmd/tlgen -layer latest|-layer <commit>|-input …`,
`scripts/update-schema.sh`; генерация сверяет лок-дайджесты и отклоняет
несовпадения.

## Пайплайн в рантайме

```
fetch (desktop primary/mirror, offline-файлы)
  → validate: SHA-256, размеры, наличие LAYER, конструкторы/методы/типы
  → schema.BuildSchema (validate.go) — декларации + индексы
  → client.SetSchema (schema_slot.go) — атомарная подмена у живого клиента
  → lookup по имени: Invoke("users.getUsers", …) → method → конструкторы →
    encode/decode (tl.Dynamic, лимиты/флаги считаются из схемы)
```

- Режимы: `pinned` (только лок-файлы/кэш), `track` (fetch + свежий слой,
  сравнение с builtin), `offline` (без сети). Переключение `-schema <mode>`.
- Декод неизвестного конструктора → `(*Unknown)` (сохранён cid + payload),
  а не ошибка — проверяется фейк-сценарием и fuzz.
- Живой прогон S1 (track): `layer=236 builtin=233 decls=2729 crc=0.769
  tdlib=234 added=78 removed=6 changed=21` — diff схем публикуется, а не
  подавляется.

## Аудит хардкода (§8)

Проверено grep'ом по не-тестовому коду:

| Что | Где | Статус |
|---|---|---|
| Вызовы по имени метода (строки `"users.getUsers"`, `"help.getConfig"`, `"auth.sendCode"`, `"channels.*"`, `"updates.*"` …) | `cmd/gtg-live`, `client/login.go`, `cmd/mtclean` | **Допустимо**: имя — вход dynamic Invoke; разрешение name→cid идёт через текущую схему (SetSchema), без таблиц в коде |
| Имена конструкторов результатов (`differenceTooLong`, `differenceEmpty`, `inputUserSelf`, `inputCheckPasswordSRP` …) | там же | **Допустимо**: классификация ответов, encode/decode через схему |
| Сырые cid/хеш-константы RPC | — | **Не найдено** (вне `tlgen`); хеши в `core/*` — крипто-константы (SHA-IV, ChaCha-magic), не RPC |
| Сгенерированные typed-биндинги (`tlgen.NewMethodHelpGetConfig_C4F9186B`, `MethodUsersGetUsers_0D91A548`) | `cmd/gtg-live` | **Исключение (документировано)**: генерируются из той же схемы (`internal/tlgen`, Layer 233), не вручную |
| Константа слоя | `internal/tlgen.Layer = 233` | **Исключение (документировано)**: слой builtin-генерации; рантайм-слой приходит из fetch (236) и публикуется в отчёте S1 |
| Seed-endpoint DC2 `149.154.167.51:443` | `cmd/gtg-live` | **Исключение (документировано)**: адрес первого bootstrap; дальнейшие DC берутся из `help.getConfig`/vault |
| Методы фейк-сервера | `internal/bootstrap/fake.go`, `*_test.go` | **Исключение**: тестовая инфраструктура |

Итог: рантайм-путь методов и конструкторов — динамический (по имени через
актуальную схему); перечисленные исключения — сгенерированный слой,
тестовый сервер и bootstrap-адрес. Полностью «без строковых имён» код быть не
может: вызывающий код всегда выбирает, какой метод звать — запрет касается
таблиц cid/сл layer в рантайме, их нет.

## Ограничения

- Схема-трекинг живёт рядом с builtin: новые методы доступны после fetch;
  откат на соседний слой проверен тестами (`layer_swap_test.go`).
- Полная динамическая схема не означает полного клиента: отдельные шаги
  (`cmd/gtg-live`) собирают конкретные запросы — это выбор шага, а не
  жёсткая привязка engine.
