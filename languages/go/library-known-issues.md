# DigiTFactory.Go.Libraries — фактический статус и известные ограничения

> Это capability guard для генерации сервисов, а не release notes. Статус снят с **текущего
> worktree** `DigiTFactory.Go.Libraries` (`go.mod`: Go 1.23). Core-изменения и их тесты могут
> быть изменены или ещё не закоммичены, поэтому ниже это всегда называется
> **current-worktree/local evidence**, а не возможностями опубликованного релиза.
>
> Наличие исходника или теста локально не доказывает, что API есть в `@latest`, что CI уже
> прошёл или что модуль опубликован. Перед использованием зафиксируй точную проверенную
> ревизию модуля, проверь её `git status`/тег и повтори `references/quality-gates.md`.
> Локальный `replace` — только инструмент разработки, не доказательство публикуемости.

## Core-путь: только current-worktree/local evidence

Допустимая цель текущей генерации — **Single + FullEventSourcing + PostgreSQL + InMemory**.
Даже её нельзя объявить готовой без всех поведенческих QG и запуска на чистом PostgreSQL.

| Возможность | Фактический API текущего worktree | Граница доказательства |
|---|---|---|
| Выполнение операции агрегата | `tacticalpatterns.NewAggregateExecutor`; `Execute` загружает latest-модель, выполняет operation и синхронно ждёт `PublishFunc` | `Exception` не публикуется; инфраструктурная/контекстная ошибка возвращается отдельно от доменного результата |
| Durable InMemory dispatch | `events.DurableEventBus`, `SubscribeDurable`; durable handlers идут последовательно до projection/general handlers | Ошибка durable handler останавливает dispatch и возвращается с `%w`. Ошибка обычной проекции логируется, но **не** превращает durable success в ошибку публикации |
| PostgreSQL Full ES | `NewFullEventSourcingRepository`, `GetByID`, `GetByIDThroughVersion`, `SaveEventExpected` | Expected-version append сериализует стрим advisory lock и в одной транзакции сравнивает `COALESCE(MAX(version), 0)` с expected. Используй `ErrVersionConflict`/`VersionConflictError` через `errors.Is`/`errors.As` |
| Replay/rehydration | `NewRehydrator[T](empty, apply)`, `NewAggregateModelRepository[T]` | Библиотека сортирует копию entries по версии; decode JSON и изменение состояния обязаны реализовать доменные callbacks. Historical replay через version/correlation отделён от Query API |
| PostgreSQL Read Store | `NewMappedReadRepository[T]`, `NewMappedReadModelStore[T]`, явный `ReadModelMapping[T]` | Mapped upsert атомарно пропускает stale/same-version writes и требует unique constraint по ID. `DeleteAsync` возвращает `ErrDeleteUnsupported`: tombstone-семантики нет |
| Rebuild | `NewPostgresBatchEventReader`, `NewRebuildService`, `RebuildProjector.Reset/Apply` | Keyset-пагинация по `(ID, Version)`, bounded batches, фильтр контекста. Атомарность Reset+Apply и координация с live writes остаются ответственностью проекции и вызывающего |
| Проверки библиотеки | В worktree есть unit/no-skip/race/real-PG suites и соответствующая CI-конфигурация | Это локальное evidence для повторного запуска, **не отчёт о зелёном CI данной ревизии и не публикация** |

## Scaffold / unsupported — не выбирать для работающего Core

Слово «реализован» в старом README или наличие конструктора не меняет этот статус. Эти ветки
можно исследовать отдельно, но нельзя молча генерировать как поддерживаемый сервис.

| Пакет / профиль | Статус | Почему Core DoD сейчас не доказан |
|---|---|---|
| `SnapshotAfterN` / `SnapshotAggregateModelRepository` | **experimental, current-worktree/local only** | `SaveEventWithStateExpected` атомарно пишет event и snapshot на каждом N-м ordinal; Nth без full state откатывается. Snapshot+tail latest/historical/correlation и concurrent append проверены на real PG. Caller обязан передать корректное состояние ПОСЛЕ текущего события; historical backfill/repair и координация live writes не заявляются |
| `StateOnly` / `StateStore` | **experimental, current-worktree/local only** | `SaveState` хранит полный marked `full-aggregate-v1` JSON с expected-version transaction; full-state update/concurrency/not-found проверены на real PG. `GetByID`/history/correlation/Rebuild и SaveEvent возвращают explicit unsupported/full-state-required. Старые unmarked full-state/diff строки отклоняются; migration/interoperability не заявляются |
| `eventbus/kafka` | **scaffold / unsupported** | Нет проверенного сквозного durable ES → publish → consume → project контура; Kafka не реализует текущий `DurableEventBus`, а реальный broker/lifecycle/ordering/ack gate не выполнен |
| `eventbus/postgres` | **experimental, current-worktree/local only** | Producer/consumer, typed VO, PublishTx, failed-handler retry, concurrent claim и Stop имеют real-PG integration evidence. Гарантия at-least-once; внешние side effects не exactly-once, а generated Cqrs/CEQRS profile ещё не прошёл E2E |
| `queryrepository/redis` | **scaffold / unsupported** | `SET` — last-writer-wins без version guard; нет полного контракта `ReadRepository` (`GetAllAsync`) и доказанного rebuild/идемпотентности |
| `queryrepository/scylla` | **scaffold / unsupported** | Нет versioned upsert/tombstone-семантики и контекстного idiomatic-Go контракта; replay/rebuild equivalence и реальные интеграционные проверки не доказаны |
| `Cqrs` / `Ceqrs`, отдельные Command/Event/Query процессы | **scaffold / unsupported** | Зависят от ещё неподдерживаемого распределённого dispatch и не имеют проверенного generated-profile E2E. Таблицы в deployment guide — целевой дизайн, не заявление поддержки |
| Mongo Event Store | **вне проверенного Core** | Не использовать по умолчанию: полнота/порядок replay, expected version и Rebuild должны быть отдельно доказаны на реальном Mongo до смены статуса |

Если пользователь просит одну из этих веток, назови ограничение и уточни объём эксперимента.
Не подменяй её молча поддерживаемым Single и не выдавай компиляцию пакета за готовность.

## Ловушки текущего API

### Две версии имеют разный смысл

- `DomainEvent.Version()` (`Ver`) — версия агрегата, **над которой** выполнили команду
  (acted-on). Передавай её как `expectedVersion` в `SaveEventExpected`.
- `event.Command.Version()` — версия результирующей модели. Именно её сохраняй в
  `DomainEventEntry.Version` и используй как версию Read Model при incremental projection.
- При Rebuild вход уже является `DomainEventEntry`: проекция берёт `entry.Version`. Нельзя
  использовать acted-on `DomainEvent.Version()` для версионирования Read Model и нельзя
  вычислять версию через `GetEventCount + 1`.

Пример проверки: acted-on = 100, resulting = 101. После команды Event Store и Read Model
должны содержать версию 101, а optimistic append вызывается с expected = 100.

### Expected-version — отдельная capability

`SaveEventExpected` находится в `ExpectedVersionEventStoreRepository`, а не в базовом
`EventStoreRepository`. На composition root проверь capability и завершись с ошибкой, если её
нет. Не откатывайся молча на `SaveEvent`: он не выполняет optimistic concurrency check.

### Сигнатуры и checked-варианты сверяй с выбранной ревизией

В текущем worktree:

```go
events.NewCommandToAggregateNow(correlationToken, commandName, subjectName)
events.NewCommandToAggregate(correlationToken, commandName, subjectName, version)
```

`NewCommandToAggregateNow` сам ставит UTC Unix-миллисекунды; старый пример с дополнительным
числовым аргументом не соответствует текущему API. Для ошибок создания события используй
`NewDomainEventFromResultChecked`, а не отбрасывающий ошибку `NewDomainEventFromResult`.
Для модели с метаданными есть `NewBaseAnemicModelWithCommandMetadata`; checked-конструктор
`NewBaseAnemicModelChecked` позволяет не потерять ошибку nil-ключа.

### Read Store имеет два разных режима

- Документный `ReadModelStore.UpsertAsync(ctx, id, model)` и его `LegacyReadModelStore` —
  **unversioned last-writer-wins**; физический delete не является tombstone.
- `MappedReadModelStore[T].UpsertAsync(ctx, model)` — versioned Core-вариант с явными
  `ID`/`Version`/`Bind`/`Scan`. Не путай его сигнатуру с generic-интерфейсом и document store.

### Ошибки проекций и Rebuild не скрывай

InMemory после durable success логирует ошибку обычной проекции и продолжает остальных
подписчиков. Поэтому нужны наблюдаемость, проверка проекций и Rebuild; нельзя утверждать, что
HTTP success доказывает актуальность Read Model. Сам `RebuildAsync` возвращает ошибки Reset,
Read, Apply и cancellation, но не обещает транзакционную атомарность всего rebuild и не
координирует concurrent live writes — это надо явно решить и протестировать на уровне сервиса.

## Запрещённые «обходы»

- Не пиши собственный Event Store, replay service или versioned upsert вместо текущих Core API.
- Не заменяй `SaveEventExpected` связкой `GetEventCount`/`SaveEvent` и не подавляй
  `ErrVersionConflict`.
- Не используй Event Store/replay для обычного Query и не читай Query напрямую из Command DB.
- Не добавляй `t.Skip`, mock PostgreSQL или `continue-on-error`, чтобы получить зелёный статус.
- Не объявляй локальные незакоммиченные API опубликованным релизом и не оставляй локальный
  `replace` в воспроизводимой CI/release-сборке.
