# Руководство по реализации — слои, зависимости, паттерны

> API ниже сверены с **current-worktree** `DigiTFactory.Go.Libraries`, включая локальные
> незакоммиченные исходники и тесты. Это не описание опубликованного релиза и не доказательство,
> что эти API доступны через `@latest`. В сервисе фиксируй точную проверенную ревизию модуля;
> локальный `replace` используй только для разработки. Актуальные ограничения и обязательные
> поведенческие проверки — в `library-known-issues.md` и `quality-gates.md`.
>
> Поддерживаемый Core-путь этого руководства: **FullEventSourcing + PostgreSQL + InMemory**,
> один процесс. Примеры используют условный модуль `example.com/orders` и операцию `RenameOrder`
> исключительно для показа сигнатур. В реальном сервисе имена и операции берутся из канвасов.

## 1. Фактические пакеты current-worktree

Используй эти import paths и сверяй сигнатуры с выбранной ревизией перед генерацией.

| import | API, используемый в Core |
|---|---|
| `seedworks/characteristics` | `ComplexKey`, `NewComplexKey`, `Paging`, `NewPaging` |
| `seedworks/definition` | `BoundedContextDescription`, `NewBoundedContextDescription` |
| `seedworks/events` | `CommandToAggregateData`, `NewCommandToAggregate`, `NewCommandToAggregateNow`, `DomainEvent`, `NewDomainEventFromResultChecked`, `DomainEventHandler`, `EventBus`, `DurableEventBus` |
| `seedworks/invariants` | `BusinessOperationSpecification`, severity и legacy `ValidateCommand` |
| `seedworks/tacticalpatterns` | `Commit[T]`, staged `CommandValidationBuilder` / `StateValidationBuilder`, `AggregateExecutor` |
| `seedworks/result` | `DomainOperationResult`, `OperationData`, `NewOperationData`, `AggregateResult` |
| `seedworks/tacticalpatterns` | `AnemicModel`, `BaseAnemicModel`, `NewBaseAnemicModelChecked`, `NewBaseAnemicModelWithCommandMetadata`, `AggregateExecutor[T]`, `NewAggregateExecutor[T]`, `EmptyModelFactory[T]`, `PublishFunc` |
| `seedworks/repository` | `AnemicModelRepository[T]`, `ReadRepository[T]`, `ReadModelStore[T]`, `RebuildService` |
| `seedworks/serialization` | `Registry`, `NewRegistry`, `Register`, `RegisterLegacyAlias`, `JSONEnvelopeSerializer`, `NewJSONEnvelopeSerializer` |
| `commandrepository/postgres` | `DomainEventEntry`, `Options`, `DefaultOptions`, `InitializeSchema`, `FullEventSourcingRepository`, `NewFullEventSourcingRepository`, `ExpectedVersionEventStoreRepository`, `Rehydrator[T]`, `AggregateModelRepository[T]`, `RebuildProjector`, `RebuildService`, `PostgresBatchEventReader` |
| `queryrepository/postgres` | `ReadModelMapping[T]`, `ColumnMapping`, `RowScanner`, `MappedReadRepository[T]`, `MappedReadModelStore[T]` |
| `eventbus/inmemory` | `EventBus`, `New(logger)`, синхронные `Publish`/`PublishAsync`, `SubscribeDurable`, `Subscribe` |

`Aggregate`, `AggregateBusinessOperation` и `BoundedContextScope` существуют, но не нужны для
основного пути с `AggregateExecutor`: `Execute` принимает обычную функцию операции. Если отдельно
используется `BoundedContextScope`, его текущий `GetValidators()` возвращает
`[]tacticalpatterns.Validator`, а не map спецификаций по имени команды.

Не выдавай наличие пакета за поддержку Core. `SnapshotRepository`, `StateOnlyRepository`, Mongo,
Redis, Scylla, Kafka и Postgres EventBus остаются scaffold/unsupported для этого пути. В частности,
не создавай собственные `Notifier`, `BusAdapter` или `EventStoreRepository` вместо API ниже.

## 2. Слои и направление зависимостей

```text
cmd/orders
  -> internal/api
  -> internal/application/commands
  -> internal/application/queries
  -> internal/storage
  -> internal/domain
  -> internal/readmodel

internal/domain
  -> seedworks/*

internal/application/commands
  -> internal/domain
  -> seedworks/tacticalpatterns, seedworks/events, seedworks/result

internal/application/queries
  -> internal/readmodel
  -> seedworks/repository

internal/storage
  -> internal/domain, internal/readmodel
  -> commandrepository/postgres, queryrepository/postgres
  -> seedworks/events, seedworks/repository, seedworks/serialization

internal/api
  -> internal/application/commands, internal/application/queries
```

| Слой | Запрещённая зависимость/поведение |
|---|---|
| domain | `pgx`, конкретные БД, HTTP, application/api/storage |
| application/commands | Построение acted-on модели вместо загрузки через executor; прямой SQL/Event Store |
| application/queries | `EventStoreRepository`, `AnemicModelRepository`, `Rehydrator`, Command DB, replay в GET |
| storage | HTTP DTO и orchestration команд |
| api | Event Store, replay и прямой доступ к БД |
| cmd | Бизнес-правила; здесь только composition root |

QG-618 для Go проверяется шаблонами `templates/structure.yaml` + `templates/check_structure.py`: один literal
bounded context на сервис и наличие canonical package layers (`internal/domain`, `internal/application/...`,
`internal/storage`, `internal/readmodel`, `internal/api`), плюс co-located test packages/manifests. Это
структурная проверка; semantic identity контекста остаётся за QG-619 `contextidentity`.

`MappedReadRepository[T]` находится в infrastructure, но Query handler получает только
`seedworks/repository.ReadRepository[T]` (или более узкий собственный read port). Это не делает
Event Store допустимым источником для Query.

## 3. Domain: VO, модель и обычная бизнес-операция

### Константы и типизированные VO

```go
package domain

import (
	"strings"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/definition"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
)

const (
	OpRenameOrder = "RenameOrder"
	SubjectOrder  = "Order"
	VoState       = "State"
)

var OrdersBoundedContext = definition.NewBoundedContextDescription("Orders", 1)

type OrderState struct {
	DisplayName string `json:"displayName"`
}

type DisplayNameRequired struct{}

func (DisplayNameRequired) IsSatisfiedBy(data *result.OperationData) bool {
	model, ok := data.Model.(*OrderAnemicModel)
	if !ok {
		return false
	}
	state, ok := model.State()
	return ok && strings.TrimSpace(state.DisplayName) != ""
}

func (DisplayNameRequired) Reason() string { return "display name is required" }

func (DisplayNameRequired) DomainResult() result.DomainOperationResult {
	return result.Exception
}
```

VO должны быть неизменяемыми по соглашению: операция создаёт новый VO и новую модель, а не меняет
объект, который уже лежит в acted-on модели. `OperationData.GetChangedValueObjects` сравнивает before
и after; удалённый ключ обозначается `nil`.

### AnemicModel через фактический BaseAnemicModel

```go
package domain

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
)

type OrderAnemicModel struct {
	tacticalpatterns.BaseAnemicModel
}

func NewOrderAnemicModel(
	id uuid.UUID,
	version int64,
	correlationToken uuid.UUID,
	commandName string,
	subjectName string,
	valueObjects map[string]any,
) *OrderAnemicModel {
	key := characteristics.NewComplexKey(id, version, correlationToken)
	base := tacticalpatterns.NewBaseAnemicModelWithCommandMetadata(
		key,
		valueObjects,
		commandName,
		subjectName,
	)
	return &OrderAnemicModel{BaseAnemicModel: base}
}

func NewEmptyOrderAnemicModel(id uuid.UUID) *OrderAnemicModel {
	return NewOrderAnemicModel(id, 0, uuid.Nil, "", "", map[string]any{})
}

func (m *OrderAnemicModel) State() (*OrderState, bool) {
	state, ok := m.GetValueObjects()[VoState].(*OrderState)
	return state, ok
}
```

`NewBaseAnemicModelWithCommandMetadata` сохраняет имена команды/субъекта. Для пути, где nil-key
нужно явно отклонять, используй `NewBaseAnemicModelChecked`; старый выдуманный `complexKey` в сервисе
не нужен — есть `characteristics.NewComplexKey`.

### Операция создаёт only resulting model, executor поставляет acted-on

```go
package domain

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
)

type RenameOrderCommand struct {
	AggregateID      uuid.UUID
	CorrelationToken uuid.UUID
	DisplayName      string
}

func RenameOrder(
	actedOn *OrderAnemicModel,
	command RenameOrderCommand,
	metadata *events.CommandToAggregateData,
) *result.AggregateResult {
	resulting := NewOrderAnemicModel(
		actedOn.ID(),
		metadata.Version(),
		metadata.CorrelationToken(),
		metadata.CommandName(),
		metadata.SubjectName(),
		map[string]any{
			VoState: &OrderState{DisplayName: command.DisplayName},
		},
	)
	return tacticalpatterns.Commit(actedOn, resulting, OrdersBoundedContext).
		ValidateCommand(DisplayNameRequired{}).
		WithoutStateAssertions()
}
```

`Commit[T]` гарантирует одинаковый static type у acted-on и resulting моделей. Стадия спецификации
определяется вызовом builder, а не её `DomainResult`:

- все command validators вычисляются по одному разу в порядке регистрации, даже после раннего Exception;
- после блокирующего command Exception state assertions не вычисляются вообще;
- warning не блокирует state; state Exception доминирует над warning;
- Exception-result содержит только Exception reasons, WithWarnings — warning reasons в исходном порядке;
- failed specification с `DomainResult == Success` — programmer error и panic; неизвестная severity
  fail-closed превращается в Exception. Nil-specification — обычный доменный Exception, а не panic.

При state-инварианте терминал обязателен:

```go
return tacticalpatterns.Commit(actedOn, resulting, OrdersBoundedContext).
	ValidateCommand(DisplayNameRequired{}).
	ValidateState(OrderStateConsistent{}).
	ToAggregateResult()
```

Если command-правил нет, сначала явно вызови `WithoutCommandValidation()`. Если правил нет вообще,
используй `WithoutValidation()`. Нельзя отбросить уже зарегистрированные правила через
`WithoutValidation`/`WithoutStateAssertions`; такие ошибки стадий и zero-value builders паникуют как
programmer errors. Обычные бизнес-отказы не требуют `recover`.

Input-aware command validator получает неизменяемое значение через конструктор/литерал и хранит его в
приватном поле. Не добавляй это значение в модель, changed VO, event или logs:

```go
type CurrentPINMatches struct {
	candidate PINCandidate // value object, не *mutable input DTO и не секрет в логах
}

func (s CurrentPINMatches) IsSatisfiedBy(data *result.OperationData) bool {
	return s.candidate.Matches(data.Aggregate)
}
func (s CurrentPINMatches) Reason() string { return "current PIN is invalid" }
func (s CurrentPINMatches) DomainResult() result.DomainOperationResult {
	return result.Exception
}
```

Такой экземпляр передаётся в `ValidateCommand(CurrentPINMatches{candidate: candidate})`. Assertions
остаются stateless; input-aware mutable scratch state и инфраструктура в спецификациях запрещены.

Это **runtime-соглашение**, а не статически доказанная иммутабельность. Начальный `specpure` из `tools/qg`
принимает только zero-field structs и отклонит даже приватное `candidate` поле: в Go нет readonly fields, а
`ValueObject = any` не доказывает .NET VO-input contract. Если consumer включает `specpure`, либо выделяй
zero-field specifications, либо явно фиксируй этот static subset как неприменимый к input-aware случаю без
заявления полного QG-024 parity; не ослабляй analyzer молча.

`ValidateCommand` остаётся compatibility API для старого кода, но не выражает две стадии и не является
каноническим API новых операций. Новые domain-операции не создают `AggregateResult` composite literal или
кастомные result-factory в обход builder.

Success/WithWarnings publishable, Exception — нет. `AggregateExecutor` обеспечивает это на основном пути;
при прямом преобразовании checked constructor тоже обязан отклонить Exception:

```go
event, err := events.NewDomainEventFromResultChecked(operationResult)
if errors.Is(err, events.ErrAggregateResultNotPublishable) {
	// Exception/unknown result: событие не создано и не публикуется.
}
```

Не игнорируй эту ошибку и не создавай вручную `DomainEvent` из неуспешного результата. Pass-through
decorator/notifier не пересоздаёт результат и не публикует его повторно.

Handler не создаёт пустую/входную модель и не подменяет ею состояние из Event Store. Он создаёт только
metadata и передаёт обычную доменную операцию в `AggregateExecutor.Execute`.

Точные сигнатуры current-worktree:

```go
package domain

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/google/uuid"
)

func renameMetadata(correlationToken uuid.UUID) *events.CommandToAggregateData {
	// Три аргумента: token, command name, subject name. Версия = UTC Unix milliseconds.
	return events.NewCommandToAggregateNow(correlationToken, OpRenameOrder, SubjectOrder)
}

func renameMetadataAt(correlationToken uuid.UUID, version int64) *events.CommandToAggregateData {
	// Четыре аргумента: token, command name, subject name, version — именно в этом порядке.
	return events.NewCommandToAggregate(correlationToken, OpRenameOrder, SubjectOrder, version)
}
```

## 4. Typed VO registry и JSON envelope

Для persisted `ChangedValueObjects` нельзя использовать свободный `json.Marshal(map[string]any)`:
при чтении теряется конкретный Go-тип. Реестр alias/factory создаётся один раз и передаётся во все
Event Store/projection/replay адаптеры.

```go
package storage

import (
	"fmt"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"example.com/orders/internal/domain"
)

func NewOrderValueObjectSerializer() (*serialization.JSONEnvelopeSerializer, error) {
	registry := serialization.NewRegistry()
	if err := registry.Register("orders.state.v1", func() any { return &domain.OrderState{} }); err != nil {
		return nil, fmt.Errorf("register order state value object: %w", err)
	}

	// Только для реально существующего legacy-формата:
	// if err := registry.RegisterLegacyAlias("orders.state.v1", "legacy-alias"); err != nil {
	// 	return nil, fmt.Errorf("register legacy order state alias: %w", err)
	// }
	return serialization.NewJSONEnvelopeSerializer(registry), nil
}
```

`JSONEnvelopeSerializer.Serialize` пишет v1-массив
`[{"key":"State","type":"orders.state.v1","payload":{"displayName":"..."}}]`, сортирует
записи по key и отклоняет незарегистрированные типы. `Deserialize` принимает только v1;
`DeserializeWithLegacy` дополнительно принимает legacy dictionary и только явно зарегистрированные
legacy aliases. Alias — стабильный контракт хранения, не имя пакета, которое можно менять произвольно.

## 5. Единый event → DomainEventEntry mapper и durable append

### Две версии не взаимозаменяемы

- `event.Version()` — версия acted-on агрегата; это `expectedVersion` для optimistic append.
- `event.Command.Version()` — версия resulting модели; это `DomainEventEntry.Version` и версия Read Model.
- При Rebuild вход уже `DomainEventEntry`; используй `entry.Version`, не восстанавливай её через count.

```go
package storage

import (
	"errors"
	"fmt"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
)

func ToDomainEventEntry(
	event *events.DomainEvent,
	serializer *serialization.JSONEnvelopeSerializer,
) (commandpostgres.DomainEventEntry, error) {
	if event == nil || event.Command == nil {
		return commandpostgres.DomainEventEntry{}, errors.New("event command metadata is missing")
	}
	changed, err := serializer.Serialize(event.ChangedValueObjects)
	if err != nil {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("serialize changed value objects: %w", err)
	}
	return commandpostgres.DomainEventEntry{
		ID:                      event.ID(),
		Version:                 event.Command.Version(), // resulting version
		CorrelationToken:        event.CorrelationToken(),
		BoundedContext:          event.BoundedContextName,
		CommandName:             event.Command.CommandName(),
		SubjectName:             event.Command.SubjectName(),
		ChangedValueObjectsJSON: string(changed),
		Result:                  event.Result().String(),
	}, nil
}
```

`CreatedAt` здесь намеренно не выдумывается из `DomainEvent`: такого поля в событии нет. PostgreSQL
repository заполняет zero `DomainEventEntry.CreatedAt` значением UTC now при сохранении. Не проецируй
это автоматически сгенерированное время как будто оно пришло из события; incremental entry и persisted
entry должны сравниваться по стабильным доменным данным.

### Durable Event Store subscriber — не BusAdapter

```go
package storage

import (
	"context"
	"fmt"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
)

type EventStoreSubscriber struct {
	Store      commandpostgres.ExpectedVersionEventStoreRepository
	Serializer *serialization.JSONEnvelopeSerializer
}

func (s *EventStoreSubscriber) HandleEvent(ctx context.Context, event *events.DomainEvent) error {
	entry, err := ToDomainEventEntry(event, s.Serializer)
	if err != nil {
		return fmt.Errorf("map domain event for durable append: %w", err)
	}
	if err := s.Store.SaveEventExpected(ctx, &entry, event.Version()); err != nil {
		return fmt.Errorf("append domain event with acted-on expected version: %w", err)
	}
	return nil
}

type ProjectionSubscriber struct {
	Projector  commandpostgres.RebuildProjector
	Serializer *serialization.JSONEnvelopeSerializer
}

func (s *ProjectionSubscriber) HandleEvent(ctx context.Context, event *events.DomainEvent) error {
	entry, err := ToDomainEventEntry(event, s.Serializer)
	if err != nil {
		return fmt.Errorf("map domain event for projection: %w", err)
	}
	return s.Projector.Apply(ctx, entry)
}
```

`SaveEventExpected` принадлежит отдельной capability
`ExpectedVersionEventStoreRepository`; composition root обязан требовать её, а не молча падать обратно
на `SaveEvent`. Ошибки `ErrVersionConflict` сохраняются через `errors.Is`/`errors.As` и маппятся API в
conflict. Нельзя заменять expected-version append на `GetEventCount + SaveEvent`.

## 6. Application command через AggregateExecutor

```go
package commands

import (
	"context"

	"example.com/orders/internal/domain"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
)

type RenameOrderHandler struct {
	executor *tacticalpatterns.AggregateExecutor[*domain.OrderAnemicModel]
}

func (h *RenameOrderHandler) Handle(
	ctx context.Context,
	command domain.RenameOrderCommand,
) (*result.AggregateResult, error) {
	metadata := events.NewCommandToAggregateNow(
		command.CorrelationToken,
		domain.OpRenameOrder,
		domain.SubjectOrder,
	)
	return h.executor.Execute(ctx, command.AggregateID, func(actedOn *domain.OrderAnemicModel) *result.AggregateResult {
		return domain.RenameOrder(actedOn, command, metadata)
	})
}
```

`NewAggregateExecutor[T](repository, emptyFactory, publish)` проверяет зависимости. `Execute`:

1. читает модели через `AnemicModelRepository[T]` и выбирает максимальную `Version`;
2. для пустого стрима вызывает `emptyFactory(id)`;
3. выполняет переданную операцию над acted-on моделью;
4. для `Exception` возвращает доменный результат без публикации;
5. для `Success`/`WithWarnings` создаёт событие через `NewDomainEventFromResultChecked` и **синхронно**
   вызывает `PublishFunc`;
6. инфраструктурную ошибку/отмену возвращает как `error`, отдельно от доменного результата.

### Composition root: durable до projections, без Start/Stop у InMemory

```go
package main

import (
	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/inmemory"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/repository"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"example.com/orders/internal/domain"
	"example.com/orders/internal/storage"
)

func newOrderExecutor(
	eventStore *commandpostgres.FullEventSourcingRepository,
	models repository.AnemicModelRepository[*domain.OrderAnemicModel],
	bus *inmemory.EventBus,
	serializer *serialization.JSONEnvelopeSerializer,
	projector commandpostgres.RebuildProjector,
) (*tacticalpatterns.AggregateExecutor[*domain.OrderAnemicModel], error) {
	bus.SubscribeDurable(domain.OrdersBoundedContext.ContextName, &storage.EventStoreSubscriber{
		Store:      eventStore,
		Serializer: serializer,
	})
	bus.Subscribe(domain.OrdersBoundedContext.ContextName, &storage.ProjectionSubscriber{
		Projector:  projector,
		Serializer: serializer,
	})

	return tacticalpatterns.NewAggregateExecutor[*domain.OrderAnemicModel](
		models,
		domain.NewEmptyOrderAnemicModel,
		bus.Publish,
	)
}
```

Регистрация завершается до приёма HTTP traffic. Durable handlers InMemory выполняются последовательно
до general/projection handlers; ошибка durable останавливает dispatch и возвращается из `Publish`.
Ошибка обычной проекции после durable success логируется и не откатывает Event Store — нужны
наблюдаемость, тесты и Rebuild. У `inmemory.EventBus` нет `Start`, `StartConsuming` или `Stop`.

## 7. Replay/rehydration — для команд и административных сценариев, не Query

```go
package storage

import (
	"fmt"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/repository"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/google/uuid"
	"example.com/orders/internal/domain"
)

func NewOrderModelRepository(
	eventStore *commandpostgres.FullEventSourcingRepository,
	serializer *serialization.JSONEnvelopeSerializer,
) (repository.AnemicModelRepository[*domain.OrderAnemicModel], error) {
	rehydrator, err := commandpostgres.NewRehydrator[*domain.OrderAnemicModel](
		func(id uuid.UUID) (*domain.OrderAnemicModel, error) {
			return domain.NewEmptyOrderAnemicModel(id), nil
		},
		func(state *domain.OrderAnemicModel, entry commandpostgres.DomainEventEntry) (*domain.OrderAnemicModel, error) {
			return applyOrderEntry(state, entry, serializer)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create order rehydrator: %w", err)
	}
	return commandpostgres.NewAggregateModelRepository(eventStore, rehydrator), nil
}

func applyOrderEntry(
	state *domain.OrderAnemicModel,
	entry commandpostgres.DomainEventEntry,
	serializer *serialization.JSONEnvelopeSerializer,
) (*domain.OrderAnemicModel, error) {
	changes, err := serializer.DeserializeWithLegacy([]byte(entry.ChangedValueObjectsJSON))
	if err != nil {
		return nil, fmt.Errorf("decode order event at resulting version %d: %w", entry.Version, err)
	}
	valueObjects := state.GetValueObjects()
	for key, value := range changes {
		if value == nil {
			delete(valueObjects, key)
			continue
		}
		valueObjects[key] = value
	}
	return domain.NewOrderAnemicModel(
		entry.ID,
		entry.Version,
		entry.CorrelationToken,
		entry.CommandName,
		entry.SubjectName,
		valueObjects,
	), nil
}
```

`Rehydrator` сортирует копию entries по `Version`, не мутирует вход и применяет доменные callbacks.
`AggregateModelRepository.GetByID` возвращает пустой slice для пустого стрима либо один latest model;
`GetByIDAndVersion` replay-ит историю через resulting version включительно;
`GetByCorrelationToken` сначала находит событие, затем replay-ит стрим через его resulting version.
Ошибки отсутствующей истории проверяются через `ErrAggregateNotFound`/`AggregateNotFoundError`.

Этот путь используется executor-ом для следующей команды и отдельными replay-сценариями. Он не
подключается к обычному GET/Query handler.

## 8. Query — только Read Repository/read port

```go
package readmodel

import "github.com/google/uuid"

type Order struct {
	ID          uuid.UUID
	Version     int64
	DisplayName string
}
```

```go
package queries

import (
	"context"

	"example.com/orders/internal/readmodel"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/repository"
	"github.com/google/uuid"
)

type GetOrderByIDHandler struct {
	orders repository.ReadRepository[readmodel.Order]
}

func (h *GetOrderByIDHandler) Handle(ctx context.Context, id uuid.UUID) (readmodel.Order, error) {
	return h.orders.GetByIDAsync(ctx, id)
}
```

Здесь нет Event Store, `pgx`, `Rehydrator` или Command DB. Для списка используй `GetAllAsync` с
`characteristics.NewPaging`, для count — `CountAsync`. Found/not-found/empty/paging проверяются по
Query API канваса.

## 9. Явный mapping и versioned Mapped Read Store

```go
package storage

import (
	"log/slog"

	"example.com/orders/internal/readmodel"
	querypostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/queryrepository/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

var orderReadMapping = querypostgres.ReadModelMapping[readmodel.Order]{
	ID:      func(model readmodel.Order) uuid.UUID { return model.ID },
	Version: func(model readmodel.Order) int64 { return model.Version },
	Columns: querypostgres.ColumnMapping{
		ID:      "Id",
		Version: "Version",
		Values:  []string{"DisplayName"},
	},
	Scan: func(scanner querypostgres.RowScanner) (readmodel.Order, error) {
		var model readmodel.Order
		err := scanner.Scan(&model.ID, &model.Version, &model.DisplayName)
		return model, err
	},
	Bind: func(model readmodel.Order) ([]any, error) {
		return []any{model.DisplayName}, nil
	},
}

func NewOrderReadSide(pool *pgxpool.Pool, logger *slog.Logger) (
	*querypostgres.MappedReadRepository[readmodel.Order],
	*querypostgres.MappedReadModelStore[readmodel.Order],
	error,
) {
	reader, err := querypostgres.NewMappedReadRepository(pool, "ReadModel.Orders", orderReadMapping, logger)
	if err != nil {
		return nil, nil, err
	}
	store, err := querypostgres.NewMappedReadModelStore(pool, "ReadModel.Orders", orderReadMapping, logger)
	if err != nil {
		return nil, nil, err
	}
	return reader, store, nil
}
```

Порядок `Scan` строго `ID`, `Version`, затем `Columns.Values`; `Bind` возвращает ровно значения
`Columns.Values` в том же порядке. `NewMappedReadModelStore` требует ID/Version/Bind; reader требует
Columns/Scan. Mapped upsert изменяет строку только при строго большей входной версии; stale и
same-version payloads — успешные no-op. Для этого миграция реальной Materialized View обязана иметь
unique constraint по mapped ID.

В библиотеке **нет** `InitializeReadSchema`. Не генерируй фиктивный DDL с неопределёнными полями:
физические schema/table/columns, nullability, JSONB и индексы создаются миграциями конкретного сервиса
из Materialized Views и проверяются на реальном PostgreSQL. Пример выше предполагает реально созданную
таблицу `"ReadModel"."Orders"` с колонками `"Id"`, `"Version"`, `"DisplayName"`; он не создаёт её сам.

Документный `ReadModelStore.UpsertAsync(ctx, id, model)` и `LegacyReadModelStore` — unversioned
last-writer-wins и не заменяют Core mapped store. `MappedReadModelStore.DeleteAsync` возвращает
`ErrDeleteUnsupported`: tombstone-семантики нет.

## 10. Общий Apply + Reset + RebuildService

Incremental delivery и clean Rebuild обязаны вызывать один и тот же `Apply`. Ниже projector строит
полную read model из полного `OrderState` VO; mapped store выполняет атомарный version guard.

```go
package storage

import (
	"context"
	"fmt"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	querypostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/queryrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/jackc/pgx/v5/pgxpool"
	"example.com/orders/internal/domain"
	"example.com/orders/internal/readmodel"
)

type OrderProjector struct {
	Store      *querypostgres.MappedReadModelStore[readmodel.Order]
	Serializer *serialization.JSONEnvelopeSerializer
	Pool       *pgxpool.Pool
}

func (p *OrderProjector) Apply(ctx context.Context, entry commandpostgres.DomainEventEntry) error {
	changes, err := p.Serializer.DeserializeWithLegacy([]byte(entry.ChangedValueObjectsJSON))
	if err != nil {
		return fmt.Errorf("decode projection event: %w", err)
	}
	value, exists := changes[domain.VoState]
	if !exists {
		return nil
	}
	state, ok := value.(*domain.OrderState)
	if !ok {
		return fmt.Errorf("projection value object %q has type %T, want *domain.OrderState", domain.VoState, value)
	}
	return p.Store.UpsertAsync(ctx, readmodel.Order{
		ID:          entry.ID,
		Version:     entry.Version,
		DisplayName: state.DisplayName,
	})
}

func (p *OrderProjector) Reset(ctx context.Context) error {
	if _, err := p.Pool.Exec(ctx, `TRUNCATE TABLE "ReadModel"."Orders"`); err != nil {
		return fmt.Errorf("reset order projection: %w", err)
	}
	return nil
}

func NewOrderRebuildService(
	eventStore *commandpostgres.FullEventSourcingRepository,
	projector *OrderProjector,
) (*commandpostgres.RebuildService, error) {
	reader, err := commandpostgres.NewPostgresBatchEventReader(eventStore)
	if err != nil {
		return nil, fmt.Errorf("create order rebuild reader: %w", err)
	}
	service, err := commandpostgres.NewRebuildService(reader, projector, commandpostgres.RebuildConfig{
		BatchSize:      commandpostgres.DefaultRebuildBatchSize,
		BoundedContext: domain.OrdersBoundedContext.ContextName,
	})
	if err != nil {
		return nil, fmt.Errorf("create order rebuild service: %w", err)
	}
	return service, nil
}
```

`RebuildAsync(ctx)` сначала вызывает `Reset`, затем `PostgresBatchEventReader` читает bounded batches в
строгом порядке `(ID, Version)` и для каждого entry вызывает тот же `Apply`. Cursor продвигается только
после успешной обработки batch. Ошибки Reset/Read/Apply/cancellation возвращаются; частичный Rebuild
нельзя считать успешным.

`Reset` реального сервиса очищает **все** MV, secondary views, correlation indexes и внутренние cursors,
а не только таблицу из примера. Библиотека не делает Reset+весь replay одной транзакцией и не
координирует live writes; паузу/блокировку/переключение read side нужно отдельно спроектировать и
проверить. Тест обязан доказать deep equality incremental и Rebuild, несколько batches, повторный
Rebuild и одинаковый duplicate/stale no-op.

## 11. Минимальные проверки реализации

- Каждая операция, инвариант и state-machine path из канваса имеет co-located domain test; цепочка
  передаёт `previous.OperationData.Model` в следующий шаг, а не свежий builder.
- Command integration test различает acted-on=100 и resulting=101: ES содержит 101, append получает
  expected=100, Read Model содержит 101.
- Durable fault injection доказывает отсутствие projection/HTTP success после ошибки append.
- Replay покрывает latest, through-version, correlation, пустой стрим и ошибки decode/callback.
- Каждая MV проходит new → duplicate → stale → same-version-other-payload → newer.
- Query tests выполняются через read port без Event Store dependency.
- Generated consumer проходит `gofmt`, `go vet ./...`, `go build ./...`, обязательные unit/race и
  real-PostgreSQL integration/no-skip gates из `quality-gates.md`.

Шаблонные фрагменты в этом документе не являются отдельным Go-модулем. Их окончательная компиляция —
обязательный gate уже сгенерированного consumer repository; нельзя заменять его успешной сборкой одной
библиотеки.
