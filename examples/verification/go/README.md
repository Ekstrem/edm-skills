# Go consumer verification fixture

This is a **small, non-deployed consumer verification fixture**, not a production service. It has no `main`, listener, deployment manifest, or release artifact. It exercises the real local Go library executor, typed serialization, PostgreSQL event store, rehydration, mapped read models, and rebuild service through unit and integration tests.

The unit path retains the in-memory `DurableEventBus` coverage in `app/executor_test.go`. The integration path uses `httptest` with a real `pgxpool` and synchronous in-process durable delivery; an in-memory bus subscription alone is never treated as database durability.

## Development-only local replace

`go.mod` deliberately contains:

```go
replace github.com/Ekstrem/DigiTFactory.Go.Libraries => ../../../../DigiTFactory.Go.Libraries
```

From this fixture, that path selects the sibling checkout at `C:\Users\About\Documents\GitHub\DigiTFactory.Go.Libraries`. Keep that checkout beside `edm-skills` under the same `GitHub` directory. The `v0.0.0` requirement is only a local-replace placeholder, not a claimed release. This replace is fixture-local and **development-only**; a real consumer should select and pin an actual library version instead. Green tests here are source-checkout compatibility evidence, **not release evidence**.

## HTTP command/query contract

`app/http.go` constructs an `http.Handler`; tests invoke it with `httptest`. It exposes only the existing `SetValue` operation and its counter query:

- `POST /counters/{uuid}` with `{"value":7}` returns `200` and `{"id":"...","version":...,"value":7}` after the event append and incremental projection complete.
- `GET /counters/{uuid}` returns the mapped `CounterReadModel` with the same JSON shape.
- A negative value returns `400`; malformed input is rejected before execution; an absent projection returns `404`; a durable append conflict returns `409`; other execution/durability failures return `500` without a success response.

## PostgreSQL runtime

`app/postgres.go` wires the current local APIs:

- `DomainEventEntry.Version = event.Command.Version()` (the resulting model version), while `SaveEventExpected(..., event.Version())` uses the acted-on aggregate version.
- `FullEventSourcingRepository` with `DotNetV1` physical naming in the fixture's own `Commands` schema.
- `NewRehydrator` callbacks that decode typed value-object envelopes, merge changes, and restore command/correlation/version metadata.
- `NewAggregateModelRepository` for latest and historical replay.
- `NewMappedReadModelStore` / `NewMappedReadRepository` with explicit `ID`, `Version`, `Columns`, `Scan`, and `Bind` callbacks for `Queries.CounterValues`.
- One `CounterProjector.Apply` for incremental and rebuild delivery, its full `Reset`, `NewPostgresBatchEventReader`, and `NewRebuildService` with bounded batches.

`NewPostgresRuntime` initializes only the disposable fixture schemas. It does not connect to a Chat database.

## Tests and required checks

From `examples/verification/go`, run:

```powershell
go test ./...
go vet ./...
go test -tags=integration -count=1 ./...
```

To run `gofmt` explicitly over all fixture Go files:

```powershell
Get-ChildItem app, domain -Filter *.go | ForEach-Object { gofmt -w $_.FullName }
```

Both packages have ordinary unit tests; the default suite requires no database. The integration suite **does not skip when PostgreSQL is unavailable**. It uses `DTF_TEST_POSTGRES`, or this default when the variable is empty:

```text
postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable
```

The configured PostgreSQL role must be able to create/drop test databases. The test refuses a `Chat` admin database, creates a uniquely named disposable database, closes the pool, drops that database with `FORCE`, and queries `pg_database` to verify cleanup.

The lifecycle integration test proves:

1. HTTP command → `200` plus ID/version → durable event row → projected HTTP query.
2. A second command on the same ID replays the first event, appends with the acted-on expected version, and advances the projection.
3. Historical replay returns the first version's typed state.
4. Negative input returns `400` and adds no event.
5. A forced durable failure returns no success and stores neither an event nor a projection.
6. Clean rebuild full read-model state deep-equals incremental state, and a second clean rebuild remains identical and safe.

## Limits and non-claims

- Event append and projection upsert are ordered but **not one cross-table transaction**. A projection error after a committed append can leave the event durable and the projection stale; the command returns an error and rebuild can repair the projection. No outbox/atomic projection claim is made.
- Rebuild resets and reapplies state but does not coordinate concurrent live writes. Run this fixture's rebuild while writes are quiesced; retry after partial failure is supported by the library, but live-write coordination is not implemented here.
- `DotNetV1` selects physical names only. These tests use a new disposable database and do **not** prove compatibility with existing .NET/Chat data or migrations.
- There is no concurrent-command race test in this fixture, no deployed listener, and no pinned/released library artifact. Only the small `SetValue` counter contract is implemented.
