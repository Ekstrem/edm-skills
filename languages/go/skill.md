---
name: edm-go
description: "Use when designing or implementing an event-driven microservice on Go with DDD, Event Sourcing and CEQRS on DigiTFactory.Go.Libraries (событийно-управляемые микросервисы). Covers the five design canvases, Command/Query API, Materialized Views, Go layering and package graph, deployment profiles, Kubernetes, CI/CD, domain tests and the service README template."
---

# EDM на Go — событийно-управляемые микросервисы

Навык ведёт микросервис от предметной области до задеплоенного кода. Пять этапов
проектирования платформонезависимы, дальше — Go-специфика.

Платформа: **Go 1.23 (по `go.mod`), DigiTFactory.Go.Libraries, InMemory EventBus, PostgreSQL**.
Версия Go должна совпадать с директивой `go` в актуальном `go.mod`; не размывай её до `1.22+`.
Доступный сейчас Core-путь и ограничения остальных пакетов — в `references/library-known-issues.md`.

## Маршрут по этапам

| # | Шаг | Читай |
|---|-----|-------|
| 0 | Защита существующих канвасов, запрет выдумывания домена, одно уточнение | раздел «Шаг 0» ниже |
| 1 | Bounded Context Canvas — границы контекста, inbound/outbound, ubiquitous language | `references/bounded-context-canvas.md` |
| 2 | Aggregate Design Canvas — состояние, инварианты, handled commands, created events | `references/aggregate-design-canvas.md` |
| 3 | Command API — POST-эндпоинты, Request/Response DTO, цепочка Request → Command → Aggregate → Event | `references/command-api.md` |
| 4 | Query API — GET-эндпоинты и Response DTO строго из колонок Materialized View | `references/query-api.md` |
| 5 | Materialized Views — таблицы Read Store и правила проекции событий | `references/materialized-views.md` |
| 6 | Реализация на Go — слои, граф пакетов, шаблоны кода | `references/implementation-guide.md` |
| 7 | Фактические возможности и ограничения Go-библиотеки — читай до выбора API/профиля | `references/library-known-issues.md` |
| 8 | Quality Gates — полный каталог edm-net QG→Go, поведенческие gates, ограниченные static analyzers и QG-618 templates | `references/quality-gates.md`, `references/qg-catalog.md`, `templates/` |
| 9 | Wave-playbook — золотой vertical slice, параллельные слои и замороженные контракты | `references/wave-playbook.md` |
| 10 | Инфраструктура и потоки данных — Command DB, Event Store, Read Store, шина | `references/ceqrs-data-flows.md` |
| 11 | Профили деплоймента — целевые Single/Cqrs/Ceqrs и их текущие ограничения, Dockerfile | `references/deployment-profiles.md` |
| 12 | Kubernetes — Kustomize-манифесты под выбранный поддерживаемый профиль | `references/kubernetes.md` |
| 13 | CI/CD — `.github/workflows/ci.yml`, сборка, тесты, образ в registry | `references/github-actions.md` |
| 14 | Тесты домена — unit на каждую операцию/инвариант и state machine | `references/domain-tests.md` |
| 15 | Integration-тесты — self-hosted API, lifecycle, replay, idempotency, Rebuild, real PostgreSQL | `references/integration-tests.md` |
| 16 | README сервиса — Go-специфичный шаблон документации по артефактам | `references/readme-template.md` |
| 17 | Roadmap улучшений CEQRS — обсуждение, не для генерации кода | `references/roadmap.md` |

Читай `references/*.md` по мере надобности, а не все сразу: файлы крупные, и каждый
относится к своему этапу. Пути резолвь от каталога навыка.

## Шаг 0 — защита контекста до проектирования и генерации

1. **Сначала найди существующие канвасы.** Прочитай указанные пользователем файлы и
   `Docs/Discovery/1-bounded-context-canvas.md` … `5-materialized-views.md`, если они есть.
   Существующие границы, команды, запросы, события, инварианты, поля и термины — исходная
   истина. Не перезаписывай и не заменяй их новой выдуманной моделью; правь существующий
   канвас только по явной просьбе и показывай, что именно меняешь.
2. **Не выдумывай домен.** Нельзя добавлять bounded context, actor, command, query, event,
   invariant, state transition или поле DTO/MV, которых нет в канвасах или прямом запросе.
   Пример по явной просьбе помечай как пример и не подменяй им артефакты пользователя.
3. **Максимум одно уточнение перед стартом.** Если после чтения остаётся блокирующий пробел
   или противоречие, задай ровно один консолидированный уточняющий вопрос (все блокеры в нём)
   и не генерируй домен/код до ответа. Если пробел не блокирует работу, не спрашивай и не
   заполняй его выдумкой: явно зафиксируй допущение без изменения существующего канваса.
4. В рабочем плане назови источник канвасов и используй его для трассировки до самого конца.

## Порядок работы

1. Определи, на каком этапе пользователь: он описал предметную область (этап 1),
   уже есть канвас (2), есть канвас агрегата (3), нужен код (6) или инфраструктура (7+).
2. Не перескакивай через проектирование: без канваса контекста и агрегата код
   получится нерелевантным. Исключение — явная просьба «просто покажи пример».
3. Артефакты проектирования сохраняй в `Docs/Discovery/` репозитория микросервиса
   (`1-bounded-context-canvas.md` … `5-materialized-views.md`).
4. Названия и атрибуты коррелируют по всей цепочке: канвас → Command API → событие →
   проекция → колонка БД → поле Response DTO. Расхождение — баг проектирования.
5. Перед коммитом сгенерированного кода собери и прогони тесты (`go build ./...`,
   `go test ./... -v`), при ошибках исправь и повтори, а не предлагай коммитить как есть.

## Core Definition of Done — обязательно до hardening

Hardening (lint, race/нагрузочные прогоны сверх обязательного CI, тюнинг, дополнительные
профили) не начинай, пока не выполнен весь этот минимум на сгенерированном сервисе:

- [ ] **Полнота канваса.** Для каждой handled command из Aggregate Canvas и каждого query из
      Query API есть реализация и поведенческий тест; happy path каждого HTTP command/query
      endpoint проверен. Нет заглушек, пропущенных операций или выдуманных операций.
- [ ] **Каноническая операция и publishability.** Доменные операции используют `tacticalpatterns.Commit`
      с явными command/state стадиями и терминалом; specs вычисляются один раз, state пропускается после
      blocking command. Success/WithWarnings публикуются ровно один раз, Exception не создаёт событие даже
      через прямой checked conversion. Input-aware validator не раскрывает immutable input в event/logs.
- [ ] **Typed VO serialization.** Registry содержит все VO aliases из контракта; envelope детерминирован,
      replay строго восстанавливает конкретные типы без свободного `map[string]any` JSON и malformed/unknown
      payload не считается успехом. Unicode/int64/NULL семантика проверена там, где входит в контракт.
- [ ] **Durable Event Sourcing.** Success/WithWarnings возвращается только после durable-записи
      в PostgreSQL Full Event Store; ошибка записи/версии доходит до вызывающего как error и не
      маскируется под успешный HTTP-ответ.
- [ ] **Replay.** Агрегат восстанавливается из полного упорядоченного стрима; проверены latest
      и исторический replay through version/correlation. Query API для этого не используется.
- [ ] **Проекции.** Каждая Materialized View имеет incremental projection, использует resulting
      `Command.Version()` и идемпотентна к повторным/устаревшим событиям. Query читает только
      Read Store.
- [ ] **Rebuild.** Чистый Rebuild через тот же `Apply`, что и incremental, даёт глубоко равное
      состояние всех MV/secondary state; повторный Rebuild безопасен, ошибки не считаются успехом.
- [ ] **Build/test.** В сгенерированном репозитории зелёные `go build ./...` и
      `go test -count=1 -v ./...`; обязательные тесты действительно выполнились, без skip.
- [ ] **QG-618 структура.** Скопированы `structure.yaml` и `check_structure.py`, настроены canonical
      package layers, и `python check_structure.py --root .`
      зелёный: один literal bounded context и обязательные пакеты/тесты/manifests. Это structural проверка;
      semantic identity контекста остаётся за QG-619 analyzer.
- [ ] **Self-hosted HTTP и health.** Каждый owned command/query endpoint проверен через реальный self-hosted
      HTTP boundary с positive/negative cases. Health endpoint из фактического контракта (`/hc`, `/health` или
      другой явно заданный) также выполнен; путь не импровизируется. Named API/projection/rebuild evidence
      проверено отдельными normal/integration manifests.
- [ ] **Чистый реальный PostgreSQL и сгенерированный профиль.** На новой пустой БД проходят
      integration-тесты без skip, а временные БД удалены и это проверено. Поддерживаемый
      сгенерированный профиль **Single + FullEventSourcing + PostgreSQL + InMemory** реально
      запущен: command → durable event → replay/projection → query → Rebuild работают end-to-end.

После этого выполни все обязательные проверки из `references/quality-gates.md`; только затем
переходи к hardening. Snapshot/StateOnly, распределённые шины и Cqrs/Ceqrs нельзя выдать за
результат hardening или использовать для обхода невыполненного Core DoD.

## Ключевые принципы

1. **Домен в центре.** Domain не зависит ни от чего, кроме `seedworks`.
2. **Событие — источник истины.** Шина событий — центральный порт, БД — адаптер.
3. **Иммутабельность.** Никаких установщиков полей в доменных моделях, только фабричные функции.
4. **CEQRS — три потока.** Command → Event Bus; Event Bus → Command DB + Read Store + outbound;
   Query → только Read Store.
5. **Staged-валидация.** Command validators → state assertions (если command не заблокировал) →
   агрегация по `DomainResult` каждой failed specification. Success/WithWarnings publishable, Exception — нет.
6. **Никаких самодельных адаптеров и молчаливого расширения поддержки.** Интерфейсы и
   реализации — только из `DigiTFactory.Go.Libraries`, но лишь в границах
   `references/library-known-issues.md`: наличие пакета Redis/Scylla/Kafka или стратегии
   Snapshot/StateOnly не означает поддержку. Своё пишем только то, что уникально для контекста:
   VO, агрегат, anemic model, спецификации, команды/запросы, контроллеры, DTO, read models,
   проекции, доменные callbacks и тесты. Точные import paths — в
   `references/implementation-guide.md`; при расхождении с текущим API сверяйся с исходниками
   выбранной ревизии и известными ограничениями.

## Правила процесса и качества

1. **Точная dependency revision.** Перед consumer CI/review зафиксируй immutable reviewed revision
   `DigiTFactory.Go.Libraries`; `go mod verify` и `go mod tidy -diff` обязательны. Development modfile и
   локальный `replace` используются только для разработки и не являются CI/release evidence.
2. **Кодировка исходников — UTF-8.** Правь `.go`/`.md` инструментами write/edit; не используй PowerShell
   `-replace`/`Set-Content` для содержимого исходников.
3. **Геометрия артефактов — ровно пять канвасов** с фиксированными именами
   (`1-bounded-context-canvas.md` … `5-materialized-views.md`). Дополнительные контракты/планы — только по
   запросу или как явная отдельная ревизия, без перезаписи исходников.
4. **HTTP-контракт не импровизировать.** Routes, health path, headers, status codes и DTO names берутся из
   канвасов/подтверждённого текущего контракта. Отклонение требует отдельного обоснования и подтверждения.
5. **Фиктивные конфиги запрещены.** Поддерживаемый профиль либо реально работает end-to-end, либо явно помечен
   scaffold/unsupported. Наличие Redis/Kafka/Snapshot/StateOnly или Cqrs/Ceqrs package не расширяет Core DoD.
6. **Тест-стек.** Domain tests co-located; self-hosted API через `httptest.NewServer`; real PostgreSQL только
   на unique disposable БД с DROP и проверкой отсутствия. Обязательны `incremental == clean Rebuild`, named
   behavioral scenarios и JSON no-skip evidence; unavailable PostgreSQL — FAIL, не skip.
7. **Static QG подключается проверкой нарушением.** Добавь intentional fixture и докажи, что прямой `dtfqg`
   падает, затем удали нарушение. `go vet -vettool` остаётся integration smoke, но его exit code не единственный
   enforcing gate. Не объявляй analyzer clean без фактического direct run на production domain packages.
8. **Authorization — conditional hardening.** Как и в edm-net, authorization/ownership не выдумываются в Core
   без канваса/профиля. Если выбраны, actor берётся только из verified auth context, а не Request DTO, и
   401/403/ownership scenarios обязательны; отсутствие этой опции не называется QG-209 PASS.
9. **QG-618 не заменяет QG-619.** `structure.yaml` + `check_structure.py` проверяют один literal context и
   наличие canonical layers/tests/manifests; привязку `BoundedContextDescription` к Go module проверяет
   `contextidentity` analyzer. QG-617 в Go — отдельный nested module `tools/qg` и packaging test, а не NuGet DLL.
