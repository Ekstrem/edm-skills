# Deployment Profiles — Rust

> Профиль — это topology + фактически собранные adapters, а не строка в config.
> В Chat.Rust сейчас есть однопроцессный Axum host. Не выдавай parser enum или
> наличие adapter crate за готовый отдельный deployment.

## 1. Матрица готовности

| Профиль | Процессы / логические роли | Command Store | Event Bus | Read Store | Статус для генерации |
|---|---|---|---|---|---|
| **Single-dev** | 1 / All | InMemory | InMemory | InMemory | **Реализовано** для разработки и быстрых tests; restart теряет состояние |
| **Single-PostgreSQL** | 1 / All | PostgreSQL, Full ES | InMemory | PostgreSQL, та же БД по умолчанию | **Реализованный reference path**; миграции и PG lifecycle существуют |
| **BudgetCqrs** | 1 / All, раздельные command/read schemas или БД | PostgreSQL, Full ES | InMemory | PostgreSQL | **Scaffold**: требуется собственный composition и PG acceptance; готового host switch нет |
| **Cqrs** | Command + Query | PostgreSQL | Postgres Outbox | PostgreSQL | **Experimental/scaffold**: adapter и два его real-PG integration готовы, но разделённые host/composition и generated live profile не готовы |
| **Ceqrs** | Command + Event + Query | PostgreSQL | Kafka | PostgreSQL; Redis опционально | **Experimental/scaffold**: нет готовых role hosts; Kafka/Redis live и scaling требуют отдельной проверки |

`Single-dev` и `Single-PostgreSQL` — два backend-варианта одного фактического Single
host, выбранные наличием `CHAT_POSTGRES_URL`. `DEPLOYMENT_PROFILE` из
`dtf-crosscutting` умеет распарсить Single/BudgetCqrs/Cqrs/Ceqrs, но Chat `main.rs`
этот parser не использует для wiring. Не добавляй одну строку env и не называй это
поддержкой профиля.

Для production по умолчанию выбирай только Single-PostgreSQL после полного PG
acceptance. Остальные профили генерируй лишь по явному запросу, с маркировкой,
собственным composition root, migrations, health, shutdown и integration evidence.

## 2. Логические роли для будущих отдельных hosts

Это проектная роль процесса, **не существующий универсальный `DeploymentRole` API**:

| Роль | Разрешено | Запрещено |
|---|---|---|
| All | Command + durable + projection + Query | Distributed claims без отдельного acceptance |
| Command | Aggregate replay, command handling, durable publication | Query через Event Store; read projection в Query response |
| Event | Consumer, projections, outbound | Приём synchronous command как скрытый fallback |
| Query | Read Store и Query handlers | Domain, replay, Event Store, event publication |

Для Cqrs/Ceqrs сначала реализуй запускаемые binaries и явный DI по роли, затем
докажи durable command → event consumer → read query на реальных adapters. До этого
не создавай deployments/services, которые не могут стартовать.

## 3. Event Store strategy

| Стратегия | Статус | Правило |
|---|---|---|
| **Full Event Sourcing** | Реализована | `PostgresEventStore` + `PostgresAnemicModelRepository` + context `EventStreamRehydrator` |
| SnapshotAfterN | **Не реализована** | Таблица Snapshots существует только для schema compatibility; не добавляй работающий config |
| StateOnly | **Не реализована** | Таблица AggregateStates не является persistence implementation |

Выбор по Aggregate Canvas (throughput/size) пока фиксируется как roadmap. Длинный
stream нельзя «оптимизировать» самодельным snapshot в consumer; сначала нужен
библиотечный контракт и replay/concurrency tests.

## 4. Host configuration Chat

| Переменная | Default | Фактическое поведение |
|---|---|---|
| `CHAT_LISTEN_ADDR` | `127.0.0.1:8080` | Axum bind address |
| `CHAT_ALLOW_ANONYMOUS` | `true` | Development identity bypass; не production authorization |
| `CHAT_POSTGRES_URL` | отсутствует | Если задан — PostgreSQL backend + startup migrations; иначе InMemory store |
| `RUST_LOG` | `chat_api=info` fallback | `tracing_subscriber::EnvFilter` |

В Docker задай `CHAT_LISTEN_ADDR=0.0.0.0:8080`, явно `CHAT_ALLOW_ANONYMOUS=false`
и реальную authentication/authorization перед exposure. Connection strings и другие
секреты передавай через orchestrator secret, не записывай в image/repository/log.

## 5. Multi-stage Dockerfile

Шаблон повторяет существующий Chat Dockerfile; замени package/binary/context names:

```dockerfile
FROM rust:bookworm AS build
WORKDIR /src
COPY . .
RUN cargo build --release --locked -p {context}-api

FROM debian:bookworm-slim AS runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --create-home app
COPY --from=build /src/target/release/{context}-api /usr/local/bin/{context}-api
USER app
ENV CHAT_LISTEN_ADDR=0.0.0.0:8080
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=2s --retries=3 \
    CMD curl --fail --silent http://127.0.0.1:8080/health || exit 1
ENTRYPOINT ["{context}-api"]
```

`Cargo.lock` обязан быть в build context. Один source image не превращается в четыре
«готовых» profile images: runtime topology должна соответствовать матрице готовности.
При native TLS или другом linker/backend проверь образ отдельно; не скрывай дополнительные
runtime libraries.

## 6. docker-compose Single-PostgreSQL

```yaml
services:
  postgres:
    image: postgres:17-alpine
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: chat_dev
      POSTGRES_DB: chat
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres -d chat"]
      interval: 2s
      timeout: 2s
      retries: 30
    volumes:
      - chat-pg:/var/lib/postgresql/data

  chat:
    build: .
    environment:
      CHAT_LISTEN_ADDR: 0.0.0.0:8080
      CHAT_ALLOW_ANONYMOUS: "true" # только local development
      CHAT_POSTGRES_URL: postgres://postgres:chat_dev@postgres:5432/chat?sslmode=disable
    depends_on:
      postgres:
        condition: service_healthy
    ports:
      - "8080:8080"

volumes:
  chat-pg:
```

Запуск: `docker compose -f docker-compose.single.yml up --build`; проверка:
`curl --fail http://127.0.0.1:8080/health`. Успешный `docker build` без запуска и
HTTP/projection/Rebuild checks не доказывает profile readiness.

## 7. Kubernetes и shutdown

Используй общий Kubernetes reference для base/overlays, Service, probes и resources.
Его `{ctx}-go` image names и Go health snippet — только общие примеры; Rust image и
binary должны быть фактически собраны. Для Single один Deployment с `/health`.

Для InMemory projections graceful shutdown должен прекратить publishes и вызвать
`wait_for_idle()`. Kafka требует `KafkaEventBus::shutdown()`, Outbox — его own
`shutdown()`. `Drop` не является async drain. В K8s настрой termination grace period
и проверь поведение на реальном adapter до включения distributed overlay.
