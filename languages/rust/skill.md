---
name: edm-rust
description: "Use when designing or implementing an event-driven Rust microservice with DDD, Event Sourcing and CEQRS on the actual Chat.Rust/dtf-seedworks API. Covers five canvases, derive macros, AggregateOperation, explicit DI, Axum, sqlx/PostgreSQL, migrations, durable-first dispatch, Rebuild, Cargo quality gates and CI. Distributed/adapters without verified live runs are explicitly scaffold/experimental."
---

# EDM Rust — событийно-управляемые микросервисы

Навык ведёт от предметной области до проверенного Rust-сервиса. Эталон — фактический
код `Chat.Rust`, а не предполагаемый API из плана миграции. Базовая платформа:
**Rust stable / MSRV 1.85, Cargo, Tokio, Axum 0.8, sqlx 0.8, PostgreSQL,
`dtf-seedworks` и локальные DTF-адаптеры**.

## Маршрут по этапам

| # | Шаг | Читай |
|---|-----|-------|
| 1 | Bounded Context Canvas — границы, inbound/outbound и ubiquitous language | `references/bounded-context-canvas.md` |
| 2 | Aggregate Design Canvas — VO, состояния, инварианты, команды и события | `references/aggregate-design-canvas.md` |
| 3 | Command API — HTTP/DTO и цепочка Request → Command → Aggregate → Event | `references/command-api.md` |
| 4 | Query API — сценарии чтения и DTO строго из Materialized Views | `references/query-api.md` |
| 5 | Materialized Views — read models, проекционные правила и индексы | `references/materialized-views.md` |
| 6 | Реализация — workspace, derive API, агрегат, слои, Axum/sqlx и явный DI | `references/implementation-guide.md` |
| 7 | CEQRS — durable/projection roles, completion, replay, recovery и Rebuild | `references/ceqrs-data-flows.md` |
| 8 | Domain tests — happy path, каждый инвариант, warnings, transitions и replay | `references/domain-tests.md` |
| 9 | Integration tests — InMemory lifecycle, реальный PostgreSQL и `incremental == rebuild` | `references/integration-tests.md` |
| 10 | Quality Gates — обязательное поведение и способ доказательства каждого gate | `references/quality-gates.md` |
| 11 | Ограничения библиотек — потери при persistence mapping и санкционированные обходы | `references/library-known-issues.md` |
| 12 | Deployment — поддерживаемый Single и границы BudgetCqrs/Cqrs/Ceqrs | `references/deployment-profiles.md` |
| 13 | Kubernetes — общий Kustomize-layout; Go-примеры не копировать как Rust API | `references/kubernetes.md` |
| 14 | GitHub Actions — fmt, clippy `-D warnings`, build, tests, PostgreSQL и GHCR | `references/github-actions.md` |
| 15 | Roadmap — только обсуждаемые улучшения, не инструкции генерации | `references/roadmap.md` |

Читай references по требованию. Пути резолвь от каталога навыка. Roadmap и любые
пункты `experimental`/`scaffold` нельзя молча превращать в готовый production-код.

## Порядок работы

1. Сначала заполни пять артефактов в `Docs/Discovery/`: от Bounded Context до MV.
   Не выдумывай команды и queries сверх канвасов. Исключение — явно запрошенный
   изолированный пример синтаксиса.
2. Сохрани сквозную трассировку: canvas → endpoint → application handler →
   aggregate operation → changed VO → MV → Query DTO → тест.
3. Зафиксируй проверенную ревизию `Chat.Rust`. До публикации crate используй
   `dtf-seedworks = { path = ".../crates/dtf-seedworks" }`; не выдавай local path
   за доступный crates.io release и не оставляй машинный path в CI/release.
4. Сгенерируй слои по графу из implementation guide. Domain зависит от
   `dtf-seedworks`, но не от Axum, Tokio, sqlx, storage или конкретного EventBus.
5. Композиция зависимостей — явная, в API/executable composition root: `Arc`,
   trait objects, `new(...)`, затем `EventBusConsumer::subscribe`. Не добавляй
   DI-контейнер, MediatR-аналог или самодельные шину/Event Store/Read Store.
6. Начинай с **Single + Full Event Sourcing**. Подтверждённый durable вариант —
   PostgreSQL Event Store/Read Store + InMemory EventBus в одном процессе.
   InMemory store — только разработка/тесты, состояние не переживает restart.
7. Kafka, Redis, Postgres Outbox, BudgetCqrs/Cqrs/Ceqrs и прочие непроверенные
   live-профили — только с маркировкой и отдельными acceptance-тестами. Mongo/Scylla
   crates существуют, но без live run остаются experimental; отсутствие реализации
   snapshots/StateOnly нельзя заменять заглушкой-success.
8. До завершения выполни и покажи фактический результат:
   `cargo fmt --all -- --check`,
   `cargo clippy --workspace --all-targets --locked -- -D warnings`,
   `cargo build --workspace --all-targets --locked` и `cargo test --workspace --locked`.
   PostgreSQL integration — отдельный explicit run через `DTF_TEST_POSTGRES`;
   ignored-тест без запуска не считается PASS.

## Незыблемые правила

- Иммутабельная модель: бизнес-метод создаёт candidate, не мутирует acted-on state.
- VO/AnemicModel маркеры реализуются штатными derive; никакой runtime-reflection
  имитации и ручного несогласованного VO-map.
- Операции используют `AggregateOperation::<BC>::commit` и явный terminal.
- `Exception` не публикуется; используй `try_event()`, а не паникующий `event()`.
- Durable Event Store handler имеет `EventHandlerRole::Durable`; проекции —
  `Projection`. `publish()` ждёт только durable handlers, не read projections.
- Команда ждёт per-operation `AggregateCompletion`. Query читает только Read Store.
- Сериализация VO — через `ValueObjectTypeRegistry` и
  `JsonEnvelopeValueObjectSerializer`, со стабильными aliases и golden tests.
- Каждая проекция идемпотентна по resulting `command.version`; обязательна
  проверка **incremental == clean Rebuild** на одних и тех же mapping functions.
- Не сообщай о зелёных проверках без фактического запуска на текущей ревизии.
