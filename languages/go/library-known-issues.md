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
| Staged aggregate operation | `tacticalpatterns.Commit[T]`; `ValidateCommand` → `ValidateState` → `ToAggregateResult`, явные `Without*` терминалы | Все command specs вычисляются один раз; state пропускается после command Exception. Failed Success — programmer error, unknown severity fail-closed. Input-aware validator хранит только immutable private input |
| Publishable result boundary | `events.NewDomainEventFromResultChecked` | Success/WithWarnings создают событие; Exception/unknown возвращают `ErrAggregateResultNotPublishable` и nil event. Legacy `NewDomainEventFromResult` возвращает nil для тех же статусов |
| Static QG subsets | Отдельный `tools/qg`: 34 ограниченных analyzers; полный список и subsets — `references/qg-catalog.md` и `tools/qg/README.md`. Плюс `packaging_test.go` (QG-617) и templates QG-618 | Только документированные direct/static cases; `specpure` принимает лишь zero-field structs и не доказывает immutable VO input; `publishable` не заменяет runtime guard. Enforcing gate — прямой `dtfqg`, не только `go vet -vettool` exit code |
| Выполнение операции агрегата | `tacticalpatterns.NewAggregateExecutor`; `Execute` загружает latest-модель, выполняет operation и синхронно ждёт `PublishFunc` | `Exception` не публикуется; инфраструктурная/контекстная ошибка возвращается отдельно от доменного результата |
| Durable InMemory dispatch | `events.DurableEventBus`, `SubscribeDurable`; durable handlers идут последовательно до projection/general handlers | Ошибка durable handler останавливает dispatch и возвращается с `%w`. Ошибка обычной проекции логируется, но **не** превращает durable success в ошибку публикации |
| PostgreSQL Full ES | `NewFullEventSourcingRepository`, `GetByID`, `GetByIDThroughVersion`, `SaveEventExpected` | Expected-version append сериализует стрим advisory lock и в одной транзакции сравнивает `COALESCE(MAX(version), 0)` с expected. Используй `ErrVersionConflict`/`VersionConflictError` через `errors.Is`/`errors.As` |
| Replay/rehydration | `NewRehydrator[T](empty, apply)`, `NewAggregateModelRepository[T]` | Библиотека сортирует копию entries по версии; decode JSON и изменение состояния обязаны реализовать доменные callbacks. Historical replay через version/correlation отделён от Query API |
| PostgreSQL Read Store | `NewMappedReadRepository[T]`, `NewMappedReadModelStore[T]`, явный `ReadModelMapping[T]` | Mapped upsert атомарно пропускает stale/same-version writes и требует unique constraint по ID. `DeleteAsync` возвращает `ErrDeleteUnsupported`: tombstone-семантики нет |
| Rebuild | `NewPostgresBatchEventReader`, `NewRebuildService`, `RebuildProjector.Reset/Apply` | Keyset-пагинация по `(ID, Version)`, bounded batches, фильтр контекста. Атомарность Reset+Apply и координация с live writes остаются ответственностью проекции и вызывающего |
| Проверки библиотеки | Required unit/no-skip/race/lint и real-service jobs; evidence привязано к точному PR SHA и run | До появления фактического hosted run это не green CI. Локальные и hosted результаты различаются; ссылка на итоговый run хранится в review report, а не подменяется наличием workflow |

## Experimental / scaffold / unsupported — ограничения обязательны

Слово «реализован» в старом README или наличие конструктора не меняет этот статус. Эти ветки
можно исследовать отдельно, но нельзя молча генерировать как поддерживаемый сервис.

| Пакет / профиль | Статус | Почему Core DoD сейчас не доказан |
|---|---|---|
| `SnapshotAfterN` / `SnapshotAggregateModelRepository` | **experimental, real-service PR CI; не verified/release** | `SaveEventWithStateExpected` атомарно пишет event и snapshot на каждом N-м ordinal; Nth без full state откатывается. Snapshot+tail latest/historical/correlation и concurrent append проверены на real PG. Caller обязан передать корректное состояние ПОСЛЕ текущего события; historical backfill/repair и координация live writes не заявляются |
| `StateOnly` / `StateStore` | **experimental, real-service PR CI; не verified/release** | `SaveState` хранит полный marked `full-aggregate-v1` JSON с expected-version transaction; full-state update/concurrency/not-found проверены на real PG. `GetByID`/history/correlation/Rebuild и SaveEvent возвращают explicit unsupported/full-state-required. Старые unmarked full-state/diff строки отклоняются; migration/interoperability не заявляются |
| `eventbus/kafka` | **experimental, real-Kafka PR CI; не verified/release** | RequireAll, aggregate-ID Hash, typed envelope, manual commit, failure/restart/ordering и lifecycle проходят real-broker suite. At-least-once duplicates и default poison-retry сохраняются; `DurableEventBus` и generated Cqrs E2E не заявляются |
| `eventbus/postgres` | **experimental, real-service PR CI; не verified/release** | Producer/consumer, typed VO, PublishTx, failed-handler retry, concurrent claim и Stop имеют real-PG integration evidence. Гарантия at-least-once; внешние side effects не exactly-once, а generated Cqrs/CEQRS profile ещё не прошёл E2E |
| `queryrepository/redis` | **experimental, real-Redis PR CI; не verified/release** | Полный SCAN/deterministic paging, model-scoped keys, TTL и atomic Lua int64 version guard проходят real-service suite. Legacy mode остаётся last-writer-wins; Delete физический, late replay может воскресить модель — RS-010 не заявляется |
| `queryrepository/scylla` | **experimental, real-Scylla PR CI; не verified/release** | `(model_type,id)`, native paging, LWT version guard и explicit legacy migration проходят real-service suite. Numbered paging и versioned Delete unsupported; pages не snapshot при concurrent writes, unversioned mode допускает late-replay resurrection |
| `Cqrs` / `Ceqrs`, отдельные Command/Event/Query процессы | **scaffold / unsupported** | Зависят от ещё неподдерживаемого распределённого dispatch и не имеют проверенного generated-profile E2E. Таблицы в deployment guide — целевой дизайн, не заявление поддержки |
| Mongo Command Store | **experimental, real-Mongo replica-set PR CI; вне verified Core** | ObjectID+aggregate_id/version, standard UUID BSON, ordered FullES/Snapshot/State, expected-version concurrency и cleanup проходят real-Mongo suite. Нет заявления о generated Rebuild E2E, legacy BSON interoperability или production profile |

Если пользователь просит одну из этих веток, назови ограничение и уточни объём эксперимента.
Не подменяй её молча поддерживаемым Single и не выдавай компиляцию пакета за готовность.

## Ловушки текущего API

`invariants.ValidateCommand` — compatibility API: плоский список не выражает command/state стадии и не
доказывает каноническую агрегацию `Commit`. Для новых операций используй staged builder. Одинаковые method
sets `BusinessOperationAssertion` и `BusinessOperationValidatorSpec` не являются stage marker; стадия задаётся
только методом builder.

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
