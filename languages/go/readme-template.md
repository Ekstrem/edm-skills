# README — шаблон Go-микросервиса

> Заполняй только из реальных канвасов, кода, конфигурации и проверок. Удаляй неприменимые разделы;
> не оставляй примерные endpoints, env, файлы или профили, которых нет в репозитории.

## Шаблон

````markdown
# {Context}.Go

{Назначение сервиса} на Go с DigiTFactory.Go.Libraries.

[![CI](https://github.com/{owner}/{Context}.Go/actions/workflows/ci.yml/badge.svg)](https://github.com/{owner}/{Context}.Go/actions/workflows/ci.yml)

## Домен

- **Bounded Context:** {Context} ({classification}).
- **Агрегат:** {Aggregate} — {описание}.
- **Инварианты:** {из Aggregate Canvas, секция 4}.

### Операции и жизненный цикл

| Команда | Назначение | Событие |
|---|---|---|
| {Из секций 6–7 Aggregate Canvas} | | |

{Диаграмма переходов из секции 3, без выдуманных состояний.}

## API

### Commands

| Метод | Endpoint | Операция |
|---|---|---|
| {Только реально реализованные POST из Command API} | | |

### Queries

| Метод | Endpoint | Источник Read Model |
|---|---|---|
| {Только реально реализованные GET из Query API + MV} | | |

### Rebuild / administration

{Описать только если endpoint/команда реально существует и протестирована. Иначе удалить раздел.}

### Ответ команды

{Вставить фактический JSON контракта сервиса, не нормативный пример ниже.}

```json
{
  "success": true,
  "messageId": "00000000-0000-0000-0000-000000000000",
  "reasons": []
}
```

## Профиль развёртывания

**Выбранный профиль:** `{Single|BudgetCqrs}`.

| Компонент | Фактическая конфигурация |
|---|---|
| Command Store | {PostgreSQL FullEventSourcing; naming mode; schema} |
| Read Store | {PostgreSQL; та же или отдельная БД; schema} |
| Event dispatch | {InMemory; один процесс} |
| Доказательство | {Ссылка на required generated-service E2E/PG/race job} |

Single и BudgetCqrs — однопроцессные Core-профили. Не описывай Cqrs/Ceqrs, Kafka, Postgres Outbox,
SnapshotAfterN, StateOnly, Redis, Scylla или Mongo как работающие, если для них нет отдельного зелёного
контура. Для запрошенной, но ещё unsupported возможности напиши явно:

> **Scaffold/unsupported:** {точное ограничение и ссылка на gate}; команды запуска пока не предоставляются.

## Конфигурация

| Переменная | Обязательна | Описание |
|---|---|---|
| {Каждая реальная env/config переменная из кода} | | |

Секреты не печатать и не хранить в README. Локальный `replace` для DTF.Go допустим только в явно
помеченной dev-верификации и не включается в CI/release.

## Быстрый старт

### Локально

```bash
go build -o {ctx}-api ./cmd/{ctx}
export COMMAND_STORE_CONNECTION="{реальная-переменная-и-DSN-формат}"
./{ctx}-api
```

### Выбранный deployment path

{Привести ровно одну команду для фактически существующего и проверенного профиля. Примеры ниже —
варианты, а не три команды подряд.}

```bash
# Single: только если этот файл существует и прошёл E2E
docker compose -f docker/docker-compose.single.yml up

# BudgetCqrs: только если этот файл существует и прошёл E2E
docker compose -f docker/docker-compose.budget-cqrs.yml up
```

{Если используется Kubernetes, дать одну команду `kubectl apply -k` только для выбранного существующего
overlay. Не перечислять остальные overlays и не ссылаться на несуществующие каталоги.}

## Проверка

```bash
gofmt -l .
go vet ./...
go build ./...
go test -count=1 ./...
CGO_ENABLED=1 go test -race -count=1 ./...
# Выполняется на новой временной PostgreSQL 16 БД; отсутствие PG = FAIL, не skip:
go test -tags=integration -count=1 ./...
```

Добавь ссылку на обязательный generated-service E2E: command → durable Event Store → replay/projection →
query → clean Rebuild. Отсутствие этого доказательства не позволяет называть Core готовым.

## Структура проекта

{Реальное дерево файлов без несуществующих `test/`, `docker/` или `k8s/` каталогов.}

## Стек

{Только фактические зависимости и версии из go.mod/migrations. Не добавляй chi/Kafka/Redis и др. по шаблону.}

## Документы домена

- [Bounded Context Canvas](Docs/Discovery/1-bounded-context-canvas.md)
- [Aggregate Design Canvas](Docs/Discovery/2-aggregate-design-canvas.md)
- [Command API](Docs/Discovery/3-command-api.md)
- [Query API](Docs/Discovery/4-query-api.md)
- [Materialized Views](Docs/Discovery/5-materialized-views.md)
````

## Правила генерации

1. Источником являются существующие канвасы и код; не выдумывать операции, поля, env, endpoints или профили.
2. Сохранять UTF-8 и валидные Markdown code fences; команды должны быть копируемыми и реально проверенными.
3. Выбирать ровно один deployment path; не создавать Docker/Kubernetes matrix по названиям профилей.
4. Core DoD и `quality-gates.md` обязательны; наличие package/конструктора не является evidence.
5. Текущий worktree и published release разделять явно, включая точную проверенную ревизию библиотеки.
