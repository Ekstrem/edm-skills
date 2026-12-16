# Каталог .NET QG → Go coverage

Снимок каталога DTG.SW/edm-net на 2026-12-16: **102 QG** в диапазонах
001…025, 101…112, 201…213, 301…313, 401…410, 501…502, 601…619,
701…702, 704…709. `QG-703` в .NET отсутствует.

Статусы:

- **static** — реализован ограниченный Go analyzer subset с regression fixtures либо прямо названный
  executable static test/template (QG-617/618);
- **behavior** — runtime, integration или CI acceptance gate;
- **convention** — проектное/ревью-правило, не автоматическое доказательство;
- **N/A** — механика .NET/Roslyn/ASP.NET/EF/Polly/DI без честного механического аналога в Go;
- **partial** — проверяется только явно описанный subset, не полный .NET QG.

Ни одна строка не означает, что сервис уже прошёл gate: для behavior/convention нужен фактический
test/CI evidence на конкретной ревизии. Полная матрица не делает analyzer проверкой runtime-поведения.

## Domain QG-001…025

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-001 | Domain зависит только от SeedWorks | partial: static `domaindeps` для пакетов с concrete AnemicModel и запрещённых прямых imports |
| QG-002 | Маркер `I{Context}` | N/A marker interface; Go использует `definition.BoundedContextDescription` |
| QG-003 | ContextName/MicroserviceVersion | behavior/convention через `NewBoundedContextDescription` |
| QG-004 | Обычный агрегат без metadata base | partial static `noabstractaggregate` (name/generic subset) + architecture convention |
| QG-005 | Приватный конструктор + factory | partial static `aggregatecontract` (private fields + `New<Type>` factory); Go no static constructor |
| QG-006 | Нет публичных сеттеров/полей | partial static `anemicmodel`; Go не имеет readonly |
| QG-007 | Бизнес-метод возвращает AggregateResult | partial static `aggregatecontract` method-return subset + `operationresult` direct return |
| QG-008 | Метод создаёт новую модель, не мутирует | partial static `anemicmodel` direct receiver-mutation subset + behavior tests |
| QG-009 | Канонический old/new Commit | behavior + partial static `operationresult` |
| QG-010 | AnemicModel marker | partial static `anemicmodel` + compile-time interface |
| QG-011 | Immutable AnemicModel | partial static `anemicmodel` + behavior tests |
| QG-012 | DefaultAnemicModel.Create(id) | partial static `anemicfactory` (`New...` uuid factory) + behavior |
| QG-013 | AggregateRoot marker | N/A marker interface |
| QG-014 | ValueObject marker | N/A: Go `ValueObject = any` |
| QG-015 | VO factory/private constructor | convention |
| QG-016 | Validator/assertion, no ad-hoc checks | partial static `specinterface` (name/interface subset) + behavior |
| QG-017 | Явные стадии builder | static `operationresult` direct-chain subset + runtime tests |
| QG-018 | Exception/WithWarnings, failed Success запрещён | static `specresult` + runtime |
| QG-019 | Guarded state machine | behavior domain tests |
| QG-020 | internal implementation | partial static `internalimpl` (implementation path/export subset); Go `/internal` compile enforcement |
| QG-021 | Ровно одно publishable event; Exception нет | runtime tests + static `publishable` subset |
| QG-022 | Namespace convention | N/A namespace; Go package layout |
| QG-023 | Результат только через builder | static `operationresult` raw-construction subset |
| QG-024 | Чистые спецификации | static `specpure` zero-field subset + runtime |
| QG-025 | Operation→spec matrix, no stage duplicates | static `operationresult` direct zero-field subset |

## Domain services QG-101…112

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-101 | Provider decorates aggregate | partial static `providercontract` legacy Notifier reference + main Go AggregateExecutor |
| QG-102 | Missing aggregate → default empty model | partial static `providercontract` legacy Default*AnemicModel reference + behavior |
| QG-103 | Notifier decorator/observable | partial static `providercontract` aggregate/bus structural legacy subset |
| QG-104 | BusAdapter only publishes | partial static `providercontract` Save/Publish name check; main path uses durable subscriber |
| QG-105 | DI registers provider/observer | partial static `dependencyregistration` legacy RegisterDependencies naming subset; no Autofac in Go |
| QG-106 | Нет самодельного EventBus/repository | partial static `custominfra` |
| QG-107 | Dependency boundary DomainServices | partial static `domaindeps`/convention |
| QG-108 | Нет dead wrappers | convention; unused lint covers part |
| QG-109 | Provider инжектит только library deps | partial static `providercontract` fields/factory-parameter library/dependency subset |
| QG-110 | Ждать durable completion | partial static `providercontract` direct provider-retrieval calls outside main path + behavior fault-injection |
| QG-111 | Durable publish завершён до возврата | behavior `DurableEventBus` |
| QG-112 | Только publishable result в pipeline | static `publishable` direct/local subset + runtime guard |

## Application QG-201…213

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-201 | MediatR command | N/A; Go command service |
| QG-202 | Handler → aggregate → result | partial static `handlerlogic` direct `NewAggregate` subset + behavior `AggregateExecutor` |
| QG-203 | Нет доменной логики в handler | partial static `handlerscope` + `handlerlogic` Validator/Assertion name subset |
| QG-204 | Query читает только Read Store | partial static `queryread` package-path subset |
| QG-205 | DTO ↔ MV fields 1:1 | convention/traceability |
| QG-206 | Flat request DTO | partial static `requestdto` structural subset; Go `ValueObject=any` has no marker |
| QG-207 | CorrelationToken idempotency | partial static `commandcorrelation` token field/method subset + behavior dedup tests |
| QG-208 | ExpectedVersion optimistic load | behavior/library tests |
| QG-209 | Actor из auth, не из body | partial static `actorfromauth` ClientId anti-pattern + conditional auth behavior |
| QG-210 | Command handler получает provider | partial static `providerscope` command *Handler Provider field/factory subset; main Go path uses executor |
| QG-211 | Provider только в command handlers | partial static `providerscope`: AggregateProvider outside command handlers rejected |
| QG-212 | Query repository только в query handlers | partial static `queryread` package-path subset |
| QG-213 | Handler не строит model/result | partial static `handlerscope` + `operationresult` |

## Storage QG-301…313

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-301 | Library Event Store | partial static `storagecontract` + `custominfra`; runtime library adapter |
| QG-302 | Library Read Store | partial static `storagecontract` suffix check + `custominfra`; runtime QueryStore |
| QG-303 | ReadModel marker | N/A marker interface |
| QG-304 | Projection handler/observer | partial static `projectioncontract` (`*EventHandler` implements exact interface) + behavior |
| QG-305 | Idempotency by Version | partial static `projectioncontract` Version-comparison presence + behavior tests (GO-QG-007) |
| QG-306 | Store writes/reads | partial static `projectioncontract` `Upsert*` presence + behavior tests |
| QG-307 | Library Rebuild == incremental | behavior/tests (GO-QG-008) |
| QG-308 | Project from DomainEventEntry | behavior shared Apply accepts entries |
| QG-309 | Typed VO serialization | partial static `serialization` + registry/replay tests |
| QG-310 | Separate Command/Read DB | optional distributed profile; Single core не требует |
| QG-311 | No free JSON for VOs | partial static `serialization` changed-VO boundary |
| QG-312 | Resulting vs acted-on version; no count+1 | partial static `eventversion` + tests |
| QG-313 | Scoped consumer dependencies | N/A DI scope; Go explicit dependencies |

## API QG-401…410

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-401 | Mutating operations POST-only | partial static `api` для chi Router; не весь net/http dispatch |
| QG-402 | `/api/v1/...` route convention | convention; фактический route contract authoritative |
| QG-403 | Controller action → one mediator command | behavior/handler convention |
| QG-404 | Library composition extensions | runtime composition uses library constructors |
| QG-405 | Library bus, no MassTransit/RabbitMQ | N/A specific libraries; custominfra/behavior |
| QG-406 | Subscribe projection | runtime composition + behavior |
| QG-407 | HTTP status mapping | self-hosted API tests |
| QG-408 | JWT + health check | health behavior; JWT conditional/not selected |
| QG-409 | DeploymentRole conditional | Go runtime currently Single only |
| QG-410 | Command/Query controller naming and `/api/command`,`/api/query` | partial static `controllers` (Go naming-zone subset); no ASP.NET attributes, routes/verbs not inferred. Текущие Chat routes остаются по контракту |

## Internal contracts QG-501…502

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-501 | Read models/contracts in InternalContracts | partial static `contractsdeps`: *ReadModel with Version must live in readmodel/contracts, not storage/persistence |
| QG-502 | Contracts do not reference Api/Application/Storage | partial static `contractsdeps` direct-import ban in readmodel/contracts packages |

## Cross-cutting QG-601…619

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-601 | Full traceability | convention + named behavior tests |
| QG-602 | No metadata-driven AbstractAggregate | partial static `noabstractaggregate` (banned names + generic `Aggregate[T]`); framework type usage not inferred |
| QG-603 | No NotImplemented stubs | partial static `noimplemented` (TODO panic subset) |
| QG-604 | Build and tests green | CI gate |
| QG-605 | Domain tests per method/invariant/state | behavior domain tests |
| QG-606 | Events are source of truth | runtime/full ES tests |
| QG-607 | Invariants only in aggregate | partial static `handlerscope` + review |
| QG-608 | No duplicate infrastructure interfaces | partial static `custominfra` |
| QG-609 | HttpClient via factory | partial static `httpclient` (direct `net/http.Client` construction outside cmd/main) |
| QG-610 | EF retry policy | N/A EF Core |
| QG-611 | HttpClient resilience policy | N/A Polly/HttpClientFactory |
| QG-612 | No sync-over-async | N/A .NET Task Result/Wait; Go context/error idiom |
| QG-613 | No hand-rolled retry; use Polly | partial static `retrypolicy`: time.Sleep/time.After loops forbidden in API/application packages; Go has no Polly canonical package |
| QG-614 | Health checks | partial static `healthroute` chi route /hc or *health* + behavior self-hosted test |
| QG-615 | One type per file | N/A: конфликтует с idiomatic Go grouping |
| QG-616 | Materialized collection boundary | partial static `materialization` for local `slices.Collect(iter.Seq)` with len/index/range |
| QG-617 | No analyzer DLL in packages | **static** `packaging_test.go`: root library не требует/не импортирует analyzer tooling; QG tools — отдельный nested module |
| QG-618 | One microservice = one context + required layers | **partial static**: Go templates `structure.yaml` + `check_structure.py` (one literal context + canonical packages/tests/manifests); QG-619 remains semantic context identity |
| QG-619 | Context marker matches service | new static `contextidentity` (Go module/package adaptation) |

## Testing/dev QG-701…709

| QG | Требование .NET | Go coverage |
|---|---|---|
| QG-701 | `Method_When_Should` test naming | N/A underscore syntax; Go scenario identity/requiredTests |
| QG-702 | Every method/invariant covered | behavior tests + named manifest evidence |
| QG-704 | Real lifecycle on real DB | real PostgreSQL integration |
| QG-705 | Event ID/version identity | partial static `eventversion` + contract tests |
| QG-706 | Service-owned API suite | required integration manifest + self-hosted tests; WAF recognition не копируется |
| QG-707 | Service-owned projection/rebuild | integration manifest + deep Rebuild tests |
| QG-708 | Clean DB migration/materialized read | disposable PostgreSQL tests |
| QG-709 | Soft delete contract | conditional/not selected; generic rule отсутствует |

## Реализованные Go analyzers

`tools/qg` — отдельный Go 1.23 module; сейчас **34 анализатора**:

- `specresult` — QG-018 direct `DomainResult` return subset;
- `specpure` — QG-024 zero-field/pure subset;
- `operationresult` — QG-017 direct Commit, QG-023 raw construction, QG-025 duplicate subset;
- `publishable` — QG-112 limited direct/local publication flow;
- `domaindeps` — QG-001/QG-107 domain direct-import subset;
- `queryread` — QG-204/QG-212 package-path query-read subset;
- `handlerscope` — QG-203/QG-213 direct handler construction/event calls;
- `noimplemented` — QG-603 TODO panic subset;
- `custominfra` — QG-106/QG-301 duplicate infrastructure names/implementations subset;
- `api` — QG-401 chi Router mutating-method subset;
- `contextidentity` — QG-619 direct BoundedContextDescription identity (Go module/GOPATH adaptation);
- `serialization` — QG-311/QG-309 changed-VO JSON boundary subset;
- `eventversion` — QG-312/QG-705 `GetEventCount + 1` subset;
- `anemicmodel` — QG-010/006/011/008 concrete AnemicModel field/setter/direct-mutation subset;
- `aggregatecontract` — QG-005/007 aggregate factory and business-method return subset;
- `anemicfactory` — QG-012 `New...` uuid factory subset;
- `specinterface` — QG-016 name/interface subset;
- `internalimpl` — QG-020 implementation path/export subset;
- `noabstractaggregate` — QG-004/602 name/generic subset;
- `requestdto` — QG-206 structural request DTO subset;
- `controllers` — QG-410 Go naming-zone subset;
- `httpclient` — QG-609 direct `net/http.Client` subset;
- `materialization` — QG-616 `iter.Seq`/`slices.Collect` subset;
- `storagecontract` — QG-301/302 custom CommandDbContext/ReadRepository subset;
- `projectioncontract` — QG-304/305/306 EventHandler interface/Version/Upsert subset;
- `handlerlogic` — QG-202/203 direct factory and Validator/Assertion name subset;
- `commandcorrelation` — QG-207 command CorrelationToken subset;
- `actorfromauth` — QG-209 ClientId-in-command anti-pattern subset;
- `providercontract` — QG-101/102/103/104/109/110 legacy provider/notifier/bus/dependency subset;
- `retrypolicy` — QG-613 API/application retry-loop boundary subset;
- `contractsdeps` — QG-501/502 readmodel contract location/dependency subset;
- `healthroute` — QG-614 chi health-route presence subset;
- `providerscope` — QG-210/211 legacy provider field/factory scoping subset;
- `dependencyregistration` — QG-105 legacy RegisterDependencies identifier subset.

Дополнительно:
- `tools/qg/packaging_test.go` — QG-617 module/import isolation check;
- `templates/structure.yaml` + `templates/check_structure.py` — QG-618 Go structural checker.

Все analyzers используют точные `go/types` symbols, исключают generated/`_test.go`, не доказывают runtime
behavior и имеют негативные fixtures. Полные команды и ограничения — в `quality-gates.md` и
`tools/qg/README.md` библиотеки.

## Принципиальная граница

`N/A` не является «нет правила»: соответствующий результат остаётся дизайнерским/поведенческим требованием.
Не копировать механически .NET-механику (Roslyn syntax, ASP.NET attributes, MVC controllers, EF, Polly,
NuGet analyzer DLL packaging, один тип на файл) в Go ради формального сходства. Для каждого применимого
семантического правила используется Go API, точный symbol identity и явно меньший static subset. Для QG-617
Go-аналог — изоляция отдельного tools-module, а не NuGet-упаковка.
