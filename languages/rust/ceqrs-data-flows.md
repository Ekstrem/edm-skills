# CEQRS — фактические потоки данных Rust

> Этот Rust-этап заменяет общий `.NET/Go`-oriented `ceqrs-data-flows.md`.
> Ниже используются только существующие Chat.Rust ports/adapters.

## 1. Command → durable Event Store → projection

```text
Axum POST
  → ChatCommands::<method>
    → idempotency lookup: AnemicModelRepository.get_by_correlation_token
    → AggregateProvider.get_aggregate_with_completion(id)
      → AnemicModelRepository.get_by_id(id) → latest historical model
      → empty stream → ChatAnemicModel::default_empty(id)
      → Aggregate + Notifier + BusAdapter + fresh oneshot completion
    → synchronous domain method(command metadata, primitive/VO inputs)
      → candidate → AggregateOperation → AggregateResult
      → Notifier → BusAdapter.on_next(&result)
        → Exception: completion Ok((), no event)
        → Success/WithWarnings: spawn EventBusProducer.publish(try_event()?)
    → AggregateCompletion.wait()
      → InMemoryEventBus.publish
        → every Durable handler, sequential subscription order, awaited
        → only after durable success: spawn Projection handlers in JoinSet
    → map full AggregateResult.reasons to response DTO
  → HTTP response
```

`BusAdapter` только публикует. Durable append выполняет
`MessageEventStoreHandler`/`PostgresMessageEventStoreHandler`, а не domain,
application handler или controller. Exception не создаёт событие и не вызывает
проекции; завершение Exception не означает business success — response mapper всё
равно смотрит `AggregateResult.result()`.

### EventHandlerRole — не просто подписка

```rust
#[async_trait]
impl AsyncDomainEventHandler<Chat> for PostgresMessageEventStoreHandler {
    fn role(&self) -> EventHandlerRole { EventHandlerRole::Durable }

    async fn handle(
        &self,
        event: Arc<DomainEventData<Chat>>,
    ) -> Result<(), EventHandlerError> {
        self.store.save(&event).await
            .map_err(|error| EventHandlerError::Failure(error.to_string()))
    }
}
```

Projection handler реализует тот же trait с `EventHandlerRole::Projection`
(это default, но в инфраструктуре лучше указывать явно). Durable ошибка возвращается
из `publish`, останавливает последующие durable handlers и полностью блокирует
projections. Projection ошибка логируется и не меняет уже успешный durable result.

`InMemoryEventBus::wait_for_idle()` ждёт tracked projection tasks. Это отдельный
barrier для tests/graceful shutdown; перед ним надо прекратить новые публикации.
Chat Single HTTP дополнительно вызывает его перед response для детерминированного
read-after-write. Это не следует переносить как ложное обещание distributed CEQRS.

## 2. Completion и async recovery

`AggregateCompletion` оборачивает `oneshot::Receiver<Result<(), DomainServicesError>>`
и создаётся **на каждый вызов provider**, не хранится как shared mutable completion.
`wait()` resolves после durable publish, а не после MV.

`ChatCommands::await_completion` при publish/completion ошибке повторно ищет
`correlation_token`: если correlated event уже сохранён, повтор команды считается
идемпотентным успехом; иначе возвращается `ApplicationError::Completion`. Сохрани
этот recovery pattern, но не скрывай первоначальную ошибку без lookup.

Domain вызывается синхронно. Async публикация запускается через текущий Tokio
`Handle`; вне runtime completion получает ошибку, а не молчаливый success. Не
используй `block_on`, `std::thread::sleep` или собственный runtime внутри домена.

## 3. Query → только Read Store

```text
Axum GET
  → ChatQueries
    → Arc<dyn ChatQueryRepository>
      → InMemoryChatStore (dev/test)
      или PostgresChatReadStore (PostgreSQL)
    → SELECT/JSONB mapping → View/DTO
```

`ChatQueryRepository` предоставляет только read-side операции: inbox rows, cursor,
recent/search, last timestamp и специфический cursor upsert для read-inbox semantics.
Query module не импортирует Event Store, `PostgresEventStore`, `AggregateProvider`
или domain replay. Read DTO соответствует MV, а не собирается через aggregate command.

## 4. Версии, optimistic concurrency и idempotency

| Значение | Семантика | Где используется |
|---|---|---|
| `DomainEventData.version` | acted-on aggregate version | Optimistic check при append |
| `DomainEventData.command.version` | resulting aggregate version | PK `(Id, Version)`, MV version, replay order |
| `correlation_token` | command/event idempotency key | Повтор HTTP/command и exact append retry |

`PostgresEventStore::save` в транзакции:

1. берёт `pg_advisory_xact_lock` по aggregate id;
2. принимает exact retry с тем же token/id/resulting version без второй записи;
3. отклоняет reuse token для другого события;
4. сравнивает current `MAX(Version)` с acted-on `event.version`;
5. при несовпадении возвращает `RepositoryError::Concurrency`, иначе INSERT+commit.

Не используй `event_count + 1` как версию. Chat application/domain вычисляют Unix-ms
и обеспечивают monotonic `previous + 1`, добавляя warning при коррекции. Это policy
Chat, не автоматическая функция SeedWorks; для другого контекста зафиксируй свою
проверенную version policy в канвасе и тестах.

### Важное ограничение .NET-compatible row

`Commands.DomainEvents` содержит только resulting `Version`. После roundtrip
`DomainEventEntry.to_event` помещает resulting version в оба version fields, а
`reason` становится пустой. Исходный acted-on version и reason восстановить нельзя.
Не используй восстановленный `event.version` как старый concurrency token.

## 5. Replay / rehydration

`PostgresAnemicModelRepository<BC, M>` читает ordered `DomainEventEntry` и вызывает
context-owned `EventStreamRehydrator<BC, M>`. Chat `MessageEventStreamRehydrator`:

1. начинает с `ChatAnemicModel::default_empty(first.id)`;
2. `DomainEventEntry::to_event` + typed registry;
3. вызывает чистый `apply_event(&mut model, &event)` для каждой записи;
4. добавляет состояние после каждого события, сохраняя одну state на entry.

Отсутствие changed key означает «preserve previous state». Replay устанавливает
metadata/id/version из `event.command`. `get_by_id` возвращает историю;
`get_by_id_and_version` — последнее состояние через upper-bound version;
`get_by_correlation_token` — состояние именно после correlated event.

## 6. Incremental projection и Rebuild

Incremental PostgreSQL writer и replay должны разделять `build_message`,
`build_inbox_rows` и связанные mapping functions. `PostgresMessageProjectionWriter`
выполняет message/inbox/cursor changes в одной DB transaction; duplicate/stale event
(`existing.version >= event.command.version`) — no-op.

`PostgresRebuildService`:

- фильтрует `BoundedContext`;
- читает deterministic keyset batches по `(Version, Id)`;
- последовательно await-ит `EventProjector::project`;
- останавливается с ошибкой, никогда не сообщает partial rebuild как success;
- default batch 500, допустимый configured диапазон 1..=10000.

Базовый rebuild service **не** очищает MV и не координирует live writes. Chat-owned
`PostgresChatStore::rebuild()` сначала вызывает `clear_projections_for_rebuild()`, затем
replay; InMemory store делает аналогичный clear/replay. Chat сохраняет `last_read`
cursors, потому что `read_inbox` может продвигать их без нового domain event. Для
другого сервиса явно определи reset semantics всех основных/secondary/operational
данных и паузу/cutover при concurrent writes.

Обязательный acceptance invariant:

```text
snapshot после incremental delivery
    == snapshot после clean Rebuild из того же Event Store
```

Проверяй deep equality, а не только counts, включая deterministic audit timestamps.
Повторный rebuild и duplicate/stale delivery не должны менять snapshot.

## 7. Outbound и distributed transports

Projection-role handler может вызывать context-specific outbound adapter, но ошибка
projection/outbound после durable commit не откатывает Event Store. Для надежной
integration publication требуется отдельно спроектированный идемпотентный механизм;
не выдавай обычный spawned handler за transactional outbox.

- **InMemory EventBus** — реализованный Single-process path.
- **Postgres Outbox** — реализованный adapter; два explicit PG integration (атомарный
  caller-transaction publish и retry/projection-after-commit) прошли в эталоне.
  Для generated Cqrs host статус всё равно experimental: at-least-once, poison-row
  retry/blocking, projections после commit, explicit `migrate/start_consuming/shutdown`;
  adapter tests не заменяют готовый отдельный host.
- **Kafka** — experimental для generated profile: реальный per-partition produce/fetch
  существует, но нет consumer-group membership/rebalancing/broker offset commits;
  каждый instance читает все известные partitions. Не масштабируй replicas как будто
  group coordination уже есть.
- Другие распределённые adapters не расширяют этот базовый контракт автоматически.

Single completion и eventual consistency distributed CEQRS — разные уровни гарантии.
Не обещай read-your-writes между отдельными deployments без version/cursor protocol.
