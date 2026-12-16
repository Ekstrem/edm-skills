package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository"
	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/inmemory"
	querypostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/queryrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/edm-skills/verification/go/domain"
)

const (
	counterReadModelTable = "Queries.CounterValues"
	counterReadModelDDL   = `
CREATE SCHEMA IF NOT EXISTS "Queries";
CREATE TABLE IF NOT EXISTS "Queries"."CounterValues" (
    "Id" uuid PRIMARY KEY,
    "Version" bigint NOT NULL,
    "Value" bigint NOT NULL
);`
)

// CounterReadModel is the single mapped query result for the fixture.
type CounterReadModel struct {
	ID      uuid.UUID `json:"id"`
	Version int64     `json:"version"`
	Value   int       `json:"value"`
}

// PostgresRuntime wires the real local library PostgreSQL implementations.
// The caller owns the pool and must close it after the runtime is no longer used.
type PostgresRuntime struct {
	EventStore *commandpostgres.FullEventSourcingRepository
	Models     *commandpostgres.AggregateModelRepository[*domain.Model]
	Executor   *Executor
	Projector  *CounterProjector
	ReadModels *querypostgres.MappedReadRepository[CounterReadModel]
	Rebuild    *commandpostgres.RebuildService
}

// NewPostgresRuntime initializes the fixture schemas and constructs the full
// command, replay, projection, query, and rebuild path on a real pool.
func NewPostgresRuntime(ctx context.Context, pool *pgxpool.Pool) (*PostgresRuntime, error) {
	if err := InitializePostgresSchema(ctx, pool); err != nil {
		return nil, err
	}
	return newPostgresRuntimeWithWriter(pool, nil)
}

// InitializePostgresSchema creates only the fixture's event and read-model
// schemas. It does not connect to or inspect any existing application database.
func InitializePostgresSchema(ctx context.Context, pool *pgxpool.Pool) error {
	if ctx == nil {
		return errors.New("app: initialize PostgreSQL schema: nil context")
	}
	if pool == nil {
		return errors.New("app: initialize PostgreSQL schema: nil pool")
	}
	if err := commandpostgres.InitializeSchema(ctx, pool, fixtureEventStoreOptions(), fixtureLogger()); err != nil {
		return fmt.Errorf("app: initialize command schema: %w", err)
	}
	if _, err := pool.Exec(ctx, counterReadModelDDL); err != nil {
		return fmt.Errorf("app: initialize counter read model: %w", err)
	}
	return nil
}

type expectedVersionEventWriter interface {
	SaveEventExpected(ctx context.Context, entry *commandpostgres.DomainEventEntry, expectedVersion int64) error
}

type counterProjection interface {
	Apply(ctx context.Context, entry commandpostgres.DomainEventEntry) error
}

type postgresDurableHandler struct {
	writer     expectedVersionEventWriter
	projector  counterProjection
	serializer *serialization.JSONEnvelopeSerializer
}

// HandleEvent appends at the version acted on by the executor, then applies
// that same stored entry to the incremental projection.
func (h *postgresDurableHandler) HandleEvent(ctx context.Context, event *events.DomainEvent) error {
	entry, err := mapDomainEvent(event, h.serializer)
	if err != nil {
		return err
	}
	if err := h.writer.SaveEventExpected(ctx, &entry, event.Version()); err != nil {
		return fmt.Errorf("app: save event at acted-on version %d: %w", event.Version(), err)
	}
	if err := h.projector.Apply(ctx, entry); err != nil {
		return fmt.Errorf("app: project event at resulting version %d: %w", entry.Version, err)
	}
	return nil
}

// CounterProjector uses one Apply implementation for incremental delivery and
// clean rebuilds. MappedReadModelStore ignores stale and duplicate versions.
type CounterProjector struct {
	pool       *pgxpool.Pool
	store      *querypostgres.MappedReadModelStore[CounterReadModel]
	serializer *serialization.JSONEnvelopeSerializer
}

// Apply decodes the persisted typed envelope and upserts the projected value.
func (p *CounterProjector) Apply(ctx context.Context, entry commandpostgres.DomainEventEntry) error {
	value, err := counterValueFromEntry(entry, p.serializer)
	if err != nil {
		return err
	}
	return p.store.UpsertAsync(ctx, CounterReadModel{
		ID:      entry.ID,
		Version: entry.Version,
		Value:   value,
	})
}

// Reset removes the complete projection. RebuildService calls this before
// replaying through this same projector's Apply method.
func (p *CounterProjector) Reset(ctx context.Context) error {
	if p == nil || p.pool == nil {
		return errors.New("app: reset counter projection: nil pool")
	}
	if _, err := p.pool.Exec(ctx, `DELETE FROM "Queries"."CounterValues"`); err != nil {
		return fmt.Errorf("app: reset counter projection: %w", err)
	}
	return nil
}

func newPostgresRuntimeWithWriter(pool *pgxpool.Pool, writer expectedVersionEventWriter) (*PostgresRuntime, error) {
	if pool == nil {
		return nil, errors.New("app: create PostgreSQL runtime: nil pool")
	}
	serializer, err := newValueObjectSerializer()
	if err != nil {
		return nil, err
	}
	logger := fixtureLogger()
	eventStore := commandpostgres.NewFullEventSourcingRepository(pool, fixtureEventStoreOptions(), logger)
	if writer == nil {
		writer = eventStore
	}

	rehydrator, err := newCounterRehydrator(serializer)
	if err != nil {
		return nil, err
	}
	models := commandpostgres.NewAggregateModelRepository[*domain.Model](eventStore, rehydrator)
	mapping := counterReadModelMapping()
	store, err := querypostgres.NewMappedReadModelStore(pool, counterReadModelTable, mapping, logger)
	if err != nil {
		return nil, fmt.Errorf("app: create mapped counter store: %w", err)
	}
	reader, err := querypostgres.NewMappedReadRepository(pool, counterReadModelTable, mapping, logger)
	if err != nil {
		return nil, fmt.Errorf("app: create mapped counter reader: %w", err)
	}
	projector := &CounterProjector{pool: pool, store: store, serializer: serializer}
	durable := &postgresDurableHandler{writer: writer, projector: projector, serializer: serializer}
	bus := inmemory.New(logger)
	bus.SubscribeDurable(domain.BoundedContextName, durable)
	executor, err := NewExecutor(models, bus)
	if err != nil {
		return nil, err
	}
	batchReader, err := commandpostgres.NewPostgresBatchEventReader(eventStore)
	if err != nil {
		return nil, fmt.Errorf("app: create rebuild event reader: %w", err)
	}
	rebuild, err := commandpostgres.NewRebuildService(batchReader, projector, commandpostgres.RebuildConfig{
		BatchSize:      1,
		BoundedContext: domain.BoundedContextName,
	})
	if err != nil {
		return nil, fmt.Errorf("app: create rebuild service: %w", err)
	}

	return &PostgresRuntime{
		EventStore: eventStore,
		Models:     models,
		Executor:   executor,
		Projector:  projector,
		ReadModels: reader,
		Rebuild:    rebuild,
	}, nil
}

func fixtureEventStoreOptions() commandpostgres.Options {
	options := commandpostgres.DefaultOptions()
	options.Strategy = commandrepository.FullEventSourcing
	options.SchemaName = "Commands"
	options.NamingMode = commandpostgres.DotNetV1
	return options
}

func fixtureLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func mapDomainEvent(event *events.DomainEvent, serializer *serialization.JSONEnvelopeSerializer) (commandpostgres.DomainEventEntry, error) {
	if event == nil {
		return commandpostgres.DomainEventEntry{}, errors.New("app: map nil domain event")
	}
	if event.Command == nil {
		return commandpostgres.DomainEventEntry{}, errors.New("app: map domain event without command")
	}
	encoded, err := serializer.Serialize(event.ChangedValueObjects)
	if err != nil {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("app: map domain event value objects: %w", err)
	}
	return commandpostgres.DomainEventEntry{
		ID:                      event.ID(),
		Version:                 event.Command.Version(),
		CorrelationToken:        event.CorrelationToken(),
		BoundedContext:          event.BoundedContextName,
		CommandName:             event.Command.CommandName(),
		SubjectName:             event.Command.SubjectName(),
		ChangedValueObjectsJSON: string(encoded),
		Result:                  event.ResultStatus.String(),
		CreatedAt:               time.UnixMilli(event.Command.Version()).UTC(),
	}, nil
}

func newCounterRehydrator(serializer *serialization.JSONEnvelopeSerializer) (*commandpostgres.Rehydrator[*domain.Model], error) {
	empty := func(id uuid.UUID) (*domain.Model, error) {
		return domain.EmptyModel(id), nil
	}
	apply := func(state *domain.Model, entry commandpostgres.DomainEventEntry) (*domain.Model, error) {
		if state == nil {
			return nil, errors.New("app: rehydrate into nil model")
		}
		if state.ID() != entry.ID {
			return nil, fmt.Errorf("app: event aggregate %s does not match model %s", entry.ID, state.ID())
		}
		if entry.Version <= state.Version() {
			return nil, fmt.Errorf("app: event version %d does not advance model version %d", entry.Version, state.Version())
		}
		changed, err := decodeChangedValueObjects(entry, serializer)
		if err != nil {
			return nil, err
		}
		valueObjects := state.GetValueObjects()
		for key, value := range changed {
			if value == nil {
				delete(valueObjects, key)
				continue
			}
			valueObjects[key] = value
		}
		return &domain.Model{BaseAnemicModel: tacticalpatterns.NewBaseAnemicModelWithCommandMetadata(
			characteristics.NewComplexKey(entry.ID, entry.Version, entry.CorrelationToken),
			valueObjects,
			entry.CommandName,
			entry.SubjectName,
		)}, nil
	}
	rehydrator, err := commandpostgres.NewRehydrator[*domain.Model](empty, apply)
	if err != nil {
		return nil, fmt.Errorf("app: create counter rehydrator: %w", err)
	}
	return rehydrator, nil
}

func counterValueFromEntry(entry commandpostgres.DomainEventEntry, serializer *serialization.JSONEnvelopeSerializer) (int, error) {
	changed, err := decodeChangedValueObjects(entry, serializer)
	if err != nil {
		return 0, err
	}
	value, ok := changed[domain.CounterValueObjectKey].(domain.CounterValue)
	if !ok {
		return 0, fmt.Errorf("app: event %s/%d has no typed counter value", entry.ID, entry.Version)
	}
	return value.Value, nil
}

func decodeChangedValueObjects(entry commandpostgres.DomainEventEntry, serializer *serialization.JSONEnvelopeSerializer) (map[string]any, error) {
	if entry.BoundedContext != domain.BoundedContextName {
		return nil, fmt.Errorf("app: unexpected bounded context %q", entry.BoundedContext)
	}
	if entry.CommandName != domain.SetValueCommand || entry.SubjectName != domain.CounterSubject {
		return nil, fmt.Errorf("app: unexpected command metadata %q/%q", entry.CommandName, entry.SubjectName)
	}
	if entry.Result != result.Success.String() && entry.Result != result.WithWarnings.String() {
		return nil, fmt.Errorf("app: unexpected event result %q", entry.Result)
	}
	changed, err := serializer.Deserialize([]byte(entry.ChangedValueObjectsJSON))
	if err != nil {
		return nil, fmt.Errorf("app: decode event %s/%d: %w", entry.ID, entry.Version, err)
	}
	return changed, nil
}

func counterReadModelMapping() querypostgres.ReadModelMapping[CounterReadModel] {
	return querypostgres.ReadModelMapping[CounterReadModel]{
		ID:      func(model CounterReadModel) uuid.UUID { return model.ID },
		Version: func(model CounterReadModel) int64 { return model.Version },
		Columns: querypostgres.ColumnMapping{
			ID:      "Id",
			Version: "Version",
			Values:  []string{"Value"},
		},
		Scan: func(scanner querypostgres.RowScanner) (CounterReadModel, error) {
			var model CounterReadModel
			if err := scanner.Scan(&model.ID, &model.Version, &model.Value); err != nil {
				return CounterReadModel{}, err
			}
			return model, nil
		},
		Bind: func(model CounterReadModel) ([]any, error) {
			return []any{model.Value}, nil
		},
	}
}
