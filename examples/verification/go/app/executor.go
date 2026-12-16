// Package app wires the domain operation to the actual library executor and bus.
package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/repository"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"

	"example.com/edm-skills/verification/go/domain"
)

// Executor is a non-deployed consumer facade for the single fixture operation.
type Executor struct {
	aggregate *tacticalpatterns.AggregateExecutor[*domain.Model]
}

// NewExecutor wires synchronous publication through a DurableEventBus. The
// serialization call is a fixture safety check; it is not durable persistence.
func NewExecutor(
	modelRepository repository.AnemicModelRepository[*domain.Model],
	bus events.DurableEventBus,
) (*Executor, error) {
	if bus == nil {
		return nil, errors.New("app: durable event bus is nil")
	}

	serializer, err := newValueObjectSerializer()
	if err != nil {
		return nil, err
	}
	publish := func(ctx context.Context, event *events.DomainEvent) error {
		if _, err := serializer.Serialize(event.ChangedValueObjects); err != nil {
			return fmt.Errorf("app: serialize changed value objects: %w", err)
		}
		return bus.Publish(ctx, event)
	}

	aggregate, err := tacticalpatterns.NewAggregateExecutor(
		modelRepository,
		domain.EmptyModel,
		publish,
	)
	if err != nil {
		return nil, fmt.Errorf("app: create aggregate executor: %w", err)
	}
	return &Executor{aggregate: aggregate}, nil
}

// SetValue executes the operation against the latest model from the repository.
func (e *Executor) SetValue(
	ctx context.Context,
	id uuid.UUID,
	value int,
	correlationToken uuid.UUID,
) (*result.AggregateResult, error) {
	return e.aggregate.Execute(ctx, id, func(model *domain.Model) *result.AggregateResult {
		return model.SetValue(value, correlationToken)
	})
}

func newValueObjectSerializer() (*serialization.JSONEnvelopeSerializer, error) {
	registry := serialization.NewRegistry()
	if err := registry.Register(domain.CounterValueAlias, func() any {
		return domain.CounterValue{}
	}); err != nil {
		return nil, fmt.Errorf("app: register counter value object: %w", err)
	}
	return serialization.NewJSONEnvelopeSerializer(registry), nil
}
