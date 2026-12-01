// Package domain contains one deliberately small aggregate operation.
package domain

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/definition"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
)

const (
	BoundedContextName    = "Verification"
	MicroserviceVersion   = 1
	SetValueCommand       = "SetValue"
	CounterSubject        = "Counter"
	CounterValueObjectKey = "counter"
	CounterValueAlias     = "verification.counter-value.v1"
)

var boundedContext = definition.NewBoundedContextDescription(BoundedContextName, MicroserviceVersion)

// CounterValue is the explicitly registered value object used by this fixture.
type CounterValue struct {
	Value int `json:"value"`
}

// Model embeds the library metadata implementation rather than reimplementing it.
type Model struct {
	tacticalpatterns.BaseAnemicModel
}

// EmptyModel creates the initial, version-zero model required by AggregateExecutor.
func EmptyModel(id uuid.UUID) *Model {
	key := characteristics.NewComplexKey(id, 0, uuid.Nil)
	return &Model{
		BaseAnemicModel: tacticalpatterns.NewBaseAnemicModel(key, map[string]any{}),
	}
}

// SetValue performs the fixture's only business operation.
func (m *Model) SetValue(value int, correlationToken uuid.UUID) *result.AggregateResult {
	if value < 0 {
		return result.NewAggregateResultException(
			result.NewOperationData(m, m),
			boundedContext,
			[]string{"value must be non-negative"},
		)
	}

	command := events.NewCommandToAggregateNow(correlationToken, SetValueCommand, CounterSubject)
	version := command.Version()
	if version <= m.Version() {
		version = m.Version() + 1
	}
	next := &Model{
		BaseAnemicModel: tacticalpatterns.NewBaseAnemicModelWithCommandMetadata(
			characteristics.NewComplexKey(m.ID(), version, correlationToken),
			map[string]any{CounterValueObjectKey: CounterValue{Value: value}},
			command.CommandName(),
			command.SubjectName(),
		),
	}

	return result.NewAggregateResultSuccess(result.NewOperationData(m, next), boundedContext)
}
