# Миграция с main на arch-v2

Краткий путь для потребителей кода main.

## Кодогенерация удалена

Закоммиченного сгенерированного tl-кода больше нет. Реестр схемы строится из
schema/testdata/*.tl при первом обращении (schema/builtin.go). Если вам нужен
генератор: cmd/tlgen остаётся, его вывод закоммиченным не является.

## Клиентские вызовы

Было (typed, генерировалось): `client.Call(ctx, tlgen.MethodX{...}.Request())`.
Стало: `connection.Call(ctx, tl.Dynamic{Name: "messages.sendMessage", Fields: map[string]any{...}})`
или `connection.Invoke(ctx, "messages.sendMessage", client.Params{...})`
(где вложенные конструкторы передаются как `map[string]any{"_": "inputPeerUser", ...}`).
Полный каталог вызовов — cmd/gtg-live/req.go (готовые обёртки).

## Корневой фасад

`gtg.NewBot(...)` теперь принимает `ObjectInvoker`
(`CallObject(ctx, name, fields map[string]tlpack.Value)`) вместо TypedCaller;
результаты — `*tlpack.Object`, навигация через Field/EachField.

## Хранилище сессий

Vault v3 с ID алгоритмов (magic `GTC1`); v2 читается, запись всегда v3.
Секреты — через secret.Box (зануление, маска, mlock на Unix).

## Гибридный KEM (opt-in)

`crypto.NewHybridKEM("hybrid-mlkem768-x25519", ...)` — не включён по умолчанию;
включение фиксируется ID в vault, откат без AllowDowngrade невозможен.

## Тесты

Тесты и фикстуры живут в ветке tests-archive. Восстановление:
`scripts/restore-tests.sh` (или `git archive origin/tests-archive | tar -x`),
удаление: `scripts/strip-tests.sh`. CI накладывает архив автоматически.

## Порядок обновления

1. Обновить зависимость до коммита arch-v2 (как GTG-bench: require на
   псевдо-версию коммита, go mod tidy && go mod verify).
2. Заменить typed-вызовы на Dynamic/Invoke (см. выше).
3. Прогнать go vet ./... и go test -p 1 ./... с восстановленными тестами.
4. Для турбо-режима и гибридного KEM — см. docs/ARCHITECTURE-V2.md.
