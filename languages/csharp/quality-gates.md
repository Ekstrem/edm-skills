# Quality Gates — каталог и эталонные решения

> Справочник QG (Quality Gates) с краткими эталонными решениями. QG проверяются
> анализаторами пакетов `DigiTFactory.Libraries.*`. Сверяй каждое решение с этим каталогом.

## Правило подключения анализаторов

Анализаторы не «текут» через `ProjectReference`: если Domain ссылается на DomainServices,
анализатор SeedWorks в DomainServices не проверяет код Domain. Поэтому в **каждый** слой
добавляй прямой `PackageReference` на `DigiTFactory.Libraries.SeedWorks`, даже если пакет
уже доступен транзитивно. После подключения проверь анализатор **намеренным нарушением** —
он обязан упасть на сборке; если не упал — анализатор не подключён.

Для полного набора QG используй один bundle
`DigiTFactory.Libraries.Analyzers.Master` (все QG + QG-619); отдельные `Analyzers.*`
остаются для узкого набора правил.

## Каталог QG

| QG | Требование | Эталонное решение |
|----|-----------|-------------------|
| QG-017 | Стадии `AggregateOperation` явны и каноничны | `ValidateCommand<T>()+` или input-aware `ValidateCommand(instance)`; либо `WithoutCommandValidation()`; затем `ValidateState<T>()+` + `ToAggregateResult()` или `WithoutStateAssertions()`; полное отсутствие правил — `WithoutValidation()`. Анализатор QG017; применяется только к реальному агрегату, не к Notifier/decorator |
| QG-018 | `DomainResult` определяется бизнесом, не интерфейсом | `DomainResult` не зависит от Validator/Assertion; обе могут дать `Exception` или `WithWarnings`; `Success` для отказавшей спецификации запрещён. Анализатор QG018 |
| QG-023 | `AggregateResult` создаётся только билдером | прямые конструкторы, собственные наследники и helper-методы в обход builder запрещены; pass-through Notifier/decorator не создаёт результат и не входит в helper-scope. Анализатор QG023 |
| QG-024 | Спецификации чистые и без инфраструктуры | stateless — предпочтительны; input-aware command validator может иметь конструктор только с `IValueObject`-параметрами и readonly VO-полями; assertions type-only. Анализатор QG024 |
| QG-025 | Матрица «операция → спецификации» полна | дубль спецификации в одной стадии — ошибка; явные `Without...` не нарушение; unused warning не реализован из-за недоказуемой reachability. Анализатор QG025 |
| QG-103 | Notifier — и агрегат, и наблюдаемый | `Notifier` реализует `I{Context}Aggregate` + `IObservable<AggregateResult<I{Context}, I{Context}AnemicModel>>` |
| QG-104 | BusAdapter не пишет в БД | `BusAdapter` только публикует (`IObserver<AggregateResult>` → `IEventBus`); запись в Event Store — отдельный `EventStoreHandler` |
| QG-110 | Команда дожидается durable-publish | команда идёт через `IAggregateProviderWithCompletion`; `await completion` до ответа 200 |
| QG-112 | В событийный конвейер — только `IPublishableAggregateResult` | `Success`/`WithWarnings` публикуемы, `Exception` — нет (`Event` throws); cast/reflection/manual bypass запрещены. Анализатор QG112 |
| QG-209 | Actor из авторизации, не из тела | `ClientId`/actor берётся из JWT `sub` (`IClientContext`), не из Request DTO |
| QG-213 | Handler не собирает модель | Handler загружает агрегат и передаёт входные VO/примитивы; сборку `AnemicModel`/`Root`/state выполняет сам бизнес-метод |
| QG-305 | Идемпотентность проекций | идемпотентность по `Version`: повторное или старое событие не меняет MV |
| QG-306 | Проекция пишет/читает через store | проекция пишет через `IReadModelStore.UpsertAsync`, читает через `IReadRepository.GetByIdAsync`; surrogate `Id` (не composite PK) |
| QG-307 | Rebuild == incremental | `EventStoreRebuildService` + `IEventProjector`; результат Rebuild обязан совпадать с incremental-проекцией |
| QG-311 | Типизированная сериализация VO | `IValueObjectSerializer` вместо `JsonSerializer.Serialize` |
| QG-410 | REST-контроллеры — Command и Query | `CommandController` (`/api/command`, POST) и `QueryController` (`/api/query`, GET); дополнительные контроллеры только `Internal*Controller`. Анализатор QG410 |
| QG-612 | Без sync-over-async | никаких `.Result` / `.Wait()` / `.GetAwaiter().GetResult()` — только `async`/`await` |
| QG-614 | Health check | `AddHealthChecks()` + `MapHealthChecks("/health")` вместо самодельного эндпоинта |
| QG-615 | Один тип — один файл | один top-level public/internal тип на файл; имя файла `TypeName.cs`; nested/file-local и partial companion filenames разрешены. Анализатор QG615 |
| QG-616 | Материализованный контракт на границе | метод принимает `IReadOnlyCollection<T>`/`IReadOnlyList<T>`; `ToList()` — на границе вызова, не внутри helper. Анализатор QG616 |
| QG-617 | Библиотечный пакет без чужих analyzer DLL | не-analyzer nupkg не содержит `analyzers/**`; QG подключаются явными `Analyzers.* PackageReference`. Гейт `check_library_package.py` |
| QG-618 | Один микросервис = один ограниченный контекст | все проекты в `src/` имеют один префикс контекста; обязательные слои `{Context}.{Api, Application, Domain, DomainServices, InternalContracts, Storage, Domain.Tests, IntegrationTests}`. Проверка `structure.yaml` + `check_structure.py` (копируются в корень сервиса из `templates/`) |
| QG-619 | Маркер `I{Context}` соответствует микросервису | `I{Context} : IBoundedContext` находится в `BC-{Context}/src/{Context}.Domain`; assembly и каталог не расходятся. Анализатор QG619 в `Analyzers.Master` |
| QG-701 | Нейминг тестов | имя теста `Method_When_Should` (минимум два `_`) |
| QG-702 | Покрытие агрегата | `AggregateCoverage.Verify<T>` + `VerifyInvariants` в Domain.Tests |
| QG-706 | Self-hosted API suite | анализатор QG706 (наличие `WebApplicationFactory`): каждый command/query endpoint happy + негатив, owner из token; scope — канонический путь `BC-{X}/src/{X}.IntegrationTests` |
| QG-707 | Поведение проекций | анализатор QG707 + `ProjectionCoverage.VerifyRebuildEquivalence`/`VerifyIdempotency` в IntegrationTests; scope — канонический путь `BC-{X}/src/{X}.IntegrationTests` |
