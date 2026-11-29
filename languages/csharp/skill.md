---
name: edm-net
description: "Use when designing or implementing an event-driven microservice on .NET/C# with DDD, Event Sourcing and CEQRS on DigiTFactory.Libraries (событийно-управляемые микросервисы на .NET). Covers the five design canvases, Command/Query API, Materialized Views, layer and namespace rules, deployment profiles, Kubernetes, CI/CD and the improvement roadmap."
---

# EDM .NET — событийно-управляемые микросервисы на .NET

Навык ведёт микросервис от предметной области до задеплоенного кода. Пять этапов
проектирования платформонезависимы, дальше — .NET-специфика.

Платформа: **.NET 8, C#, ASP.NET Core, MediatR, EF Core, Autofac, DigiTFactory.Libraries**.

Reference-проект: [Chat](https://github.com/Ekstrem/Chat). «Абстрактный агрегат» в его
истории — это легаси-пакет `DigiTFactory.Libraries.AbstractAggregate` (metadata-driven,
**не использовать**): бери plain-агрегат из `references/implementation-guide.md`, а не
историю Chat до этого пакета.

## Маршрут по этапам

| # | Шаг | Читай |
|---|-----|-------|
| 1 | Bounded Context Canvas — границы контекста, inbound/outbound, ubiquitous language | `references/bounded-context-canvas.md` |
| 2 | Aggregate Design Canvas — состояние, инварианты, handled commands, created events | `references/aggregate-design-canvas.md` |
| 3 | Command API — POST-эндпоинты, Request/Response DTO, цепочка Request → Command → Aggregate → Event | `references/command-api.md` |
| 4 | Query API — GET-эндпоинты и Response DTO строго из колонок Materialized View | `references/query-api.md` |
| 5 | Materialized Views — таблицы Read Store и правила проекции событий | `references/materialized-views.md` |
| 6 | Реализация на C# — слои, пространства имён, шаблоны кода | `references/implementation-guide.md` |
| 7 | Известные дефекты библиотеки — санкционированные обходы | `references/library-known-issues.md` |
| 8 | Quality Gates — каталог QG и эталонные решения | `references/quality-gates.md` |
| 9 | Wave-playbook — параллельные слои и замороженные контракты для большой генерации | `references/wave-playbook.md` |
| 10 | Инфраструктура и потоки данных — Command DB, Event Store, Read Store, шина | `references/ceqrs-data-flows.md` |
| 11 | Профили деплоймента — Single → BudgetCqrs → Cqrs → Ceqrs, Dockerfile | `references/deployment-profiles.md` |
| 12 | Kubernetes — Kustomize-манифесты под выбранный профиль | `references/kubernetes.md` |
| 13 | CI/CD — `.github/workflows/ci.yml`, сборка, тесты, образ в GHCR | `references/github-actions.md` |
| 14 | Тесты домена — unit на каждый метод: happy-path + провал инварианта + state machine | `references/domain-tests.md` |
| 15 | Integration-тесты — lifecycle-проекция, replay, idempotency | `references/integration-tests.md` |
| 16 | Roadmap улучшений CEQRS — обсуждение, не для генерации кода | `references/roadmap.md` |

Читай `references/*.md` по мере надобности, а не все сразу: файлы крупные, и каждый
относится к своему этапу. Пути резолвь от каталога навыка.

## Шаг 0 — установление домена

1. Прежде чем проектировать — проверь рабочую папку на существующие канвасы
   (`Docs/Discovery/*.md` или любые `*-canvas.md`). Найденные канвасы — это ТЗ:
   читай их обязательно и следуй им.
2. **Существующие канвасы не перезаписывать.** Дополнения — только отдельным файлом
   или в явной ревизии контракта, не затирая исходник (случай «DeepSeek v4 Flash wQG
   перезаписал вход»).
3. Домен не выдумывай: предметная область, ubiquitous language, инварианты и события
   берутся из канвасов пользователя, а не из догадок.
4. При конфликте или неоднозначности в канвасах — задай **один** уточняющий вопрос и
   дождись ответа. Не выбирай трактовку «по-своему».

## Порядок работы

1. Определи, на каком этапе пользователь: он описывает предметную область (этап 1),
   есть канвас контекста (2), есть канвас агрегата (3), нужен код (6), инфраструктура (7+).
2. Не перескакивай через проектирование: без канвасов код получится нерелевантным.
   Исключение — явная просьба «просто покажи пример».
3. Артефакты проектирования сохраняй в `Docs/Discovery/` репозитория микросервиса
   (`1-bounded-context-canvas.md` … `5-materialized-views.md`).
4. Названия и атрибуты коррелируют по всей цепочке: канвас → Command API → событие →
   проекция → колонка БД → поле Response DTO. Расхождение — баг проектирования.
5. Перед коммитом сгенерированного кода собери и прогони тесты
   (`dotnet build`, `dotnet test`), при ошибках исправь и повтори, а не предлагай
   коммитить как есть.

## Core первой генерации

Обязательны: канвасы, агрегат с инвариантами и state machine, Command/Query API,
сохранение событий, replay, проекции, Rebuild и тесты этих сценариев.
Авторизация, ownership, идемпотентность команд, optimistic concurrency, outbox,
распределённые профили и snapshots подключаются только если явно выбраны канвасами
или эксплуатационным профилем. Их отсутствие не является core-дефектом.

## Definition of Done первой генерации

Первая генерация считается готовой только когда ВСЁ перечисленное выполнено:

- все команды и queries из канвасов реализованы (каждая Handled Command → эндпоинт,
  каждый сценарий чтения → Query API);
- Rebuild работает и совпадает с incremental-проекцией;
- `dotnet build -warnaserror` проходит с 0 ошибок и 0 предупреждений;
- тесты зелёные (`dotnet test` без падений);
- миграции накатываются на чистую БД;
- Dockerfile собирается и запускается;
- CI (`.github/workflows/ci.yml`) проходит: restore → build → unit → integration.

Запрещено объявлять готовность при красных тестах или падающей сборке: исправь и
перезапусти, а не отчитывайся «почти готово».

Hardening (НЕ блокирует core-DoD, подключается только если выбран канвасами/профилем):
авторизация/ownership, идемпотентность команд (Idempotency-Key/CorrelationToken),
optimistic concurrency (ExpectedVersion), outbox, Kafka/Cqrs/Ceqrs, snapshots.
Их отсутствие — не дефект первой генерации; их наличие при сломанном core — не засчитывается.

## Ключевые принципы

1. **Домен в центре.** Domain зависит ТОЛЬКО от `DigiTFactory.Libraries.SeedWorks`.
2. **Событие — источник истины.** Шина событий — центральный порт, БД — адаптер.
3. **Иммутабельность.** Приватные конструкторы и фабричные методы, никаких установщиков.
4. **CEQRS — три потока.** Command → Event Bus; Event Bus → Command DB + Read Store + outbound;
   Query → только Read Store.
5. **Трёхуровневая валидация.** Assertions → Validators → Success/Exception/Warnings.
6. **Никаких самодельных реализаций** `IEventBus`, `IAnemicModelRepository`, `IReadRepository`,
   обёрток и заглушек вокруг SeedWorks. Всё инфраструктурное берётся из NuGet-пакетов
   `DigiTFactory.Libraries.*`: `EventBus.InMemory`/`Kafka`/`Postgres`,
   `CommandRepository.Postgres`/`Mongo`, `ReadRepository.Postgres`/`Redis`/`Scylla`.
   Пакеты опубликованы на nuget.org, `dotnet restore` работает без токена.
   Единственное санкционированное исключение — обходы из
   `references/library-known-issues.md`; всё прочее — запрещено.
7. **Своё пишем только уникальное для контекста**: `I{Context}`/`{Context}`, VO, агрегат,
   anemic model, спецификации, команды/запросы MediatR, контроллеры, DTO, read models,
   проекции, тесты. Точные пространства имён — в `references/implementation-guide.md`.

## Правила процесса и качества

1. **Источники версий пакетов** (по возрастанию доверия): nuget.org flatcontainer →
   GitHub master (`csproj`, не README — README отстаёт) → локальный checkout
   `DigiTFactory.Libraries` (может быть новее). Пакет не опубликован — собрать `.nupkg`
   из pinned-коммита и зафиксировать коммит в `docs/`.
   **Обязательная сверка (шаг 0):** перед пином версий в csproj/`Directory.Build.props`
   запроси для каждого пакета `DigiTFactory.Libraries.*`:
   `https://api.nuget.org/v3-flatcontainer/<id>/index.json` и возьми последнюю версию
   из ответа. Запиненную версию сверяй с этим списком; при расхождении — обновись.
   **Локальный feed/снапшот пакетов НЕ источник версий**: если restore идёт из локальной
   папки (`_scratch\pkgs`, локальный источник в `nuget.config`), это фолбэк — версии в нём
   могли устареть на день и больше (случай: локальный feed от 22:09 не содержал 0.9.x, и
   агент молча запинил 0.8.0). Фолбэк допустим только с записью в `docs/`: «использована
   версия X вместо последней Y, причина, чем компенсируется». Версия из локального feed,
   не сверенная с nuget.org, — дефект постановки, а не «осознанный выбор».
2. **Кодировка исходников** — только UTF-8. Правь .cs/.md инструментами write/edit;
   PowerShell `-replace`/`Set-Content` по содержимому .cs запрещён (CP1251 → mojibake).
3. **Геометрия артефактов** — ровно пять канвасов с фиксированными именами
   (`1-bounded-context-canvas.md` … `5-materialized-views.md`); путь согласуй в шаге 0.
   Лишние `plan.md`/прочие — только по запросу.
4. **HTTP-контракт не импровизировать**: эндпоинты, заголовки, коды, имена DTO — строго
   из канвасов. Отклонение — отдельный файл-обоснование + подтверждение пользователя.
5. **Фиктивные конфиги запрещены**: профиль либо работает end-to-end, либо помечен
   `scaffold`; канвасы/README не описывают нереализованное.
6. **Тест-стек**: InMemory `WebApplicationFactory` для быстрых сценариев; env-var
   fallback без Docker; `--artifacts-path` против зомби-testhost; обязательный тест
   `incremental == rebuild` для проекций; в песочнице — `xunit.console` (S6, см. `templates/`).
7. **Content root тестовой фабрики задаётся явно, и в дереве обязан быть `.sln`.**
   По умолчанию `WebApplicationFactory<Program>` берёт content root **от каталога решения** и ждёт
   там папку `{Context}.Api` — при другой вложенности (`src/…`) путь неверен. Бери
   `templates/test-host/{Context}WebApplicationFactory.cs`: `UseContentRoot` с подъёмом до каталога,
   где лежит `{Context}.Api.csproj`. Проверяй в двух раскладках (`bin/Release/net8.0` и
   `-p:OutDir=bin/Release8`) — вторая ловит неверный подсчёт уровней.
   **Ограничение (проверено на Mvc.Testing 8.0.x; стенд 29.11: Mvc.Testing 8.0.11 + TestHost 8.0.25):** если выше тестового проекта нет **ни одного**
   `.sln`, фабрика бросает `InvalidOperationException: Solution root could not be located` раньше,
   чем выполнится `UseContentRoot` (бросает TestHost.`UseSolutionRelativeContentRoot` по вызову внутреннего `SetContentRoot(IWebHostBuilder)` из `ConfigureHostBuilder` — оба НЕ виртуальные, CS0115); переопределения `CreateHostBuilder`/`SetContentRoot`/`CreateHost`/`ConfigureHostBuilder`
   и переменная `TEST_CONTENTROOT_<сборка>` этого не обходят. Отсутствие `.sln` —
   дефект репозитория, не фабрики (`dotnet new sln`). Конфиг через `WithWebHostBuilder(ConfigureAppConfiguration)` доходит
   до `builder.Configuration` в `Program.Main` (проверено, в т.ч. с Autofac) — «не попадает в хост»
   вердиктом не является, причину ищи измерением (например `JwtBearerEvents`).
8. **Подмена версии из кэша — ошибка.** `NU1603` («взята ближайшая версия») — единственный
   код, который ловит подмену всегда (проверено: `-warnaserror` у restore забывают,
   `--locked-mode` без lock-файла и ключ в `nuget.config` НЕ ловят). Это одно свойство,
   отдельный файл не нужен — добавь в `Directory.Build.props` репозитория:

   ```xml
   <PropertyGroup>
     <WarningsAsErrors>$(WarningsAsErrors);NU1603</WarningsAsErrors>
   </PropertyGroup>
   ```

   Офлайн-конфигурация NuGet (локальный feed + глобальный кэш как источник) в шаблоны
   **не входит**: в типовом прогоне она не нужна, а кэш как источник не проверяет точность
   версии и сам порождает подмены. Если restore падает с `NU1301` — это сбой сети или
   отсутствующая публикация, разбери причину, а не обходи офлайн-конфигом.

## Шаблоны (`templates/`) — копировать, не писать заново

По логам 16 сессий генерации: 606 сборок (53% упало), 366 запусков тестов (47% упало),
473 самодельных пробника рефлексии — почти всё повторялось из прогона в прогон.

| Шаблон | Когда использовать |
|---|---|
| `templates/test-runner-xunit2/` | **Существующие** проекты на xUnit 2 + `Microsoft.NET.Test.Sdk`. `tools/TestRunner` (2 файла) запускает `xunit.console.dll` из кэша NuGet по `deps.json` тестовой сборки: `dotnet run --project tools/TestRunner -- src/X.Tests/bin/Release/net8.0/X.Tests.dll`. Отчёт — в `TestResults` рядом со сборкой, код 1 при падении. Тестовые проекты не меняются, `dotnet test` в CI продолжает работать |
| `templates/test-runner-v3/` | **Только новые** тестовые проекты в песочнице: `xunit.v3` + `<OutputType>Exe</OutputType>`, запуск как обычное приложение (`dotnet run`), без VSTest/testhost. **Существующие проекты на xUnit 2 не мигрировать** — для них `test-runner-xunit2`; миграция существующего набора тестов на v3 даёт больше работы, чем снимает боли (testhost у них уже обходится раннером) |
| `templates/api-probe/` | Шаг «разведка API» до кода: один запуск печатает фактические публичные сигнатуры `DigiTFactory.Libraries` → `docs/library-api.md`. `search <подстрока>` печатает похожие имена при промахе. Версии пакетов — в `ApiProbe.csproj`, обновляй при бампе библиотек |
| `templates/test-host/` | Тестовая фабрика с явным content root (`{Context}WebApplicationFactory.cs`): замена голому `IClassFixture<WebApplicationFactory<Program>>`, у которого скрытая зависимость от расположения `.sln` |

Правило: перед тем как писать свой пробник/раннер/конфиг — возьми шаблон. Своя реализация
допустима только если шаблон не подошёл, с записью причины в `docs/`.
