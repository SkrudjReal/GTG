# Project state

## ПРОТОКОЛ 2026-12-11 — валидация слитого дерева (проверочный ход)
- Слияние двух потоков проверено целиком. Тесты: восстановлены из tests-archive (143 файла + 27 фикстур), полный прогон 23 пакета ok, 0 FAIL; race на 10 целевых пакетах (mtproto/bootstrap/turbo/tlpack/core/client/runtime/botapi/updates/api) — 0 гонок; vet/gofmt чистые; scan-traces по всему дереву (включая файлы второго потока) — 0 находок.
- Память cold build -p 1: 792.6 → 389.6 МиБ (компактный Value/flat ctor/lazy builtin), wall 515s стабильно. Дерево tracked 2.93 MiB (277 файлов); удалены 3 остаточные фикстуры schema/testdata (корпус их несёт).
- Живая батарея на слитом коде (бот 9029278199): L1/L2/L5/L7/L8/L13 PASS; 4T: L12 turbo lanes PASS (12+60 МиБ, принудовый обрыв сокета пережит, sha256 совпал), send-file group (msg 308) и channel (msg 338) PASS, сообщения удалены.
- Benchmarks/go жив после чисток (mtproto-reuse ≈4.92M ops/s, 0 allocs); полный кросс-язык локально пропущен (нет Rust/Python тулинга).
- Обфускация слитого дерева подтверждена: normal 13,868,010 → garble 36,409,468 → +BLA 37,581,103 б; строки 0 (api.telegram.org/GTG_LIVE/i-execute/пути); живой смоук обфусцированного бинаря L1/L2/L5/L7 PASS. SECURITY.md дополнен (append).
- Итоговая сводка: docs/FINAL-ARCH-V2-REPORT.md (таблицы до/после, статусы возможностей, бенч-цифры с честными проигрышами, блокеры, пределы защиты).

## ПРОТОКОЛ 2026-12-10 — обфускация и интеграция потоков
- Мерж MTProto 2 потока (98097fe) + интеграция тестов: их 160 файлов возвращены как актуальная база, сьют зелёная (24 пакета). Аудит: corpus tests-archive обновлён до 137 зелёных файлов (бенчи/live/soak вырезаны), дерево без тестов (-19599 строк). Запушено: GTG arch-v2 2d756b6, tests-archive 5be793e.
- Обфускация ПОЛНОСТЬЮ: garble -literals (без -tiny) → gtg-live 36,106,467 б vs normal 13,783,491 б; строки вырезаны (api.telegram.org/GTG_LIVE/i-execute/пути GTG = 0 при 1/3/1993/1969 в normal); BLA harden (bla-agents@3.9.1, intensity=bankrupt, Node 22) → 37,278,102 б, verify ok. Живой смоук обфусцированного+хардненного бинаря: L1 PASS (getMe/send/edit/delete/document/getUpdates), L2/L5/L7 PASS (initConnection layer=236, handshake, getState, differenceEmpty).
- Скрипты: scripts/build-obfuscated.sh (GOGC=10 GOMEMLIMIT=700MiB — иначе OOM на botapi), scripts/check-obfuscated.sh (замеры+строки), scripts/test-essential.sh (гейт).

## arch-v2 — unified zero-codegen MTProto 2.0 architecture & live -404 closure (2026-12-10)

- Объединены наработки zero-codegen `arch-v2` (встроенные `.tl`, `tlpack`, `views`, `BuildAny`/`InvokeAny`, публичный bootstrap/DC resolver, transfer lanes) и MTProto 2.0 / continuous stream / codec-hardening / `api.ObjectClient` на ветке `arch-v2`.
- **Закрыт корневой дефект транспортного `-404` на продакшн DC Telegram (`core/mtproto.go`)**:
  - `SealInPlace` формировал случайный padding в диапазоне `[12, 1024]`, попадая в `padding == 1024` с вероятностью `1/64` (~1.56%/пакет). Постфрейминговая диагностика (`DiagSnapshot`) поймала точный кадр на DC2 (`plain=48`, `cipher=1096` → `padding=1024`), после которого DC через 1 RTT возвращал `transport status -404`.
  - Исходящий padding ограничен `[12, 256]` (выравнивание по 16 байт, как в официальных клиентах Telegram); приём по-прежнему допускает `[12, 1024]`. Добавлен регрессионный тест `TestMTProtoSealInPlacePaddingBounds`.
- **Ключевые архитектурные изменения**:
  - `internal/bootstrap`: удалён legacy MTProto 1.0 (`legacy.go`), внедрён MTProto 2.0 `packetBox`, непрерывный `Stream` (до 128 параллельных RPC, writer-side control barrier перед шифрованием и аллокацией `msg_id`/`seq_no`, батчинг `msgs_ack` до 64, min-heap replay window 4096, `sentIDRing` для коррекции часов, `DiagSnapshot`, race-safe `wsConn`).
  - `schema`/`tl`/`tlpack`: транзакционный `FetchCandidate` (валидация + компиляция до записи в кэш), `schema.Loader`, строгая валидация флагов/дубликатов, универсальные `!X`-результаты, безопасный `BuildAny` (точный `int64` через `int64`/десятичные строки/`json.Number`, отказ от небезопасных `float64` вне `±(2^53-1)` и циклов).
  - `client`/`api`/`views`: атомарный неизменяемый `SchemaSnapshot`, single-copy `ObjectResult`, вызов `OnUpdate` строго вне блокировки соединения, generation-based параллельный `Managed`, `api.ObjectClient`.
  - `client/transfer.go`: потоковый `TurboUpload` без неограниченного `io.ReadAll`, валидация размеров частей и лимита `MaxParts`, раздельные `ConnectionsPerDC`/`InFlightPerConnection`, полная CDN-ветка (`CTRCDN` AES-256-CTR + `VerifyCDNPart` SHA-256 + `cdnFileReuploadNeeded` + `getCdnFileHashes`, `ErrCDNHashMismatch`).
- **Живая проверка на продакшн Telegram DC2 (с `-race`, бот-сессия, временный стенд удалён)**:
  - `schema.Resolve(ModeTrack)`: Layer 237 (`decls=2756`, 0 предупреждений) — PASS.
  - DH-хендшейк MTProto 2.0 DC2, single-flight, continuous single-flight — PASS.
  - Continuous multiplexed soak: 30 раундов × 6 параллельных RPC + 10 ping = **489 кадров за 8.68 с** — **0 ошибок `-404`, 0 гонок**.
  - `Managed` 8-way параллельный RPC — PASS (79 ms).
  - Multiplexed `TurboUpload` (2×2, 1 MiB) — PASS (338 ms, 2.96 MiB/s).
  - WebSocket `/apiws` DC2 MTProto 2.0 continuous 4-way параллельный RPC + ping — PASS.

## ЦЕЛЬ (постоянная, 2026-12-10, владелец)

Либа = укреплённый форпост Telegram: даже при CVE/вредоносном сервере атакующий
обязан реверсить код — мы выигрываем драгоценное время. Подробности: docs/GOAL.md.
Текущий заказ: (1) обфускация СНАЧАЛА и полностью; (2) вырезать мусор, тесты
только в workflow, аудит именно нужных тестов; (3) готовность к релизу; писать
промпт продолжения. Пушить немедленно после каждого шага.


## Этап 7 завершён (2026-12-10)

tests-archive: ветка с 148 файлами (все тесты + core/testdata + runtime/testdata
+ RESTORE.md + manifest), восстановление проверено на чистом клоне (vet+тесты
зелёные). restore-tests.sh/strip-tests.sh в scripts/, ci.yml накладывает архив
после checkout во всех джобах. arch-v2 без тестов: build+vet чисто (f3f732b).
Также: req.go догнал gitignore-ловушку (0a269ba). ARCHITECTURE-V2.md — таблица
до/после + crypto agility/turbo/пост-квант/обфускация; docs/MIGRATION.md.

HEAD: GTG arch-v2 f3f732b (после docs-коммита), GTG-bench 62696cb, ветка
tests-archive 4e400cb. Далее: финальный отчёт владельцу и СТОП до указаний
про main/теги.


## Этапы 5-6 завершены (2026-12-10)

Этап 5: сгенерированный код удалён (internal/tlgen types+registry 166k строк,
telegram/typed+tltyped, client/{as,typed,invoke}); gtg-live на ручные tl.Dynamic
(req.go), фасад gtg.go на ObjectInvoker+tlpack, bootstrap на snake_case имена;
реестр схемы строится из schema/testdata/*.tl (schema/builtin.go) + rpc_result/
msg_container вручную, слой из «// LAYER 237». Проверки: build/vet чисто, тесты и
race зелёные, кросс-сборка 6/6, память cold build -p 1 792.6 МиБ (было 902.6).
Коммит 2f16d41; botapi/catalog_generated.go — вне объёма (оговорено владельцу).

Этап 6: schema-update.yml manual-only; GTG-bench пинит GTG v0.0.0-20261210113142-
ab6042740f71 (tidy+verify, версия GTG в отчётах/kernels.json через build info);
scan-traces.sh ноль находок + denylist garble-конфигов; коллизия доков устранена
(ab60427). HEAD: GTG 25a4b81, GTG-bench 62696cb.

Далее — этап 7: tests-archive (тесты+фикстуры+README) отдельной веткой,
restore-tests.sh + strip-tests.sh, ci.yml накладывает архив, ARCHITECTURE-V2.md
(таблица до/после + crypto agility/turbo/пост-квант/обфускация), MIGRATION.md,
финальный отчёт ≤900 симв → СТОП.


## next-r8 — padded intermediate fix, crash recovery, A1/A2/A3 (2026-12-08)

- Фикс padded intermediate (RandomizedIntermediate, тег 0xdddddddd): чтение
  отбрасывает (len % 4) последних байт кадра; запись padding 0–3 байта
  (было до 15). Plain Intermediate с несовпадающей длиной теперь отклоняется
  ErrTransport вместо тихого съедания хвостового байта. Кадры
  с 0x80000000 (quick-acks) не тронуты. Фиксировано в 1ead3f6.
  Живое подтверждение (mtg EE :3124, getUsers): 607ms err=nil, items ok=true len=1.
- Авария песочницы 2026-12-08 (juicefs /home/user, «Transport endpoint is
  not connected», дважды): сборка git bundle не успела; работа спасена через
  клон next-r7 в /tmp и повторное применение документированного фикса;
  после восстановления снепшота локальный HEAD 1ead3f6 (весь стек EE/FakeTLS)
  ушёл в origin/next-r8 принудительно (--force-with-lease, remote был
  1da544d — подмножество, терялось ничего). Порядок восстановления:
  clone next-r7 → wip apply → push (1da544d) → restore → push 1ead3f6.
- A1 DONE (71dd10d): юнит-тесты транспорта (все pad 0–3 в обе стороны,
  obfuscated + plain, регрессии aligned-кадров Abridged/Intermediate,
  oversize/zero/max length, quick-ack passthrough, end-to-end obfuscation
  round trip 128 итераций) + FuzzPaddedIntermediateRead 60s — 0 падений
  (30,821 execs, 3 corpus additions). Тесты проходят на финальном дереве.
- A2 (прямой путь, живой, свежий bot-vault): L1 PASS (send/edit/delete/
  sendDocument/download+sha256/getUpdates), L2 PASS (новая auth key dc2,
  req_pq=1), L5 PASS (восстановление без хендшейка), L7 PASS (pts=5091,
  differenceEmpty). U1 FAIL — импортированная Telethon-сессия отозвана на
  стороне сервера (Telethon: UNAUTHORIZED; AuthRestartError в r8-u2-логах):
  внешняя причина, не баг GTG. Нужен свежий StringSession от владельца.
- A3 DONE: отладочные выводы GTG_PROXY_DEBUG отсутствуют в дереве
  (grep чист); временные пробники cmd/probestage, cmd/sessionfmt,
  cmd/sessionimport, cmd/verifyuser, cmd/authcheck удалены.
- B1/X1 (MTProxy, :31211): конфиг переписан на DC-адреса mtg essentials
  (upstreams теперь устанавливают соединения, crypto_flags=2); но клиент
  не получает ответа на init — MTProxy закрывает соединение: «no complete
  packet received within the initial deadline» (воспроизведено Telethon и
  сырым зондом) — MTProxy в этой песочнице не отвечает ни на один
  обфусцированный клиент; причина не в GTG. X2 (dd)/X3 (ee) не запущены:
  бинарь mtg потерян со смонтированным /home/user (go/bin/mtg),
  MTProxy dd отклоняет -S dd<hex>; понадобится восстановление /home/user
  либо повторная установка mtg.
- B2 (WebSocket): wss://pluto/venus/aurora.web.telegram.org/apiws принимают
  субпротокол binary (kws1=pluto, kws2=venus, kws3=aurora); рукопожатие OK,
  сервер закрывает соединение на не-MTProto кадры (проверено ping) —
  поведение соответствует спецификации (MTProto-over-WS не реализован в GTG).
- EE/FakeTLS стек целиком восстановлен в origin/next-r8 (1ead3f6):
  DialProxy, FakeTLS, obfuscation v2 keys, decryptReader, padded frames.
- dist/ НЕ пересобран (сборка wedges FS; отложено до стабильной песочницы).
- A5 PASS (прежнее состояние). A6 BLOCKED (тег v0.2.0 — те же блокеры:
  живой вход и proxy-матрица).


## next-r7 регрессионный живой прогон + forum/basic group (2026-12-05)

- Re-run живых шагов (bot-vault): L1 PASS 8/8, L2 PASS 11/11 (dc2, req_pq=0,
  importBotAuthorization), L5 PASS, L7 PASS (differenceEmpty), L12 PASS
  (12MiB и 60MiB, sha256 совпал, 24/120 частей), U1 PASS 6/6 (dc5, без
  хендшейка).
- Basic group «GTG Test Group»: владелец вступил по ссылке; живой
  MTProto send/edit/delete от user-сессии PASS (сообщение 180 создано →
  отредактировано → удалено revoke; scratch-сообщения вычищены).
- Forum закрыт: создана форум-мегагруппа «GTG Test Forum»; топики «Общий»
  (top_msg_id=2) и «Релизы» (top_msg_id=3); сообщение внутри топика
  (msg_id=4); `messages.getForumTopics` → 3 топика; бот @gtg_live_r8_check_bot
  назначен админом (post/edit/delete). Invite-ссылка отправлена владельцу.
- Новый бот: Bot API getMe PASS и sendMessage владельцу PASS.
- U2 live: владелец отказался от QR/кодов («их нельзя открыть … мне не
  ккода») — дальнейшие попытки логина по коду/ссылке НЕ выполняются;
  signIn остаётся «не проверено живьём» (по решению владельца).
- Временная диагностика cmd/userops удалена; репозиторий чист,
  cmd/gtg-live без изменений (dist актуален).
- Пуш разрешён владельцем на сегодня (временный токен).

## next-r7 user-session warmup (2026-12-05, по прямому запросу владельца)

- Пуш next-r7 выполнен по явному разрешению владельца: `e8e32b2..e4bd285`,
  без force, временный askpass удалён сразу после операции.
- Прогрев аккаунта логина (939 действий владелец одоборил в чате):
  2 сообщения владельцу, созданы basic group «GTG Test Group», megagroup
  «GTG Test Megagroup», broadcast-канал «GTG Test Channel», по 1 сообщению
  в каждом, имя аккаунта изменено. Владельца в группы добавить не удалось:
  privacy «кто может добавлять в группы» (missingInvitee) — ссылки-приглашения
  отправлены владельцу в ЛС; настройки приватности владельца не трогали.
- Бот `@gtg_live_r8_check_bot` создан через BotFather (живая сессия),
  Bot API getMe PASS, токен сохранён вне репо (`~/.gtg/gtg-live-bot.token`,
  mode600), бот назначен админом (post/edit/delete) в мегагруппе и канале.
  Токен в исходники/доки/коммиты не попадает.
- Временная диагностика cmd/userops удалена; репозиторий чист.

## next-r7 A8-r8 + U2 — полная fuzz-кампания и итог живого логина (2026-12-05)

- A8 закрыта: полная fuzz-кампания r8 — 11 таргетов × 2м, 0 падений,
  всего ≈1.19×10⁹ execs (`evidence/r8-fuzz-*.log`): core (IGE, IGEVariedBatch,
  MTProtoBatch, GCM), runtime (DecodeBotUpdate, DecodeMTProtoMessage),
  tl (DynamicDecode, FullGeneratedDynamicDecode с fullfuzz), vault (Open,
  DecodePortable), tlgen (RenderTrimmedSchema). L7-проверка: `go test -p 1 ./...`
  зелёное до и после прогона.
- U2 live — итог: Phase1 LIVE PASS (sendCode dc5, тип `auth.sentCodeTypeApp`,
  код доставлен в сервис-чат за ~1s, стабильно читается диалогами аккаунта);
  Phase2 — сервер стабильно отвергает `auth.signIn` ответом `RPC 400
  PHONE_CODE_EXPIRED` (3/3, код age≤2s, параметры проверены тестом, resume-DC
  по pending.DCID — на месте). QR-вариант `-login-qr` (exportLoginToken,
  4м-окно, migrate-to-DC) дважды отправлен владельцу — вход в окне не
  подтверждён. Вход пользователя остаётся «не проверено живьём»
  (допустимо по критериям) — доказательства, причина и статус зафиксированы
  в `docs/LIVE.md`, `docs/KNOWN-ISSUES.md#8`, README; фейковое покрытие
  сохранено. `cmd/readcode`/`cmd/checkauth`/`cmd/showpending`
  (временные диагностики) удалены.
- Вторую живую сессию сервером не получаем до подтверждения владельца по
  tg://login-ссылке; импортированная StringSession (U1 6/6) остаётся рабочей.
- Остаток: пуш (ждём GITHUB_TOKEN/владельца), basic group (ответ владельца),
  тег v0.2.0 — НЕ ставить (блокеры прежние).

## next-r7 stage A9 — StringSession, U1 live, login flow (2026-12-07)

- Пуш-блокер доказан: `GIT_TERMINAL_PROMPT=0 git push origin next-r7` →
  `fatal: could not read Username` (нет GITHUB_TOKEN в песочнице). Локально
  next-r7 = `5830f3a` (remote был `e8e32b2`, лок был ahead) — допуш должен
  сделать владелец или дать токен. Сила-push не применялся.
- A9a LIVE PASS: импорт нативного Telethon StringSession
  (`session.ParseTelethon`/`ImportTelethon`, prefix '1', DC5, authkey 256) в
  `~/.gtg/user-vault.bin`; шаг **U1 6/6**: connect (delta=0), getSelf
  (dynamic Invoke), getConfig (dc_options=19), persist pts/date/salt,
  reconnect (delta=0), difference (`updates.differenceEmpty`).
- A9b: login flow реализован — `client/login.go` (`SendCode`, `SignIn`,
  `CheckPassword` через dynamic Invoke; `IsPasswordNeeded`,
  `IsSessionInvalid`), SRP на `core.BuildSRPProof` (вектор уже в
  `TestSRPVector`), `session.PendingLogin` (resume), флаги
  `-login-phone/-login-code/-login-password/-login-vault`, шаг U2 в
  `cmd/gtg-live`. НОВАЯ сессия — только в login-vault (default
  `~/.gtg/login-vault.bin`), существующие vault-файлы не трогаются.
- Тесты (все PASS): `client.TestLoginFlowFake` (sendCode/signIn; 2FA —
  неверный пароль отклонён, верный принят с серверной проверкой M1;
  CODE_INVALID; SESSION_REVOKED классифицирован), `session.
  TestPendingLoginRoundTrip`, `session.TestNewLoginVaultLeavesOldVaultUntouched`.
  `go test ./...` целиком PASS; gofmt/vet чисто.
- Доки §13: созданы `docs/SCHEMA.md` (источники commit/SHA-256/layer,
  пайплайн, таблица аудита хардкода §8) и `docs/ARCHITECTURE.md`; LIVE.md —
  секция A9 + матрица чатов §11; KNOWN-ISSUES #7 (forum/basic group) и
  #8 (живой login ждёт номер/код владельца — запрос отправлен).
- §14 закрыт: race PASS, GOARCH=386 PASS, examples EXIT=0, fuzz-smoke
  PASS (FuzzParse 3.06M + FuzzDynamicDecode 3.45M, evidence/r7c-fuzz-*.log),
  dist пересобран, HEAD `79a9505`. Архив
  `handoff/gtg-handoff-r7c.tar.gz` (198246007 Б, sha256
  `2523e6084f6a55ba2a2c4e411c40828b65e1d35424a81f55200ca00ba138bee2`):
  GTG.bundle (все локальные ветки) + GTG-bench.bundle + dist/ + HANDOFF.md
  + SHA256SUMS + verify.sh; verify OK, секрет-скан чист; доставлен через
  MTProto `-send-file` в приват владельца — **msg 2028**.
- §15: отчёт из 17 пунктов доставлен владельцу (deliver.sh, 885 симв.) +
  полная версия следующим сообщением.
- Примечание: бандл в архиве r7c соответствует `79a9505`; поверх него в
  репозитории лежат только docs-коммиты этой записи (для пуша владельцу —
  fetch бандла, затем push из актуального репозитория; force не нужен).
- D1 (динамический Invoke live) закрыт U1: getSelf/getState/getDifference —
  всё через имя метода и SetSchema, без typed-обёрток.
- Остаток/блокеры: живой U2 (ждём номер+код от владельца), пуш (ждём
  токен/владельца), basic group (запрос владельцу отправлен), полная
  fuzz-кампания (release-blocker, A8).


## next-r7 stage r7b — регрессии vault/цели, живые повторы, soak30, очистка (2026-12-07)

- Пуш сверен: GTG next-r7 `e8e32b2` = remote, GTG-bench `ef6b356` = remote.
- Регрессии (KNOWN-ISSUES #5, #6; коммиты `7928ec6`, `647a5c1`):
  1. `session.UpdateFile` — чтение-изменение-запись под одним файловым локом,
     атомарная запись temp+rename, отсутствующий файл создаётся; `saveVaultAccount`
     и ресид L2 идут через него — пиры/Updates/сессия переживают любой шаг и
     параллельные записи. Тесты: TestSaveVaultAccountPreservesFields,
     TestSaveVaultAccountSequentialStepsKeepState,
     TestSaveVaultAccountParallelWritesKeepData, TestUpdateFileCreatesMissingVault,
     TestUpdateFileParallelPutKeepsAllAccounts.
  2. `resolveSendTarget` — send-file по умолчанию ТОЛЬКО в приватный чат владельца;
     группа/канал исключительно с `--chat-type group|channel` + `--confirm-chat`;
     пир вне vault — явная ошибка, fallback убран; конструктор по Kind
     (`inputPeerFor`), отчёт по `extractMTMessageFor`. Тест TestResolveSendTarget
     (private/group/channel/неизвестный/пустой/неверный тип — 14 кейсов).
  3. CI: job `cross` — linux amd64/arm64/**386**, windows amd64/arm64,
     CGO_ENABLED=0; GOARCH=386 закреплён в проверках (локально =0).
  4. botapi `WithRetry(3, 60s)` — `retry_after` >10s больше не роняет шаг (429 на L13).
- Живо r7b: **S1 PASS** (mode=track layer=236 builtin=233 decls=2729 crc=0.769
  tdlib=234 added=78 removed=6 changed=21); **L4 PASS** в привате, группе и канале
  (delete: messages.deleteMessages / channels.deleteMessages по типу чата);
  **L13 PASS 27/27** канал; **L11 soak 30m PASS** группа (soak-events bot=7 mt=47
  dups=0 history=24 breaks=2; soak-memory goroutines 1->2 heap 0->4MiB;
  evidence/r7b-soak30.log); **fuzz-smoke PASS** FuzzParse 1.32M + FuzzDynamicDecode
  1.34M execs (evidence/r7b-fuzz-smoke.log).
- Очистка тестовых сообщений (cmd/mtclean: перебор id через channels.getMessages,
  атрибуция out/from_id, channels.deleteMessages батчами по100 с FLOOD_WAIT-retry):
  канал **75**, группа **104**, всего **179**; повторный скан обоих чатов — **0
  остаток**. Чтение истории боту недоступно (messages.getHistory/search —
  BOT_METHOD_INVALID) — поэтому перебором по своему чату.
- A8: частично — smoke 60s×2 PASS; полная fuzz-кампания остаётся release-blocker'ом.
- B6: закрыт (soak30m PASS). C4: лёгкий handoff (bundle обеих веток, HANDOFF.md,
  SHA256SUMS, verify.sh, dist/) уходит одним файлом через MTProto — размер >45 МиБ,
  поэтому `-send-file` в приватный чат владельца.

## next-r7: доставка архива репо одним файлом + фиксы vault/пиров (2026-12-07)

- Архив обоих репо отправлен владельцу ОДНИМ файлом через MTProto
  (`gtg-live -send-file`, 321 части × 512 КиБ, ~1m12s): `gtg-repos-r7a2.tar.gz`
  (168 077 819 Б), SHA-256 `1565151d9a2d5f491d1897f8354ea0e6a43941496885b03ff63fa7415f810021`,
  содержимое: GTG @ `67dfdef` + GTG-bench @ `ef6b356` (.git включён, worktree чист,
  fsck OK). Проверка сервером: `messages.getMessages` → id=1940, peerUser(owner),
  media=document.
- Диагностика и фиксы (`92b718f`):
  1. **L2 затирал vault целиком** (пересобирал Account с нуля) — терялись Peers и
     Updates; после L2 targetPeer падал в fallback на единственный уцелевший пир,
     и `-send-file` молча уходил в группу (в группе лежат прежние копии архива —
     тестовые, можно удалить). L2 теперь мержит сессионные поля в загруженный аккаунт.
  2. `runSendFile` использовал жёсткий `inputPeerUser` — для канала/группы нужен
     свой конструктор; заменено на `inputPeerFor(peer)`. Ответ парсится
     `extractMTMessageFor(peer)` — отчёт называет реальный чат.
  3. Восстановлены пиры vault (канал <channel-id>, user <owner-id>, группа <group-id>; реальные id убраны).
- Побочный фикс (`ef76c46`): `client/invoke.go` — сравнение с `math.MaxUint32`
  через `int64(value)` (сборка GOARCH=386 падала: untyped constant overflow).
- Валидация после фиксов: vet/test/race = 0, gofmt чист, 4 кросс-сборки (linux amd64/arm64,
  windows, 386) = 0, `scripts/check-examples.sh` = 0.

## next-r7 stage A7/B — живые канал и группа, L13 (2026-12-07)

- Владелец дал рабочие цели: публичный канал @Hotaru_gift_id (Bot API id
  канал и супергруппу (реальные id убраны);
  в канале — только тесты, картинки генерируются локально (чёрный квадрат,
  media/ под /home/user/gtg/media: jpg/gif/webp/mp4/mp3/ogg/videonote).
- gtg-live: inputPeerFor по Kind (user/chat/channel), targetPeer по GTG_CHAT_ID
  (сначала не-user пир, иначе owner), chatRawID (-100…→raw), L3 извлекает
  conversationPeer из difference.chats (updateNewChannelMessage тоже), пиров
  сохраняет через upsertPeers (не затирает чужие), фолбэк-сбор conv-пира без
  ответа владельца; deleteMessage: канал → channels.deleteMessages (иначе
  messages.deleteMessages даёт MESSAGE_DELETE_FORBIDDEN); entitiesKind для
  эхо-адаптера; runSendFile читает GTG_CHAT_ID.
- botapi: encode теперь умеет вложенные Upload (attach://N + multipart-части
  с именем N) — sendMediaGroup с файлами работает.
- runtime: pollToTL добавлен обязательный hash:long (encode падал ErrCodec);
  ForwardMessagesRequest/GetMessagesRequest кладут int32(id) (Vector<int>).
- L13 (новый шаг) — исходящая матрица: Bot API 20 видов (text-format, photo,
  spoiler, document, animation, sticker, voice, audio, video, video-note, poll,
  contact, location, live-location, venue, dice, album, reply, forward, copy)
  + MTProto 7 (text с flood-retry, photo, poll, contact, location, dice,
  forward) — 27/27 PASS в канале.
- Живо: S1/L1/L2/L5/L6/L7/L8/L12/L13 PASS; L3 PASS дважды (owner ответил,
  user+channel-пиры в vault; финальный прогон — conv-harvest, peer PASS);
  L4 PASS (send/edit/delete) в группе и канале; L9 PASS дважды живьём
  (botapi=2 mtproto=4), поздние окна — FAIL без ввода владельца; фикс L9:
  живой re-seed getState (старый pts из vault давал эхо бэклога) + note
  ошибок api-эхо. L11 soak 5m в группе PASS (bot=78 mt=71 dups=0,
  breaks=2). L10 (входная матрица 16 видов) в r7 не перегонялся — r6 PASS.
- Валидация: vet/test/test -race ./... =0 (22 пакета), CGO_ENABLED=0
  linux/windows amd64+arm64 =0, check-examples =0, секрет-скан чист.
  Коммиты: 035683f (канал/группа), 5883a17 (L13+фиксы).
  Evidence: evidence/r7-final.log, evidence/r7-a6-fuzz-smoke.log.

## next-r7 stage A6 — тесты: соседние слои, откат, завтрашний метод (2026-12-06)

- testdata: сохранённые соседние схемы desktop_api_layer236.tl (настоящая tdesktop,
  LAYER 236) и desktop_api_layer237.tl (завтрашняя фикстура: новый конструктор
  futureWidget, новый метод messages.sendFuture, новое поле в account.updateStatus,
  LAYER 237) + desktop_mtproto.tl. Файлы схем — данные из tdesktop (GPLv3, разрешено).
- schema/layer_swap_test.go: Adopt 236 → живая смена на 237 → откат-триггеры
  (слой ниже builtin без allow-lower → отклонён, активный слой не меняется;
  порча api.tl/mtproto.tl → отклонён; бандл >16 МиБ → отклонён до парсинга —
  новый размерный чек в Validate). Детерминизм BuildSchema (DeepEqual).
- client/tomorrow_test.go: клиент строит запрос messages.sendFuture по имени из
  принятой схемы 237, wire-фейк декодирует (FakeServer.SetSchema — новый метод
  internal/bootstrap), ответ futureConfig читается по имени (Get), старая схема
  236 отдаёт unknown-конструктор с cid и сырыми байтами.
- internal/bootstrap/fake.go: SetSchema/requestSchema — декод запросов по схеме теста.
- fuzz-smoke 50с: FuzzParse 1.9M execs, FuzzDynamicDecode 2.0M execs — оба PASS
  (evidence/r7-a6-fuzz-smoke.log). go test ./... =0, go test -race ./... =0 (22 пакета).
  Коммиты: 9dd6d13 (тесты), 831f05f (Restore — доделка A5).

## next-r7 stage A3-A5 — рантайм-реестр, Invoke, CLI и шаги gtg-live (2026-12-06)

- A3: client/schema_slot.go — атомарный слот схемы+слоя (SetSchema/ActiveSchema/ActiveLayer),
  initialize сбрасывается → следующий initConnection шлёт invokeWithLayer с новым слоем;
  Managed.SetSchema прокидывает схему на текущий и будущие сессии. decodeResult при
  неизвестном конструкторе больше не падает: возвращает динамический объект с маркером,
  cid и сырыми байтами. schema/merge.go — слияние принятой схемы с генерируемой
  (кэш побеждает по имени, вайр-объявления вида rpc_result/msg_container из встроенного
  сохраняются — в mtproto.tl tdesktop они закомментированы «parsed manually»),
  детерминированная сортировка. Runtime события: Message.Attrs + Get(name)/Sender()
  (runtime/lazy.go), MTProto-декодер кладёт исходные поля, Bot — JSON-объект.
- A4: client/invoke.go — Client.Invoke(ctx, "messages.sendMessage", Params{...}):
  сборка по имени, неизвестные методы/поля, отсутствующие обязательные, типы (int/long/
  double/string/bytes/int128/int256/Bool/true/векторы/вложенные объекты с проверкой
  результата), нормализация (JSON float64→int, bool→Bool, map с "_"→Dynamic, срезы→[]any);
  Result.Get("a.b.0") по точному пути; client/as.go — регистр конвертеров + As[T]
  (зарегистрированы message/user/chat/channel/updates). Managed.Invoke тоже есть.
- A5: cmd/gtg schema fetch|diff|verify|use (кэш ~/.gtg/schema-cache рядом с vault;
  fetch откатывает кэш на прежнее состояние при отвергнутой валидации; diff — layer,
  added/removed/changed против встроенного; verify — полный отчёт; use — файл mode).
  schema/mode_file.go (ReadMode/WriteMode/ModeFromDirOr, default pinned).
  gtg-live: шаг S1 (fetch/validate/diff, PASS 468ms: layer=236 builtin=233 decls=2729
  crc=0.769 tdlib=234 added=78 removed=6 changed=21), флаг -schema, L2 применяет
  схему через applySchemaToClient и пишет реальный слой в invokeWithLayer-деталь.
  check-examples EXIT=0. Коммиты: a8deba0 (A3/A4), 8e24dce (A5).

## next-r7 stage A0-A2 — конспект, загрузчик tdesktop, валидация и режимы (2026-12-06)

- A0: изучены 5 вопросов о схеме у референс-фреймворка (только схемные разделы), конспект в
  private/reference-notes/SPEC.md (вне репо, в архивы не входит); исходники закрыты.
- A1: schema/desktop.go — загрузка api.tl+mtproto.tl с tdesktop dev (raw + зеркало jsDelivr,
  If-None-Match/304, лимит 8 МиБ, таймауты, атомарный кэш meta.json рядом с вызывающим
  каталогом: слой `// LAYER N`, время, SHA-256, источник primary/mirror, коммит GitHub
  best-effort, ETag). Тесты: roundtrip+304, зеркало, переразмер, нет слоя, порча кэша.
  Живой прогон: слой=236, commit=69d6e8ce…, api 308803 B, primary PASS. Коммит 1104377.
- A2: schema/canonical.go — каноничная форма TL-объявления (Vector<…>→`Vector X`, [X]→`Vector X`,
  флаги, `{…}`) и пересчёт CRC32 против явного id; официальная схема даёт ~0.77 (исторический
  дрейф id у ~23% объявлений — проверка пороговая, default ≥0.70, плюс жёсткие лимиты через
  tl.Build на дубликаты). schema/validate.go — режимы pinned/track/offline (ParseMode),
  проверки: парсинг обоих файлов, число объявлений [1000,20000], слой ≥ встроенного
  (понижение только AllowLower с предупреждением), сверка слоя TDLib (Version.h, сбой —
  warning, слой < builtin — fail), отчёт Report. schema/runtime.go — Runtime с атомарным
  указателем: Adopt/AdoptValidated/ResetToBuiltin, откат = не заменять + LastError.
  tlparse: закомментированные объявления больше не парсятся (в mtproto.tl tdesktop есть
  легаси-строки вида //name#id … — ломали Build дубликатом help.configSimple).
  Живой прогон (tags=integration, GTG_LIVE=1): layer=236 builtin=233 tdlib=234 decls=2729
  ctors=1820 methods=909 crc=0.769 PASS. Коммит 784c963.

## next-r6 stage A1-A5 — все типы сообщений (2026-12-06)

- Корневая диагностика (см. docs/KNOWN-ISSUES.md #1): стикер/GIF терялись в трёх местах —
  MTProto-декодер игнорировал `media`, Bot-декодер читал только text/caption/document,
  эхо фильтровалось по непустому Text. Исправлено на уровне модели, а не симптома.
- Единая модель: `runtime.Message.Kind` + `Media` + аксессоры (Photo/Sticker/Animation/
  Voice/VideoNote/Audio/Document/Location/Venue/Contact/Poll/Dice/Game/Story/WebPage),
  Reply/Forward/GroupedID/HasSpoiler/Silent/Outgoing, `KindUnknown` с сырыми данными.
- Фильтры `runtime/filters` на каждый вид + Media/Forwarded/Reply/Service.
- botapi: генератор типизирует поля объектов (Photo *[]PhotoSize, Sticker *Sticker, …),
  перегенерация catalog_generated.go.
- Эхо: examples/echo-bot (copyMessage→forward→text), gtg-live L9 (MTProto InputMedia/
  sendMedia/sendMultiMedia/forwardMessages + FILE_REFERENCE_EXPIRED re-read, альбомы).
- A5: TestBotMediaMatrix, TestMTProtoMediaMatrix, TestMediaWireMatrix (wire-фейк),
  TestBotEchoMatrix, fuzz-smoke 56s PASS, -race PASS.


## next-r5 stage 6 — live L3/L4/L7/L8/L9 + close

- Final live suite with final code: `-steps L3,L4,L7,L8,L9` → all PASS, EXIT=0 (evidence/L-final.log); earlier L1 8/8, L2, L5, L6 PASS.
- Fixes landed: `updateShortSentMessage` for send results; `updates/telegram.go` wraps `difference.new_messages` into `updateNewMessage` (private messages were invisible to the engine); L3 state seeding from vault (no getState before getDifference); L9 seeds the updates snapshot (avoids PERSISTENT_TIMESTAMP_EMPTY); own prompts filtered by botMeID; vault Peers replaced as a whole.
- P1-P5 complete (README five-minute recipe, examples verified, gtg-live L1-L9, dist binaries, docs refresh). Remaining documented non-live limits: phone/2FA login, Telethon StringSession import, MTProxy dd/ee, WebSocket.

## next-r5 stage 4 — resilience (A2/A3 fake wire + live L5/L6)

- Added `internal/bootstrap/fake.go`: unified wire-level fake MTProto server over TCP/Intermediate — full client-side handshake against a real RSA-2048 key and RFC 3526 group-14 prime (DH secret, g_a/g_b, encrypted phase with legacy box), fault modes (bad_server_salt, bad_msg_notification, gzip_packed, FLOOD_WAIT, container, new_session_created, duplicate/reorder), `SetSalt`/`SetHandler`/`Push`/`DropClients`, `Requests`/`Acks` counters.
- `bootstrap.CreateAuthKeyWithKeys` seam for tests; `bootstrap.HandshakeCount()` for req_pq evidence.
- Exchange hardening: per-packet `msgs_ack` (encoded as int64 vector), ack written only after `acceptService` updates the salt (live fix: otherwise the ack goes out with the stale salt and the server answers a second bad_server_salt), resend only when `bad_msg_id` equals the current request id, gzip_packed unwrapping in `unpackMessages`, `bad_msg_notification`/`new_session_created` handling, service-frame tests updated for ack draining on `net.Pipe`.
- `client`: `Disconnect`, `SessionState`, `KeepAlive` (returns `ctx.Err()` when the context expires mid-ping); `Managed.migrate` clones the resolved config before clearing the current one (fixes zeroed AuthKey when a resolver returns the input config).
- A2 end-to-end fake test: handshake -> managed -> authorizeBot/config/getUsers -> `updates.getDifference` delivering `updateNewMessage` into the runtime router (`NewMTProtoAdapter`+`NewRouter`+`Run`) -> send/edit/delete -> `DropClients` reconnect -> vault `SaveFile`/`Load` -> `ConfigFromAccount` -> `Dial` -> `Call` with `HandshakeCount` unchanged, goleak clean.
- A3 service-frame subtests: ping/pong, bad_server_salt salt rotation, bad_msg_notification, gzip, container+new_session salt switch, duplicates, msgs_ack counter, FLOOD_WAIT limited by `MaxFloodWait`, disconnect/reconnect, BOT_MIGRATE_2 DC migration with resolver, context cancel, keepalive.
- Live L5 PASS (restore from vault, getUsers without bootstrap, req_pq=0) and L6 PASS (corrupted salt -> bad_server_salt auto-recover, forced disconnect, reconnect req_pq=0 + ping, keepalive 300ms for 1.3s). Details in docs/LIVE.md.
- Continue from: L3 (owner prompt + access_hash into peer cache), L4 (send/edit/delete via MTProto to owner), L7 (getDifference after restart), L8 (10 KiB file upload/download SHA-256), L9 (echo bot one minute both transports), then P1 README five-minute recipe, P3 remaining gtg-live steps + dist binaries, P5 doc refresh, stage close (stage1 evidence, secret scan, commit, handoff archive, deliver).

## next-r5 stage 3 — MTProto L2 live

- `cmd/gtg-live` now implements L2: Bot API getMe comparison, bootstrap (CreateAuthKeyDC against a production entry point) or encrypted-vault restore, client.Dial, initConnection+invokeWithLayer (layer from schema), standalone help.getConfig with DC list parsed from dc_options (no hardcoded DC list), auth.importBotAuthorization with BOT_MIGRATE redial path (re-handshake on the target DC using config DC endpoints), users.getUsers(inputUserSelf) compared to the Bot API getMe id, vault persistence (auth key, DCs, server salt, time offset, user id, layer) under a machine credential derived from the process environment.
- Added `bootstrap.HandshakeCount()` (atomic req_pq counter) for no-handshake restore evidence; `EncryptedSession.Salt()/TimeOffset()` and `client.SessionState()` for persistence.
- Fixed root-level TL vector decoding (`tl.Schema.DecodeExpect` + client RPC result path): previously `users.getUsers` and any Vector-returning RPC failed with `gtg: invalid TL value`. Dynamic path returns `Dynamic{Name: "Vector<...>", Fields["items"]}`. Typed path still decodes vectors only for constructor results (known gap, see notes).
- Fixed `AuthorizeBot` clearing apiHash even on failure (blocked BOT_MIGRATE retries).
- Live L2 PASS twice: fresh run (req_pq=1) and restart restore (req_pq=0), id matched getMe both times. Details in docs/LIVE.md.
- Continue from: stage 4 — resilience: ping/keepalive, reconnect with backoff, bad_server_salt/bad_msg_notification/new_session_created/msgs_ack/containers/gzip_packed/FLOOD_WAIT/DC-migration/context-cancel coverage, unified wire-level fake MTProto, end-to-end A2/A3 tests, live L5 (formal step) and L6 (forced socket drop).

## next-r5 stage 2 — validation + gtg-live L1

- Branched `next-r5` from `next-r4` at `36f6a81f4cd305d1655798a4c431533b01326d5a` (matches expected HEAD). GTG-bench `next-r5` from `ef6b35649eee2fed2dd41a364e0d6051d996f149` (matches expected HEAD), no changes yet.
- Stage 1 serial validation green under Go 1.27.4 toolchain with `GOGC=20`, 2 GiB host: `go build -p 1 ./...`, `go vet -p 1 ./...`, `go test -p 1 ./... -count=1` (44 packages ok), `go test -race -p 1 ./... -count=1`, CGO_ENABLED=0 builds for linux/amd64, linux/arm64, windows/amd64, windows/arm64. Evidence: `evidence/stage1.log` in the handoff workspace.
- Added `cmd/gtg-live`: step runner with PASS/FAIL/SKIP verdicts, timing, secret/chat-id masking, message budget (<=20 per run), 403-continue handling, webhook-conflict detection for getUpdates. Stage 2 implements L1 (Bot API) fully; L2-L9 report SKIP until their stages.
- Live L1 PASS on the disposable test bot (details in docs/LIVE.md): getMe, sendMessage, editMessageText, deleteMessage, sendDocument, getFile+download with SHA-256 match, deleteMessage for the document, getUpdates. One FAIL on run 1 (download used file_id instead of getFile file_path) fixed and re-verified PASS.
- Binaries: `dist/gtg-live-linux-amd64`, `dist/gtg-live-windows-amd64.exe`, delivered to the owner.
- Continue from: stage 3 — MTProto bot path (L2) wired into gtg-live: bootstrap, vault persistence of auth key/salts/time, restore without handshake, initConnection+invokeWithLayer, help.getConfig, DC list from config, auth.importBotAuthorization, BOT_MIGRATE handling, users.getUsers(inputUserSelf) compared against Bot API getMe id.

## next-r4 step 0 validation

- Verified the GTG `next-r2` base at `9e9e326dff3c549e6d1b75ac01f2042037d4a800` and created local `next-r4`. GTG-bench is at its verified `next-r2` base `ef6b35649eee2fed2dd41a364e0d6051d996f149` on local `next-r4`.
- Real baseline inspection confirms the Bot API generator/client, common runtime event/router/FSM, MTProto runtime adapter, eight local examples, partitioned reflect-based typed codec, and allocation-profile history are present. The root `gtg` public API, `client.CallTyped`, live command, and distribution binaries are absent.
- Go 1.27.4 serial validation passed with `GOGC=20`: `go build -p 1 ./...`, `go vet -p 1 ./...`, `go test -p 1 ./... -count=1`, and `go test -race -p 1 ./... -count=1`. Measured peak resident memory was 626164 KiB for the serial build and 692252 KiB for race, below 2 GiB. The host has no `/usr/bin/time`; an isolated Python child-resource measurement was used for the package rows recorded in `docs/CODEC.md`.
- CGO-disabled serial builds passed for Linux amd64/arm64 and Windows amd64/arm64. No live environment values were used.
- Step 1.1 and 1.2 now add the root `gtg` API with context-first functional options and no global state, plus `client.CallTyped` backed by the generated typed registry. The root bot can construct typed authorization, self lookup, and send-message requests; a scripted typed caller verifies the concrete request types. `CallTyped` has local typed encode/decode coverage and shares the established encrypted exchange, initialization, and RPC-error paths. Bootstrap persistence, a wire fake, continuous recovery, edit/delete helpers, and live utility remain next.

## Unified runtime Part 2 completion

- Checkpoints 2a through 2g are complete on local `next-r2`: borrowed shared events, router/middleware, Bot API client, FSM, MTProto adapter, local examples, and fault/concurrency/fuzz coverage.
- Full serial tests, vet, assembly declaration vet, race tests, local examples, and CGO-disabled Linux/Windows amd64/arm64 builds passed on this host. Live execution remains unverified because permitted environment variables were absent.

## Unified runtime checkpoint 2g

- Added malformed-update and webhook failure tests, duplicate suppression coverage, high-concurrency router delivery coverage, lifecycle goleak checks, and an external Bot API update fuzz target.
- A bounded single-worker runtime fuzz run completed without a crash or failure. It is malformed-input regression evidence, not an exhaustive protocol security claim.
- Added an opt-in integration runtime Bot API lifecycle limited to one get-me, send, edit, and delete. No permitted live variables were observed, so it remains unverified live.

## Unified runtime checkpoint 2f

- Added eight self-contained local examples: echo Bot API polling, inline answer, callback answer, file upload, MTProxy stream, synthetic user session, FSM, and webhook.
- Extended the existing CI example check to build and run every example against only local HTTP fakes or existing local protocol primitives.

## Unified runtime checkpoint 2e

- Added an MTProto adapter over the existing context-first caller, `updates` difference engine, and entity cache. Its message, callback, and inline updates are translated into the common runtime model and dispatched through the same router.
- The adapter supports explicit bot authorization when available and plain message send through cached peers. Bot-only callback and inline answer helpers reject MTProto with a clear transport error.

## Unified runtime checkpoint 2d

- Added a concurrent-safe dialogue FSM with explicit Bot API/MTProto chat-user keys, ordered guarded transitions, bounded copied data, lazy timeout reset, memory storage, and vault-backed records.
- Vault-backed records are versioned and are preserved by the existing encrypted vault marshal/file APIs; FSM code neither handles credentials nor starts cleanup goroutines.

## Unified runtime checkpoint 2c

- Added the context-first Bot API runtime client with explicit transport selection, functional options, sequential long polling, webhook handler/server lifecycle, owned offsets, command/callback/inline helpers, and no global state.
- Added HTML and Markdown entity formatting for Bot API send calls. Local HTTP fakes cover polling, callback and inline answers, sending entities, and webhook shutdown.

## Unified runtime checkpoint 2b

- Added a context-first router with deterministic group/priority dispatch and type, text, command, regexp, chat-ID, and user-ID filters.
- Added synchronous logging, panic recovery, timeout, and bounded-concurrency middleware. Router close/cancellation and no-goroutine-leak behavior have local coverage.

## Unified runtime checkpoint 2a

- Added the `runtime` unified borrowed event model with explicit Bot API/MTProto transport identity, messages, callback queries, inline queries, users, chats, files, safe deep copies, and explicit release.
- Bot API decoding validates the external JSON and keeps raw, text, callback-data, and nested-object byte slices borrowed from the supplied input. `docs/RUNTIME.md` defines the synchronous ownership boundary and safe-copy rule.

## Bot API union checkpoint 2.0

- The Part 1 Bot API specification remains pinned to source digest `b967f6fb4d95a5598600361edac304b205c28b5e8d7cf2f0b8fc8cf51456cf30`; it was not refreshed to the separately reviewed newer official page.
- The normalized catalog now adds only eleven reviewed common union pseudo-types. `ReplyMarkup`, `InputMedia`, `ChatMember`, `ReactionType`, `BotCommandScope`, `MenuButton`, `MessageOrigin`, `ChatBoostSource`, `PassportElementError`, `InlineQueryResult`, and `InputMessageContent` decode through generated tagged interfaces and lossless unknown alternatives.
- Parser tests use a compressed frozen official HTML fixture and reject missing/invalid recognized table structures before a fetch can replace `spec.json`. No live variables were present; Bot API `getMe` is an opt-in integration scenario guarded by `GTG_LIVE=1`.


## Release preparation checkpoint

- API stability, security review, unreleased v0.2.0 checklist/changelog, executable local-only example proof, and Linux/Windows/race/fuzz CI configuration are prepared.
- The private timing module is prepared outside this repository. It has no result claim because compilation of its complete reference package exceeded this host's memory/time budget; no timing data is stored here.
- CI fuzzing is a one-minute regression smoke. The ten-minute reduced decoder campaign is recorded separately; unavailable live, full-schema, and missing-surface checks remain explicitly incomplete.

## Next client-layer program

- Active branch: `next`, based on public `v0.1.0` at `545d0b7f8b1ad0e5ccbc28e9f3d12208e833ba13`.
- Scope: advance the pure-Go library toward a verified client layer while preserving `main` and tags unchanged. Work is checkpointed on `next` only.
- Author and committer policy: `i-execute <i_execute@icloud.com>`.
- Current execution host: Linux amd64, Intel Xeon Processor at 2.60 GHz, two visible logical CPUs, KVM virtualization, Go 1.27.4 and Python 3.13.18. This is not the requested Windows Ryzen target. Measurements from this host are recorded as Linux/KVM-only and are not Windows or Zen 4 claims.
- Secrets are environment-only. No credential, chat identity, local path, or secret-derived output belongs in this repository, docs, commits, evidence, or test logs.

## Baseline present before next work

- Pure-Go AES-IGE, GCM wrappers, SHA state, MTProto message-key and packet helpers, key bootstrap components, TL codec and a bounded RPC foundation exist.
- A general encrypted vault exists, but it is not yet a full multi-account client session store with record migration, account activation, atomic file lifecycle, or live restore coverage.
- The schema is pinned and generated, but the generator, dynamic coverage, client transport lifecycle, and live session path must be audited against the next-program requirements.
- The public branch does not claim a production-complete Telegram client. `next` must retain that honesty until live checks prove a bounded path.

## Completed on next

- Baseline unit, vet, assembly-declaration, and race validation passed with `GOGC=20` after constraining compilation memory. The host limitation and its KVM/Intel boundary are recorded above.
- Added the Vault-cell session store in `session`: multiple named accounts, active-cell selection, account/update/peer metadata, AES-256-GCM sealed records, Argon2id password credentials, raw and machine-bound credentials, HKDF record keys, rotation, portable transfer, atomic file replacement, lock-file concurrency fallback, public session-string import/export, tamper tests, fuzz input, race checks, and Linux/Windows cross-compilation checks.
- Added `client.ConfigFromAccount` so a restored Vault cell can construct an encrypted client configuration without exposing a caller-side reconstruction path.
- Corrected `EncryptedSession.Exchange` to retain service frames until the matching `rpc_result` arrives. The previous first-frame return could discard a valid later RPC response after an acknowledgement or other service frame.
- Completed a controlled live bot run without persisting credentials. Bootstrap, encrypted ping, initialization, bot authorization, typed and dynamic config calls, get-me, session marshal/open, restored session use without a second bot login, and a send/edit/delete cycle in the supplied chat passed. `docs/LIVE.md` contains only non-secret results.
- Split vault OS-dependent memory locking and file-lock behavior behind allowed build tags so session and vault paths cross-compile for Linux and Windows targets without cgo.
- Ran `FuzzStoreOpen` for a bounded 30-second single-worker campaign under `GOGC=20`. It completed without a crash, failure, or persisted corpus addition; it is bounded malformed-input evidence, not an exhaustive security proof.

## Crypto checkpoint B

- Added an AES-NI folded IGE decrypt kernel. It carries the next IGE input through the final AES decrypt round, preserves exact in-place behavior, and remains behind the existing pure-Go fallback on systems without AES-NI.
- Differential validation covers caller-buffer and in-place decrypt against `crypto/aes` IGE reference vectors across 16 B through 64 KiB. Kernel benchmark rows report zero allocations.
- Linux/KVM A/B/A/B (`count=20`, `benchstat`) retained the folded decrypt path: 4 KiB 3.598 µs versus 3.671 µs baseline, 64 KiB 57.98 µs versus 59.00 µs, and 1 MiB 932.5 µs versus 949.6 µs.
- The 4096-block continuous-chain ceiling on this Intel/KVM host was 52.20 µs encrypt and 52.38 µs decrypt. IGE caller-buffer encrypt was 52.38 µs and folded decrypt 57.50 µs, approximately 91.1% of the decrypt chain ceiling. The requested 97% target was not reached on this host; no unsupported extrapolation is made.

## Crypto checkpoint C

- `SealBatch` and `OpenBatch` now use the existing four-message varied-key AES path for distinct batches of four or more streams, while smaller, repeated-box, and pure-Go-dispatch cases retain the sequential path. The public API remains zero-allocation after caller buffers and boxes are established.
- Batch Open derives, decrypts, hashes, and constant-time verifies every stream in a native four-message group before it returns any plaintext from that group. A mismatch clears all processed batch output and returns the existing unified rejection error.
- The existing two-worker `MTProtoPool` Open path now clears packet and payload output for all Open streams if any stream fails. This preserves a usable independent-message pipeline without releasing mixed authenticated and rejected results.
- Differential batch tests compare four, six, and eight streams at 16 B and 4 KiB with sequential Seal/Open. Authentication-rejection tests verify batch and pool clearing. `FuzzMTProtoBatch` exercises the new Seal/Open batch path.
- Linux/KVM A/B/A/B count-20 batch measurements are retained with the delivery evidence and a benchstat summary. The host-only four-stream 4 KiB sample showed Seal at 21.30 µs batched versus 30.13 µs sequential, and Open at 21.34 µs versus 31.39 µs, both with zero allocations. The grouping executes four independent AES/IGE streams in the accelerated varied-key kernel; no Zen 4, Windows, or bare-metal conclusion is made.
- SHA-NI remains selected by the existing runtime dispatch for message-key and derivation SHA-256 blocks. No speculative goroutine overlap was retained: it would add synchronization or allocation overhead on the two-vCPU host and was not required by the measured multistream path.

## Dispatch checkpoint D

- `GTG_KERNEL` accepts `purego`, `aesni-reference`, `aesni-folded`, `vaes2`, and `vaes4` on amd64. It is an explicit test and measurement override: automatic selection remains AES-NI-gated and keeps the folded default, while `purego` clears every native dispatch hook.
- `vaes2` is a two-independent-stream varied-key IGE routine. It requires AES, XSAVE, OSXSAVE, AVX, AVX2, VAES, and enabled XMM/YMM XCR0 state. `vaes4` additionally requires AVX-512F and enabled AVX-512 XCR0 state, and runs four independent varied-key streams. An unavailable VAES request keeps the folded AES-NI path rather than issuing an unsupported instruction.
- The vector paths are used only by the public varied-key batch operations. Their AES rounds are lane-packed from independently expanded keys; ordinary single-message IGE retains its existing folded AES-NI path and portable fallback. Two- and four-block same-message IGE decrypt unrolling is not an independent AES chain because plaintext feedback remains serial.
- Forced subprocess tests run a static AES-IGE known-answer vector, AES/reference differential round trips, 4 KiB multi-block varied-key encrypt/decrypt, and in-place destination coverage for each dispatch request. Direct batch tests cover two, four, six, and eight streams, both directions, and zero hot-path allocations. The portable path remains available on every architecture.
- Linux/KVM default-GOGC A/B/A/B count-20 screening at four KiB retained the VAES routines as correct, force-selectable target-specific kernels but did not select either by default. On this constrained Intel VM, two-stream VAES was about 73x to 81x slower than folded AES-NI and four-stream AVX-512 VAES about 134x to 141x slower for the four-stream rows, with zero allocations in both arms. This result is host-specific and makes no Windows, Zen 4, or bare-metal speed claim.
- `core.Kernel` and `core.KernelVariants` expose the selected dispatch identity and available request names through the public `ige` package. The dispatch benchmark covers 16 B, 4 KiB, 64 KiB, and 1 MiB in both directions, and subprocess tests force every available override through a full round trip. `FuzzIGEVariedBatch` covers two, four, six, and eight varied-key streams in both directions; tails retain the checked scalar path.

## Output-overhead checkpoint E

- Fresh allocating output was measured separately from caller-buffer IGE without unsafe runtime hooks or a hidden buffer pool. Linux/KVM A/B/A/B count-20 at 4 KiB measured caller-buffer encrypt at 3.270 µs and fresh allocation at 5.703 µs; at 1 MiB it measured 852.0 µs and 2.392 ms. Caller buffers remained zero allocation; fresh form was exactly one allocation and the body size per operation.
- No allocation-elision change was retained. Reusing a caller-visible allocation or retaining it in a hidden pool would change ownership, lifetime, or zeroization behavior. The public caller-buffer API remains the safe high-throughput form, and benchmark comparisons record allocating and caller-buffer forms separately.

## Current work order

1. Complete varying-key IGE batch selection, dispatch controls, and target-host kernel investigation.
2. Audit schema regeneration and extend transport lifecycle, update handling, and recovery paths with protocol-level tests.
3. Extend GTG-bench kernel reporting, timer verification, and worker-series credibility independently of GTG source.
4. Run fuzz, full-package cross-build, scans, and release packaging after each additional checkpoint.
5. Keep benchmark work in GTG-bench only; do not add external-comparison material to GTG.

## Delivery checkpoint F

- Final Linux validation with Go 1.27.4 and `GOGC=20` passed: single-worker package tests, vet, assembly declaration vet, and race tests. Bounded ten-second fuzz campaigns passed for direct IGE, varied-key IGE batch, and MTProto Seal/Open batch paths.
- CGO-disabled package builds passed for Linux amd64 and arm64 plus Windows amd64 and arm64. These are compile checks only; they do not substitute for Windows execution.
- `git fsck --full`, staged-diff checks, next-branch author/committer checks, and full-history tracked-blob and commit-message scans for prohibited comparison names passed. `main` and tags remained unchanged.
- Final benchmark evidence remains bounded to the Linux Intel KVM host. It is not a claim about Zen 4, Windows, or bare-metal behavior.

## Required verification before any delivery

```text
go test -p 1 ./... -count=1
go vet -p 1 ./...
go vet -asmdecl ./core
GOGC=20 go test -p 1 -race ./... -count=1
```

Additional fuzz, cross-build, static scans, and live checks are tracked as work is added.

## Live verification recovery checkpoint

- The verified recovery input contains GTG `next` at `147a4da39063d57d3c6b87550d2e8f7aa8cb4984`; the expected later object is not present in the input or public remote. The checked public `next` ref advertises that same recovery revision. Local work continues from the verified archive on `next` only; no push occurred.
- Integration-tagged MTProto checks now read only the permitted API, bot, and chat environment names. The extra live-toggle and endpoint environment names were removed. `scripts/live-check.sh` exits successfully when the required bot values are absent and otherwise runs the bounded integration package set.
- No permitted live environment values were set for this run. Live verification is therefore not verified live, with no network or chat action performed.
- The recovered checkpoint predates the Bot HTTP API and unified runtime work requested for live parity. Their live scenarios are explicitly incomplete rather than represented as available.

## Session service recovery checkpoint

- Future-salt values now have bounded interval storage, deduplication, server-time selection, and parser coverage for incoming `future_salts`. A `bad_server_salt` updates the active salt through the same service path.
- Public request encoders now exist for future salts, drop-answer, destroy-session, state, resend, all-info, and context-bounded ping-delay-disconnect. Service-ID vectors reject empty, zero, and over-bound input. The irreversible auth-key operation requires an explicit confirmation value and is not invoked by tests.
- A local net.Pipe peer test covers retry after `bad_server_salt`, duplicated/reordered `future_salts`, and a response without an acknowledgement. The recovered checkpoint still has no vault integration for future salts, proactive refresh scheduler, replay store, or exhaustive reordered/lost-ack matrix. These items remain incomplete and are recorded in `docs/SESSION.md`.

## Decoder fuzzing recovery checkpoint

- The ordinary dynamic decoder fuzz target no longer imports the generated codec benchmark dependency. The benchmark source is opt-in behind the `benchmark` build tag, while the fuzz target builds a 97-declaration schema with flags, vectors, fixed integers, scalar byte/text values, and nesting.
- A single-worker ten-minute dynamic decoder campaign completed 17,931,797 executions after the reduced-registry split, without a panic, failure, or retained crash input. The target compiled and ran under the constrained host budget.
- The complete generated-schema target is isolated behind `fullfuzz`; `docs/FUZZING.md` records the command for a larger owner machine. The reduced registry is now an independent `internal/tlfuzz` package. Typed reduced-schema generation and the absent Bot API/Fake-TLS/WebSocket boundaries remain incomplete in the recovered checkpoint.

## Bot API generation checkpoint

- Added `botapi`, a context-first Bot API client with bounded JSON and multipart requests, upload/download limits, proxy support, retry-after handling, long-poll update retrieval, a secret-token webhook handler, strict response envelopes, and dynamic retention of unknown result fields.
- `cmd/botapigen` now fetches the official Bot API document, records normalized type/method specifications and source digest/revision, and deterministically generates field-shaped object/request structs, method names, and the catalog. The catalog currently records 387 types and 185 methods. The scheduled workflow creates a review branch and pull request when this source changes.
- Local `httptest` coverage exercises malformed and error responses, retry-after, cancellation, multipart upload, download paths, update payloads, webhook secret verification, generated catalog lookup, and deterministic regeneration.
- The generated parameter surface uses named dynamic parameter maps to preserve Bot API unions and forward-compatible fields. Fully field-shaped generated request/result structs, live Bot API execution, and a unified runtime remain incomplete and are not claimed here.

## next-r6 stage A6-A7 (живая матрица L10) — 2026-12-05

- `cmd/gtg-live`: шаг **L10** (`-l10-transport bot|mt|both`, `-owner-wait`, `-capture`),
  эхо один раз на вид на транспорт, бюджет-гейт, захваты с обезличиванием, seed матриц.
- Живые прогоны (окно 10м + повторное окно): **bot 14/14 PASS (copy), mt 14/14 PASS
  (sendtext/media; service=na)**. Фиксы по живым ошибкам: poll passthrough,
  stripAnswerMedia (ANSWER_2_MEDIA_INVALID), полигон от complete().
- Фикстуры: `runtime/testdata/live/` (23), тест `TestLiveCaptureFixtures` PASS.
  Таблица и инциденты: `docs/LIVE.md`. Логи: `evidence/L10-*.log`,
  захваты: `evidence/live-capture/`.
- Не живьём: спойлер, альбом, live-гео, inline/callback/реакции, группа/канал,
  FILE_REFERENCE_EXPIRED/MEDIA_EMPTY (см. docs/LIVE.md).

## next-r6 stage B+C (soak, файлы, контексты, продукт) — 2026-12-06

- **B1 soak**: шаг `gtg-live -steps L11 -soak 30m` — оба транспорта параллельно,
  2 принудительных разрыва сокета (managed.Disconnect + CloseIdleConnections),
  счётчики событий/дублей, NumGoroutine/heap до/после. Фейк-goleak:
  `TestSoakFakeGoleak` (2 разрыва + goleak.VerifyNone) PASS.
  Живые результаты (evidence/L11-soak.log): окно 30m0s, breaks=2,
  bot=19 mt=204 (history=185 → live ≈19=bot), dups=0, goroutines 1→2, heap 0→3MiB,
  soak-events PASS, soak-memory PASS; два ложных `run FAIL context canceled`
  исправлены (учёт intentional cancel), подтверждено смоук-прогоном L11 PASS/EXIT=0
  (evidence/L11-smoke.log). Фейк-goleak PASS.
- **B2 файлы**: шаг `gtg-live -steps L12` — 12 и 60 МиБ, upload.saveBigFilePart
  (3 воркера, разрыв на середине 60 МиБ + докачка), sendMedia inputMediaUploadedDocument,
  getFile частями (3 воркера), SHA-256 сравнение, удаление сообщений и temp-файлов.
  Лимит Bot API (50 МиБ) описан: >50 МиБ только через MTProto.
  Живые результаты (evidence/L12-files.log): **12MiB PASS** (24 части, sha_match=true,
  13.4s), **60MiB PASS** (120 частей, принудительный разрыв сокета на середине
  загрузки + докачка, sha_match=true, 1m44s). Фиксы по ходу: размер части 512 КиБ
  (1 МиБ упирался в лимит сообщения — `bootstrap encrypted exchange failed`),
  `upload.getFile limit` в байтах, кратный 4096 (`LIMIT_INVALID` при512).
- **B3 контексты**: `TestContextMatrixBot` + `TestContextMatrixMTProto` (группа,
  правка, удаление, реакции, callback, inline, участники) — оба транспорта, роутер
  с битами KindDeleted/KindReactions. PASS.
- **B4**: docs/KNOWN-ISSUES.md — записи #2-#4 (живые баги опроса и бюджета эхо).
- **C1**: README — таблица видов×статусов, эхо-за-5-минут, политика динамических методов.
- **C2**: `examples/media-bot` (вид → типизированный ответ), `scripts/check-examples.sh`
  гоняет все примеры против локальных фейков (EXIT=0).
- **C3**: docs/API-STABILITY.md (динамический поверх вне контракта), docs/RELEASE-v0.2.0.md
  (актуальные блокеры, тег НЕ ставится).
- Философия динамической схемы: `tl.Schema.BuildMethod(name, fields)` — любой метод
  схемы по имени в рантайме, без сгенерированной обёртки и без хардкода (тест
  `TestBuildMethodByName`); Bot API — `Call(ctx, "method", params)` по имени.

## next-r9 — Part C доставка: scrub, dist rebuild (2026-12-08)

- 3e82fe1: из test-фикстур убраны реальные peer/user/bot id и access_hash
  (cmd/gtg-live/main_test.go переведён на вымышленные числовые id); удалён
  cmd/mtclean (разовая утилита очистки с захардкоженными id) — восстановим
  из истории git при необходимости. Код тестов зелёный (go test ./...,
  без FAIL; gofmt чисто).
- dist/ пересобран с HEAD next-r9 (CGO_ENABLED=0 -trimpath): gtg/gtg-live
  linux amd64+386, windows amd64. Секрет-скан бинарей (токен бота, api_hash)
  пуст; 0 совпадений по всем 7 файлам.
- Доставка (handoff/gtg-handoff-r9c): tar.gz 504 MiB, SHA-256
  40b9fd86f947486ae9e8bc91ffee85878e3113b78ffb0d5f41effe3d29404fdc;
  verify.sh в чистом дереве: sha256sum -c OK, git fsck --strict OK,
  bundle verify OK (GTG next-r9 a559bf8, GTG-bench ef6b356) — «verify OK».
- docs/LIVE.md: запись U1/U2 twink (next-r9) добавлена.
- Комментарии-only правка session/layer_swap_test.go (ранее выполненная
  без запроса) полностью отменена (git checkout HEAD); дерево чистое.

## next-r9 — Part C closure (U2/U2R) + Part B (MTProxy ee) (2026-12-08)

- /tmp воркспейс (env.sh, twink-vault.bin, live-vault.bin, логи) потерян
  при рестарте песочницы; восстановлено: env.sh пересоздан (chmod 600),
  twink StringSession заново импортирован из сохранённой строки во
  /tmp/rescue2/work/twink-vault.bin. live-vault (bot) восстановлен из
  /home/user/.gtg/live-vault.bin (verified X3 getUsers). Бинари/сборки
  не пострадали (dist в репо пересобран ниже).
- QR-логин 2FA: `runLoginQRAccept` теперь принимает 2FA — при RPC 401
  SESSION_PASSWORD_NEEDED на повторном exportLoginToken выполняет
  account.getPassword + SRP auth.checkPassword (пароль — только
  -login-password/GTG_LOGIN_PASSWORD, не логируется; тест фейком зелёные).
  Live: **U2Q PASS** (bootstrap 2.07s → acceptToken PASS 3.158s →
  checkPassword PASS 4.427s → loginTokenSuccess, сессия в login-vault,
  id tail 2711).
- `runU2Reset` (U2R) исправлен: у current authorization hash всегда 0
  (by design), поэтому поиск тестовой сессии в списке source-сессии
  выполняется по (api_id, date_created) c требованием ровно одного
  совпадения (иначе reset не вызывается). Live: **U2R PASS**
  (test-getSelf PASS → source находит единственное совпадение →
  account.resetAuthorization PASS → тестовая сессия AUTH_KEY_UNREGISTERED →
  source twink жив). Сессий кроме тестовой не трогали.
- dist/ пересобран снова (в dist были бинари без 2FA-QR-фикса): все 6,
  секрет-скан чист (токен/api_hash/пароль/прокси-секрет/StringSession —
  0 совпадений).
- Доставка (handoff/gtg-handoff-r9d): tar.gz 587612248 Б, SHA-256
  4220bee4e8bb00a7860c35d38ba4e0e83c295ea5e8b7ae81339e2226b7695863;
  verify.sh в чистом дереве: sha256sum -c OK, git fsck OK, bundle verify
  OK (GTG next-r9 66622d7, GTG-bench ef6b356).
- **Part B (MTProxy):** X3 PASS — авторизация через предоставленный
  ee/FakeTLS-прокси восстановлена (req_pq=0), getUsers PASS ~1s.
  dd/plain не проверялись (эндпоинт один). Секрет/адрес в репо не
  хранятся. Владелец дал прокси https://t.me/proxy?server=… (в STATE
  намеренно не раскрывается).
- Пуш: GTG next-r9 (все коммиты), GTG-bench next-r8 (ef6b356) залит на
  GitHub по прямому запросу владельца («заливай все на гитхаб»);
  остальные ветки в обоих репо синхронны с origin.

## next-r9 — WebSocket transport (ЧАСТЬ A) (2026-12-08)

- A1 DONE: WebSocket transport к /apiws dc1..5 (pluto/venus/aurora/vesta/flora),
  RFC 6455 handshake (Sec-WebSocket-Protocol: binary, Origin https://web.telegram.org),
  обfuscated2 поверх WS (init 64 байта, теги abridged 0xefefefef / intermediate
  0xeeeeeeee / padded 0xdddddddd — теги сверены с Telethon tcpabridged/tcpintermediate),
  masked client frames, fragmentation-конкатенация на приёме, ping→pong,
  close-рукопожатие, лимиты wsMaxFrame/wsMaxMessage=2 MiB, контрольные фреймы
  ≤125 байт без фрагментации, отказ от замаскированных серверных фреймов.
  Реализация на чистом stdlib (crypto/tls + net), без новых зависимостей.
- core: newObfuscation допускает пустой secret (классический obfuscated2 без
  proxy-secret; Telegram web transports), ParseProxySecret не вызывается.
- bootstrap: encodeTransport теперь поддерживает Abridged для obfuscated-потока
  (раньше default → ErrTransport; abridged-over-WS не работал).
- A2 DONE: internal/bootstrap/websocket_test.go — 19 тестов + goleak;
  локальный фейковый WS-сервер loopback (handshake ok/404/bad accept/bad
  subprotocol, маскировка, фрагментация, ping/pong, close, oversize,
  unknown opcode, masked-server, fragmented control, 64-bit len high bit,
  concurrent writes race, write-after-close). -race PASS, fuzz-smoke
  FuzzWSFrameParse 60s — падений нет (~700k execs), corpus-файлов-падений нет.
- A3 W1 (живой bot vault, -steps W1): dc2 WS dial PASS (~620ms), getConfig
  PASS, reconnect+getConfig PASS, peer harvested из getDifference (pts-1),
  send/edit/delete PASS (owner DM, сообщение удалено сразу), getDifference
  PASS. Транспорты: intermediate PASS, abridged PASS, padded PASS 5/6 прогонов
  (интермиттирующий EOF при первом getConfig на /apiws — серверный сброс
  стрима, не детерминирован; повторный прогон проходит; evidence в
  docs/LIVE.md). Хендшейк-проба dc1/dc3/dc4/dc5 (vesta/flora НЕ проверялись
  до этого): все PASS. DC4/DC5 рабочие endpoints.
- Известное: свежий bot-vault не содержит peers до первого inbound-сообщения
  владельца; для MTProto send к owner-DM реализован harvest users из
  updates.getDifference(pts-1) — возвращает owner с access_hash, сохраняется
  в vault.

## next-r9 — Part C (twink, живой user) (2026-12-08)

- U1 PASS (новый twink StringSession, dc2, import через session.ImportTelethon;
  строка, помеченная владельцем «Pyrogram-style», структурно — Telethon:
  dc=2, 149.154.167.51:443; ParsePyrogram её отклоняет (len 264≠271)):
  connect без handshake (auth restored), getSelf PASS, getConfig PASS
  (dc_options=21), getState pts=115738, reconnect PASS, difference PASS,
  dialogs PASS (32), owner peer сохранён в vault (из dialogs users),
  send/edit/delete в owner-DM PASS (сообщение удалено сразу),
  echo SKIP (владелец не ответил за 10 минут).
- Новое в gtg-live: runU1 расширен — dialogs→peer→send/edit/delete→echo,
  флаг -echo-window (по умолчанию 10m); runU2Reset (шаг U2R): getSelf
  тестовой сессии, account.getAuthorizations (current→hash), source
  account.resetAuthorization, проверка revoke тестовой и живости source.
- U2 (QR без человека) — НЕ ЗАВЕРШЁН, блокер на стороне сервера:
  auth.exportLoginToken PASS (new anon session, token), auth.acceptLoginToken
  PASS (source twink принял, 3.16s), повторный auth.exportLoginToken →
  RPC 401 SESSION_PASSWORD_NEEDED (у twink включён облачный пароль).
  Тестовая сессия НЕ авторизована, vault не создан, resetAuthorization
  не требуется и НЕ вызывался. Source twink сессия жива
  (acceptToken после U1 прошёл). auth.checkPassword не вызывался
  (облачный пароль в рамках задачи не раскрывался).
- C3 (PHONE_CODE_EXPIRED): нет телефона/кода twink в этой сессии —
  онлайн-дифференциальная проверка невозможна; см. docs/LIVE.md.

## next-r11 — Часть B2 (padded поверх WebSocket) (2026-12-08)

- Разбор (≤1ч): /apiws роняет padded-потоки; официальные веб-клиенты по WS
  не используют padded (abridged/intermediate); padded — TCP-обфускация
  против DPI (core.telegram.org). Серверного фикса нет.
- Решение: padded ЗАПРЕЩЁН на WebSocket — ErrWSPadded из DialWebSocket и
  DialWebSocketExistingAuth (без сети), W1 отклоняет флаг сразу с пояснением,
  default — intermediate. Close-код сервера виден: wsCloseError{code}
  (Unwrap->io.EOF), тесты TestWSPaddedRejected, TestWSCloseFromServer
  ReportCode. KNOWN-ISSUES #8 закрыт (ограничение сервера).

## next-r11 — Часть B1 (Pyrogram export) (2026-12-08)

- PyrogramString без user_id (Telethon import их не несёт — причина #9)
  теперь заполняется getMe: PY1 (новая live-шаг): dial + users.getUsers
  (inputUserSelf) → backfill UserID/Kind (fillSelfFromGetMe) → vault
  перезаписывается → экспорт пишется в -pyrogram-out (0600).
  Unit: TestFillSelfFromGetMe (repo round-trip PyrogramString/ParsePyrogram
  с проверкой UserID/DCID/APIID/Kind/IsBot), TestIsAuthKeyDuplicated.
- Живая проверка ЗАБЛОКИРОВАНА: хранимые пользовательские учётные данные
  мертвы — users.getUsers и L5 getUsers падают «gtg: RPC response
  rejected»; вне Go, чёрный ящик python: Telethon is_user_authorized()=False,
  get_me()=None; Pyrogram open() структурно PASS (строка принимается
  MemoryStorage.open), живой get_me → AuthKeyUnregistered. NOT
  AUTH_KEY_DUPLICATED (класс запрещён — guard в report.add выходит с
  кодом 2), учётка просто не авторизована/отозвана сервером.
- Код путей декодирования обёрнут контекстом (ErrRPC wrap): ошибка теперь
  показывает стадию («response did not match request», «cannot decode …»),
  AUTH_KEY_DUPLICATED перехватывается report.add ДО печати с аварийной
  остаовкой; тесты client/cmd-gtg-live — PASS; vet/gofmt чисты.
- Ответ на B1-требование «fill from getMe»: реализовано и покрыто; живой
  getMe недостижим без свежей сессии владельца (QR/SMS, только владелец).
  Свежая сессия НЕ генерировалась, vault'ы не трогались, ничего не отзывалось.

## next-r11 — Часть B5 (zero-trace scan) (2026-12-08)

- scripts/scan-traces.sh: deny-substring list из файла GTG_TRACE_DENYLIST
  (вне repo, иначе пропуск с заметкой), builtin-паттерны (t.me/+, joinchat,
  ghp_/github_pat_/AKIA, bot-token shape 8-10:30+, PEM-блоки, gtgs1/2:,
  session-string shape, значения GTG_CHAT_ID/GTG_OWNER_USER_ID и всех
  GTG_PROXY*_ от env), провал на попаданиях в отслеживаемых файлах;
  self-test: plant → FAIL, чистый repo → clean.
- ci.yml: job zero-trace (checkout → scan); при отсутствии secret
  GTG_TRACE_DENYLIST — builtin-паттерны + заметка; при наличии — контент
  во временный файл (umask 077, удаляется после) и полный скан.
- Локальный прогон: clean. Инструмент не печатает сами denylist-строки
  (только пути/номера).

## next-r11 — Часть B (итоги) (2026-12-08)

- B3 (U1 owner echo): SKIP — пользовательская сессия не авторизована
  (Telethon is_user_authorized=False; Pyrogram get_me AuthKeyUnregistered;
  GTG L5/PY1 «RPC response rejected»). 15-минутный таймер истёк, ответ не
  наблюдался; повтор (1×) — в конце сессии. Бот-канал доставки работает
  (Bot API), MTProto-пользователь — нет.
- B4 (plain/dd proxy live): НЕ ПРОВЕРЕНО ЖИВЬЁМ — эндпоинты не
  предоставлены (GTG_PROXY_PLAIN_* и GTG_PROXY_DD_* пусты в любой доступной
  конфигурации). Проверять fake-тестами не требуется; пункт зафиксирован
  как «not live-checked».
- Push origin/next-r11: заблокирован — встроенный токен GTG_GH_TOKEN
  перестал работать (401 Bad credentials, проверено 2026-12-08 ~14:10);
  origin/next-r11 = c31b845. Инкрементальный bundle доставлен владельцу
  (gtg-next-r11-inc.bundle, origin/next-r11..next-r11, 4 коммита:
  B1 4b76c59, B2 0e8803a+76f07e2, B5 84c4544+4c79465; SHA в сообщении
  доставки). Дальнейшие push (кандидат, Actions) требуют свежий токен.

## next-r11 — Части A3/A4/A5 (GTG-bench верификация) (2026-12-08)

- A3: проверено (GTG-bench): hot loop caller-buffer AES-256-IGE = 0 B/op,
  0 allocs/op (6 повторов ×2, -benchtime=200ms); process-local учёт
  working-set (оценка из собственных sample'ов отчёта × 2 против
  Environment.MemoryBytes из /proc/meminfo MemTotal) — юнит-тесты
  TestWorkerMemoryCredibility/TestWorkerThroughputUses* (count=5 PASS);
  отмена: context+SIGINT останавливает прогон на следующем retained
  sample, partial JSON/MD/CSV пишутся и печатается команда --resume;
  TestRunResume count=5 PASS. Код не менялся.
- A4: через РЕАЛЬНЫЙ бинарь gtg-bench 2026-12-08 (Linux amd64, 2 threads,
  ~2 ГБ, virtualized): --env PASS (memory 2079105024); --fast --workers 2
  PASS (48 retained samples, все duration_qualified, workers=2, отчёты
  /tmp); full-прогон прерван SIGINT на 25с (110 samples, partial saved),
  --resume + повторный SIGINT на 10с (158 samples, resume_count=1, без
  дубликатов); `suite --reduced --no-python` запущен дымом (fast-01 done,
  full-01 в процессе на момент записи; итоги — в финальной сводке).
  Ничего о Ryzen/native Windows этим не доказано.
- A5: RELEASE-AND-OPTIMIZATION.md под таким именем в обоих репо НЕ
  существует; вместо него прочитаны и сверены: GTG RELEASE-v0.2.0.md
  (целиком), GTG-bench docs/RELEASE.md (целиком), docs/BUILD.md
  (целиком — GOAMD64 evidence + PGO решение), GTG docs/codec-allocation-
  profile.md, compiler-memory.md, docs/benchmarks/README.md + typed-ab-*.
  Ни один из прочитанных документов не содержит неподтверждённых
  performance-обещаний относительно текущего GTG на этой машине.
  RELEASE-файлы зафиксированы как «no tag is created» + явные блокеры.

## next-r11 — Итог сессии 2026-12-08 (C-часть) (2026-12-08)

- C1: release-v0.2.0-candidate создан ОДИН раз (0238253), затем
  пересоздан ПОСЛЕ C2/C4 (финальный SHA — в сообщении доставки):
  origin/main (545d0b7) → один commit «feat: v0.2.0 release candidate
  (squashed from next-r11)», tree байт-в-байт == next-r11, 0 файлов
  dist/, никаких архивов (botapi/source.html.gz — 128 КиБ, исходник,
  сохранён в next-r11), единственный родительская цепочка от main.
  Push и Actions — ЗАБЛОКИРОВАНЫ: GTG_GH_TOKEN → 401 Bad credentials
  (проверено дважды). Actions не наблюдаемы; поручить владельцу с
  свежим токеном. Кандидат НЕ влит в main, тегов НЕТ, релиза НЕТ.
- C2: release.yml — триггеры: push tags v* (вкл. v0.2.0-rc.* → prerelease
  через case в gh release), push branches release-v* (только build +
  artifact, БЕЗ создания GitHub Release), workflow_dispatch. scripts/release.sh
  создан и НЕ запускался: проверки — чистый tree, Ветка main, HEAD ==
  origin/main (после fetch), CI green на HEAD через gh (иначе отказ),
  scripts/scan-traces.sh, go test ./... -count=1, аннотированный tag
  ЛОКАЛЬНО, печать push-команд. docs/RELEASE-v0.2.0.md: секция
  «Release order (owner-authoritative)».
- C3: GTG-bench next-r11 = 195d508. go get на кандидат НЕДОСТУПЕН
  (коммит не запушен на момент прогона, proxy его не знает); локальная замена
  (temporary replace -> локальный checkout, НЕ закоммичен) +
  kernels --gtg-dir → прогон кода кандидата, gtg_revision записан
  в kernels.json (см. bench STATE.md). GTG version в report: v0.1.0
  (require-строка при replace) — после push владельцу: go get
  github.com/i-execute/GTG@<candidate>; go mod tidy; go mod verify.
  dist не коммичился. go test / vet — зелены.
- C4: README — таблица статусов с таксономией live/local/server-limitation/
  planned и отдельными строками WS(intermediate/abridged/padded), ee, dd,
  plain, QR, 2FA, phone-code, Pyrogram; CI перечисляет zero-trace;
  KNOWN-ISSUES #8 закрыт (ОТКЛОНЁН, сервер), #9 код закрыт/live заблокирован;
  RELEASE-v0.2.0.md — блокеры обновлены (токен/Actions; AUTH_KEY_DUPLICATED
  guard; padded; phone-code). Zero-trace scan: clean.
- Итоговый бандл origin/next-r11..next-r11 и кандидатный bundle
  (origin/main..release-v0.2.0-candidate) — доставлены владельцу
  (см. сообщения доставки за 2026-12-08).

## next-r11 — Push выполнен (2026-12-08 ~16:2x)

- Новый токен владельца (i-execute) проверен: GET /user → 200.
- Запушено: GTG next-r11 c31b845..a05054c; release-v0.2.0-candidate (новая
  ветка, 8062e30); GTG-bench next-r11 (новая ветка, 6564798).
- main НЕ пушился, тегов НЕТ, кандидат НЕ влит; Actions — снаружи GitHub
  только read-наблюдением.
- Замечание: в дереве кандидата RELEASE-v0.2.0.md упоминает «push pending»
  (текст закоммичен в 8062e30 до успешного пуша); это устарело в момент
  пуша — канонический статус: ветка на GitHub, Actions см. отдельно.

## next-r11 — Замечание 2026-12-08: reduced suite GTG-bench остановлен (2026-12-08)

- GTG-bench `suite --reduced --no-python` после ~2 ч: fast-01 завершён и
  `gtg-bench verify` на нём PASS (reports=1 legacy=0); full-01 не завершён
  (хостовый CPU крайне медленный/общий); worker-уровни не достигнуты;
  процесс остановлен оператором. verify на частичном full-каталоге ожидаемо
  падает по sample-count (partial-отчёты не валидны как v2 reports).
- C3-верификация на коде кандидата: kernels.json несёт gtg_revision
  (9c2274c29b... на момент прогона; после пересоздания кандидата —
  финальный SHA из сообщения доставки) и gtg_module_version (v0.1.0 при
  локальном replace; закрепление на кандидатный SHA — только после push).

## next-r11 — Часть A2 (отпечатки тестовых авторизаций) (2026-12-08)

- gtg-live: при каждом успешном входе тестовой сессии (phone signIn,
  link-confirmation QR, QR-accept) тестовая сессия сама записывает
  отпечаток своей авторизации в `<login-vault>.fingerprint` (0600):
  api_id, date_created, device_model, platform, app_name, system_version,
  ip, country (account.getAuthorizations, запись current).
- runU2Reset (U2R): отзыв только при РОВНО ОДНОМ совпадении по ВСЕМ полям
  отпечатка среди не-current авторизаций исходной сессии; иначе отказ
  с причиной (0 → «no source authorization matches»; >1 → «N match,
  want exactly 1»), resetAuthorization не вызывается, ничего не меняется.
- Выбор по (api_id, date_created) удалён; hash=0-нюанс больше не нужен.
- Тесты: TestMatchAuthorizationFingerprint (одно совпадение, несколько,
  отсутствие, частичное по каждому полю, current исключён, полный кортеж),
  TestLoadAuthorizationFingerprint (missing/corrupt/ok) — PASS.

## next-r11 — Часть A1 (гигиена: отозванная «Creds») (2026-12-08)

- A1 анализ: «Creds» (api_id=37930389=GTG_API_ID, app «Creds»,
  device_model=GTG, system_version=Go, app_version=0.2.0, platform=Web,
  date_created 2026-12-08 09:49:33Z) — МОЯ. Сервер создал авторизацию на
  шаге acceptLoginToken во время первой QR-попытки (коммит e67e511,
  09:50:15Z); затем exportLoginToken упал 401 SESSION_PASSWORD_NEEDED,
  vault не создан, сессия осиротела. gtg-live логин-путь шлёт именно
  AppVersion=0.2.0, restore-путь — 0.2-next (сверено по коду).
  Вход по коду (2026-12-05/07) авторизации не создавал (неуспех до
  signIn); вторая QR-сессия (успех ~11:2x) отозвана в U2R.
  Токен бота из pack/.env (доставки) мёртв (401) — доставка переведена
  на deliver-live.sh (бот из /home/user/.gtg/gtg-live-bot.token),
  owner's deliver.sh не трогал.

## next-r10 — Часть E + зачистка (2026-12-08)

- README приведён в честное соответствие: U2 (QR+2FA SRP, live PASS),
  MTProxy ee (4 endpoint'а, live X3), WebSocket (W1 intermediate/abridged,
  live), Telethon/Pyrogram раздел, CI/release.yml/build-dist заметки.
  RELEASE-v0.2.0.md: live-статус next-r10; блокеры актуализированы
  (закрыты: U2, push/CI, basic group/forum; открыты: schema fuzz campaign,
  service-frame matrix, API diff + scans, живой Pyrogram, X1/dd endpoint).
- Zero-trace scan (386 tracked files): литеральные api_hash/GH-токены не
  встречаются; длинные base64 — только синтетические фикстуры и client-fake
  (+10000000000/1); «BEGIN RSA» — публичные серверные ключи Telegram
  (main/test, required by handshake) — не секреты.
- Находка: имена хостов прокси (не секреты, без ключей) фигурировали в
  README/LIVE/STATE/KNOWN-ISSUES с a018c02 — вычищены из дерева.
  История next-r10 их содержит; полная перезапись истории возможна только
  force-push и требует решения владельца (НЕ выполнялась).
- Actions run 48058291661 (476acac): linux/windows/race/cross/fmt/secrets —
  ALL GREEN (fuzz skipped by design). release.yml диспетчеризуем только с
  default branch (после squash-merge в main); тегов не создаём.

## next-r10 — Часть D (CI, release.yml, dist/ из дерева) (2026-12-08)

- `.github/workflows/ci.yml` (переименован из test.yml; суффикс `name: ci`
  сохранён): ubuntu (build/test/vet + check-examples + vet -asmdecl),
  windows (build/test/vet), race (-race ubuntu), cross (linux amd64/arm64/386,
  windows amd64/arm64/386, CGO_ENABLED=0), fmt (gofmt -l), secrets
  (grep-скан на ghp_/github_pat_/AKIA/PRIVATE KEY), fuzz (только по
  schedule/dispatch, 1m, FuzzDynamicDecode).
- Новый `.github/workflows/release.yml`: триггер тег `v*` или
  workflow_dispatch; сборка через scripts/build-dist.sh; upload-artifact;
  на теге — gh release create с dist/* и сгенерированными примечаниями.
  Тегов не создаёт, релизы не публикует без тега.
- `scripts/build-dist.sh` + `scripts/build-dist.ps1`: 6 бинарей
  (gtg, gtg-live × linux/amd64, linux/386, windows/amd64), CGO_ENABLED=0
  -trimpath -ldflags '-s -w', SHA256SUMS в dist/. Локальная сборка прошла
  (SHA256SUMS сгенерированы; gtg -help / gtg-live -help отвечают).
- `git rm -r dist/` (7 файлов, ~87 МиБ): бинарники удалены из дерева;
  история хранит; .gitignore += dist/; squash-note в RELEASE-v0.2.0.md.
- check-examples.sh локально PASS (12 примеров); gofmt по репо чист;
  secret-grep по репо — 0 совпадений.

## next-r10 — Часть C (кросс-формат, U1 echo, чистка) (2026-12-08)

- Telethon↔GTG: ImportTelethon/ExportTelethon живой PASS (U1, next-r9);
  round-trip тесты PASS. Pyrogram: GTG→Pyrogram структурно PASS через
  Python Pyrogram MemoryStorage.open() (dc=2, api_id=37930389, key 256B,
  user_id=0 — см. KNOWN-ISSUES #9); Telethon-строка в Pyrogram отклоняется
  (need 271 bytes) — форматы несовместимы; GTG ParsePyrogram + тест PASS.
- C3 (PHONE_CODE_EXPIRED): онлайн-дифференциал невозможен; wire-уровень
  GTG == Telethon (побайтово).
- U1 echo SKIP (нет ответа владельца за 10m); код на месте (runU1,
  -echo-window).
- Чистка: «Creds» auth (api_id=37930389, created 1796723373) отозвана
  resetAuthorization (единственное не-current совпадение по
  api_id+date_created); current/iPhone не тронуты. Одноразовые хелперы
  (cmd/authlist, cmd/authreset, cmd/xdump) удалены, не коммитятся.
- KNOWN-ISSUES: +#9 (user_id=0 у Telethon-импортированных экспортов),
  обновлён блок «Ограничения» (телефонный вход/2FA/Telethon/WS/ee —
  живьём проверены; остались plain X1, dd-апстрим, живой Pyrogram).

## next-r10 — Часть B (MTProxy матрица + отрицательные) (2026-12-08)

- runProxyStep расширен до полного набора: dial → getConfig → send →
  edit → delete (owner DM, сообщение удаляется) → reconnect → getDifference
  → проверка req_pq=0. Применяется к X1/X2/X3.
- ee (предоставлены владельцем): endpoint #1:443 PASS, #2:8443 PASS,
  #3:443 PASS (замена прежнего ee-эндпоинта), #4:8443 PASS — все полностью;
  endpoint #5:443 FAIL («connection rejected» ×2, мёртв);
  dd endpoint :443 FAIL ×3 (dial PASS, getConfig EOF — мёртвый upstream);
  plain X1 — НЕ ПРОВЕРЕНО ЖИВЬЁМ (эндпоинт не предоставлен).
- Отрицательные ee: флипнутый байт ключа → чистая ошибка за 5.4s без
  паники/зависания; чужой домен в SNI → соединение проходит (прокси
  авторизует по ключу, SNI — камуфляж для DPI; задокументировано в LIVE.md).
- Адреса/секреты в репо не хранятся; логи без секретов.

## next-r10 — Часть A (WebSocket) (2026-12-08)

- Код WebSocket-транспорта присутствует с next-r9 (internal/bootstrap/websocket.go,
  core obfuscated2, DialWebSocketExistingAuth): wss://<sub>.web.telegram.org/apiws,
  dc1..dc5 (pluto/venus/aurora/vesta/flora), RFC 6455 + binary subprotocol,
  маскирование клиентских кадров, фрагментация, ping→pong, close, лимиты 2 MiB.
- A2 локально: `go test ./internal/bootstrap -race -run WS` PASS; fuzz-smoke
  FuzzWSFrameParse 60s: 1.25M execs, падений нет; goleak зелёный.
- A3 живьём (bot vault, -steps W1): intermediate PASS (dial 642ms, getConfig
  465ms, reconnect PASS, send/edit/delete PASS, difference PASS);
  abridged PASS (dial 609ms); padded — нестабилен (см. KNOWN-ISSUES #8:
  1 PASS / 3 FAIL за 4 прогона, EOF от сервера /apiws, не дефект клиента);
  DC4/DC5 handshake probe PASS (next-r9). Получены updateShortSentMessage
  по WS на обоих стабильных транспортах; pushed updateNewMessage по WS —
  SKIP (нужен входящий от владельца, как L3/L9); getDifference по WS PASS.
- Часть A закрыта: WebSocket реализован и покрыт (фейки + живъём), padded
  задокументирован как нестабильный на стороне сервера.

## next-r11 — Squash to v0.0.1 prototype baseline (2026-12-08)

Owner directive: «удаляй все ветки — оставляй только main и сквошни все в
1 коммит … версию … 0.0.1 как прототип … удаляй бинари … gc … только
чистый код».

- Tree: no compiled binaries, archives, or screenshots are tracked
  (verified via `git ls-tree`); the single exception is
  `botapi/source.html.gz` (128 KiB gzipped official Bot API HTML snapshot
  used by `TestFrozenOfficialHTML`) — kept deliberately so the parser
  regression test stays green; removing it would weaken CI with no
  size benefit.
- Version identifiers set to the prototype: `cmd/gtg-live` AppVersion =
  `0.0.1`; CHANGELOG re-scoped to «v0.0.1 - prototype (squashed baseline)»;
  release documentation rewritten as `docs/RELEASE.md` (local `v0.0.1` tag
  exists, never pushed by the agent — pushing triggers `release.yml`,
  i.e. an actual GitHub Release with dist binaries; owner's call).
- Squash: orphan single commit on `main` with the full tree; all branches
  except `main` and tag `v0.1.0` deleted (local & origin); reflog expired;
  `git gc --prune=now --aggressive`. Result: `main` = 1 commit, `.git`
  ≈ working-tree size.
- Pre-squash ref manifests saved at
  /home/user/release-backups/*-refs-presquash.txt; full history remains
  on GitHub dangling objects (limited retention) until GC server-side.
- GTG-bench received the same treatment (single squashed commit,
  prototype version `0.0.1-dev`, only `main` on origin).

## arch-v2 — Architecture v2 (dynamic-first, clean-room) — 2026-12-09

Directive 2026-12-09: rebuild GTG «dynamics first» in the spirit of
the reference dynamic framework (clean-room; no code/structure/names/text copied), 7 stages,
`arch-v2` branch only in GTG and GTG-bench; `main` untouched; no
force-push, no tags by agent.

- Stage 0 — «before» table in `docs/ARCHITECTURE-V2.md`: 297,182 Go
  lines (255,222 generated / 28,870 hand / 13,090 tests); 83 packages
  (42 generated); tree 12.00 MiB / 12,579,356 B / 388 files; `.git`
  1.9 MB; cold build `-p 1` wall 596.8 s; peak ≈902.6 MiB (2 GB limit).
  Commit 56737b5, pushed to `arch-v2` in both repos.
- Stage 1 — clean-room conspectus `SPEC2.md` (private, outside repo,
  NOT committed); `scripts/clean-room-check.sh` (local-only): PASS,
  0 non-allowlisted collisions (allowlist: built-in TL/schema/RPC
  facts + 510 reviewed private tokens); `READ-LOG.md` documents sources.
  Caveat: reviewed allowlist is not a proof of clean-room. Commits c5469a9,
  28e2ba6. Stage 2 done BEFORE stage 1 (deviation; reported).
- Stage 2 — target design in `docs/ARCHITECTURE-V2.md` +
  `docs/MIGRATION.md`: dynamic core Plan/Object (maxDepth 64 limits,
  CRC32, boxed/bare, no reflect on hot path, no codegen), atomic.Pointer
  registry swap, hand-written views, single `Event`, deletion set,
  optimization out of scope. Commit 63225df (unpushed until stages
  land together).
- Stage 3 (progress) — embedded round-trip property test
  `schema/roundtrip_property_test.go` over the merged MTProto+layer237
  overlay schema: 1820 usable declarations, 3488 encode→decode→
  re-encode round-trips, unknowns=0. `tl/codec.go` encode fix:
  multi-member fields sharing one flag bit (e.g. views/forwards) must
  now encode as a group or fail loudly instead of setting the bit
  partially. Full `go build ./...` + `go test ./... -p 1` green.
  Stage 3 continues (plan compiler, unknown-without-loss, differential
  vs main oracle via worktree, fuzz/race/goleak).
- Stage 3.1-3.3 done — package `tlpack` (dynamic core): plan compiler
  over accepted schema (direct-index op tables per constructor/method;
  flags/flags2 with shared bits all-or-nothing; boxed/bare refs by name
  shape; bare+boxed vectors; int128/256; true flags; generics
  self-describing; conditional fields with undeclared flag word are
  dropped, matching the generator), Object (values by plan ordinal,
  name and dotted-path access, borrowed strings/bytes + Copy), Arena +
  DecodeInto storage reuse, limits (maxDepth<=64 and friends), unknown
  policy: top-level Unknown{ID,Raw} lossless, nested -> UnknownError
  with field path (no trial-length scan), atomic registry swap
  Set/Current with checksum. Tests green: mini-schema round-trip,
  shared-bit group all-or-nothing, nested unknown + hot-swap
  "tomorrow constructor", borrowed ownership, arena reuse, limits,
  real schema files compile (message plan: flags2, views/forwards share
  one bit). Earlier: names neutralized (clean-room check PASS 0/0).
- Stage 3.4a — property round-trip on tlpack (`tlpack/roundtrip_test.go`):
  2731/2732 declarations of the merged schema (constructors AND methods,
  incl. generic wrappers via any-constructor slots), encode -> decode ->
  re-encode byte-exact; 1 deep-recursive declaration skipped; ops carry
  declared type names (union candidates + future views).
- Stage 3.4b — differential vs main oracle via git worktree (main
  294f744, detached): `scripts/oracle-dump` generates golden encodings
  from the old implementation; `tlpack/differential_test.go` (env
  GTG_ORACLE_GOLDEN) — 2653/2653 entries byte-identical + round-trip.
  4 decls with bare refs skipped by the generator (old code never
  exercised bare forms: containers parsed manually; wire format of bare
  vectors verified against the live container parser — count follows
  the constructor directly). Registry compile now drops declarations
  with unresolvable bare refs (e.g. `%Message` ambiguous union) — their
  constructors stay unknown per policy; generic slots accept any
  constructor. Golden not committed (1.4 MB, regenerate via worktree).
- Stage 3.4c — fuzz-smoke (FuzzDecode mini+real schema, FuzzCompile,
  existing FuzzParse) 48 s total, no crashes; race on targeted packages
  (tlpack+tl) green incl. concurrent registry swap; goleak (test-only
  dep go.uber.org/goleak v1.3.0) green. NOTE: full -race build of the
  schema package exceeds sandbox memory (2 GB, no swap) — serialized
  GOMAXPROCS=1 workaround used; re-check on bigger runner in CI.
- STAGE 3 COMPLETE (3.1-3.4): dynamic core, plans, Object, unknown
  policy, registry swap, property 2731/2732, differential 2653/2653 vs
  main oracle, fuzz/race/goleak green. Next: stage 4 views + consumer
  migration (botapi/mtproto/runtime/session/files), then 4T turbo
  lanes, 5 delete generated code, 6 chores, 7 final cleanup + report.
- Stage 4.1a — package `views`: thin lazy accessors over tlpack.Object
  (Message, MessageMedia, Document, Photo, Peer incl. from-message
  variants, User, Chat, Channel as narrowing of Chat union per modern
  layers, Update dispatcher with typed projections, Dialog, RPC Error;
  borrowed access via Get/Value; tests green on real schema snapshots).
- Stage 4.2 slice A — client gains native dynamic RPC path alongside the
  legacy one: `client/object.go` (InvokeObject -> ObjectResult with
  object/list/unknown, rpc_error via parseRPCError, gzip_packed, request
  field validation), registry slot defaulting to compiled legacy schema
  declarations with atomic swap wired into SetSchema (layer change hot
  swaps the registry); `tlpack/result.go` DecodeResult (vector results,
  plain, unknown). Tests green (tlpack, client incl. e2e fake, views).
  Next: migrate updates -> auth -> api -> runtime onto InvokeObject +
  views, then delete typed paths; optional `gtg gen views` deferred.
- Stages 4.2–7 complete (2026-12-10, `arch-v2` dynamic-first):
  - **Embedded schema + tlpack builders**: embedded Layer 236 `.tl` snapshots
    (`schema/builtin_api.tl`, `builtin_mtproto.tl`, `builtin_wire.tl`) via
    `//go:embed` in `schema/builtin.go`; `schema.Resolve` (`ModePinned`,
    `ModeTrack`, `ModeOffline`, rollback/fallback) compiles `*tlpack.Registry`
    directly (~20 ms). Added `tlpack.Registry.Build`, `BuildAny`,
    `ObjectToDynamic`, `DynamicToObject`; fixed `tlpack.DecodeResult` to decode
    `rpc_error` cleanly on `Vector<...>` methods; fixed `client/object.go`
    borrowed-slice zeroing under `clearMessages`.
  - **Constructors & protocol views**: `views/constructors.go` (30+ schema-driven
    constructors for peers, init/config, auth/2FA/QR, messaging, updates,
    upload/download, MTProto service — zero hardcoded constructor hashes) and
    `views/protocol.go` (`Config`, `DCOption`, `SentCode`, `Authorization`,
    `LoginToken`, `ExportedAuthorization`, `AccountPassword`, `UpdatesState`,
    `UpdatesDifference`, `UploadFile`).
  - **Client schema & full lifecycle**: per-client atomic `schema` + `registry`
    + `layer` slots (`SetSchema`, `SetRegistry`, `SyncSchema`); `Client` and
    `Managed` migrated off `internal/tlgen` and `telegram/typed`; `Managed`
    adds `Connect` (with optional auto-schema sync), `CallObject`,
    `InvokeObject`, `InvokeAny`, `AuthorizeBot`, `GetMeUser`, `GetConfig`,
    `ExportAuthorization`, `OnUpdate` push delivery, `PollPush`, WebSocket
    target support, and `RunLifecycle` (keepalive + exponential reconnect
    backoff + hooks, `goleak` verified).
  - **Stage 4T — Parallel turbo file transfer lanes**: `client/transfer.go`
    (`TurboUpload`, `TurboDownload`, `TurboDownloadBytes`, `TransferOptions`)
    with N parallel authorized MTProto lane connections, strided chunks
    (`saveFilePart` / `saveBigFilePart` / `upload.getFile`), automatic
    cross-DC `FILE_MIGRATE_X` + `auth.exportAuthorization` /
    `auth.importAuthorization`, SHA-256 verification, and `goleak`-clean
    shutdown.
  - **Consumer migration & Stage 5 deletion**: migrated `internal/bootstrap`,
    `entities`, `updates`, `auth` (+ QR login), `api`, `runtime`, `html`,
    `tl`, `tlpack`, root `gtg` (supporting both MTProto and BotAPI),
    `cmd/gtg`, and `cmd/gtg-live`. Deleted `telegram/` (40 generated typed
    packages + `types_generated.go` + `tltyped`), `internal/tlgen/` (5.2 MiB),
    and `scripts/oracle-dump/`. Fixed Windows parallel lockfile contention in
    `session/store.go` and `vault/file_windows.go`, plus `GOARCH=386` guards
    in `core/`.
  - **Stage 6 & 7 verification**: `.github/workflows/schema-update.yml`
    switched to manual `workflow_dispatch` refreshing embedded `.tl` snapshots.
    Tree shrank 12.00 MiB -> 3.71 MiB (-69.1%), Go lines 297,182 -> 61,938
    (-79.2%, 0 generated TL lines), packages 83 -> 41, cold `go build -p 1 ./...`
    wall 41.64 s. `gofmt`, `go vet`, `go vet -asmdecl ./core`, `go test ./...`,
    12/12 examples, 6/6 `CGO_ENABLED=0` cross-builds, and 2.83M fuzz execs all
    green; clean-room & secret scans 0 hits.
  - **Live production verification (2026-12-10, `arch-v2`)**:
    - Added public `client.CreateAuthKey`, `client.HandshakeCount`, and
      `client.DCMapResolver` (`client/bootstrap.go`) so external modules no
      longer need `internal/bootstrap` for DH handshakes or DC migration.
    - Auto-schema `schema.Resolve(ModeTrack)` fetched live Layer 237 upstream
      (`decls=2756, crc=0.769`, over embedded Layer 236) and compiled cleanly.
    - Bot API live: `getMe`, `sendMessage` -> `editMessageText` -> `deleteMessage`,
      `sendDocument` + `getFile` + `Download` (SHA-256 exact match) + cleanup PASS.
    - MTProto Bot live (Layer 237): DH handshake DC2, `Connect`, `help.getConfig`
      (`dc_options=19`), `auth.importBotAuthorization`, `GetMeUser` matching Bot API,
      vault save/restore (0 handshakes) + forced `bad_server_salt` auto-recovery,
      `RunLifecycle` keepalive + disconnect recovery, WebSocket `/apiws` live PASS.
    - MTProto User live (DC2, Layer 237): zero-handshake session connect, `GetMeUser`,
      `contacts.resolveUsername` + `entities.Cache.IngestObject`, user -> bot
      `messages.sendMessage`, bot `updates.getDifference` delivery, bot MTProto
      `send` -> `edit` -> `delete(revoke)` PASS.
    - Parallel Turbo Lanes live (4 lanes × 512 KiB, 2 MiB): `TurboUpload` (480 ms,
      4.17 MiB/s) + `TurboDownloadBytes` (704 ms, 2.84 MiB/s, SHA-256 exact match),
      test messages cleaned up PASS.

- Stage 4.2 slice B — package `updates` migrated to the dynamic core:
  engine + fetcher speak tlpack.Object (ObjectCaller.CallObject interface,
  difference/state parsing via object accessors, updateNewMessage synthesis
  via hot registry); `entities.IngestObject`; `updates.LegacyHandler/
  LegacyDynamic` bridge keeps runtime decode path during transition;
  client gains Client/Managed.CallObject (Managed delegates to object
  sessions with the legacy retry/migrate/flood policy); rpc results are
  deep-copied at the decode boundary (message buffers are wiped).
  Legacy fetcher's generated calls are gone. All tests green incl. client
  e2e/soak/media_wire through the new path. Next: auth -> api -> runtime.
- Stage 4.2 slice C — package `auth` migrated: Flow speaks
  ObjectCaller.CallObject and tlpack values (sendCode/signIn/signUp/
  checkPassword/logOut), SRP parameters parsed from dynamic objects
  (account.password + passwordKdfAlgo), secret hygiene preserved (code/
  password/prime buffers cleared, parameters destroyed); generated
  request builders and typed FromDynamic parsing are gone from auth.
  Tests green. Next: api -> runtime.
- Stage 4.2 slice D — package `api` migrated: ObjectInvoker.CallObject,
  methods return dynamic objects (SendSaved/SendTo/SendToUsername/
  ResolveUsername/SavedHistory/Dialogs), Router dispatches object updates;
  `entities.InputPeerObject` builds input peers from the hot registry
  (legacy Dynamic InputPeer kept for runtime). Tests green. Next: runtime
  (media + mtproto send path), then live tests L1/L2/L5/L7 + media matrix.
- Stage 4.2 slice E — package `runtime` migrated off generated code:
  MTProtoAdapter.Send speaks CallObject (input peers + messageEntity
  objects from the hot registry); message Raw re-encoded via new
  transitional `tlpack.FromDynamic` (Dynamic->object->bytes, no generated
  registry); media_send request builders hand-built (legacy encoder
  derives flag bits from presence). No tlgen imports remain in runtime.
  Full suite green incl. client e2e. Migration of updates/auth/api/
  runtime complete; live tests L1/L2/L5/L7 next.
- 4T group/channel send-file EXTERNAL BLOCKER: mandated target chats
  4304786869/2051604740 unreachable by the live bot (Bot API "chat not
  found" both id forms; MTProto CHANNEL_INVALID; bots have no getDialogs).
  send-file itself implements confirm via getMessages + delete own message.
  Parked (docs/LIVE.md); needs bot added to chats. Continuing 4S.
- 4T COMPLETE (2026-12-10): group/channel send-file PASS on both targets
  (SENT + getMessages confirm + delete) with the right bot (@ArenaAI_agent_Bot;
  the earlier blocker was a wrong-bot issue - documented in docs/LIVE.md).
  getMessages vector is Vector<InputMessage> in layer 237. STAGE 4T DONE
  (wiring + L14 live + measurement + send-file). Next: 4S obfuscation
  smoke (garble crashed the sandbox once - use memory-safe settings),
  SECURITY.md, CRYPTO-AGILITY.md hybrid migration path, then stages 5-7.
- Stage 4T LIVE TURBO PASS (L14, 2026-12-10): file-DC dialer with
  auth.export/importAuthorization + importBotAuthorization bridge for the
  account home DC (bot lives on DC5; saveFilePart migrates there -
  tgdial.ResolveFileDC auto-detects), saveBigFilePart lanes + upload.getFile
  download, SHA-256 match, message deleted. MEASUREMENT (64 MiB, report):
  1 lane 72.4s vs 8 lanes 12.1s upload (~6x), download 8 lanes 34.9s.
  Bugs found+fixed on the way: frame AAD must bind container version
  (becffbb - legacy v2 vaults open again), upload.getFile offset is long
  in layer 237 (was int32 -> ErrCodec).
- LIVE BATTERY RERUN GREEN (2026-12-09): the directive token is revoked but
  ~/.gtg/gtg-live-bot.token is alive ("GTG Live Test Bot"); L1/L2/L5/L7/L8
  ALL PASS, L13 media matrix ALL PASS (logs /tmp/live-batteryB.log,
  /tmp/live-l13.log). L5 Vector<User> quirk confirmed revoked-session-only.
  Open: group/channel send-file + turbo 60-100 MiB + 1-vs-N measurement.
- Stage 4T turbo CORE COMPLETE `turbo/`: FileClient/Dialer interfaces,
  N-lane Upload/Download (default lanes from size, cap 8), stride claiming
  (claim/complete queue, survives re-target), streaming SHA-256, progress,
  retry with backoff, FloodError with MaxFlood cap (ErrFloodWait),
  MigrateError re-target loop (FILE_MIGRATE), context cancel, lane Close,
  goleak in every test. Fake transport tests: lossy+slow+duplicate lanes,
  short read (ErrPart), conflicting duplicate part, flood cap, migrate,
  cancel — all PASS. REMAINING 4T: Telegram wiring (export/importAuthor-
  ization file-DC dialer on the runtime client), gtg-live turbo step
  (--turbo up/down 60-100 MiB, SHA-256 match), "1 vs N lanes" measurement
  into the report, delete own files; live parts blocked by the dead bot
  token (docs/LIVE.md) — rerun when a token is available.
- Stage 4U (crypto agility) COMPLETE `crypto/` package: AEAD/KDF/KEM/Hash
  interfaces + registry (string IDs, algorithm versions, factory register,
  runtime default swap), versioned envelope Header (v3, IDs recorded),
  Seal/Open with downgrade refusal (ErrDowngrade without explicit flag),
  built-ins aes-256-gcm / argon2id (params 9-byte) / pbkdf2-sha256 / sha-256
  / sha-1. Session vault wired through the registry: store format v3 records
  alg IDs via crypto header section (same version byte), v2 files open with
  implicit defaults (TestLegacyStoreVersionReadable). Tests: runtime swap,
  old-data-after-default-swap, downgrade refusal, unknown-ID clean error,
  FuzzParseHeader 12 s smoke. docs/CRYPTO-AGILITY.md (honest framing).
  Next: 4T turbo lanes (export/importAuthorization, stride, streaming,
  backoff, FILE_MIGRATE, FLOOD_WAIT, cancel, resume, SHA-256, goleak, fakes),
  then 4S, then stages 5-7.
- Stage 4.3 — live battery BLOCKED externally: supplied bot token is
  revoked server-side (Bot API 401 on getMe incl. direct curl) and the bot
  session key came back SESSION_REVOKED; MTProto connectivity is fine
  (Telegram answered; refusal is authentication). New bots forbidden by
  rules, so live steps L1/L2/L5/L7/L8/L13 + group/channel sends are parked
  with exact rerun commands in docs/LIVE.md (needs one fresh token). Unit
  suite green. Continuing: 4U crypto agility, 4T, 4S, 5-7.
- Push: `arch-v2` only in GTG and GTG-bench; `main` untouched;
  force-push forbidden; agent creates no tags.
- CONTINUATION POINT (end of run 2026-12-09, context exhausted):
  Owner decisions 2026-12-09: (1) tests ARE to be cleaned out of the
  library tree in the end (binaries/fixtures/generated checks must not
  be committed; do a dedicated cleanup pass AFTER stages 5-7; reference
  archive lives in private/, outside git). (2) parallel file transfer (working name: turbo lanes) =
  adapt the idea of parallel file transfer (N parallel authorized
  connections, interleaved parts, export/import authorization to file DC)
  under OUR OWN name, with NO third-party/foreign names anywhere in the
  repo (working names: turbo lanes / own variant). (3) scope is the
  agent's call; dynamic schema (constructors self-describing, no lib
  update) is the model to match.
  Next steps of stage 3, in order: (a) private notes on unknown-box
  isolation semantics in a dynamic decoder (fact: a nested unknown box
  has no wire framing; ideas read in private/reference-src, code to be
  REWRITTEN clean-room); (b) new package `tlpack`: Plan[] direct-index
  tables (union ordinals), Object {Constructor, Values}, borrowed
  string/bytes, limits (maxDepth<=64), schema CRC32, boxed/bare,
  int128/int256, true-flags, shared flag bits all-or-nothing (port of
  the tl/codec.go fix), unknown-without-loss (top-level always; nested:
  isolate by trial length + remainder validation); (c) differential
  tests vs oracle: git worktree /home/user/gtg/oracle-main (main
  294f744, do NOT touch); (d) fuzz-smoke <=60 s, race, goleak;
  (e) stage 4 client migration (botapi->tlpack, mtproto codec tables,
  transports+session on Object); (f) stage 5 consumers, then the test
  cleanup pass; (g) stage 6 schema-update off the network; (h) stage 7
  before/after table.
  Known defect of legacy `tl/codec.go` (do not patch legacy; handle in
  tlpack): nested Unknown.Data = data[pos-4:] grabs to end of buffer,
  duplicating following fields on re-encode.
  Forbidden: touch `main`; force-push; tags; commit private/ or creds;
  third-party project names in code or repo.
