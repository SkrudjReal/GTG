# Аудит тестов (релизный гейт)

Принцип (docs/GOAL.md): тесты должны защищать от реальных поломок —
кодирования протокола, крипто, сессий, анти-даунгрейда. Всё остальное —
не релизный гейт.

## Нужные (запускаются в workflow)

| Пакет | Что защищает |
|---|---|
| core | IGE/MTProto-примитивы, handshake, аутентификация, SRP, CDN, контрольная сумма |
| crypto | AEAD/KDF/KEM/Hash, гибрид ML-KEM+x25519, отказ от отката |
| secret | зануление и маскирование секретов |
| session | vault v3/v2, AAD кадров, login-состояния |
| internal/bootstrap | ключи авторизации, зашифрованная сессия, служебные кадры |
| client | протокольное состояние, login-flow, e2e на фейк-сервере, векторы результатов, эволюция схемы |
| tl, tlpack | кодек, дифференциальные и property-тесты, fuzz |
| schema | валидация, смена слоёв, анти-даунгрейд, roundtrip-свойства |
| updates, views, entities, vault | машина обновлений, представления, сущности |
| api, auth | object-путь вызовов на фейках |
| turbo | движок N-линийного переноса |
| cmd/tlgen | fuzz парсера схемы (цепочка поставки схемы) |
| корень | фасад Bot/User |

## Вырезано (не в workflow, удалено из tests-archive)

| Файлы | Причина |
|---|---|
| *_bench_test.go (core×10, client, tl, vault) | бенчмарки вынесены в GTG-bench |
| live_integration_test.go (client, botapi, bootstrap, runtime), schema/live_a2_test.go | требуют живой сети и токенов; процедура в docs/LIVE.md |
| client/soak_fake_test.go | длительный soak, шум для гейта |
| session/telethon_test.go | тяжёлое внешнее окружение (python/Telethon) |
| html/html_test.go | косметика рендера, не безопасность |
| cmd/botapigen/main_test.go, cmd/gtg-live/main_test.go | dev-инструменты, не библиотека |

Исключение: core/bench_support_test.go — чистый хелпер (sizeName), остаётся.

## Гейт

CI: scripts/test-essential.sh — восстановление из tests-archive + go vet +
go test по нужному набору (после обрезки архива = go test ./...). Race-джоба —
тот же набор с -race.
