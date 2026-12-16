# Тесты домена

> Примеры соответствуют **current-worktree** API `DigiTFactory.Go.Libraries`, а не заявлению о
> published release. Они используют условную доменную операцию `RenameOrder` из
> `implementation-guide.md`; реальные имена, инварианты и переходы берутся только из канвасов.

## Назначение и расположение

Domain unit tests проверяют обычные бизнес-операции без PostgreSQL, EventBus, HTTP и
`AggregateExecutor`. Executor с repository/publish dependencies проверяется отдельными application и
integration tests; он не должен превращать доменный тест в инфраструктурный.

Тесты и helpers **co-located** с доменным пакетом. Не создавай отдельный `test/aggregate_test.go` или
`test/builders.go`:

```text
internal/domain/
├── order.go                 # VO, model, operations, specifications
├── order_test.go            # operations, invariants, state-machine paths
└── order_test_helpers_test.go  # optional; только test fixtures/assert helpers
```

Имя helper-файла должно заканчиваться на `_test.go`, чтобы helpers не попали в production package.
Допустимы `package domain` для white-box tests или `package domain_test` для public-contract tests;
выбери один подход осознанно и используй корректные imports.

## Матрица обязательных сценариев

| Источник | Что генерировать |
|---|---|
| Handled Commands / операции агрегата | Минимум один happy path на **каждую** операцию; дополнительные допустимые ветки и warnings по контракту |
| Enforced Invariants / specifications | Отказ **каждого** assertion/invariant с проверкой `Exception`, причины и отсутствия применимого результата; отдельно `WithWarnings`, если это warning-specification |
| State Transitions | Каждый разрешённый переход и каждый запрещённый переход; сквозные paths для каждого lifecycle-сценария |
| Границы VO | Пустые/Unicode/int64/NULL-семантику, если они входят в доменный контракт |

Нельзя ограничиться одним общим happy path или проверять только `Result()` у одной операции. Для отказа
проверяй конкретную причину и, где это важно, что состояние/изменённые VO не выдаются за успешные.

## Покрытие и именование — соответствие QG-701/702

Для каждой handled operation, каждого invariant и каждого state transition из канваса веди явную трассировку
`canvas item → test scenario`. Отсутствие теста нельзя компенсировать компиляцией, package-level coverage или
reflection-списком методов. В Go нет санкционированного аналога `AggregateCoverage.Verify`/`VerifyInvariants`.

Имя нового теста должно содержать метод, сценарий и ожидаемый результат; рекомендуемая форма —
`TestMethod_When_Should`. Стабильные behavioral IDs из `requiredTests` не переименовывай ради числа underscores:
они являются machine-checked контрактом evidence. .NET QG-701 analyzer с минимум двумя `_` механически не
переносится, но требование читаемой scenario identity сохраняется.

## Happy path операции и две версии события

Пример использует standard `testing`, без обязательной зависимости от testify. Явный
`NewCommandToAggregate(token, commandName, subjectName, version)` делает версии детерминированными:
acted-on=100, resulting=101.

```go
package domain

import (
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	seedresult "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
)

func TestRenameOrderSuccess(t *testing.T) {
	id := uuid.New()
	actedOn := NewOrderAnemicModel(
		id,
		100,
		uuid.New(),
		"PreviousOperation",
		SubjectOrder,
		map[string]any{VoState: &OrderState{DisplayName: "Before"}},
	)
	metadata := events.NewCommandToAggregate(
		uuid.New(),
		OpRenameOrder,
		SubjectOrder,
		101,
	)

	got := RenameOrder(actedOn, RenameOrderCommand{
		AggregateID:      id,
		CorrelationToken: metadata.CorrelationToken(),
		DisplayName:      "After",
	}, metadata)

	resulting := requireOrderSuccess(t, got)
	state, ok := resulting.State()
	if !ok || state.DisplayName != "After" {
		t.Fatalf("resulting state = %#v, ok=%v; want display name After", state, ok)
	}
	if actedOn.Version() != 100 {
		t.Fatalf("acted-on version mutated to %d", actedOn.Version())
	}
	before, _ := actedOn.State()
	if before.DisplayName != "Before" {
		t.Fatalf("acted-on VO mutated to %q", before.DisplayName)
	}

	event, err := events.NewDomainEventFromResultChecked(got)
	if err != nil {
		t.Fatalf("NewDomainEventFromResultChecked() error = %v", err)
	}
	if event.Version() != 100 {
		t.Errorf("event acted-on version = %d, want 100", event.Version())
	}
	if event.Command == nil || event.Command.Version() != 101 {
		t.Errorf("event resulting command version = %#v, want 101", event.Command)
	}
}

func requireOrderSuccess(t *testing.T, got *seedresult.AggregateResult) *OrderAnemicModel {
	t.Helper()
	if got == nil {
		t.Fatal("operation returned nil result")
	}
	if got.Result() != seedresult.Success {
		t.Fatalf("operation result = %v, reasons=%v; want Success", got.Result(), got.Reasons)
	}
	if got.OperationData == nil {
		t.Fatal("successful result has nil OperationData")
	}
	model, ok := got.OperationData.Model.(*OrderAnemicModel)
	if !ok || model == nil {
		t.Fatalf("resulting model type = %T, want non-nil *OrderAnemicModel", got.OperationData.Model)
	}
	return model
}
```

Не добавляй второй числовой аргумент в `NewCommandToAggregateNow`: текущая сигнатура принимает ровно
`(correlationToken, commandName, subjectName)`. Для фиксированной версии используй четырёхаргументный
`NewCommandToAggregate`, как выше.

## Отдельный тест каждого инварианта

Тест идёт через публичную операцию, чтобы доказать не только метод specification, но и её фактическое
подключение к операции и severity.

```go
package domain

import (
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	seedresult "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
)

func TestRenameOrderRejectsBlankDisplayName(t *testing.T) {
	id := uuid.New()
	actedOn := NewOrderAnemicModel(
		id,
		100,
		uuid.New(),
		"PreviousOperation",
		SubjectOrder,
		map[string]any{VoState: &OrderState{DisplayName: "Before"}},
	)
	metadata := events.NewCommandToAggregate(uuid.New(), OpRenameOrder, SubjectOrder, 101)

	got := RenameOrder(actedOn, RenameOrderCommand{
		AggregateID:      id,
		CorrelationToken: metadata.CorrelationToken(),
		DisplayName:      " \t ",
	}, metadata)

	if got == nil {
		t.Fatal("operation returned nil result")
	}
	if got.Result() != seedresult.Exception {
		t.Fatalf("operation result = %v, want Exception", got.Result())
	}
	if got.Reason() != (DisplayNameRequired{}).Reason() {
		t.Fatalf("failure reason = %q, want %q", got.Reason(), (DisplayNameRequired{}).Reason())
	}
	event, err := events.NewDomainEventFromResultChecked(got)
	if err == nil || event != nil {
		t.Fatalf("Exception produced publishable event %#v with error %v", event, err)
	}
}
```

Для остальных спецификаций создай отдельные `Test{Operation}_{Invariant}_...`, а не один тест, где
одновременно нарушено несколько правил и неизвестно, какое сработало. Если specification имеет
нестандартную логику, добавь и узкий unit test самой specification, но не вместо operation-level test.

## Staged operation: обязательная матрица builder

Для `tacticalpatterns.Commit` проверяй поведение всей цепочки, а не только список спецификаций:

1. command warning + valid state → `WithWarnings`, checked event создаётся;
2. command Exception → все command specs вызваны ровно один раз, state не вызван, event отсутствует;
3. command warning + state Exception → `Exception` только с exception-reasons;
4. command/state warnings → порядок reasons сохранён, дубликаты не удалены;
5. `WithoutCommandValidation` открывает state stage; `WithoutStateAssertions` завершает command-only;
6. `WithoutValidation` — единственный explicit no-rules Success;
7. попытка пропустить стадию или отбросить правила — отдельный `requirePanic` programmer-error test;
8. failed `DomainResult == Success` — panic; unknown severity — fail-closed Exception;
9. nil/typed-nil specification — доменный Exception без panic; nil/typed-nil model — fail-fast;
10. две builder-ветки от одного base не разделяют appended slices;
11. builder→`AggregateExecutor` даёт ровно одну публикацию для Success/WithWarnings и ноль для Exception;
12. input-aware validator с immutable candidate не добавляет candidate/raw secret в changed VO, event JSON или logs.

Проверяй точные `ResultStatus` и полный `Reasons`, а не только «не Success». В negative-тесте дополнительно
проверяй `errors.Is(err, events.ErrAggregateResultNotPublishable)` и nil event. Pass-through decorators в
эту матрицу не входят: они не обязаны повторять builder, но не должны создавать второй результат/публикацию.

## State machine: каждый Step получает previous result

В цепочке начальную модель создают один раз. После каждого шага следующий acted-on — это именно
`previous.OperationData.Model` после проверки типа, а не новый вызов builder с версией, угаданной
вручную. Ниже две операции переименования показывают только механику передачи состояния; для реального
lifecycle вместо них подставь последовательные операции и ожидаемые состояния из State Transitions
канваса, ничего не добавляя к домену.

```go
package domain

import (
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/google/uuid"
)

func TestStateMachinePathUsesPreviousResult(t *testing.T) {
	id := uuid.New()
	current := NewEmptyOrderAnemicModel(id)

	firstMetadata := events.NewCommandToAggregate(uuid.New(), OpRenameOrder, SubjectOrder, 101)
	first := RenameOrder(current, RenameOrderCommand{
		AggregateID:      id,
		CorrelationToken: firstMetadata.CorrelationToken(),
		DisplayName:      "First state",
	}, firstMetadata)
	current = requireOrderSuccess(t, first)
	if current.Version() != 101 {
		t.Fatalf("first resulting version = %d, want 101", current.Version())
	}

	secondMetadata := events.NewCommandToAggregate(uuid.New(), OpRenameOrder, SubjectOrder, 102)
	second := RenameOrder(current, RenameOrderCommand{
		AggregateID:      id,
		CorrelationToken: secondMetadata.CorrelationToken(),
		DisplayName:      "Second state",
	}, secondMetadata)
	current = requireOrderSuccess(t, second)

	state, ok := current.State()
	if !ok || state.DisplayName != "Second state" || current.Version() != 102 {
		t.Fatalf("final state = %#v, version=%d, ok=%v", state, current.Version(), ok)
	}
	if second.OperationData.Aggregate != first.OperationData.Model {
		t.Fatal("second step did not receive the exact model returned by the first step")
	}
}
```

Для каждого реального state-machine path повторяй этот принцип:

1. `current` инициализируется только до первого шага.
2. Каждый шаг получает `current`, вычисленный из предыдущего результата.
3. После шага проверяются status, новое состояние, версия и changed VO.
4. Запрещённый переход начинается из состояния, полученного предыдущими законными шагами, и возвращает
   ожидаемый `Exception`/причину; следующий шаг после неуспешной операции не выполняется как success.
5. Не пересоздавай модель `NewOrderAnemicModel(..., 1, ...)`/`buildStepTwo()` между шагами: такой тест
   может пройти, даже если before/after mapping или state transition сломаны.

`AggregateExecutor` дополнительно проверяется на выбор latest model, empty factory, отсутствие publish
для `Exception`, синхронный publish Success/WithWarnings и сохранение ошибок. Эти инфраструктурные
сценарии не заменяют co-located domain tests.

## Запуск

Из корня сгенерированного consumer module:

```bash
go test -count=1 ./internal/domain
go test -count=1 ./...
```

Первая команда — быстрый domain-only loop. Вторая и последующие race/real-PostgreSQL/no-skip проверки
обязательны для окончательного gate; успешный domain-only запуск не доказывает durable write, Query,
projection или Rebuild.
