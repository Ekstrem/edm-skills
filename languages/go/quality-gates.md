# Go Quality Gates — поведение и воспроизводимые проверки

> Это **поведенческие acceptance gates**, а не выдуманные аналоги Roslyn-анализаторов.
> Идентификаторы `GO-QG-*` локальны для этого руководства: в Go-библиотеке нет анализаторов,
> которые автоматически доказывают эти правила. Каждый gate закрывается наблюдаемым тестом,
> командой и сохранённым результатом на точной ревизии; компиляция сама по себе недостаточна.
>
> Сначала выполни Core DoD из роутера, затем обязательные CI gates ниже. Ограничения API и
> unsupported-профили — в `library-known-issues.md`.

## Каталог

| Gate | Обязательное поведение | Минимальное доказательство |
|---|---|---|
| GO-QG-001 | Реализованы **все** handled commands и queries из существующих канвасов, без выдуманных и пропущенных операций | Трассировка canvas → endpoint → handler → тест; happy path и доменные отказы каждой команды, happy/empty/not-found каждого query |
| GO-QG-002 | Команда ждёт durable ES append; durable ошибка возвращается и останавливает последующие handlers | Fault-injection тесты `Publish` и `PublishAsync`, `errors.Is`, отсутствие ложного 2xx/projection/outbound после сбоя |
| GO-QG-003 | Query читает **только Read Store** | Query handlers зависят от `ReadRepository`/typed read interface; нет Event Store, Command DB, replay или `pgx` в query application layer |
| GO-QG-004 | Проекция и ES используют resulting `Command.Version()`, а optimistic guard — acted-on `DomainEvent.Version()` | Тест с разными acted-on/resulting версиями проверяет обе; nil `event.Command` даёт ошибку, не panic |
| GO-QG-005 | Append атомарно проверяет expected version | Два concurrent append с одним expected на реальном PG: ровно один success и один `ErrVersionConflict`; rollback освобождает lock |
| GO-QG-006 | Full ES replay восстанавливает latest и историческое состояние | Тесты `Rehydrator`/`AggregateModelRepository`: перемешанный ввод, through-version, correlation, пустой стрим, ошибки callbacks |
| GO-QG-007 | Incremental projections идемпотентны и versioned | Duplicate/stale/same-version-other-payload не меняют состояние; newer меняет; проверены все MV и secondary state |
| GO-QG-008 | **Incremental == clean Rebuild** | Общий `Apply`; `Reset` очищает всё; deep equality после событий и после Rebuild, несколько batches и повторный Rebuild |
| GO-QG-009 | Persistence contracts проверены на **реальном PostgreSQL**, без skip | Отдельный integration job, новая пустая БД, JSONB/NULL/Unicode/int64/UTC, concurrency, cleanup с проверкой удаления |
| GO-QG-010 | Сгенерированный поддерживаемый профиль работает end-to-end | Запуск Single + Full ES + PostgreSQL + InMemory на чистой БД: все command/query endpoints, durable row, replay, projection, Rebuild |
| GO-QG-011 | Код и ошибки идиоматичны для Go | `gofmt`, `go vet`, `go build`; `context.Context` пропущен, ошибки обёрнуты `%w`, нет fire-and-forget для durable path |
| GO-QG-012 | Обязательные CI checks доказывают выполнение тестов, no-skip, race и real infrastructure | Required PR checks без `continue-on-error`; JSON manifest validator, отдельный `-race`, отдельные PostgreSQL/Redis/Mongo/Kafka/Scylla jobs |

## GO-QG-002 — durable до ответа, ошибки не исчезают

Composition root регистрирует PostgreSQL Event Store handler через
`events.DurableEventBus.SubscribeDurable` **до** обычных projections/outbound subscribers.
`AggregateExecutor.Execute` получает `PublishFunc`, которая напрямую вызывает InMemory
`Publish`/`PublishAsync`; HTTP handler дожидается возврата `Execute`.

Проверь поведение, а не порядок строк в main:

1. Заблокируй durable handler: projection не запускается и HTTP response не отправляется,
   пока handler не завершился.
2. Durable handler возвращает sentinel error: последующие durable/projection/outbound handlers
   не вызываются; `Execute` и транспорт сохраняют причину (`fmt.Errorf("...: %w", err)`,
   `errors.Is`). Нельзя вернуть Success/2xx вместо ошибки.
3. Ошибка самого `SaveEventExpected` не даёт успешного append/ответа. `ErrVersionConflict`
   маппится в conflict по правилам API, не в безразличный 500 и не в успех.
4. Отмена контекста также сохраняется через wrapping; никаких goroutine fire-and-forget,
   `panic` или `log`-only на обязательном durable пути.

Текущий InMemory намеренно логирует ошибку **обычной** проекции после durable success и идёт к
следующему subscriber. Не выдумывай rollback Event Store в этом случае: вместо этого проверь
логирование/наблюдаемость и возможность восстановления через Rebuild.

## GO-QG-003 — Query не имеет пути в Event Store

Query handler получает typed read interface, например
`seedworks/repository.ReadRepository[T]`, реализованный PostgreSQL read repository. Response
DTO маппится только из Read Model/Materialized View.

Недопустимы даже «временно»: `EventStoreRepository.GetByID`, `AnemicModelRepository`,
`Rehydrator`, запросы к Command schema или replay внутри GET. Поведенческий тест использует
Read Store fixture и доказывает, что query выполняется без Event Store dependency. Для каждого
query проверь found, empty/not-found и paging по контракту канваса.

## GO-QG-004/005 — версии и optimistic append

Общий event → entry mapper проверяет метаданные и сохраняет resulting version:

```go
if event == nil || event.Command == nil {
    return errors.New("event command metadata is missing")
}
entry.Version = event.Command.Version() // resulting version: ES + Read Model
```

Только durable Event Store handler выполняет append; incremental projector получает этот entry
для `Apply` и не делает повторный append:

```go
err := store.SaveEventExpected(ctx, &entry, event.Version()) // acted-on expected version
```

`entry.Version` и `ReadModel.Version` никогда не заполняются acted-on `event.Version()` или
`GetEventCount + 1`. При Rebuild `DomainEventEntry.Version` уже содержит resulting version;
тот же `Apply` использует его. Проверь различимые значения, например acted-on 100 и resulting
101, чтобы тест не прошёл случайно.

Composition root требует `postgres.ExpectedVersionEventStoreRepository`; отсутствие capability —
ошибка запуска, не fallback на `SaveEvent`. На реальном PostgreSQL проверь:

- пустой стрим принимает expected 0;
- два concurrent append с одинаковым expected дают один success и один
  `errors.Is(err, postgres.ErrVersionConflict)`; `errors.As` извлекает `VersionConflictError`
  с фактическими expected/actual;
- stale append ничего не меняет;
- ошибка INSERT откатывает транзакцию, а следующий append успешно получает lock.

## GO-QG-006/007 — replay и проекции

Для `NewRehydrator[T]` домен задаёт `EmptyFunc` и `ApplyFunc`; они декодируют
`ChangedValueObjectsJSON` без потери int64/Unicode/NULL и возвращают ошибки вместо partial
success. Проверь, что replay сортирует копию, не мутирует вход, не разделяет состояние между
агрегатами и сохраняет identity ошибок через `errors.Is`/`errors.As`.

Incremental event adapter создаёт тот же доменный `DomainEventEntry`, что сохраняется в ES, и
передаёт его в общий `RebuildProjector.Apply`. Для записи используй versioned
`MappedReadModelStore[T]` с явными `ID`, `Version`, `Columns`, `Bind`, `Scan` и unique ID в DDL.
Document/Legacy store без version guard не закрывает этот gate.

На каждой MV проверь последовательность new → duplicate → stale → same-version с другим
payload → newer. Только newer меняет deep snapshot. `MappedReadModelStore.DeleteAsync` без
tombstone возвращает `ErrDeleteUnsupported`; физический delete нельзя выдать за безопасную
event-sourced семантику.

## GO-QG-008 — incremental == rebuild

Один projector реализует оба пути:

- incremental delivery вызывает `Apply(ctx, entry)`;
- `NewRebuildService(NewPostgresBatchEventReader(...), projector, config)` сначала вызывает
  `Reset(ctx)`, затем читает bounded batches и вызывает **тот же** `Apply`.

`Reset` удаляет все основные и secondary views, correlation indexes и внутренние cursors, а не
только одну таблицу. Тест заполняет старое/мусорное состояние, применяет события incremental,
запускает Rebuild с маленьким `BatchSize`, чтобы было несколько страниц, и сравнивает глубокие
snapshots. Повтори Rebuild и duplicate/stale delivery на обоих путях.

Отдельно проверь фильтр bounded context, строгий порядок `(ID, Version)`, ошибки Reset/Read/Apply
и cancellation. Ошибка не может вернуть успех или «готово» для частичного rebuild. Сервис
библиотеки не делает весь rebuild атомарным и не координирует live writes: если профиль это
допускает, блокировку/паузу/переключение read side реализуй и проверь отдельно.

## GO-QG-009/010 — чистый PostgreSQL и реальный generated profile

Integration suites имеют явный build tag/профиль и выполняются против PostgreSQL service или
container. Mock, SQLite и InMemory не заменяют PG. Отсутствие БД/DSN, failed ping, permission
error и cleanup error — **FAIL**, никогда `t.Skip`.

Каждый прогон создаёт новую пустую одноразовую БД с уникальным именем, инициализирует схему и в
cleanup закрывает pool, удаляет БД и запросом подтверждает удаление. Не используй существующую
рабочую БД. Проверь обе схемы `GoLegacy` и `DotNetV1`, если заявляешь совместимость с обеими.

Затем собери и запусти именно сгенерированный сервис, а не только library fixtures. Единственный
Core-профиль сейчас — Single + FullEventSourcing + PostgreSQL + InMemory. На новой БД выполни
все canvas commands/queries через HTTP, убедись в durable event row и Read Model, проверь replay
на следующей команде и clean Rebuild. Snapshot/StateOnly, Redis/Scylla, Kafka/Postgres bus имеют собственные
experimental gates и **не закрывают** этот Full ES Core gate; Cqrs/Ceqrs остаются unsupported.

## GO-QG-011/012 — обязательные команды и CI

Для библиотеки текущий worktree уже содержит `test-manifest.json` и
`scripts/verify_go_tests.py`; для сгенерированного сервиса создай эквивалентный manifest всех
обязательных core/test packages и validator или переиспользуй этот механизм без ослабления.
Manifest обязан включать command, query, replay, projection и persistence packages сервиса.
Пакет без выполненного top-level теста, любой skip/fail в required package — ошибка проверки.

Linux CI должен выполнять как минимум:

```bash
test -z "$(gofmt -l .)"
go vet ./...
go build ./...
go test -count=1 -json ./... > go-test.json
python scripts/verify_go_tests.py --events go-test.json --manifest test-manifest.json
CGO_ENABLED=1 go test -race -count=1 ./...
go test -tags=integration -count=1 ./...
```

Для самой библиотеки real-PG job сужает последнюю команду до
`./commandrepository/postgres ./queryrepository/postgres ./eventbus/postgres`; integration job получает
`DTF_TEST_POSTGRES` и PostgreSQL 16 service. Для сервиса перечисли его фактические integration
packages или используй `./...`, но не выбрасывай tagged tests из CI.

Текущий workflow библиотеки также содержит отдельные required jobs для Redis, Mongo replica set, Kafka KRaft
и Scylla; release зависит от них. Наличие job не является PASS: фактический зелёный run и его точный SHA
фиксируются в review report. Локальные и hosted результаты указываются отдельно от compile-only проверок.

`verify`, `race` и `postgres-integration` (или эквивалентно названные сервисные jobs) обязательны
для PR. Нельзя использовать `continue-on-error`, `|| true`, необязательный manual-only запуск,
skip при отсутствии PostgreSQL или заменять race-прогон обычным `go test`. Сохраняй JSON test
events как CI artifact, чтобы no-skip evidence можно было проверить после прогона.
