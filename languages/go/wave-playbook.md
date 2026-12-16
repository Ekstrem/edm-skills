# Wave-playbook — параллельные слои для большой Go-генерации

Для сервиса с несколькими командами, queries, Event Store и проекциями работай волнами. Сначала один
золотой vertical slice до конца, затем репликация независимых срезов. Не распараллеливай общие файлы без
замороженных контрактов и не создавай домен по догадке.

## Выбор схемы

- **Default — вертикальный golden slice.** Lead проводит одну command/query пару через Domain → executor →
  durable Event Store → projection → Query → self-hosted API → Rebuild. Фиксирует фактические API, ловушки и
  test evidence в implementation notes. Независимые operation slices затем можно делегировать.
- **Слои — только для большого параллельного объёма.** Domain / application / storage / API разрабатываются по
  замороженным контрактам с ревизиями. Общие serializers, mappings, composition root и manifests имеют явного
  владельца; concurrent edits без координации запрещены.

QG-615 one-type-per-file здесь не действует: вертикальный срез означает независимые файлы/пакеты там, где это
естественно для Go, а не механическое копирование C# partial-классов.

## Последовательность

1. **W0 — контекст и dependency boundary.** Прочитай пять канвасов и `library-known-issues.md`, сверь фактический
   API выбранной Go library revision. Зафиксируй routes, DTO, commands/events/VO/MV, acted-on/resulting versions,
   health path и правила ownership. Локальный `replace`/development modfile не становится CI/release evidence.
2. **W1 — золотой доменный срез.** VO/model, одна операция через canonical `Commit`, все её specifications,
   state transition и co-located tests. Добавь intentional analyzer violation и подтверди, что прямой `dtfqg`
   падает; убери нарушение после проверки.
3. **W2a ∥ W2b — persistence.** Durable append/replay/expected version ∥ typed VO registry, versioned Read Store,
   общий projection `Apply` и `Reset`. Общий mapper/serializer согласуется одним владельцем.
4. **W3 — application/API.** Executor не подменяется ручным model construction; Query читает только Read Store.
   HTTP routes, health и DTO строго по замороженному контракту; никаких импровизированных endpoints.
5. **W4 — acceptance.** Self-hosted все commands/queries и negative paths, real-PostgreSQL lifecycle, replay,
   idempotency, clean Rebuild, named manifests. Только после этого расширяй slices или начинай selected hardening.

## Гейты между волнами

```bash
gofmt -l <changed-go-files>
go build ./...
go vet ./...
go test -count=1 -json ./... > go-test.json
python scripts/verify_go_tests.py --events go-test.json --manifest test-manifest.json
/path/to/dtfqg ./internal/domain/...
```

Перед W4 дополнительно выполни integration manifest на реальной disposable PostgreSQL БД. Перед review — hosted
race/lint и фактический supported Single profile. Наличие workflow или успешная компиляция не заменяет зелёный run.

Отчёт каждой волны содержит: фактически изменённые файлы, замороженные контракты, выполненные команды и точные
результаты, experimental/unsupported поведение и оставшуюся работу. Красный gate возвращает работу на волну;
«почти готово» не является DoD.

## Правила параллельности

- Существующие канвасы не перезаписываются; конфликт/неоднозначность — одна консолидированная эскалация владельцу.
- Изменение контракта — новая явная ревизия, не локальная правка consumer под уже замороженный producer.
- Runtime/API обходы только из `library-known-issues.md`; новые static QG subsets не выдаются за полный .NET parity.
- Интегрирующий агент читает финальный diff, запускает полные tests и не удаляет/не перезаписывает чужие изменения.
