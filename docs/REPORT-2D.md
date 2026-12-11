# GTG arch-v2 — итоги двух дней (наша работа + работа друга)

Цель-тезис (docs/GOAL.md): библиотека существует, чтобы даже при
компрометации процесса (CVE, вредоносный сервер) атакующий обязан
реверсить код — мы выигрываем драгоценное время. Честные формулировки:
обфускация — порог для массового анализа, не «невозможно взломать»;
отладчик с правами — фундаментальный предел.

## I. Наша работа

### 1. Этапы 0–7: перенос архитектуры (zero-codegen)

- Строки Go 297,182 → 45,160 (−85%), пакеты 83 → 46, дерево 12.0 → 3.2 MiB.
- Dynamic-first ядро: `tl`/`tlpack` (без кодогенерации), схема слой 237,
  snake_case-методы, `Invoke(ctx, name, Params)` с `"_"`-маркерами;
  rpc_result 0xf35c6d01, msg_container 0x73f1f8dc литералами
  (result:**string**, vector<%Message>).
- Крипто-гибкость: ml-kem-768 / x25519 / hybrid-mlkem768-x25519
  (circl v1.6.5), vault v3 GTC1, track-режим updates + getDifference.
- Метрики: build peak RSS 902.6 → 792.6 MiB; 64 MiB 1 vs 8 линий
  72.4s → 12.1s (≈6×); живой send-file PASS (group 4304786869,
  channel 2051604740, сообщения удалены).
- Инфраструктура: cmd/gtg-live (матрица L1–L14), schema-update manual,
  ci.yml, документы (ARCHITECTURE-V2, SCHEMA, CODEC, RUNTIME, LIVE,
  MIGRATION, API-STABILITY, BOTAPI, EXAMPLES и др.).

### 2. Обфускация — полностью

- garble v0.18.0 `-literals` (запрещённый `-tiny` не используется;
  позже вычищен и из .ps1), go1.27.5 вне modcache, GOTOOLCHAIN=local.
- Замеры: normal 13,783,491 б → obfuscated 36,106,467 б → +BLA
  37,278,102 б.
- Строки вырезаны (normal → obfuscated): api.telegram.org 1→0,
  GTG_LIVE 3→0, i-execute 1993→0, пути github.com/i-execute/GTG 1969→0.
- BLA-харден (bla-agents 3.9.1, intensity=bankrupt, Node 22), verify ok.
- Живой смоук обфусцированного+хардненного бинаря (бот 9029278199,
  свои чаты): L1 PASS (getMe, send/edit/delete, документ sha256,
  getUpdates), L2/L5/L7 PASS (initConnection layer=236, handshake,
  getState → updates.differenceEmpty).
- docs/SECURITY.md: модель угроз, замеры, честные пределы.

### 3. Тесты: только в workflow + аудит нужных

- docs/TEST-AUDIT.md: из дерева вырезаны бенчи (core/client/tl/vault),
  live-интеграции (botapi/client/bootstrap/runtime/schema), soak,
  telethon, cmd/gtg-live-тесты, html-тесты.
- Корпус tests-archive: 137 зелёных тестов + 27 фикстур (testdata);
  restore-tests.sh ставит их в дерево перед гейтом.
- Дерево релиза без тестов: −19,599 строк; testdata тоже уведены.
- Гейт: scripts/test-essential.sh (и -race вариант; исключает checkout
  tests-archive). Чистый клон → restore → 23 пакета ok, 0 FAIL;
  race — зелёный. Все пакеты из аудита покрыты.

### 4. Чистка релизного дерева

- Вырезано 25 файлов: тесты, testdata, устаревший ARCHITECTURE.md
  (эпоха next-r7 с несуществующими пакетами).
- tools.go пинит goleak (иначе `go mod tidy` без тестов его выбрасывает),
  scan-traces.sh починен (unbound `files`), gofmt/vet чисты.

### 5. Release-путь

- release.yml, build-dist.sh/.ps1: релизные артефакты обфусцированы
  (garble -literals), BLA-харден по умолчанию, dist-матрица 6 бинарей
  (gtg/gtg-live × linux-amd64/linux-386/windows-amd64) + SHA256SUMS.
- docs/RELEASE.md актуализирован; docs/CONTINUATION.md — промпт
  продолжения; check-obfuscated.sh — скрипт замеров.

### 6. Интеграция с потоком друга

- Мерж MTProto 2 stream (98097fe) без force; их API (Caller с
  Call/InvokeAny/ActiveRegistry, ObjectResult, tlpack.Value) стал
  основой; наши тесты под него адаптированы, архив пересобран.
- Параллельная работа двух агентов в одной ветке: fetch+merge перед
  каждым пушем, малые коммиты, main/теги не трогались.

## II. Работа друга (Scrooge)

### 1. MTProto 2 stream (первый мерж)

MTProto 2.0 (packetBox, Stream, coalesced framing), фикс −404,
SchemaSnapshot (атомарный снапшот schema/registry/layer), Managed
generations, ObjectResult, CDN Turbo, default BLA hardening
(harden-bla.sh/.ps1), zero-codegen schema/builtin.go.

### 2. Кросс-языковой бенч-стенд (benchmarks/)

Воспроизводимый стенд GTG vs Rust (teloxide 0.17 / grammers 0.12) vs
Python (aiogram/kurigram): benchmarks/README.md, docs/BENCHMARKS.md,
бинарники в benchmarks/bin (артефакты Rust/Python в git не входят).

### 3. Глубокие оптимизации — 21 коммит (10–11 декабря), +4000/−798 строк

- core: AES-NI (encrypt-only schedule), SHA-NI multi-block, L1D-tiled
  IGE, register-resident chaining IGE+SHA, single-block KDF/SHA-256
  (1.10M ops/s на 64B), cap outbound padding 64B.
- tlpack/schema/client: zero-alloc EncodeTo/DecodeWithArena, компактный
  56B Value, flat ctor table, dirty-bit fast paths, lazy builtin init,
  stack cycle guard, one-pass short calls, общий scalar-slot для int/double.
- botapi/runtime/bootstrap: pool JSON-буферов, fast-path flat Params,
  zero-reflection OK envelope, single-pass JSON updates, coalesced framing.
- transport: reuse TCP writev descriptors, учёт partial frames.
- фиксы: вложенность envelope, bounded reads, owned update attributes,
  saturate retry, отвязка alias при смене конструктора, nil fieldMask,
  удалён мёртвый SHA256MSG1.
- ci(build): унификация флагов garble/BLA, race-гейт tests-archive,
  верификация бинарей в release.yml; +2 коммита в tests-archive
  (codec ownership, protocol bounds, tracked frame writes, SRP-fake sync).

### 4. Замеры (медианы 5 прогонов, Windows x86-64, Ryzen 5 5500H)

| Нагрузка | GTG (после) | Rust | Соотношение |
| --- | --- | --- | --- |
| Cold start + getMe | 18.04 ms | 32.29 ms | 1.79× быстрее |
| MTProto crypto 64 B | 1,187,846 ops/s | 784,077 | 1.51× |
| MTProto crypto 4 KiB | 358.5 MiB/s | 116.1 | 3.09× |
| MTProto crypto 512 KiB | 372.2 MiB/s | 123.2 | 3.02× |
| TL sendMessage (reuse) | 5,242,024 (0 allocs) | 2,396,312 | 2.19× |
| TL 512 KiB (reuse) | 43.28 GiB/s | 18.22 | 2.38× |
| Full MTProto 2.0 pipeline | 971,209 / 625,412 ops/s | 544,820 | 1.78× (reuse) · 1.15× (fresh) |
| Bot API typed 32 workers | 26,862 req/s (p99 4.99 ms) | 31,644 (p99 6.52 ms) | Rust +15% RPS, GTG p99 ниже 1.31× |
| TL sendMessage (новые объекты) | 1.33 млн оп/с | 2.33 млн | Rust быстрее в этом режиме |
| Schema compile / Peak RSS | 5.5 ms / 15.11 MiB | build-time / 10.41 MiB | 0 кодогенерации |

Эффект глубокого ревью оптимизаций (до → после): MTProto 512KiB
333.5 → 368.4 MiB/s; полный путь (новые объекты) 552 → 594 тыс. оп/с;
полный путь (буфер+арена) 875 → 897 тыс. оп/с; TL sendMessage (новые)
1.11 → 1.33 млн оп/с; TL sendMessage (буфер+арена) 5.23 → 5.45 млн оп/с
при 0 аллокаций; Bot API typed 32w 26.2 → 26.7 тыс. зап/с.

## III. Итоговое состояние

- arch-v2 = b288288 (наша работа + весь стек друга; чистый FF, пуш
  выполнен). main (294f744) и теги не тронуты.
- tests-archive = 5945ddb (корпус + фикстуры + его 2 коммита).
- GTG-bench (v0.0.1) не менялся; стенд живёт в benchmarks/ основного репо.
- Сквозная валидация dist-матрицы локально упиралась в 2 ГБ RAM
  песочницы (OOM на botapi → SIGBUS → смерть FUSE); его b288288 добавил
  верификацию бинарей в release.yml — на CI-раннере путь закрыт.

## IV. Честные пределы (повторяются в SECURITY.md)

Обфускация — порог для массового анализа. Отладчик с правами над живым
процессом — фундаментальный предел для любого userspace-софта. 2FA —
полный SRP (PBKDF2-HMAC-SHA512 / HMAC-SHA256-Ex / ModExp 2048), не фасад.
