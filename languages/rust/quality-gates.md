# Rust Quality Gates — каталог соответствия .NET QG-NNN

> Нумерация `QG-NNN` сохранена как контракт между .NET и Rust: сервис и @DR ссылаются
> на одно правило, независимо от платформы. Канон — `DigiTFactory.Libraries/Docs/qg/*.md`
> (100 правил; QG-703 в нумерации .NET отсутствует). Принцип владельца: максимально близко
> к .NET; расхождение — только там,
> где правило закрывает сам Rust (типы/derive) или где конструкции нет.
>
> Каждый статус `lint`/`тест` требует фактической проверки на текущем SHA; тип, derive
> или workflow file сами по себе не доказывают runtime behavior.

## Легенда статуса

| Статус | Смысл | Доказательство |
|---|---|---|
| **lint** | механическая проверка (`dtf-lints` / clippy / cargo metadata) | positive+negative тест |
| **тип** | компилятор / derive навязывает | compile-pass/compile-fail тест |
| **тест** | поведенческий/интеграционный тест | фактический прогон на текущем SHA |
| **ревью** | механической проверки нет (дисциплина/конвенция, как в .NET) | строка каталога, без ложного PASS |
| **N/A** | конструкция не существует в Rust | обоснование в матрице |

---

## 1. Полная матрица QG-NNN → Rust

### Domain (QG-001..025)

| QG | Статус | Носитель |
|---|---|---|
| 001 | lint | `cargo metadata`: deps domain == `dtf-seedworks` |
| 002 | тип | `#[derive(BoundedContext)]` |
| 003 | тип | `#[bounded_context(name, version)]` |
| 004 | тип | нет `AbstractAggregate`/`DynamicAggregateRoot` |
| 005 | тип+ревью | приватный ctor + фабрика `Create` |
| 006 | тип+lint | immutability + lint на `RefCell/Cell/Mutex` в домене |
| 007 | тип | builder → `AggregateResult` |
| 008 | тип | immutability: порождает новую модель |
| 009 | тип | `Commit(old, new)` |
| 010 | тип | `#[derive(AnemicModel)]` |
| 011 | тип | readonly поля |
| 012 | тип | `DefaultAnemicModel::create(id)` |
| 013 | тип | `#[derive(AggregateRoot)]` |
| 014 | тип | `#[derive(ValueObject)]` |
| 015 | тип+ревью | приватный ctor + фабрика |
| 016 | тип+тест | traits Validator/Assertion + old/new |
| 017 | тип | builder-стадии на типах |
| 018 | тест | «Success у отказавшей спецификации» |
| 019 | тест | матрица операция→правила + тесты переходов |
| 020 | тип+ревью | `pub`/`pub(crate)` |
| 021 | тип+тест | `try_event()`: Exception без события |
| 022 | ревью | module layout |
| 023 | тип | приватные конструкторы `AggregateResult` |
| 024 | ревью+тест | спецификация без инфраструктуры |
| 025 | тест | дубль спецификации — ошибка |

### DomainServices (QG-101..112)

| QG | Статус | Носитель |
|---|---|---|
| 101 | тип+тест | `AggregateProvider` декорирует `Notifier` |
| 102 | тип+тест | промах → `DefaultAnemicModel` |
| 103 | тип+тест | `Notifier` — decorator + observer |
| 104 | тест+ревью | `BusAdapter` только публикует |
| 105 | ревью | registry |
| 106 | тест+ревью | нет самодельных шин/репозиториев |
| 107 | lint | `cargo metadata`: DomainServices deps |
| 108 | lint | clippy `dead_code` |
| 109 | ревью | provider инжектит библиотечное |
| 110 | тип+тест | durable-first: response после durable |
| 111 | тест | durable await до projection |
| 112 | тип+тест | publishable-типы |

### Application (QG-201..213)

| QG | Статус | Носитель |
|---|---|---|
| 201 | N/A | нет MediatR |
| 202 | ревью | handler: provider→business→mapping |
| 203 | ревью | handler без доменной логики |
| 204 | тип | query-порт зависит от `ReadRepository` |
| 205 | ревью | DTO 1:1 с MV |
| 206 | ревью | Request DTO плоский |
| 207 | тест | дедупликация по `CorrelationToken` |
| 208 | тип+тест | `GetByIdAndVersion` + optimistic check |
| 209 | тест+ревью | actor из verified context |
| 210 | ревью | command handler инжектит provider |
| 211 | ревью | provider только в command handler |
| 212 | ревью | query repo только в query handler |
| 213 | ревью+тест | handler не собирает AnemicModel |

### Storage (QG-301..313)

| QG | Статус | Носитель |
|---|---|---|
| 301 | тип | `dtf-commandrepo-postgres` |
| 302 | тип | `dtf-readrepo-postgres` |
| 303 | тип | `#[derive(ReadModel)]` |
| 304 | тип | `AsyncDomainEventHandler` |
| 305 | тест | идемпотентность по `Version` |
| 306 | тип | `ReadModelStore::upsert` |
| 307 | тест | `verify_rebuild_equivalence` |
| 308 | тест | JSON-replay `ProjectFromEntry` |
| 309 | тест | runtime-type VO, `{}` запрещён |
| 310 | ревью | раздельные command/read пулы |
| 311 | тип | `JsonEnvelopeValueObjectSerializer` обязателен |
| 312 | тип+тест | `from_event` хранит `command.version` |
| 313 | N/A | нет DI-scope; pool per handler |

### API (QG-401..410)

| QG | Статус | Носитель |
|---|---|---|
| 401 | lint | `ForbiddenMethod` в QG-410 |
| 402 | lint | префикс `/api/v1/` |
| 403 | ревью | тонкий handler |
| 404 | тип | composition root |
| 405 | N/A | нет MassTransit |
| 406 | тип | `bus.subscribe` |
| 407 | тест | маппинг результат → HTTP-статус |
| 408 | тест | `/health` + auth |
| 409 | N/A | нет `DeploymentRole` |
| 410 | lint | `dtf-lints::api::check_qg410` ✅ |

### InternalContracts (QG-501..502)

| QG | Статус | Носитель |
|---|---|---|
| 501 | тип+ревью | read-модели в `*-internal-contracts` |
| 502 | lint | `cargo metadata`: нет deps Api/App/Storage |

### CrossCutting (QG-601..617, 701..709)

| QG | Статус | Носитель |
|---|---|---|
| 601 | тест | трассировка canvas→…→query |
| 602 | тип | нет `AbstractAggregate` |
| 603 | lint | clippy `disallowed_macros`: `todo!`/`unimplemented!` |
| 604 | lint | CI build+test |
| 605 | тест | happy+провал каждого инварианта |
| 606 | тип+тест | ES replay |
| 607 | ревью | инварианты только в агрегате |
| 608 | ревью | нет дублей интерфейсов |
| 609 | N/A+ревью | `reqwest::Client` из конфига |
| 610 | N/A | sqlx, не EF |
| 611 | тип+ревью | resilience dtf-crosscutting |
| 612 | lint | clippy `disallowed_methods`: `block_on` |
| 613 | lint | clippy: запрет `thread::sleep` |
| 614 | тест | `/health` |
| 615 | ревью | один тип на файл |
| 616 | N/A | нет lazy `IEnumerable` |
| 617 | N/A | линты — clippy/dtf-lints, не DLL |
| 618 | lint | `structure.yaml` + `check_structure.py`: один BC, 8 обязательных слоёв |
| 619 | тип+lint | derive-имя маркера совпадает с crate/path `BC-{Context}` |
| 701 | ревью | имя теста `method_when_should` |
| 702 | тест | `CoverageManifest` |
| 704 | тест | full lifecycle на PostgreSQL |
| 705 | тип+тест | новая версия = `command.version` |
| 706 | тест | self-hosted API suite |
| 707 | тест | идемпотентность + rebuild |
| 708 | тест | миграции на чистой БД |
| 709 | ревью+тест | soft delete идемпотентно |

### Сводка

| Статус | Кол-во |
|---|---|
| lint | 18 |
| тип | 28 |
| тест | 24 |
| ревью | 21 |
| N/A | 11 |
| **итого** | **102** |

Неприменимые (11): QG-201 (MediatR), 313 (DI-scope), 405 (MassTransit), 409
(DeploymentRole), 609 (IHttpClientFactory), 610 (EF Core), 616 (lazy `IEnumerable`),
617 (analyzer-DLL в пакете) — конструкций нет в Rust, аналог зафиксирован в матрице.

Новые правила (2026-12-13): QG-618 — один BC = один микросервис + 8 обязательных
слоёв (structure.yaml/check_structure.py); QG-619 — маркер контекста соответствует
`BC-{Context}` (в Rust: имя derive-маркера совпадает с crate/path).

---

## 2. Executable acceptance gates (поведенческие)

> `RUST-QG-*` — локальные acceptance gates навыка; последняя колонка показывает
> покрываемые канонические `QG-NNN`. Каждый PASS требует фактической проверки.

| Gate | Требование / Rust-эталон | Минимальное доказательство | QG-NNN |
|---|---|---|---|
| RUST-QG-001 | Операции/запросы канвасов трассируются до кода и DTO | Canvas → route → application → aggregate → event/VO → MV → query → named tests | 601/704 |
| RUST-QG-002 | Domain изолирован от инфраструктуры | `cargo metadata`/manifest review: нет Axum/Tokio/sqlx/storage/concrete bus | 001/107 |
| RUST-QG-003 | Штатные derives и точные attributes | Compile + derive behavior tests | 311 |
| RUST-QG-004 | `AggregateOperation`: command→state + explicit terminal | Builder matrix | 017/018/023/025 |
| RUST-QG-005 | Exception не публикуется; Success/WithWarnings публикуемы | `try_event` + BusAdapter fault/spy | 021/112 |
| RUST-QG-006 | Notifier pass-through, BusAdapter не пишет БД | Decorator test | 103/104 |
| RUST-QG-007 | Команда ждёт per-operation durable completion | Fault-injection durable test | 110 |
| RUST-QG-008 | Handler не собирает candidate model | Code review + operation tests | 213 |
| RUST-QG-009 | Query читает только Read Store | Query fixture без Event Store | 306/706 |
| RUST-QG-010 | acted-on/resulting не смешаны; append атомарен | Concurrent real-PG race | 705/312 |
| RUST-QG-011 | Проекция versioned/idempotent | Duplicate/stale/newer sequence + deep snapshots | 305/306/707 |
| RUST-QG-012 | Incremental == clean Rebuild | Общие mapping, несколько batches, deep equality | 307/707 |
| RUST-QG-013 | Typed VO registry | Aliases/keys; Unicode/NULL/int64 golden; unknown rejected | 309/311 |
| RUST-QG-014 | Нет sync-over-async и потери durable errors | `block_on` запрещён; Tokio fault tests | 612 |
| RUST-QG-015 | Каждая операция/invariant/transition покрыта | Canvas→test matrix + exact run | 701/702 |
| RUST-QG-016 | Self-hosted API соответствует контракту | Axum Router tests, happy+negative+health | 614/706 |
| RUST-QG-017 | Actor/ownership из verified context | 401/403 каждого protected route | 209 |
| RUST-QG-018 | Профиль end-to-end | Single-PostgreSQL: migrations→replay→projections→Rebuild→`/health` | 704/706/707 |

RUST-QG-017 неприменим, только если authorization действительно не выбрана; это не
PASS. `CHAT_ALLOW_ANONYMOUS=true` и доверие actor из Request DTO не закрывают gate.
Health route из фактического контракта; строка `/health` без работающего endpoint
недостаточна.

## 3. Обязательные команды

```bash
{{fmt_command}}
{{clippy_command}}
{{build_command}}
{{test_command}}
```

- **fmt** — `cargo fmt --all` для исправления, затем check.
- **clippy** — `--all-targets` + `-D warnings`. Не заменяет QG-004…018.
- **build** — компилирует targets с lockfile, не доказывает tests.
- **test** — non-ignored unit/InMemory. `ignored` в summary — не FAIL, но не PostgreSQL PASS.

Для библиотечного crate вне root workspace — `--manifest-path`; для consumer — `-p
{package}`/`--workspace` по фактической структуре.

## 4. Durable/concurrency evidence

Минимальный fault matrix:

1. Заблокированный Durable handler: completion/HTTP pending, projection не запущена;
   после release append завершён, затем projection разрешена.
2. Durable error: последующие handlers не вызваны; command получает ошибку, если
   correlation recovery не нашёл сохранённое событие.
3. Exact retry: тот же correlation/id/resulting version не создаёт вторую запись.
4. Два writers на PostgreSQL с одинаковым acted-on: один success, другой typed
   Concurrency; неуспешная транзакция не оставляет lock/row.
5. Projection error после durable commit не выдаётся за rollback; Rebuild проверен.

InMemory fault tests доказывают dispatch semantics; optimistic SQL/advisory lock
обязательно проверяются на PostgreSQL.

## 5. Projection/Rebuild evidence

Для каждой MV deep snapshot до/после:

```text
new → duplicate → stale → same-version conflict → newer
     → clean Rebuild → duplicate Rebuild
```

Сравнивай поля, JSON contents, audit timestamps, secondary state — не counts. Rebuild с
малым batch size проходит >1 страницу. Ошибка projector останавливает rebuild; partial
result не успешен. Базовый `PostgresRebuildService` не reset-ит live writes — это
application-owned gate.

`dtf-testing` даёт `verify_rebuild_equivalence` и `verify_projection_idempotency`;
обязательны реальные store/projector calls и deep typed snapshots — сравнение двух
констант не PASS.

## 6. Serialization и derive review

- Persisted VO зарегистрированы со стабильными alias; raw dictionary требует `with_at`.
- Envelope keys — exact case; payload/envelope поля — camelCase по контракту.
- `#[anemic_model(empty = "...")]` возвращает пустую map только для provider-empty state.
- Duplicate `#[vo(key = "...")]` и потерянные поля — review/behavior test.
- .NET Event Store mapping теряет acted-on version/reason: тесты ожидают documented
  restored values, не подгоняют mapper.
- Не используй arbitrary type deserialization / untyped `HashMap<String, Value>` как
  доказательство typed roundtrip.

## 7. API/domain coverage evidence

Веди таблицу exact Rust test names; рекомендуемые имена `method_scenario_expected`;
механически копировать `Method_When_Should` analyzer не требуется. Для каждого command
endpoint — happy + domain/transport negative; для query — happy/empty/not-found; health —
фактический response.

Domain-only green run не доказывает durable path. Self-hosted Single с InMemory не
доказывает PG. PG integration с прямым `project()` вместо bus не доказывает durable
ordering. В отчёте разделяй compile-only, unit, real-PG, live-transport, hosted CI.

## 8. Experimental profiles не наследуют Core PASS

Postgres Outbox может иметь свои PG tests, но это не PASS для Cqrs host. Kafka
per-partition fetch не доказывает consumer group; Redis/Scylla/Mongo unit checks не
доказывают live integration. Каждый профиль получает свой QG-704 evidence и явный
статус. SnapshotAfterN/StateOnly не реализованы — не отмечать PASS и не предлагать
config-only workaround.
