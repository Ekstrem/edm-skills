# Go Quality Gates — поведение и воспроизводимые проверки

> Это прежде всего **поведенческие acceptance gates**, а не выдуманные аналоги Roslyn-анализаторов.
> Идентификаторы `GO-QG-*` локальны для этого руководства. Отдельный `tools/qg` содержит ограниченные Go
> analyzers; они доказывают только документированные static subsets и не закрывают остальные gates.
> Полная матрица всех 102 .NET QG → Go: [qg-catalog.md](references/qg-catalog.md). Каждый behavioral gate
> закрывается наблюдаемым тестом, командой и сохранённым результатом на точной ревизии; компиляция или
> analyzer symbol сама по себе недостаточна.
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
| GO-QG-013 | AggregateOperation соблюдает command→state стадии и публикует только Success/WithWarnings | Builder matrix: once-only evaluation, state skip, exact reasons, explicit terminals, input non-leak, Exception→checked conversion error/nil event |
| GO-QG-014 | Typed VO registry и deterministic serialization сохраняют контракт хранения | Все aliases зарегистрированы; round-trip Unicode/int64/NULL, defensive copies, malformed/unknown/duplicate replay errors; нет свободного `json.Marshal(map[string]any)` |
| GO-QG-015 | Self-hosted API и health соответствуют фактическому контракту | `TestSelfHostedAPIContract` через `httptest.NewServer`: все commands/queries, negative transport cases и health path из канваса/контроллера |
| GO-QG-016 | Каждая операция/инвариант/state transition имеет domain behavioral test и понятное scenario identity | Canvas→operation/invariant→test traceability; naming содержит метод/сценарий/ожидание, exact requiredTests проходят. `AggregateCoverage`/Roslyn naming analyzer не имитируются |
| GO-QG-017 | **Только при выбранной authorization:** actor из verified auth context, не из тела; ownership enforced | 401/403 каждого protected endpoint, actor/clientId в теле игнорируется, чужие records недоступны. Без выбранной опции gate неприменим, не PASS |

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

## GO-QG-013 — staged operation и publishable result

Каноническая операция строится через `tacticalpatterns.Commit(actedOn, resulting, bc)`. Command и state
стадии не выводятся из `DomainResult`: severity влияет только на итоговый результат. Все command specs
вычисляются один раз; state пропускается после command Exception. Exception-result содержит только
Exception reasons. `Success` для failed spec — programmer error, unknown severity fail-closed.

Явные терминалы обязательны: `WithoutCommandValidation`, `WithoutStateAssertions`, `WithoutValidation`
или `ToAggregateResult`. Нельзя отбрасывать зарегистрированные правила. Проверяй input-aware validator на
отсутствие candidate/raw secret в changed VO/event/logs. Для публикации используй `AggregateExecutor`;
прямой `NewDomainEventFromResultChecked` обязан отклонить Exception и unknown status.

## GO-QG-014/015/016 — serialization, HTTP и domain coverage

Typed VO registry — стабильный persistence contract, а не техническая деталь replay. Каждый persisted VO имеет
alias/factory; deterministic envelope и strict errors проверяются через round-trip/replay/projection/Rebuild.
Сериализация свободного `map[string]any` не доказывает восстановление конкретного Go-типа.

Self-hosted API suite запускает фактический composed handler через `httptest.NewServer` и real HTTP client.
Каждый command/query получает positive и required negative cases; health path берётся только из контракта.
Нет отдельного правила «всегда `/health`» или «всегда `/hc`»: существующий wire contract нельзя изменить ради
механического сходства с .NET helper. Подробная матрица — в `integration-tests.md`.

Domain coverage строится по канвасу: каждая handled operation, каждый invariant и каждый state transition имеют
собственный behavioral test. Имя нового теста должно показывать метод/сценарий/ожидание; форма
`TestMethod_When_Should` допустима и полезна для трассировки, но стабильные scenario IDs из `requiredTests`
важнее механического числа underscores. В Go нет санкционированного `AggregateCoverage.Verify` или QG-701/702
Roslyn analyzer: не выдавай reflection/name check за поведенческое покрытие.

## GO-QG-017 — conditional actor/ownership

Этот локальный gate соответствует .NET QG-209 и применяется только когда authorization/ownership выбраны
канвасами или профилем. Он не относится к .NET QG-017 AggregateOperation. В отсутствие выбранной authorization
его отсутствие не core-дефект и не провал; однако нельзя записать QG-209 как PASS или заявить, что actor из
Request DTO доказывает authenticated identity.

## Соответствие актуальному каталогу edm-net

Таблица показывает **семантическое соответствие**, а не одинаковый framework mechanics. Если поведение ещё не
проверено фактическим тестом, соответствие в документе не является PASS сервиса.

| edm-net | Go gate / решение | Граница переноса |
|---|---|---|
| QG-103/104 | GO-QG-002/013: durable Event Store subscriber отделён от projections; pass-through notifier/decorator не пересоздаёт result и не публикует повторно | Номинальные `IAggregate + IObservable` и самодельный `BusAdapter` не копируются |
| QG-110 | GO-QG-002: HTTP handler ждёт synchronous `AggregateExecutor.Execute`/durable append | Fault injection обязателен; async fire-and-forget запрещён |
| QG-213 | GO-QG-013 и implementation guide: handler передаёт input в executor/domain operation; acted-on model загружает executor | Handler не создаёт пустую/входную модель и не подменяет replay |
| QG-305/307 | GO-QG-007/008: versioned idempotency и `incremental == clean Rebuild` | Все MV/secondary state и operational cursors проверяются по фактическому контракту |
| QG-311 | GO-QG-014: typed VO registry, deterministic envelope и strict replay | `IValueObjectSerializer` заменяется фактическим Go registry/serializer API, не свободным JSON map |
| QG-612 | GO-QG-011: `context.Context`, returned errors, нет durable fire-and-forget | `.Result`/`.Wait()` — .NET API, в Go не применимы; семантика ожидания сохраняется |
| QG-701/702 | GO-QG-016 и domain-tests: операция/инвариант/state transition имеют behavioral tests и читаемые scenario names | Нет `AggregateCoverage.Verify` или analyzer двух underscores; compile/name presence не заменяет сценарии |
| QG-209 | GO-QG-017 conditional: verified auth context, 401/403, ownership | Только при выбранной authorization; actor из DTO не считается authenticated identity |
| QG-306 | GO-QG-003/007/009: projection пишет versioned store, Query читает Read Store, mapped ID имеет unique/version guard | Surrogate PK и запрет composite PK не копируются механически; физический ключ определяет MV canvas |
| QG-706/707 | GO-QG-007/008/015 и integration-tests: self-hosted API + named projection/Rebuild evidence | `WebApplicationFactory` и symbol-presence не требуются; нужны exact top-level PASS и real PostgreSQL |
| QG-614 | GO-QG-015: health endpoint работает в self-hosted suite | `AddHealthChecks` не существует в Go Core; path `/health` или `/hc` строго из контракта |
| QG-601/704/705 | GO-QG-001/004/005/010: traceability, full lifecycle, event identity и различимые версии | Проверяется вся цепочка на реальной БД, а не только наличие файла теста |

## Перенос .NET analyzer QG: поведение, а не механическое копирование

| .NET правило | Go gate |
|---|---|
| QG-017/023 | Новые domain-операции используют прямую canonical `Commit` цепочку с явными стадиями и терминалом; raw result constructors/helper-factories — не canonical path |
| QG-018 | Каждая failed spec имеет Exception/WithWarnings; behavior-тест failed Success и fail-closed unknown |
| QG-021/112 | Success/WithWarnings publishable; Exception не преобразуется и не публикуется даже напрямую |
| QG-024 | Specification чистая, без HTTP/DB/network и mutable scratch state; runtime input-aware только immutable private input у command validator, а начальный static `specpure` принимает только zero-field structs |
| QG-025 | Прямые дубликаты zero-field specification types в одной стадии — analyzer ошибка; stateful/input-aware instances не считаются доказанными дубликатами, runtime порядок/дубликаты причин не изменять молча |
| QG-706/707 | Обязательства принадлежат service-owned API/projection tests и доказываются выполненными сценариями, а не именем `WebApplicationFactory`/путём сборки |

Pass-through Notifier/decorator не пересоздаёт результат и не публикует повторно. Consumer contract/E2E
packages не получают фиктивные service-owned API/projection тесты.

Не переносить как фиктивные Go-правила: QG-615 one-type-per-file, QG-616 LINQ materialization,
`WebApplicationFactory` recognition, Roslyn fluent grammar и BC-filesystem paths. Go-аналоги QG-410/616/617/618
ниже — намеренно ограниченные naming/structure adapters; их нельзя выдавать за полную .NET-механику.
Срезы Go уже материализованы, а `ValueObject = any` и отсутствие readonly fields не позволяют доказать .NET
input-aware contract только типами.

В библиотеке реализован отдельный `tools/qg` module с тридцатью четырьмя ограниченными анализаторами. Все они исключают
generated/`_test.go` и используют точные `go/types` symbols; ни один не доказывает полный runtime QG или Roslyn parity.
Полная таблица «.NET QG → Go static/behavior/N/A» находится в [qg-catalog.md](references/qg-catalog.md).

| Analyzer | Фактический subset | Нельзя выдавать за доказанное |
|---|---|---|
| `specresult` | QG-018: один unconditional top-level return точного `result.Exception`/`result.WithWarnings` | Composite/dynamic severity, runtime behavior и другие QG |
| `specpure` | QG-024: concrete specification — zero-field struct; semantic infrastructure references в type/all methods запрещены, включая cross-file methods | Приватные/input-aware/VO-like поля тоже отклоняются: Go readonly и точный .NET VO-input proof отсутствуют. Чистота всех оставшихся вычислений не доказывается |
| `operationresult` | QG-017 direct `Commit` return; QG-023 raw constructors; QG-025 duplicate zero-field specification types по каждой стадии | Dynamic/interprocedural provenance; interface/stateful input-aware duplicates пропускаются. Direct `AggregateExecutor.Execute` callback — pass-through, но raw constructor внутри него всё равно QG-023 |
| `publishable` | QG-112 direct/local `Publish`/`PublishAsync` flow: manual Exception/Unknown, manual event из AggregateResult, legacy unchecked conversion | Нет reassignment/control-flow/interprocedural/reflection/unsafe proof. Unknown external event не считается ни нарушением, ни compliance. Runtime checked conversion и `AggregateExecutor` обязательны |
| `domaindeps` | QG-001/QG-107: package с concrete AnemicModel не импортирует direct infrastructure roots | Только direct imports; framework packages skipped; stdlib broadly allowed |
| `queryread` | QG-204/QG-212: `/query`/`/queries` package не импортирует Event Store, bus, command repositories, persistence | Package-path scope; query service с другим именем не проверяется; DI ownership не доказан |
| `handlerscope` | QG-203/QG-213: handler paths не вызывают direct `Commit`, event factories или raw result constructors | Direct calls only; domain logic можно спрятать в helper; полный QG-203 не доказан |
| `noimplemented` | QG-603: builtin panic с constant TODO/not implemented marker | Panic-only subset; returned placeholder errors/empty bodies не проверяются |
| `custominfra` | QG-106/QG-301: duplicate local infrastructure names and concrete non-generic EventBus/EventStore implementations | Generic repository implementations и произвольные custom types не проверяются |
| `api` | QG-401: chi/v5 PUT/PATCH/DELETE route subset | Только chi; QG-402 prefixes и ASP.NET QG-410 не следуют из route-проверки; для QG-410 есть отдельный `controllers` subset |
| `contextidentity` | QG-619: direct BoundedContextDescription значение соответствует module-derived context | Go не имеет marker interface; indirect descriptors не доказаны; QG-618 single-context дополнительно проверяется structural template, но не как semantic proof |
| `serialization` | QG-311/QG-309: direct encoding/json на changed-VO extraction | Только exact changed-VO boundary; произвольные serializer paths не доказаны |
| `eventversion` | QG-312/QG-705: direct/simple-local `GetEventCount + 1` | Dynamic data flow и полный version contract остаются behavior tests |
| `anemicmodel` | QG-010/QG-006/QG-011/QG-008: exact AnemicModel implementation, no exported fields, no explicit local `Set*`/direct receiver mutation | Pointer alias mutation, VO markers и QG-013/014/015 не доказываются; Go readonly отсутствует |
| `aggregatecontract` | QG-005/QG-007: aggregate type has private fields, `New<Type>` factory and exported methods returning exact `AggregateResult` | Go no `IAggregate`/static constructor; name/factory/method-return adaptation |
| `anemicfactory` | QG-012: `AnemicModel`/`DefaultAnemicModel` has allowed `New...` factory accepting exact uuid.UUID | Go factory names/input adaptation; not .NET static Create member |
| `specinterface` | QG-016: `*Validator`/`*Assertion` and domain `*Rule`/`*Spec` implement exact spec interfaces | Name-based subset; imperative ad-hoc validation not detected |
| `internalimpl` | QG-020: `/implementation` packages expose no exported structs | Path/export analogue; Go `/internal` itself is compiler-enforced |
| `noabstractaggregate` | QG-004/QG-602: banned metadata-driven names and generic `Aggregate[T]` | Name/generic declaration subset; framework type usage not inferred |
| `requestdto` | QG-206: Command/Query DTO cannot be or contain domain AnemicModel/domain-package types | Go `ValueObject=any` has no `IValueObject` marker; direct fields only |
| `controllers` | QG-410: API-package `*Controller` types must be Command/Query/Internal naming | No ASP.NET attributes; Go naming-zone subset only |
| `httpclient` | QG-609: direct `net/http.Client` construction rejected outside `cmd`/`main` | Go has no `IHttpClientFactory`; composition-root exception |
| `materialization` | QG-616: local `slices.Collect(iter.Seq param)` with len/index/range use | Simple-local, no alias/field/return/interprocedural flow |
| `storagecontract` | QG-301/QG-302: custom `CommandDbContext` and concrete `*ReadRepository` types | Naming subset; framework/library adapters exempt |
| `projectioncontract` | QG-304/QG-305/QG-306: `*EventHandler` interface, Version comparison, `Upsert` call presence | Presence checks, not idempotency/upsert correctness |
| `handlerlogic` | QG-202/QG-203: `*Handler` не вызывает exact `NewAggregate` и не ссылается на `*Validator`/`*Assertion` | Direct-call/name subset; helper logic не доказывается |
| `commandcorrelation` | QG-207: `*Command` carries exported CorrelationToken uuid.UUID field or method | Handler dedup через `GetByCorrelationToken` остаётся behavior test |
| `actorfromauth` | QG-209: `*Command` не содержит exported ClientId/JSON clientId | Static anti-pattern; verified-auth flow остаётся conditional behavior |
| `providercontract` | QG-101/102/103/104/109/110: legacy AggregateProvider/Notifier/BusAdapter structural checks + handler provider-retrieval ban | Only legacy names when present; main Go path is AggregateExecutor/DurableEventBus, not provider/notifier |
| `retrypolicy` | QG-613: no `time.Sleep`/`time.After` loop in API/application handler packages | Go has no Polly canonical package; retry/backoff remains infrastructure/review |
| `contractsdeps` | QG-501/502: ReadModel-with-Version must live in readmodel/contracts; contracts packages ban Api/Application/Storage direct imports | Location/direct-import subset; no transitive graph proof |
| `healthroute` | QG-614: chi API package with routes must register constant `/hc` or `*health*` path | Route-presence static check only; actual health behavior remains self-hosted test |
| `providerscope` | QG-210/211: legacy command `*Handler` requires Provider field/factory; AggregateProvider outside commands rejected | Legacy-path subset only; main Go path uses AggregateExecutor |
| `dependencyregistration` | QG-105: legacy local `RegisterDependencies` must reference Provider + observer/subscribe/notifier | Identifier-name composition subset; no Autofac/DI runtime |

QG-617 в Go — тест `tools/qg/packaging_test.go`: корневой библиотечный module не требует и не импортирует
analyzer tooling, а `tools/qg` остаётся отдельным nested module. QG-618 — шаблоны
`templates/structure.yaml` и `templates/check_structure.py`: один literal bounded context + канонические
Go-пакеты слоёв/тесты/manifests; semantic identity остаётся за `contextidentity`.

Обязательные CI gates:

```bash
cd tools/qg
go mod verify
go mod tidy -diff
go vet ./...
go test -count=1 ./...
go build -o "$RUNNER_TEMP/dtfqg" ./cmd/dtfqg
cd ../..
go vet "-vettool=$RUNNER_TEMP/dtfqg" ./seedworks/...
"$RUNNER_TEMP/dtfqg" ./seedworks/...
```

Последняя команда — enforcing diagnostic gate. На локально проверенном toolchain `go vet -vettool` вывел JSON
diagnostics для заведомо нечистого consumer, но вернул 0; прямой `dtfqg` вернул ненулевой код. Поэтому vet
integration smoke сохраняется, но его exit code нельзя использовать как единственное доказательство отсутствия
diagnostics. Для consumer запускай прямой бинарник на production domain packages с фактической module
configuration; development `replace` не является CI/release dependency evidence.

`go vet` кеширует результаты analysis. После изменения analyzer binary/набора запускай проверку с новым
`GOCACHE` (или `go vet -a`) и проверяй сами diagnostics: закешированный пустой JSON не доказывает, что новый
analyzer выполнился.

## Named behavioral evidence — requiredTests

`verify_go_tests.py` дополнительно принимает optional `requiredTests`: object `package -> [top-level names]`.
Каждый named test обязан иметь exact top-level `pass`; pass только у `TestName/subtest`, отсутствие имени, skip
или fail не засчитываются. Package-level `requiredPackages` по-прежнему обязателен и не заменяется named list.
Validator имеет отдельные unit tests для pass/missing/subtest/failure/malformed input.

```json
{
  "requiredPackages": ["example.com/service/internal/persistence"],
  "requiredTests": {
    "example.com/service/internal/persistence": [
      "TestProjectionIdempotencyAndVersions",
      "TestIncrementalEqualsCleanRebuild"
    ]
  }
}
```

Для service-owned API/projection/rebuild используй как минимум `TestSelfHostedAPIContract`,
`TestProjectionIdempotencyAndVersions` и `TestIncrementalEqualsCleanRebuild` в фактических owning packages.
Tagged integration tests отсутствуют в обычном `go test -json`: сохраняй отдельный integration event stream и
отдельный manifest, затем валидируй каждый независимо. Не добавляй integration-only имя в обычный manifest и не
выдавай unit package count за выполненный real-PostgreSQL lifecycle.
