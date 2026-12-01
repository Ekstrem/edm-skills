# Профили деплоймента

> Статус относится к **current-worktree** `DigiTFactory.Go.Libraries`, включая локальные незакоммиченные
> API/tests. Это не характеристика published release. Наличие конструктора EventBus или пакета БД не
> доказывает поддержку распределённого профиля. Перед генерацией сверь точную ревизию и выполни
> `quality-gates.md`.

## 1. Current Core: два однопроцессных профиля

| Профиль | Процессы | Command Store | Read Store | Dispatch | Назначение |
|---|---:|---|---|---|---|
| **Single** | 1 | PostgreSQL, FullEventSourcing | PostgreSQL, та же БД; отдельная read schema | InMemory | Локальная разработка, демо, небольшой сервис |
| **BudgetCqrs** | 1 | PostgreSQL, FullEventSourcing | PostgreSQL, отдельная физическая БД/pool | InMemory | Разделение command/read resources без распределённой шины |

Оба профиля используют один и тот же application composition: command → `AggregateExecutor` →
синхронный InMemory `Publish` → durable `SaveEventExpected` → projections. Query читает только
`MappedReadRepository[T]`/read port. Отличие BudgetCqrs — два PostgreSQL pool и две независимые
маграции/строки подключения, а не новые роли или consumer-процессы.

**InMemory не пересекает границу процесса.** Поэтому Command, Event и Query нельзя разнести по разным
подам/контейнерам ни в Single, ни в BudgetCqrs. HTTP success и актуальность Read Model не являются
одной гарантией: после durable success InMemory логирует ошибку обычной проекции; нужны наблюдаемость
и проверенный Rebuild.

### Обязательный состав обоих Core-профилей

- `FullEventSourcingRepository` с `InitializeSchema` для Event Store;
- `ExpectedVersionEventStoreRepository` и expected=`event.Version()` (acted-on);
- `DomainEventEntry.Version` и Read Model Version=`event.Command.Version()` (resulting);
- typed `serialization.Registry`/`JSONEnvelopeSerializer` для persisted VO;
- `Rehydrator` + `AggregateModelRepository` для следующей команды/replay вне Query;
- `SubscribeDurable` для Event Store до обычных projections;
- `MappedReadModelStore[T]` с явным mapping, unique ID в реальной миграции и versioned upsert;
- один projector `Apply` для incremental/Rebuild, полный `Reset`, `PostgresBatchEventReader` и
  `RebuildService`;
- generated-service E2E на новой реальной PostgreSQL БД без skip, race/no-skip CI gates.

До выполнения этих условий профиль — scaffold, даже если `go build ./...` успешен.

## 2. Cqrs и Ceqrs — только scaffold/target design

| Профиль | Целевая идея | Почему нельзя генерировать как работающий current Core |
|---|---|---|
| **Cqrs** | Отдельные write/read процессы | Требуется доказанный durable межпроцессный dispatch; текущий Postgres EventBus не реализует `DurableEventBus`, а consumer не сохраняет durable error/ordering semantics InMemory Core |
| **Ceqrs** | Распределённая событийная обработка и независимое масштабирование | Зависит от того же отсутствующего durable контура; текущий Kafka path не реализует `DurableEventBus`, а typed VO/envelope/replay/projection equivalence требуют отдельных доказательств |

Не создавай для них вымышленные `Command`/`Event`/`Query` consumer deployments, `DEPLOYMENT_ROLE=Event`,
Docker Compose/Kustomize-файлы или заявления о Kafka/Outbox production support. Такие артефакты возможны
только как явно запрошенный эксперимент со списком открытых gates. Нельзя молча заменить запрошенный
Cqrs/Ceqrs на Single: сначала назови ограничение и согласуй объём.

`SnapshotAfterN`, `StateOnly`, Redis/Scylla/Mongo также не выбираются автоматически под профиль или tps.
В current-worktree нет доказанной для них пары replay + expected-version + Rebuild. Числовые пороги
`tps → профиль` из старых шаблонов не являются измеренными характеристиками библиотеки.

## 3. Конфигурация принадлежит сервису, не библиотеке

Библиотека не определяет `DEPLOYMENT_PROFILE`, `DEPLOYMENT_ROLE` или стандартный набор env. Generated
consumer может ввести собственные переменные, например:

| Пример env сервиса | Single | BudgetCqrs |
|---|---|---|
| `DEPLOYMENT_PROFILE` | `Single` | `BudgetCqrs` |
| `COMMAND_STORE_CONNECTION` | DSN общей БД | DSN command БД |
| `READ_STORE_CONNECTION` | Тот же DSN | DSN отдельной read БД |
| `COMMAND_STORE_SCHEMA` | Например, `commands` | Например, `commands` |
| `READ_STORE_SCHEMA` | Например, `ReadModel` | Например, `ReadModel` |

Это пример конфигурации приложения, а не поля `commandrepository/postgres.Options`. В `Options`
current-worktree реально есть `Strategy`, `SnapshotInterval`, `SchemaName`, `NamingMode`; Event Store
repository получает уже созданный `*pgxpool.Pool`, `Options`, `*slog.Logger`.

Composition root выбирает только `Single`/`BudgetCqrs`, создаёт нужное число pools и применяет миграции
к каждой БД. Неизвестный/unsupported profile должен завершать запуск с ошибкой, а не молча включать
InMemory с распределённой топологией.

## 4. Жизненный цикл EventBus — только фактические API

| Тип current-worktree | Подписка | Запуск/остановка | Core-статус |
|---|---|---|---|
| `eventbus/inmemory.EventBus` | `SubscribeDurable`, `Subscribe` | Нет `Start`, `StartConsuming` или `Stop`; dispatch синхронный в `Publish` | Используется в Single/BudgetCqrs |
| `eventbus/postgres.EventBus` | `Subscribe`; нет `SubscribeDurable` | `StartConsuming(ctx) error`, `Stop()` | **Experimental current-worktree**: real-PG adapter suite зелёный; generated Cqrs/Ceqrs profile всё ещё unsupported |
| `eventbus/kafka.EventBus` | `Subscribe`; нет `SubscribeDurable` | `StartConsuming(ctx)`, `Stop()` | Distributed scaffold/unsupported |

Не пиши generic `bus.Start()`/`bus.Stop()` через `events.EventBus` или `events.DurableEventBus`: таких
методов в интерфейсах нет. Для InMemory graceful shutdown означает прекратить приём HTTP и дождаться
текущих запросов; отдельной остановки шины нет. `StartConsuming`/`Stop` допустимы только при явной
работе с конкретным distributed scaffold и не делают его поддерживаемым.

## 5. Dockerfile — один binary, без profile matrix

Версия builder image берётся из директивы `go` в `go.mod` и передаётся как `GO_VERSION`; CI показывает
это в `github-actions.md`. Сам профиль — runtime-конфигурация выбранного развёртывания, а не четыре
разных Docker build.

```dockerfile
ARG GO_VERSION
FROM golang:${GO_VERSION}-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/orders-api ./cmd/orders

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/orders-api /usr/local/bin/orders-api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/orders-api"]
```

Для реального сервиса замени `orders` на фактический `cmd/<service>` path. Не добавляй
`ARG DEPLOYMENT_PROFILE`, profile tags или неиспользуемый `DEPLOYMENT_ROLE`. Миграции read/write БД
должны быть реальными артефактами выбранного сервиса и применяться до readiness; приведённый Dockerfile
их не выдумывает и не выполняет автоматически.

## 6. Публикация и запуск

- Собирай один image на проверенную source revision; тегируй SHA/tag, а не `single/cqrs/ceqrs` matrix.
- Генерируй только один выбранный Compose/Kustomize path, если эти файлы действительно созданы и
  проверены. README не должен ссылаться на `docker-compose.cqrs.yml`, `ceqrs.yml` или несуществующие
  overlays «на будущее».
- Single требует одну чистую БД и обе схемы; BudgetCqrs — две чистые БД, независимые пулы и миграции.
- Для обоих проверь реальный generated-service E2E: все commands/queries, durable row, replay на
  следующей команде, projection, clean Rebuild, shutdown. Отсутствие PostgreSQL — FAIL, не skip.
- Не сообщай о production readiness distributed profiles на основании успешного Docker build или
  наличия `StartConsuming`.
