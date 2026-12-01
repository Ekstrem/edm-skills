package app

import (
	"context"
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/inmemory"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"example.com/edm-skills/verification/go/domain"
)

type emptyModelRepository struct{}

func (emptyModelRepository) GetByID(context.Context, uuid.UUID) ([]*domain.Model, error) {
	return nil, nil
}

func (emptyModelRepository) GetByIDAndVersion(context.Context, uuid.UUID, int64) (*domain.Model, error) {
	return nil, nil
}

func (emptyModelRepository) GetByCorrelationToken(context.Context, uuid.UUID) (*domain.Model, error) {
	return nil, nil
}

type recordingDurableHandler struct {
	events []*events.DomainEvent
}

func (h *recordingDurableHandler) HandleEvent(_ context.Context, event *events.DomainEvent) error {
	h.events = append(h.events, event)
	return nil
}

func TestSetValueHappyPath(t *testing.T) {
	executor := newTestExecutor(t, inmemory.New(nil))
	id := uuid.New()
	correlationToken := uuid.New()

	got, err := executor.SetValue(context.Background(), id, 7, correlationToken)
	if err != nil {
		t.Fatalf("SetValue() error = %v", err)
	}
	if got.ResultStatus != result.Success {
		t.Fatalf("SetValue() status = %v, want Success", got.ResultStatus)
	}

	next, ok := got.OperationData.Model.(*domain.Model)
	if !ok {
		t.Fatalf("result model type = %T, want *domain.Model", got.OperationData.Model)
	}
	if next.ID() != id || next.CorrelationToken() != correlationToken {
		t.Fatalf("result metadata = (%v, %v), want (%v, %v)", next.ID(), next.CorrelationToken(), id, correlationToken)
	}
	if next.CommandName() != domain.SetValueCommand || next.SubjectName() != domain.CounterSubject {
		t.Fatalf("command metadata = (%q, %q)", next.CommandName(), next.SubjectName())
	}
	if next.Version() <= 0 {
		t.Fatalf("result version = %d, want a positive command version", next.Version())
	}
	value, ok := next.GetValueObjects()[domain.CounterValueObjectKey].(domain.CounterValue)
	if !ok || value.Value != 7 {
		t.Fatalf("counter value object = %#v, want value 7", next.GetValueObjects()[domain.CounterValueObjectKey])
	}
}

func TestSetValueExceptionDoesNotPublish(t *testing.T) {
	bus := inmemory.New(nil)
	recorder := &recordingDurableHandler{}
	bus.SubscribeDurable(domain.BoundedContextName, recorder)
	executor := newTestExecutor(t, bus)

	got, err := executor.SetValue(context.Background(), uuid.New(), -1, uuid.New())
	if err != nil {
		t.Fatalf("SetValue() error = %v", err)
	}
	if got.ResultStatus != result.Exception {
		t.Fatalf("SetValue() status = %v, want Exception", got.ResultStatus)
	}
	if got.Reason() != "value must be non-negative" {
		t.Fatalf("SetValue() reason = %q", got.Reason())
	}
	if len(recorder.events) != 0 {
		t.Fatalf("durable publications = %d, want 0", len(recorder.events))
	}
}

func TestSetValueSuccessPublishesDurableTypedEvent(t *testing.T) {
	bus := inmemory.New(nil)
	recorder := &recordingDurableHandler{}
	bus.SubscribeDurable(domain.BoundedContextName, recorder)
	executor := newTestExecutor(t, bus)
	id := uuid.New()
	correlationToken := uuid.New()

	got, err := executor.SetValue(context.Background(), id, 12, correlationToken)
	if err != nil {
		t.Fatalf("SetValue() error = %v", err)
	}
	if got.ResultStatus != result.Success {
		t.Fatalf("SetValue() status = %v, want Success", got.ResultStatus)
	}
	if len(recorder.events) != 1 {
		t.Fatalf("durable publications = %d, want 1", len(recorder.events))
	}

	event := recorder.events[0]
	if event.ID() != id || event.CorrelationToken() != correlationToken {
		t.Fatalf("event identity = (%v, %v), want (%v, %v)", event.ID(), event.CorrelationToken(), id, correlationToken)
	}
	if event.BoundedContextName != domain.BoundedContextName || event.ResultStatus != result.Success {
		t.Fatalf("event metadata = (%q, %v)", event.BoundedContextName, event.ResultStatus)
	}
	if event.Command == nil || event.Command.CommandName() != domain.SetValueCommand {
		t.Fatalf("event command = %#v", event.Command)
	}

	serializer, err := newValueObjectSerializer()
	if err != nil {
		t.Fatalf("newValueObjectSerializer() error = %v", err)
	}
	encoded, err := serializer.Serialize(event.ChangedValueObjects)
	if err != nil {
		t.Fatalf("Serialize() error = %v", err)
	}
	wantJSON := `[{"key":"counter","type":"verification.counter-value.v1","payload":{"value":12}}]`
	if string(encoded) != wantJSON {
		t.Fatalf("Serialize() = %s, want %s", encoded, wantJSON)
	}
	decoded, err := serializer.Deserialize(encoded)
	if err != nil {
		t.Fatalf("Deserialize() error = %v", err)
	}
	value, ok := decoded[domain.CounterValueObjectKey].(domain.CounterValue)
	if !ok || value.Value != 12 {
		t.Fatalf("decoded counter = %#v, want typed value 12", decoded[domain.CounterValueObjectKey])
	}
}

func newTestExecutor(t *testing.T, bus events.DurableEventBus) *Executor {
	t.Helper()
	executor, err := NewExecutor(emptyModelRepository{}, bus)
	if err != nil {
		t.Fatalf("NewExecutor() error = %v", err)
	}
	return executor
}
