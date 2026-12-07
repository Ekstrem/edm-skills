# Implementation Guide — Rust / Chat.Rust

> Источник истины — текущий `Chat.Rust` (`rust-version = 1.85`, edition 2021).
> Ниже задокументированы существующие сигнатуры. Примеры с `{Context}` требуют
> замены на предметную область из канвасов; они не добавляют новый library API.

## 1. Crate graph и границы

Эталонный workspace содержит следующий направленный граф:

```text
dtf-seedworks-derive ◄── dtf-seedworks
                              ▲
{context}-domain ─────────────┘
        ▲              ▲
        │              └──── {context}-internal-contracts ──► dtf-seedworks
        │                              ▲
{context}-domain-services ─────────────┼──► dtf-seedworks
        ▲                              │
{context}-application ─────────────────┴──► domain + domain-services + dtf-seedworks
        ▲
{context}-storage ─► application + contracts + domain-services
                  └► dtf-commandrepo-postgres + dtf-readrepo-postgres
        ▲
{context}-api ─► application + storage + dtf-eventbus-inmemory + Axum/Tokio/sqlx
```

Правила:

- `*-domain`: только SeedWorks и небольшие domain-only dependencies (`serde`, `uuid`,
  при необходимости `regex`). Нет HTTP, DB, Tokio, repository implementation и bus adapter.
- `*-domain-services`: aggregate loading/decorating и EventBus **ports**; не конкретная БД.
- `*-internal-contracts`: persistence/API-facing read contracts; не бизнес-операции.
- `*-application`: commands используют provider/domain; queries зависят только от
  собственного read-side port. Query не получает Event Store или aggregate repository.
- `*-storage`: rehydration, projections, SQL/migrations и адаптеры; не HTTP routes.
- `*-api`: DTO, authorization boundary, routes и единственный composition root.

Не создавай циклы `domain ↔ application`, `application ↔ storage`. Не клади generic
SQL generator или service locator в SeedWorks: существующие adapters сознательно
требуют context-owned mapping.

## 2. Cargo workspace и local path

```toml
[workspace]
resolver = "2"
members = [
  "crates/{context}-domain",
  "crates/{context}-domain-services",
  "crates/{context}-internal-contracts",
  "crates/{context}-application",
  "crates/{context}-storage",
  "crates/{context}-api",
  "crates/{context}-tests",
]

[workspace.package]
version = "0.1.0"
edition = "2021"
rust-version = "1.85"

[workspace.dependencies]
# Замени на путь к зафиксированному Chat.Rust checkout; для sibling repo примерно так:
dtf-seedworks = { path = "../Chat.Rust/crates/dtf-seedworks" }
dtf-eventbus-inmemory = { path = "../Chat.Rust/crates/dtf-eventbus-inmemory" }
dtf-commandrepo-postgres = { path = "../Chat.Rust/crates/dtf-commandrepo-postgres" }
dtf-readrepo-postgres = { path = "../Chat.Rust/crates/dtf-readrepo-postgres" }
async-trait = "0.1"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["macros", "rt-multi-thread", "sync", "time"] }
uuid = { version = "1", features = ["v4", "serde"] }
```

`dtf-seedworks` реэкспортирует derive crate, поэтому downstream добавляет только
`dtf-seedworks`; отдельная зависимость на `dtf-seedworks-derive` не нужна. Для
CI/release замени machine-local paths на доступную runner точную git revision/tag,
либо собирай в монорепозитории с libraries. Не утверждай, что опубликован crate,
не проверив это отдельно. Зафиксируй `Cargo.lock`.

Domain dependency:

```toml
[dependencies]
dtf-seedworks.workspace = true
serde.workspace = true
uuid.workspace = true
```

## 3. Derive API — точные атрибуты

### BoundedContext

```rust
use dtf_seedworks::BoundedContext;

#[derive(Debug, BoundedContext)]
#[bounded_context(name = "Chat", version = 1)]
pub enum Chat {}
```

Это `#[bounded_context(name = ..., version = ...)]`, **не** `context_name` и не
`microservice_version` в attribute. Результат — `BoundedContextDescription` с
`context_name: &'static str` и `microservice_version: i32`.

### ValueObject и AggregateRoot

```rust
use dtf_seedworks::{AggregateRoot, ValueObject};
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, ValueObject, AggregateRoot)]
#[serde(rename_all = "camelCase")]
#[bounded_context = "crate::Chat"]
pub struct MessageRoot {
    pub product: String,
    pub role: String,
    pub timestamp: i64,
}
```

`ValueObject` требует `Debug + Clone + Serialize + Send + Sync + 'static` и генерирует
`as_any`, `into_any`, `clone_box`, `json_payload`, `type_name`. `DeserializeOwned`
нужен для регистрации типа в serializer registry. `AggregateRoot<BC>` — marker поверх
ValueObject, а не замена ему. Equality/diff используют concrete type name и JSON payload.

### AnemicModel

```rust
use dtf_seedworks::AnemicModel;
use uuid::Uuid;

#[derive(Debug, Clone, AnemicModel)]
#[bounded_context = "crate::Chat"]
#[anemic_model(empty = "is_default")]
pub struct ChatAnemicModel {
    pub id: Uuid,
    pub version: i64,
    pub correlation_token: Uuid,
    pub command_name: String,
    pub subject_name: String,
    #[vo(key = "Root")]
    pub root: MessageRoot,
    #[vo(key = "Text")]
    pub text: MessageText,
    pub is_default: bool,
}
```

Обязательные имена metadata-полей именно `id`, `version`, `correlation_token`,
`command_name`, `subject_name`. `#[vo]` использует имя поля как key;
`#[vo(key = "Root")]` задаёт стабильный wire key. `#[anemic_model(empty = "is_default")]`
возвращает пустую map для provider fallback; это решает проблему фиктивного diff
пустых VO перед первой командой. Derive работает для struct с named fields.

`ReadModel` имеет тот же context attribute:

```rust
#[derive(Debug, Clone, serde::Serialize, serde::Deserialize, dtf_seedworks::ReadModel)]
#[bounded_context = "chat_domain::Chat"]
pub struct MessageReadModel { /* только поля конкретной MV */ }
```

## 4. Aggregate и AggregateOperation builder

`Aggregate<BC>: AnemicModel<BC>` — marker. Конкретный `Aggregate` хранит текущую
`ChatAnemicModel`, вручную делегирует ей `AnemicModel`, затем реализует marker и
context-specific trait с бизнес-методами. Каждый метод возвращает новый candidate.

Канонический command-validated путь из Chat:

```rust
let result = AggregateOperation::<Chat>::commit(&self.model, candidate)
    .validate_command::<MessageRootValidator>()
    .validate_command::<MessageTextValidator>()
    .validate_command::<AddresseeValidator>()
    .validate_command::<NewMessageValidator>()
    .validate_command::<SecretFreeSpecification>()
    .without_state_assertions();
```

Полный фактический builder API:

| Стадия | Метод | Контракт |
|---|---|---|
| entry | `AggregateOperation::<BC>::commit(&aggregate, candidate)` | Требует `M: AnemicModel<BC> + Clone` |
| command | `.validate_command::<V>()` | `V: BusinessOperationValidator + Default + 'static` |
| command | `.with_command_validator(v)` | Добавляет конкретный stateful/input-aware validator |
| transition | `.without_command_validation()` | Только до регистрации command validators |
| transition | `.validate_state::<A>()` | Первая state assertion требует хотя бы один command validator |
| terminal | `.without_state_assertions()` | Command-only result; не отбрасывает уже добавленные assertions |
| terminal | `.to_aggregate_result()` | После одной или нескольких state assertions |
| terminal | `.without_validation()` | Единственный явный no-rules Success |

State builder также поддерживает повторные `.validate_state::<A>()`. Неправильное
использование explicit terminals — programmer error (`assert!`), а не domain warning.

Спецификация реализует общий trait и пустой marker нужной стадии:

```rust
#[derive(Default)]
pub struct MessageTextValidator;

impl BusinessOperationSpecification<Chat, ChatAnemicModel> for MessageTextValidator {
    fn is_satisfied_by(&self, data: &BusinessOperationData<Chat, ChatAnemicModel>) -> bool {
        MessageText::try_create(Some(&data.model().text.value)).is_ok()
    }

    fn reason(&self) -> &str {
        "text: текст обязателен, ≤ 32 КБ UTF-8, без BOM и символов-заменителей"
    }

    fn domain_result(&self) -> DomainOperationResult {
        DomainOperationResult::Exception
    }
}
impl BusinessOperationValidator<Chat, ChatAnemicModel> for MessageTextValidator {}
```

State assertion реализует тот же `BusinessOperationSpecification` плюс пустой
`BusinessOperationAssertion`; отдельного `assert() -> Result` в текущем API нет.
Failed specification не может объявлять `Success`: builder делает `assert!`.

Семантика evaluation:

1. Все command validators вычисляются; command `Exception` блокирует state stage.
2. Warnings не блокируют state. При любом `Exception` итог — `Exception` и в reasons
   остаются только exception reasons. Иначе любые failures дают `WithWarnings`.
3. `try_event()` разрешён для Success/WithWarnings и возвращает `EventUnavailable`
   для Exception. Compatibility helper `event()` паникует на Exception — не вызывай
   его до проверки `is_publishable()` и предпочитай checked API.
4. `DomainEventData.version` = acted-on `aggregate.version`; persisted/resulting
   version = `model.version`, перенесённая в `event.command.version`.
5. `try_event()` копирует только первую reason в `DomainEventData.reason`; полный
   список остаётся в `AggregateResult::reasons()`. Это ограничение, не разрешение
   терять reasons в HTTP response.

## 5. Typed VO serialization

```rust
pub fn chat_value_object_serializer() -> JsonEnvelopeValueObjectSerializer {
    let registry = ValueObjectTypeRegistry::new()
        .with_at::<MessageRoot>("Root", "MessageRoot")
        .with_at::<MessageText>("Text", "MessageText");
    JsonEnvelopeValueObjectSerializer::new(registry)
}
```

- `with::<T>(alias)` / `register::<T>(alias)` регистрируют envelope alias.
- `with_at::<T>(key, alias)` / `register_at` дополнительно разрешают raw dictionary key
  для legacy .NET transport.
- Event Store JSON — отсортированный по key массив `[{key,type,payload}]`.
- `deserialize_compat` принимает envelope array либо raw object; unknown alias/key —
  ошибка. Не включай неявный `$type`/arbitrary class loading.
- Golden fixture обязан проверять реальные Unicode/NULL/int64 payloads и roundtrip.
  Свободный `serde_json::to_string(HashMap<...>)` не заменяет typed registry.

## 6. Explicit DI и Axum composition root

DI контейнера нет. В `build_postgres_app` библиотека/эталон явно связывает порты:

```rust
let store = PostgresChatStore::new(pool);
store.migrate().await?;
let bus = Arc::new(InMemoryEventBus::<Chat>::new());
bus.subscribe(Arc::new(store.durable_handler())).await?;
bus.subscribe(Arc::new(store.projection_handler())).await?;

let repository: Arc<dyn AnemicModelRepository<Chat, ChatAnemicModel>> = store.repository();
let event_bus: Arc<dyn EventBus<Chat>> = bus.clone();
let provider = Arc::new(AggregateProvider::new(repository.clone(), event_bus));
let query_repository: Arc<dyn ChatQueryRepository> = Arc::new(store.read_store().clone());
let commands = Arc::new(ChatCommands::new(provider, repository));
let queries = Arc::new(ChatQueries::new(query_repository));
```

Создай аналогичный composition root своего сервиса и передай `Arc<ChatCommands>` /
`Arc<ChatQueries>` в Axum `State`. Не скрывай регистрацию durable handler: он должен
быть подписан до публикаций. Durable subscription order сохраняется; projections
запускаются после durable success.

Текущий Axum router использует `Router::new().route(...).with_state(state)`, DTO с
`#[serde(rename_all = "camelCase")]`, `Result<Json<T>, JsonRejection>` для явного 400,
и `tokio::main`. Health route `/health` уже есть в Chat. Публичные constructors:
`build_single_app(allow_anonymous)` и `build_postgres_app(pool, allow_anonymous)`.
Host читает `CHAT_LISTEN_ADDR`, `CHAT_ALLOW_ANONYMOUS`, `CHAT_POSTGRES_URL`; это
именно Chat host contract, не универсальные переменные SeedWorks.

## 7. PostgreSQL adapters и миграции

Event Store:

```rust
let serializer = chat_value_object_serializer();
let events = PostgresEventStore::<Chat>::new(pool.clone(), serializer.clone());
events.run_migrations().await?;
let repository = PostgresAnemicModelRepository::new(
    events.clone(),
    Arc::new(MessageEventStreamRehydrator::new(serializer)),
);
```

- `PostgresEventStore::save/load`, raw `load_entries`, correlation lookup и
  `CommandRepository` существуют. Append берёт transaction-scoped advisory lock,
  проверяет acted-on version и делает exact correlation-token retry идемпотентным.
- `PostgresAnemicModelRepository` требует context `EventStreamRehydrator`; `get_by_id`
  возвращает **все historical states**, latest выбирает provider через `.last()`.
- Read side использует `PostgresReadModelMapper<BC, RM>` с `load_by_id/upsert/delete`
  и `PostgresReadRepository`, `PostgresReadModelStore` либо `PostgresReadRepositoryUnified`.
  Все SQL, row decode, table names и affected-row semantics принадлежат контексту.
- Используй runtime `sqlx::query/query_as` и `QueryBuilder`; `DATABASE_URL` и
  compile-time query metadata для них не нужны. Конструкторы repository не открывают
  соединение; `PgPool` передаётся снаружи.
- `dtf-commandrepo-postgres::migrate(&PgPool)` применяет exported baseline
  `MIGRATION_SQL` через `CREATE ... IF NOT EXISTS`; это не версионированный upgrader
  несовместимой существующей таблицы.
- Chat Read Store применяет `sqlx::migrate!("./migrations")`; миграции лежат в
  crate-root `migrations/`. `PostgresChatStore::migrate()` вызывает оба пути, а
  `build_postgres_app` делает это до подписки/обслуживания запросов.

Текущая реализованная persistence strategy — **Full Event Sourcing**. Таблицы
Snapshots/AggregateStates создаются для schema compatibility, но SnapshotAfterN и
StateOnly не реализованы; не добавляй config enums как будто они работают.

## 8. Обязательный локальный цикл

```bash
cargo fmt --all
{{fmt_command}}
{{clippy_command}}
{{build_command}}
{{test_command}}
```

Игнорируемые PostgreSQL suites запускаются отдельно по инструкции integration-tests.
Нельзя заменить clippy/test простым `cargo check` или заявить distributed profile
готовым по успешной компиляции adapter crate.
