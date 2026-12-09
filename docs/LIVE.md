# LIVE — живая матрица вид × транспорт (этап A6/A7)

Шаг `gtg-live -steps L10` (флаги `-l10-transport bot|mt|both`, `-owner-wait`, `-capture`).
Окно ожидания владельца: 10 минут, повторное окно со списком недостающих видов — тоже пройдено.

## Матрица (по ответу эхо: copy / sendtext / media / forward)

| Вид | Bot API | MTProto | Флаги (Bot / MT) |
|---|---|---|---|
| text (вкл. форматирование) | PASS copy | PASS sendtext | entities есть |
| пересланное (forward) | PASS copy | PASS media | forwarded ✓ / forwarded ✓ |
| ответ (reply) | PASS copy | PASS sendtext | reply ✓ / reply ✓ |
| sticker | PASS copy | PASS media | — |
| animation (GIF) | PASS copy | PASS media | — |
| photo | PASS copy | PASS media | — |
| video | PASS copy | PASS media | — |
| voice | PASS copy | PASS media | — |
| video_note (кружок) | PASS copy | PASS media | — |
| audio | PASS copy | PASS media | — |
| document (файл) | PASS copy | PASS media | — |
| location (геоточка) | PASS copy | PASS media | — |
| contact | PASS copy | PASS media | — |
| poll (опрос) | PASS copy | PASS media | см. примечание |
| dice (кубик) | PASS copy | PASS media | — |
| service (закреп) | PASS copy | na (не эхо-ируется) | — |

Сводки: `evidence/live-capture/matrix-bot.json`, `matrix-mt.json`.
Итог прогона: bot 14/14 PASS, mt 14/14 PASS (service = na, не считается FAIL).

## Ошибки TL/RPC из живых прогонов и фиксы

1. `poll → gtg: invalid TL value` — pollToTL собирал poll из неполных полей (терялись
   `flags`-биты `public_voters`/`open_answers`/`multiple_choice`/`hash`). Фикс: передавать
   исходный poll-объект как есть (passthrough).
2. `poll → RPC 400 ANSWER_2_MEDIA_INVALID` — опция опроса с фото внутри answer.media
   не принимается при отправке. Фикс: `stripAnswerMedia` убирает media из опций
   (текст опций сохраняется, вид poll эхо-ируется).
3. Шум `mt-run FAIL context canceled` после complete() — фикс: не репортить, если матрица завершена.
4. Эхо-петля бюджета: первый прогон bot шёл до фикса (copy на каждое сообщение).
   Фикс: echo один раз на вид на транспорт + ранний гейт по бюджету (≤18 на прогон).
   Повторные прогоны укладываются в лимит ≤20 сообщений.

## Обезличивание и фикстуры

- Захваты: `evidence/live-capture/*-{kind}.json` — bot: raw JSON сообщения (id/access_hash/
  file_reference/file_id/chat_id → 900000001/«ANON»), mt: TL-hex медиа после обнуления
  id/access_hash/file_reference/user_id/chat_id/random_id.
- Регрессионные фикстуры: `runtime/testdata/live/` (23 файла, bot + mt),
  тест `TestLiveCaptureFixtures` (декод → вид; bot — сквозной DecodeBotUpdate).

## Что не проверено живьём (и почему)

- спойлер-медиа, альбом (grouped_id), live-гео, inline/callback/реакции/правки —
  владелец их не присылал в окнах; покрыты фейками (A5) и будут в B3.
- группа/канал — только если владелец добавит бота (B3).
- FILE_REFERENCE_EXPIRED / MEDIA_EMPTY / noforwards вживую не встречались —
  ветки обработки покрыты фейками (L9/A4), без живого подтверждения.

## A9 — сессии и живой вход (next-r7, U1/U2)

- `gtg-live -import-stringsession <файл>` — импорт нативного Telethon
  StringSession в `~/.gtg/user-vault.bin` (отдельно от бот-волта): парсинг
  prefix/DC/адрес/authkey 256 подтверждён, файл сессии в исходники/отчёты
  не попадает.
- `gtg-live -steps U1` (LIVE PASS, 6/6): connect — восстановление auth key
  без хендшейка (delta=0); getSelf и getState — **динамический Invoke**
  (`users.getUsers`/`updates.getState`); getConfig (dc_options=19); persist
  (pts/date/salt/offset в user-vault); reconnect — повторный диалог без
  хендшейка; difference — `updates.differenceEmpty`.
- Прогрев user-аккаунта (2026-12-05): 2 сообщения владельцу, basic/megagroup/
  broadcast-канал созданы и содержат по 1 сообщению, имя аккаунта изменено,
  бот (@gtg_live_r8_check_bot) создан и назначен админом в megagroup и канале,
  invite-ссылки отправлены владельцу (не в репо). Добавление владельца в
  группы/канал блокируется его privacy (missingInvitee) — обходить не стали.
- `gtg-live -login-phone … -login-code … [-login-password …] -login-vault …`
  (U2): bootstrap новой auth key → auth.sendCode → `PendingLogin` в
  login-vault → auth.signIn → при 2FA `account.getPassword`+SRP
  (`auth.checkPassword`) → getSelf → новая сессия в login-vault.
  Дополнительно: `-login-qr` — вход через `auth.exportLoginToken`
  (tg://login-ссылка, владелец подтверждает в Telegram; используется,
  если вход кодом отвергнут или недоступен).
  **Живой прогон U2: Phase1 и доставка кода подтверждены** (sendCode PASS на
  production dc5, `auth.sentCodeTypeApp`, код доставлен в чат сервиса за ~1s,
  читается из диалогов аккаунта логина); **auth.signIn живо не подтверждён**:
  сервер стабильно отвечает `RPC 400 PHONE_CODE_EXPIRED` даже при коде
  и phone_code_hash возрастом 1–2s, при верной кодировке параметров
  (флаги проверены кодовым тестом), на том же DC5, где принят sendCode,
  и после resume-DC-фикса. QR-вариант: ссылка дважды отправлена владельцу,
  в окне ожидания (4м) вход не подтверждён. По критериям готовности вход
  пользователя — явно допустимое «не проверено живьём»; покрыт фейками:
  `client.TestLoginFlowFake` (happy, 2FA SRP с проверкой M1 на
  «сервере», неверный код, SESSION_REVOKED), `session.TestPendingLoginRoundTrip`,
  `session.TestNewLoginVaultLeavesOldVaultUntouched`.
  Заметка владельцу в Telegram 2026-12-05: запрошена либо подтверждение по
  ссылке, либо указание, что уведомления о входе отклоняются на его стороне.

## U1/U2 twink (next-r9, живой user, 2026-12-08)

- U1 PASS (новый twink StringSession, dc2, импорт через `session.ImportTelethon`):
  connect без хендшейка, getSelf PASS, getConfig PASS (dc_options=21),
  getState pts=115738, reconnect PASS, difference PASS, dialogs PASS (32),
  owner peer сохранён в vault из dialogs, send/edit/delete в owner-DM PASS
  (сообщение удалено сразу), echo SKIP (владелец не ответил за 10 минут).
- U2 (QR без человека) — PASS (2026-12-08, после раскрытия владельцем
  облачного 2FA-пароля, пароль нигде не логировался/не коммитился):
  bootstrap fresh auth key dc2 → auth.exportLoginToken PASS →
  auth.acceptLoginToken PASS (source twink принял) → повторный
  auth.exportLoginToken → RPC 401 SESSION_PASSWORD_NEEDED →
  account.getPassword + SRP `auth.checkPassword` PASS → auth.loginTokenSuccess
  (авторизован тот же аккаунт) → сессия сохранена в отдельном login-vault.
- U2R (отзыв тестовой авторизации через source twink) — PASS: current
  authorization в списке тестовой сессии имеет hash=0 (by design), тестовая
  авторизация сопоставлена с не-current записью source-сессии по
  (api_id, date_created) — единственное совпадение; account.resetAuthorization
  PASS; тестовая сессия: RPC 401 AUTH_KEY_UNREGISTERED (отозвана); source
  twink: updates.getState PASS (жив). Других сессий не трогали.
- C3 (PHONE_CODE_EXPIRED): онлайн-дифференциальная проверка невозможна —
  нет телефона/кода twink в этой сессии; wire-level дифференциал
  GTG == Telethon (auth.sendCode/auth.signIn/auth.exportLoginToken,
  побайтовая проверка) дефекта не выявил.

## Кросс-формат сессий и чистка (next-r10, Часть C, 2026-12-08)

- Telethon→GTG: `session.ImportTelethon` — живой PASS (next-r9, U1).
- GTG→Telethon: ExportTelethon покрыт `TestTelethonRoundTripAndVault` (PASS).
- GTG→Pyrogram (структурно, без живой авторизации Pyrogram-клиента):
  Account из twink-vault → `PyrogramString()` → Python Pyrogram
  `MemoryStorage.open()` — PASS (dc=2, api_id=37930389, auth_key 256B;
  user_id=0 — Telethon-формат его не несёт, см. KNOWN-ISSUES #9).
  Обратная попытка (строка Telethon в Pyrogram) — отказ:
  «unpack requires a buffer of 271 bytes» — форматы несовместимы по дизайну.
- GTG `ParsePyrogram` реализован и покрыт `TestPyrogramAndTelethonRoundTrip`
  (PASS).
- C3 (PHONE_CODE_EXPIRED): онлайн-дифференциал невозможен (нет
  телефона/кода в сессии); wire-level дифференциал GTG == Telethon
  (побайтовая проверка примитивов) дефекта не выявил.
- U1 echo: SKIP — владелец не ответил за окно 10 минут (код: gtg-live
  runU1, флаг -echo-window). Не считается PASS.
- Чистка: авторизация «Creds» (GTG API app, api_id=37930389,
  created 2026-12-08 09:49:33Z) отозвана через account.resetAuthorization —
  сопоставление по (api_id, date_created), единственное не-current
  совпадение; current (twink, api_id=37871058) и iPhone (api_id=1)
  не тронуты. Одноразовые отладочные хелперы (authlist/authreset/xdump)
  в репозиторий не попадают (удалены).
- Live-подтверждение защищённых методов: account.resetAuthorization
  вызван дважды за сессию (U2R и эта чистка) — только к GTG-тестовым
  сессиям, обе успешны.

## WebSocket (next-r9/next-r10, Часть A, 2026-12-08)

- Живьём (bot vault, `-steps W1 -ws-transport …`): intermediate PASS
  (dial 642ms; getConfig; reconnect; send/edit/delete; getDifference),
  abridged PASS (dial 609ms; всё то же), padded — ОТКЛОНЁН в next-r11 (B2):
  сервер /apiws роняет поток (1/4 PASS ранее), библиотека возвращает
  ErrWSPadded без сети, W1 отклоняет флаг сразу (см. docs/KNOWN-ISSUES.md #8).
  Close-код сервера теперь виден в ошибке (wsCloseError).
  updateShortSentMessage получен по WS на обоих стабильных транспортах;
  pushed updateNewMessage — SKIP (нет входящих от владельца); getDifference
  по WS PASS во всех прогонах.
- DC1..DC5: TLS+WS handshake probe PASS (next-r9; DC4/DC5 vesta/flora рабочие).

## MTProxy (next-r9/next-r10, Part B, 2026-12-08)

Полный набор через прокси (dial → getConfig → send → edit → delete →
reconnect → getDifference → req_pq=0), bot vault, `-steps X1|X2|X3`:

- ee endpoint #1 (443) — PASS полностью (dial 500ms).
- ee endpoint #2 (8443) — PASS полностью (dial 379ms).
- ee endpoint #3 (443) — PASS полностью (dial 391ms; замена прежнего
  ee-эндпоинта).
- ee endpoint #4 (8443) — PASS полностью (dial 576ms).
- ee endpoint #5 (443) — FAIL ×2: «proxy connection rejected» после
  ~2.2s (публичный эндпоинт мёртв).
- dd endpoint (443) — FAIL ×3: dial PASS (init принят), getConfig EOF
  (~300–800ms) — прокси принимает обфускацию и роняет upstream; мёртв.
- отрицательные: ee с байтом-флипом в ключе → чистая ошибка
  «proxy connection rejected» (5.4s), без паники и зависания. ee с чужим
  доменом в SNI (xapama.ozon.ru при рабочем ключе) → соединение проходит:
  этот прокси авторизует по ключу, SNI — лишь маскировка для DPI,
  «неверный SNI = ошибка» не воспроизводится.
- plain (X1, секрет без префиксов) — НЕ ПРОВЕРЕНО ЖИВЬЁМ
  (эндпоинт не предоставлен); покрыто фейками.
- Адреса и секреты в репо не хранятся.

## Матрица чатов (§11, next-r7)

| Вид чата | Живой статус | Основание |
|---|---|---|
| private (личка владельца) | PASS | L4, U1, send-file, L12 |
| supergroup (Hotaru Userbot) | PASS | L9/L13-прогоны, mtclean (104 своих сообщения удалены) |
| channel | PASS | L13 27/27, mtclean (75 удалено) |
| basic group | PASS | «GTG Test Group» (владелец вступил): живой MTProto send/edit/delete (сообщение создано, отредактировано, удалено), вход по invite-ссылке |
| forum | PASS | «GTG Test Forum» (форум-мегагруппа): топики «Общий»/«Релизы» созданы, сообщение в топик доставлено, `messages.getForumTopics` = 3, бот — админ |
