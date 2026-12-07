# Roadmap Rust CEQRS — обсуждаемые улучшения

> Этот документ фиксирует направления и открытые вопросы. Он **не является инструкцией
> генерации** и не меняет статус реализованных API. Любой пункт требует отдельного
> design review, тестов и явного изменения readiness matrix.

## 1. Распределённые профили и роли

**Статус: scaffold / требует end-to-end проверки.**

Обсудить единый explicit composition для Command/Event/Query hosts, конфигурацию,
readiness/liveness, graceful shutdown и миграции. Наличие `DeploymentProfile` parser
и adapters не решает topology. Критерий будущей готовности — запускаемый generated
service и полный real-infrastructure lifecycle, а не компиляция role enum.

## 2. Kafka consumer coordination

**Статус: experimental; known limitation.**

Нужен выбор клиента/протокола с настоящими JoinGroup/SyncGroup/OffsetCommit,
assignment/rebalancing и broker-side offsets. Отдельно решить keying/partition ordering,
persistent offset semantics, poison records, retry/DLT и доставку projections.
Persistent `KafkaOffsetStore` без group coordination не закрывает проблему duplicate
work между replicas. Требуются live multi-instance tests и .NET both-direction checks
на одном topic с исправленными deployed serializers.

## 3. PostgreSQL Outbox как Cqrs profile

**Статус: adapter реализован; profile integration открыта.**

Атомарный caller-transaction publish и retry/projection-after-commit уже покрыты
explicit PG tests. Остаются operational вопросы: poison-row isolation, retry policy,
batching/latency, cleanup/archival, monitoring, migrations и отдельные Command/Query
hosts. Projection failures сейчас не вызывают redelivery; возможный replay/Rebuild
protocol должен быть спроектирован без ложного exactly-once обещания.

## 4. Redis, ScyllaDB и MongoDB readiness

**Статус: experimental до live integration.**

Для каждого adapter нужны чистый disposable service, CRUD/codec/mapper tests, ошибки
и cleanup, а затем generated-service lifecycle/Rebuild. Отдельно: TLS/authentication,
keyspace/key/schema migrations, TTL semantics, consistency, optimistic concurrency и
cross-language payload compatibility. Наличие crate не повышает статус автоматически.

## 5. SnapshotAfterN и StateOnly

**Статус: не реализовано.**

Нужны typed snapshot/state contracts, serialization/versioning, optimistic concurrency,
replay от snapshot, Rebuild interactions и real-store tests. Существующие compatibility
tables не задают поведение. Решение должно исходить из Aggregate Canvas size/throughput,
а не из желания добавить config option.

## 6. Schema evolution и upcasting

**Статус: обсуждение.**

Открытые вопросы: версии event/VO schema, стабильные aliases, additive/breaking changes,
upcasters, чтение старых .NET/Rust rows и deterministic golden fixtures. Нельзя молча
использовать текущий Rust type name как wire alias или менять persisted payload без
compatibility policy. Возможные Protobuf/MessagePack — отдельное измерение после
подтверждённой необходимости; текущий реестр не предоставляет эти форматы из коробки.

## 7. Версии, reasons и совместимая схема Event Store

**Статус: требует межъязыкового ADR.**

Текущая .NET-compatible row теряет acted-on version/reason/microservice version.
Любое расширение schema затрагивает обе платформы, миграции и replay semantics.
Обсудить отдельные acted-on/resulting columns, полный reason list и context metadata;
до ADR сохраняется documented lossy mapping. Correlation uniqueness across bounded
contexts также требует осознанного compatibility решения, а не локального DDL change.

## 8. Rebuild под live write load

**Статус: частичная application responsibility.**

Нужны pause/cutover/blue-green read models, reset semantics всех MV и operational
cursors, detection новых writes во время replay и recovery после partial failure.
Batch replay уже deterministic, но не образует глобальную транзакцию. Будущий инструмент
должен доказывать incremental==rebuild и конкурентные сценарии на каждом store.

## 9. Testing и lint tooling

**Статус: частично реализовано / не ready как полный toolchain.**

`CoverageManifest` и future-based equivalence helpers можно развивать, но Rust не
получает Roslyn analyzers автоматически. Обсудить compile-time/Clippy/Dylint subsets,
canvas-to-test manifest, named evidence, coverage и mutation testing. Главный принцип:
static symbols не заменяют behavioral tests; Clippy `-D warnings` остаётся общим lint,
а не доказательством всех QG.

## 10. Async lifecycle, observability и security

**Статус: production hardening.**

Требуются единые timeouts/cancellation, graceful drain всех buses, metrics/tracing
для durable vs projection failures, correlation propagation и alerts на Rebuild lag.
Health должен отражать реальные dependencies. Header/anonymous identity заменяется
проверенным OIDC/JWT boundary, ownership и секреты — orchestrator/secret manager.
Эти пункты нельзя считать закрытыми простым `/health` или `CHAT_ALLOW_ANONYMOUS=false`.

## Приоритет обсуждения

| Порядок | Тема | Почему |
|---|---|---|
| 1 | Реальные generated Single/PG acceptance и воспроизводимая dependency distribution | Базовый путь должен быть доступен не только как local worktree |
| 2 | Version/reason compatibility ADR и migration policy | Ошибка здесь становится постоянным wire/storage debt |
| 3 | Kafka coordination и Outbox profile hardening | Без этого distributed scaling небезопасен |
| 4 | Live Redis/Scylla/Mongo и Rebuild under writes | Повышение readiness только фактическими сценариями |
| 5 | Snapshots/StateOnly, upcasting, дополнительные formats | После подтверждённых нагрузок и стабильного базового контура |
| 6 | Расширенные analyzers/tooling | Автоматизация после стабилизации behavioral contracts |
