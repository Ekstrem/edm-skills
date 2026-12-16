package app

import (
	"context"
	"errors"
	"reflect"
	"testing"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"example.com/edm-skills/verification/go/domain"
)

type recordedExpectedWrite struct {
	entry           commandpostgres.DomainEventEntry
	expectedVersion int64
}

type recordingExpectedWriter struct {
	writes []recordedExpectedWrite
	err    error
}

func (w *recordingExpectedWriter) SaveEventExpected(_ context.Context, entry *commandpostgres.DomainEventEntry, expectedVersion int64) error {
	if w.err != nil {
		return w.err
	}
	w.writes = append(w.writes, recordedExpectedWrite{entry: *entry, expectedVersion: expectedVersion})
	return nil
}

type recordingCounterProjection struct {
	entries []commandpostgres.DomainEventEntry
}

func (p *recordingCounterProjection) Apply(_ context.Context, entry commandpostgres.DomainEventEntry) error {
	p.entries = append(p.entries, entry)
	return nil
}

func TestDurableHandlerMapsResultingAndActedOnVersions(t *testing.T) {
	serializer, err := newValueObjectSerializer()
	if err != nil {
		t.Fatalf("newValueObjectSerializer() error = %v", err)
	}
	id := uuid.New()
	initial := domain.EmptyModel(id)
	first := initial.SetValue(7, uuid.New())
	firstModel := first.OperationData.Model.(*domain.Model)
	second := firstModel.SetValue(11, uuid.New())
	secondModel := second.OperationData.Model.(*domain.Model)
	event := checkedFixtureEvent(t, second)

	writer := &recordingExpectedWriter{}
	projector := &recordingCounterProjection{}
	handler := &postgresDurableHandler{writer: writer, projector: projector, serializer: serializer}
	if err := handler.HandleEvent(context.Background(), event); err != nil {
		t.Fatalf("HandleEvent() error = %v", err)
	}
	if len(writer.writes) != 1 {
		t.Fatalf("SaveEventExpected calls = %d, want 1", len(writer.writes))
	}
	write := writer.writes[0]
	if event.Version() != firstModel.Version() || write.expectedVersion != firstModel.Version() {
		t.Fatalf("expected version = %d (event %d), want acted-on %d", write.expectedVersion, event.Version(), firstModel.Version())
	}
	if write.entry.Version != secondModel.Version() || write.entry.Version != event.Command.Version() {
		t.Fatalf("stored version = %d, want resulting command version %d", write.entry.Version, secondModel.Version())
	}
	if write.entry.ID != id || write.entry.CorrelationToken != secondModel.CorrelationToken() {
		t.Fatalf("stored identity = (%s, %s)", write.entry.ID, write.entry.CorrelationToken)
	}
	if write.entry.CommandName != domain.SetValueCommand || write.entry.SubjectName != domain.CounterSubject || write.entry.Result != result.Success.String() {
		t.Fatalf("stored metadata = %#v", write.entry)
	}
	value, err := counterValueFromEntry(write.entry, serializer)
	if err != nil || value != 11 {
		t.Fatalf("counterValueFromEntry() = %d, %v; want 11", value, err)
	}
	if !reflect.DeepEqual(projector.entries, []commandpostgres.DomainEventEntry{write.entry}) {
		t.Fatalf("projected entries = %#v, want stored entry %#v", projector.entries, write.entry)
	}
}

func TestDurableHandlerFailureDoesNotProject(t *testing.T) {
	serializer, err := newValueObjectSerializer()
	if err != nil {
		t.Fatalf("newValueObjectSerializer() error = %v", err)
	}
	forced := errors.New("forced durable failure")
	writer := &recordingExpectedWriter{err: forced}
	projector := &recordingCounterProjection{}
	handler := &postgresDurableHandler{writer: writer, projector: projector, serializer: serializer}
	operation := domain.EmptyModel(uuid.New()).SetValue(9, uuid.New())

	err = handler.HandleEvent(context.Background(), checkedFixtureEvent(t, operation))
	if !errors.Is(err, forced) {
		t.Fatalf("HandleEvent() error = %v, want forced durable failure", err)
	}
	if len(writer.writes) != 0 || len(projector.entries) != 0 {
		t.Fatalf("failed durable write produced writes=%d projections=%d", len(writer.writes), len(projector.entries))
	}
}

func TestCounterRehydratorCallbacksReplayTypedState(t *testing.T) {
	serializer, err := newValueObjectSerializer()
	if err != nil {
		t.Fatalf("newValueObjectSerializer() error = %v", err)
	}
	rehydrator, err := newCounterRehydrator(serializer)
	if err != nil {
		t.Fatalf("newCounterRehydrator() error = %v", err)
	}
	id := uuid.New()
	first := fixtureEventEntry(t, serializer, id, 101, 7, uuid.New())
	second := fixtureEventEntry(t, serializer, id, 202, 11, uuid.New())

	model, err := rehydrator.Rehydrate(id, []commandpostgres.DomainEventEntry{second, first})
	if err != nil {
		t.Fatalf("Rehydrate() error = %v", err)
	}
	if model.ID() != id || model.Version() != 202 || model.CorrelationToken() != second.CorrelationToken {
		t.Fatalf("rehydrated metadata = (%s, %d, %s)", model.ID(), model.Version(), model.CorrelationToken())
	}
	if model.CommandName() != domain.SetValueCommand || model.SubjectName() != domain.CounterSubject {
		t.Fatalf("rehydrated command = %q/%q", model.CommandName(), model.SubjectName())
	}
	value, ok := model.GetValueObjects()[domain.CounterValueObjectKey].(domain.CounterValue)
	if !ok || value.Value != 11 {
		t.Fatalf("rehydrated value = %#v, want typed value 11", model.GetValueObjects()[domain.CounterValueObjectKey])
	}

	empty, err := rehydrator.Rehydrate(id, nil)
	if err != nil || empty.ID() != id || empty.Version() != 0 || len(empty.GetValueObjects()) != 0 {
		t.Fatalf("empty replay = %#v, %v", empty, err)
	}
}

func TestCounterReadModelMappingScanAndBind(t *testing.T) {
	mapping := counterReadModelMapping()
	want := CounterReadModel{ID: uuid.New(), Version: 42, Value: 17}
	if mapping.ID(want) != want.ID || mapping.Version(want) != want.Version {
		t.Fatalf("mapping key callbacks = (%s, %d)", mapping.ID(want), mapping.Version(want))
	}
	bound, err := mapping.Bind(want)
	if err != nil || !reflect.DeepEqual(bound, []any{want.Value}) {
		t.Fatalf("Bind() = %#v, %v; want [%d]", bound, err, want.Value)
	}
	scanner := rowScannerFunc(func(dest ...any) error {
		if len(dest) != 3 {
			t.Fatalf("Scan destination count = %d, want 3", len(dest))
		}
		*dest[0].(*uuid.UUID) = want.ID
		*dest[1].(*int64) = want.Version
		*dest[2].(*int) = want.Value
		return nil
	})
	got, err := mapping.Scan(scanner)
	if err != nil || got != want {
		t.Fatalf("Scan() = %#v, %v; want %#v", got, err, want)
	}
}

type rowScannerFunc func(dest ...any) error

func (f rowScannerFunc) Scan(dest ...any) error { return f(dest...) }

func checkedFixtureEvent(t *testing.T, operation *result.AggregateResult) *events.DomainEvent {
	t.Helper()
	event, err := events.NewDomainEventFromResultChecked(operation)
	if err != nil {
		t.Fatalf("NewDomainEventFromResultChecked() error = %v", err)
	}
	return event
}

func fixtureEventEntry(t *testing.T, serializer interface {
	Serialize(map[string]any) ([]byte, error)
}, id uuid.UUID, version int64, value int, correlationToken uuid.UUID) commandpostgres.DomainEventEntry {
	t.Helper()
	encoded, err := serializer.Serialize(map[string]any{domain.CounterValueObjectKey: domain.CounterValue{Value: value}})
	if err != nil {
		t.Fatalf("Serialize() error = %v", err)
	}
	return commandpostgres.DomainEventEntry{
		ID:                      id,
		Version:                 version,
		CorrelationToken:        correlationToken,
		BoundedContext:          domain.BoundedContextName,
		CommandName:             domain.SetValueCommand,
		SubjectName:             domain.CounterSubject,
		ChangedValueObjectsJSON: string(encoded),
		Result:                  result.Success.String(),
	}
}
