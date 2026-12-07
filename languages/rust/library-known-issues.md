# Rust library known issues и санкционированные обходы

> Это реестр фактических ограничений текущего Chat.Rust. Санкционирован только
> описанный здесь явный обход. Не создавай параллельную шину/repository/serializer
> и не маскируй ограничение заглушкой, возвращающей success.

## 1. Source availability и MSRV

**Local path — не published release.** Эталонные crates связаны `path = "../..."`.
Для локального smoke это канон; для CI/release зафиксируй доступную runner ревизию
или монорепозиторий. Не выдумывай crates.io version. Workspace MSRV — Rust 1.85;
не поднимай зависимости, требующие более новый compiler, без осознанного MSRV change.
Mongo/Scylla пины в их manifests связаны с этим ограничением.

## 2. Derive API и model shape

- BoundedContext использует `#[bounded_context(name = "...", version = 1)]`.
- Другие derives используют `#[bounded_context = "path::ToContext"]`.
- AnemicModel требует named fields с точными metadata names и `Clone` для builder.
  `#[vo]`/`#[vo(key = "...")]` клонирует concrete VO в boxed trait object.
- `#[anemic_model(empty = "is_default")]` требует bool guard. Не используй ordinary
  `Default::default()` как provider-empty, если он должен давать непустой VO diff.
- ValueObject derive требует Debug/Clone/Serialize; registry дополнительно требует
  DeserializeOwned. Добавляй PartialEq/Eq для удобных typed assertions, но помни,
  что dynamic `ValueObject::equals` сравнивает type name + stable JSON payload.
- Derive не ведет сквозной registry и не доказывает уникальность повторяющихся VO keys.
  Явно проверяй key/alias mapping тестами и review.

**Санкционированный обход отсутствия reflection:** только штатные derives и explicit
`ValueObjectTypeRegistry`; ручной несогласованный `value_objects()` для нового model
не выбирай без крайней необходимости и compile/behavior evidence.

## 3. AggregateOperation — programmer errors и result details

- Неправильные builder terminals используют `assert!`: нельзя отбросить registered
  validators/assertions или молча пропустить стадию. Это не user-input error handling.
- Failed spec с `DomainOperationResult::Success` вызывает panic (QG-018 semantics).
  Возвращай Exception/WithWarnings и проверяй это тестом.
- Command Exception блокирует state assertions; warnings не блокируют. При итоговом
  Exception result содержит только exception reasons, warning reasons отфильтрованы.
- `AggregateResult::event()` паникует на Exception. Канон — `try_event()` или сначала
  `is_publishable()`, но checked API предпочтительнее.
- `try_event()` переносит в `DomainEventData.reason` только `reasons().first()`.
  Полный список для API бери из `AggregateResult::reasons()` до публикации. Не пытайся
  восстановить остальные reasons из события.
- Один provider decoration содержит одно one-shot completion. Используй свежий
  provider result на одну бизнес-операцию; не выполняй серию команд через один и тот же
  decorated aggregate, ожидая независимые completions.

## 4. InMemory dispatch — границы гарантии

- Durable handlers awaited sequential/subscription order; projections spawned после
  durable success. Durable error блокирует projections.
- Projection errors/panics только логируются; publish уже успешен. **Обход:** мониторинг
  + idempotent retry/Rebuild, а не выдуманный rollback Event Store.
- `wait_for_idle()` ждёт tracked tasks только после прекращения новых publishes. Он не
  распределённый barrier и не durable acknowledgement для Kafka/Outbox.
- InMemoryChatStore и InMemoryEventBus process-local; restart/replica не разделяет
  состояние. Single-dev не production persistence. Не масштабируй такой Deployment.

## 5. PostgreSQL Event Store mapping — потерянные поля

Физическая .NET `Commands.DomainEvents` таблица сохраняет resulting
`event.command.version` в `Version`. В ней нет acted-on `DomainEventData.version`,
`Reason` и persisted microservice version.

После `DomainEventEntry.to_event`:

- `event.version == event.command.version == stored resulting Version`;
- `reason == ""`;
- context/microservice metadata берутся из текущего `BC::description()`.

**Санкционированный обход:** считать это documented lossy compatibility mapping,
использовать acted-on version только при исходном append, а restored event — для
replay/projection по resulting version. Не добавляй вымышленные columns в shared .NET
schema и не используй loaded acted-on value как исходный concurrency token.

Correlation token имеет unique index без пары bounded-context в текущей baseline
schema, а append idempotency lookup ищет token глобально. Используй новый globally
unique UUID на команду, не переиспользуй token между контекстами. Exact same
id/version/token retry идемпотентен; другой event с тем же token отклоняется.

## 6. Replay и Rebuild

- `get_by_id` возвращает все states, не только latest; provider выбирает `.last()`.
- `get_by_id_and_version` — upper-bound/inclusive replay, не обязательно exact version.
- Rehydrator обязан вернуть ровно одну state на входной entry; иначе repository error.
- `PostgresRebuildService` не делает reset, не даёт глобальную transaction и не
  координирует concurrent live writes. Он sequential/idempotent-by-projector и
  останавливается на ошибке.
- **Обход:** application-owned reset/cutover/pause + общий projector + idempotency.
  Chat `PostgresChatStore::rebuild()` очищает event-derived messages/inbox и сохраняет
  read cursors. Не копируй это слепо: operational state твоего контекста может иметь
  другую rebuild semantics.
- Тест `incremental == rebuild` обязателен; counts не доказывают equivalence.

## 7. Migrations

`dtf-commandrepo-postgres::migrate`/`run_migrations` применяет baseline `MIGRATION_SQL`
с `CREATE ... IF NOT EXISTS`. Это не versioned upgrade несовместимых существующих
tables. Legacy duplicate correlation tokens должны быть разрешены до unique index.
Chat Read Store использует `sqlx::migrate!("./migrations")`, а `PostgresChatStore::migrate`
вызывает оба пути.

**Обход:** для изменений schema используй обычные последовательные project migrations
с backup/rollback и отдельным clean+upgrade test. Не меняй baseline так, будто он
обновит существующие production tables. Не запускай lifecycle/Rebuild на shared БД:
Chat cleanup удаляет event-derived read models.

## 8. Read repositories

PostgreSQL adapter намеренно не генерирует SQL. Контекст реализует
`PostgresReadModelMapper<BC, RM>` и владеет SQL, row decode, not-found/affected rows.
Конструкторы не connect; передавай configured `PgPool`. Runtime `query/query_as` не
требуют `DATABASE_URL`/offline query metadata. Это не разрешение на строковую
интерполяцию values: используй binds/`QueryBuilder::push_bind`.

Redis/Scylla аналогично требуют context codec/mapper. `ReadModel` не имеет `id()`;
Redis codec явно задаёт `id(model)` и key. Не выдумывай generic key/CQL/SQL generator.

## 9. Adapter/profile readiness

| Область | Фактический статус и разрешённое использование |
|---|---|
| InMemory + PostgreSQL Event/Read Store | Реализованный Single reference path; distributed semantics не предоставляет |
| Postgres Outbox | Adapter реализован; explicit PG tests атомарного transactional publish и retry/projection-after-commit существуют и пройдены в эталоне. Это **не** доказательство готового generated Cqrs host. At-least-once, durable handlers идемпотентны, poison row может блокировать следующие, projection failures не redeliver; нужны migrate/start/shutdown |
| Kafka | **Experimental для профиля.** `rskafka` per-partition produce/fetch + configurable `KafkaOffsetStore`; нет JoinGroup/SyncGroup/OffsetCommit, membership/rebalancing/broker commits. `assigned_partitions = None` — single-reader/all partitions; `Some([...])` — проверенный static subset для disjoint instances. Default offset store process-local. Это не consumer group |
| Redis Read Store | Crate/GET/SET/DEL/TTL и explicit `DTF_TEST_REDIS` test существуют; live integration в текущей проверке не запускалась. Статус **experimental**, до собственного live run |
| ScyllaDB Read Store | Crate, explicit mapper и `DTF_TEST_SCYLLA` test существуют; live integration не запускалась. Статус **experimental**; TLS/auth не сконфигурированы crate |
| MongoDB Event Store | Full ES crate существует, snapshots не реализованы; live integration не подтверждена. Статус **experimental/scaffold**, не drop-in замена проверенного PostgreSQL Single |
| SnapshotAfterN / StateOnly | **Не реализованы.** Compatibility tables не считаются implementation; config-only включение запрещено |
| CrossCutting / testing / DAL | Части API существуют, но remaining tooling/integration не отмечены ready. Parser DeploymentProfile не выполняет composition автоматически |

Outbox `publish_in_transaction(&mut PgConnection, event)` существует и не commit-ит
caller transaction. Это единственный санкционированный путь атомарной business/outbox
записи; обычный `publish()` не делает её частью чужой transaction.

## 10. .NET wire compatibility

Event Store envelope — `[{key,type,payload}]`; Kafka/Postgres transport envelope —
flat camelCase DTO, где `changedValueObjectsJson` — **string** с raw dictionary JSON.
Не подменяй одно другим. Raw dictionary читается только для явно зарегистрированных keys.

Локальный .NET Kafka/Postgres serializer был исправлен для runtime-VO payload;
goldens/probes покрывают обе стороны mapping. Этот fix обязан реально входить в
используемую deployed .NET package. Старые packages с `{}` payload несовместимы;
Rust-side обход не восстановит потерянные VO. Live both-direction Kafka на одном topic
остаётся отдельным acceptance, golden files его не заменяют.

## 11. Tests, secrets и development identity

`DTF_TEST_POSTGRES`, `DTF_TEST_KAFKA`, `DTF_TEST_REDIS`, `DTF_TEST_SCYLLA` — explicit
external-service contracts. При выбранном `--ignored` отсутствие env/server — FAIL,
не skip. Не печатай URLs, contact points или driver errors с credentials.

`CHAT_ALLOW_ANONYMOUS=true` и header identity — development/minimal Chat contract,
не JWT/OIDC. Не называй actor из тела authenticated principal. Для production требуется
реальный verified auth boundary и 401/403/ownership tests.
