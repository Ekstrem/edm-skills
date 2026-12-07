# Integration Tests — Rust, PostgreSQL и Rebuild

## 1. Два обязательных уровня

| Уровень | Инфраструктура | Что доказывает |
|---|---|---|
| InMemory lifecycle | `InMemoryChatStore` + `InMemoryEventBus` | Полный command → durable append → async projection → query, recovery и clean Rebuild без внешних services |
| PostgreSQL lifecycle | `PostgresChatStore` + тот же InMemory bus | Реальные migrations, SQL/JSONB, optimistic append, replay, transactional projection и Rebuild |
| HTTP boundary | Axum `Router` через `tower::ServiceExt::oneshot` | Фактические routes, DTO/status/auth и read-after-write Single host |

InMemory не заменяет PostgreSQL acceptance. PostgreSQL + InMemory bus не доказывает
Kafka/Outbox distributed topology. У Outbox уже есть два зелёных real-PG adapter tests,
но generated Cqrs host проверяется отдельно. Для Kafka/Redis/Scylla/Mongo нужны свои
live tests; их статус остаётся experimental до фактического зелёного run.

## 2. Composition fixture

Повторяй production wiring, а не вызывай projection напрямую в основном lifecycle:

```rust
let store = PostgresChatStore::connect(&url).await.expect("connect test DB");
store.migrate().await.expect("apply real migrations");
let bus = Arc::new(InMemoryEventBus::<Chat>::new());
bus.subscribe(Arc::new(store.durable_handler())).await.unwrap();
bus.subscribe(Arc::new(store.projection_handler())).await.unwrap();

let repository: Arc<dyn AnemicModelRepository<Chat, ChatAnemicModel>> = store.repository();
let provider = Arc::new(AggregateProvider::new(
    repository.clone(),
    bus.clone() as Arc<dyn EventBus<Chat>>,
));
let queries = ChatQueries::new(
    Arc::new(store.read_store().clone()) as Arc<dyn ChatQueryRepository>
);
let commands = ChatCommands::new(provider, repository);
```

Далее выполни **все** handled commands и queries из канвасов, дождись
`bus.wait_for_idle()` там, где нужен read-after-write, проверь durable events, полный
read model и replay на следующей команде. Не ограничивайся `event_count`.

## 3. Главный сценарий incremental == rebuild

```rust
// commands: create/send → все transitions → queries
bus.wait_for_idle().await;
let before = queries.recent(0, 200, Some(&product)).await.unwrap();

let projected = store.rebuild().await.expect("clean Rebuild must complete");
assert!(projected >= expected_event_count);
let after = queries.recent(0, 200, Some(&product)).await.unwrap();
assert_eq!(before, after, "incremental projection must equal clean Rebuild");

// Rebuild повторно: тот же deep snapshot.
let rebuilt_again = store.rebuild().await.unwrap();
assert_eq!(rebuilt_again, projected);
assert_eq!(queries.recent(0, 200, Some(&product)).await.unwrap(), before);
```

Используй маленький batch у `PostgresRebuildService::with_batch_size` в adapter-level
test, чтобы пройти несколько keyset pages. `PostgresChatStore::rebuild()` использует
default service; если тестируешь paging, собери service напрямую с тем же writer.
Проверяй все MV и secondary state по контракту. Chat сознательно сохраняет read cursors:
не требуй их очистки, если пользовательский read-inbox сам продвинул cursor без event.

Дополнительно проверь:

- duplicate exact event и stale version — no-op;
- newer event меняет MV ровно один раз;
- same-version conflict не перезаписывает прочитанное состояние;
- ошибка Durable handler не запускает projection/outbound и доходит до completion;
- ошибка Projection после durable success логируется и восстанавливается Rebuild,
  а не выдаётся за rollback Event Store;
- две concurrent команды с одним acted-on version дают один append и один
  `RepositoryError::Concurrency`;
- exact correlation-token retry возвращает тот же aggregate/event, reuse token для
  другого события отклоняется.

## 4. Explicit PostgreSQL через DTF_TEST_POSTGRES

Текущий Chat.Rust **не использует testcontainers crate**. Его PG tests — ignored
scenarios против уже запущенной выделенной БД. Пример сигнатуры:

```rust
#[tokio::test]
#[ignore = "requires a dedicated PostgreSQL database in DTF_TEST_POSTGRES"]
async fn postgres_full_lifecycle_idempotency_and_rebuild() {
    let url = std::env::var("DTF_TEST_POSTGRES")
        .expect("set DTF_TEST_POSTGRES for the explicit PostgreSQL integration run");
    let store = PostgresChatStore::connect(&url).await.unwrap();
    store.migrate().await.unwrap();
    // production-equivalent composition and assertions...
}
```

PowerShell:

```powershell
$env:DTF_TEST_POSTGRES = "postgres://postgres:postgres@127.0.0.1:5432/dtf_test?sslmode=disable"
cargo test -p dtf-commandrepo-postgres --test postgres --locked -- --ignored
cargo test -p dtf-readrepo-postgres --test postgres --locked -- --ignored
cargo test -p chat-tests --test postgres_lifecycle --locked -- --ignored --test-threads=1
cargo test -p chat-tests --test dotnet_event_store_compat --locked -- --ignored --test-threads=1
cargo test -p chat-api --test http_api --locked -- --ignored --test-threads=1
```

Запускай только те targets, которые соответствуют имеющемуся backend. Для generated
service замени package/target names. В отчёте нельзя считать `1 ignored` за PASS:
нужен отдельный фактический запуск с `--ignored` и `0 failed`.

Правила среды:

1. Используй новую disposable БД на suite/run; Chat Rebuild очищает messages/inbox,
   поэтому shared developer/production DB запрещены.
2. После выбора ignored test отсутствие переменной или unavailable PG — hard failure,
   никогда не silent skip. Не печатай DSN/connection errors с credentials.
3. Применяй фактические `store.migrate()`/`PostgresEventStore::run_migrations()` и
   read-store `sqlx::migrate!`; не создавай упрощённую test-only схему для lifecycle.
4. Закрывай `PgPool`, очищай/удаляй выделенную БД по своей test provisioning policy.
   Существующие Chat tests предполагают выделенную БД, но не являются универсальным
   database provisioner.
5. Проверяй Unicode, JSONB NULL/empty envelope, int64/Unix-ms versions, UTC mapping,
   concurrency, transaction rollback и replay loaded event limitations.

Testcontainers можно добавить как **project-owned test provisioning**, если это явно
нужно: контейнер обязан стартовать до connect, а полученный dynamic URL попасть в
`DTF_TEST_POSTGRES`. Такой helper не существует в текущем Chat.Rust API; не называй
его встроенным и не оставляй нескомпилированный пример как доказательство.

## 5. HTTP self-hosted suite

Используй фактический `build_single_app(true/false)` и `build_postgres_app(pool, ...)`
с `tower::ServiceExt::oneshot`. Минимальная матрица:

| Область | Проверки |
|---|---|
| Каждая command route | Happy path; domain 400; not-found 404; malformed/missing JSON; duplicate correlation |
| Каждая query route | Happy/empty/not-found по контракту; filters/paging; exact camelCase DTO |
| Transport | Wrong method/404, malformed query/JSON, UTF-8/Unicode |
| Auth, если выбрана | 401/403 каждого protected endpoint; actor из verified context; чужие данные недоступны |
| Health | Фактический `/health` status/body; DB checks, если зарегистрированы |
| Single consistency | Command ожидает completion; controller drain projection перед следующим GET |

`CHAT_ALLOW_ANONYMOUS=true` — development bypass, не доказательство authorization.
При `false` текущий Chat ожидает `x-chat-product`/`x-chat-role`; это minimal header
identity, а не JWT/OIDC. Для production auth спроектируй и проверь реальный verifier.

## 6. Migrations и compatibility

Отдельно проверь чистую БД и повторный startup/migrate. Baseline Event Store migration
не обновляет несовместимую существующую таблицу; schema upgrade требует обычного
versioned migration плана. Для legacy correlation index сначала устрани duplicates.

Если заявлена .NET compatibility, используй фактический golden VO envelope и raw
`DomainEventEntry` insert, затем Rust rehydrate/project/query. Проверь оба version
fields и задокументируй потерю acted-on version/reason. Golden/unit compatibility не
заменяет live Kafka both-direction test.
