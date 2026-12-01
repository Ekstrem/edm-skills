//go:build integration

package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/edm-skills/verification/go/domain"
)

const defaultFixturePostgresDSN = "postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable"

func TestIntegrationPostgresHTTPLifecycle(t *testing.T) {
	pool := newDisposableFixturePostgresPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	runtime, err := NewPostgresRuntime(ctx, pool)
	if err != nil {
		t.Fatalf("NewPostgresRuntime() error = %v", err)
	}
	handler := NewHTTPHandler(runtime.Executor, runtime.ReadModels)
	id := uuid.New()
	path := "/counters/" + id.String()

	firstResponse := performCounterRequest(t, handler, http.MethodPost, path, `{"value":7}`)
	first := requireCounterResponse(t, firstResponse, http.StatusOK)
	if first.ID != id || first.Version <= 0 || first.Value != 7 {
		t.Fatalf("first command = %#v, want ID %s, positive version, value 7", first, id)
	}
	assertStoredCounterEvents(t, ctx, runtime, id, first)

	queryResponse := performCounterRequest(t, handler, http.MethodGet, path, "")
	if got := requireCounterResponse(t, queryResponse, http.StatusOK); got != first {
		t.Fatalf("first query = %#v, want %#v", got, first)
	}

	secondResponse := performCounterRequest(t, handler, http.MethodPost, path, `{"value":11}`)
	second := requireCounterResponse(t, secondResponse, http.StatusOK)
	if second.ID != id || second.Version <= first.Version || second.Value != 11 {
		t.Fatalf("second command = %#v, want same ID, version > %d, value 11", second, first.Version)
	}
	stored := assertStoredCounterEvents(t, ctx, runtime, id, first, second)
	if stored[1].Version != second.Version || stored[0].Version != first.Version {
		t.Fatalf("stored versions = (%d, %d), want (%d, %d)", stored[0].Version, stored[1].Version, first.Version, second.Version)
	}
	queryResponse = performCounterRequest(t, handler, http.MethodGet, path, "")
	if got := requireCounterResponse(t, queryResponse, http.StatusOK); got != second {
		t.Fatalf("second query = %#v, want replayed projection %#v", got, second)
	}

	historical, err := runtime.Models.GetByIDAndVersion(ctx, id, first.Version)
	if err != nil {
		t.Fatalf("GetByIDAndVersion(first) error = %v", err)
	}
	historicalValue, ok := historical.GetValueObjects()[domain.CounterValueObjectKey].(domain.CounterValue)
	if historical.Version() != first.Version || !ok || historicalValue.Value != 7 {
		t.Fatalf("historical replay = version %d value %#v, want %d and 7", historical.Version(), historical.GetValueObjects(), first.Version)
	}

	invalidResponse := performCounterRequest(t, handler, http.MethodPost, path, `{"value":-1}`)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("negative command status = %d, body = %s; want 400", invalidResponse.Code, invalidResponse.Body.String())
	}
	assertStoredCounterEvents(t, ctx, runtime, id, first, second)

	forced := errors.New("forced integration durable failure")
	failedRuntime, err := newPostgresRuntimeWithWriter(pool, forcedFailureWriter{err: forced})
	if err != nil {
		t.Fatalf("newPostgresRuntimeWithWriter(forced failure) error = %v", err)
	}
	failedHandler := NewHTTPHandler(failedRuntime.Executor, failedRuntime.ReadModels)
	failedID := uuid.New()
	failedPath := "/counters/" + failedID.String()
	failedResponse := performCounterRequest(t, failedHandler, http.MethodPost, failedPath, `{"value":99}`)
	if failedResponse.Code != http.StatusInternalServerError {
		t.Fatalf("forced failure status = %d, body = %s; want 500", failedResponse.Code, failedResponse.Body.String())
	}
	failedEntries, err := runtime.EventStore.GetByID(ctx, failedID)
	if err != nil {
		t.Fatalf("GetByID(forced failure) error = %v", err)
	}
	if len(failedEntries) != 0 {
		t.Fatalf("forced durable failure stored %d events, want 0", len(failedEntries))
	}
	failedQuery := performCounterRequest(t, failedHandler, http.MethodGet, failedPath, "")
	if failedQuery.Code != http.StatusNotFound {
		t.Fatalf("forced failure query status = %d, body = %s; want 404", failedQuery.Code, failedQuery.Body.String())
	}

	incremental := allCounterReadModels(t, ctx, runtime)
	wantState := []CounterReadModel{second}
	if !reflect.DeepEqual(incremental, wantState) {
		t.Fatalf("incremental full state = %#v, want %#v", incremental, wantState)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := runtime.Rebuild.RebuildAsync(ctx); err != nil {
			t.Fatalf("RebuildAsync() attempt %d error = %v", attempt, err)
		}
		rebuilt := allCounterReadModels(t, ctx, runtime)
		if !reflect.DeepEqual(rebuilt, incremental) {
			t.Fatalf("rebuild attempt %d full state = %#v, want incremental %#v", attempt, rebuilt, incremental)
		}
		assertStoredCounterEvents(t, ctx, runtime, id, first, second)
	}
}

type forcedFailureWriter struct {
	err error
}

func (w forcedFailureWriter) SaveEventExpected(context.Context, *commandpostgres.DomainEventEntry, int64) error {
	return w.err
}

func requireCounterResponse(t *testing.T, response *httptest.ResponseRecorder, status int) CounterReadModel {
	t.Helper()
	if response.Code != status {
		t.Fatalf("HTTP status = %d, body = %s; want %d", response.Code, response.Body.String(), status)
	}
	var model CounterReadModel
	if err := json.Unmarshal(response.Body.Bytes(), &model); err != nil {
		t.Fatalf("decode counter response: %v", err)
	}
	return model
}

func assertStoredCounterEvents(t *testing.T, ctx context.Context, runtime *PostgresRuntime, id uuid.UUID, expected ...CounterReadModel) []commandpostgres.DomainEventEntry {
	t.Helper()
	entries, err := runtime.EventStore.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID(%s) error = %v", id, err)
	}
	if len(entries) != len(expected) {
		t.Fatalf("durable event count = %d, want %d; entries = %#v", len(entries), len(expected), entries)
	}
	for index, response := range expected {
		entry := entries[index]
		if entry.ID != response.ID || entry.Version != response.Version {
			t.Fatalf("durable event %d identity = (%s, %d), want (%s, %d)", index, entry.ID, entry.Version, response.ID, response.Version)
		}
		if entry.BoundedContext != domain.BoundedContextName || entry.CommandName != domain.SetValueCommand || entry.SubjectName != domain.CounterSubject {
			t.Fatalf("durable event %d metadata = %#v", index, entry)
		}
	}
	return entries
}

func allCounterReadModels(t *testing.T, ctx context.Context, runtime *PostgresRuntime) []CounterReadModel {
	t.Helper()
	models, err := runtime.ReadModels.GetAllAsync(ctx, characteristics.NewPaging(1, 100))
	if err != nil {
		t.Fatalf("GetAllAsync() error = %v", err)
	}
	return models
}

func newDisposableFixturePostgresPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("DTF_TEST_POSTGRES")
	if dsn == "" {
		dsn = defaultFixturePostgresDSN
	}
	adminConfig, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse DTF_TEST_POSTGRES: %v", err)
	}
	if strings.EqualFold(adminConfig.Database, "Chat") {
		t.Fatal("refusing to use the Chat database as an integration admin connection")
	}

	connectCtx, connectCancel := context.WithTimeout(context.Background(), 15*time.Second)
	admin, err := pgx.ConnectConfig(connectCtx, adminConfig)
	connectCancel()
	if err != nil {
		t.Fatalf("real PostgreSQL is required for integration tests (no skip): %v", err)
	}
	databaseName := "dtf_go_fixture_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	createCtx, createCancel := context.WithTimeout(context.Background(), 20*time.Second)
	_, err = admin.Exec(createCtx, "CREATE DATABASE "+quotedDatabase)
	createCancel()
	if err != nil {
		_ = admin.Close(context.Background())
		t.Fatalf("create disposable database %s: %v", databaseName, err)
	}

	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+quotedDatabase+" WITH (FORCE)"); err != nil {
			t.Errorf("drop disposable database %s: %v", databaseName, err)
			_ = admin.Close(cleanupCtx)
			return
		}
		var exists bool
		if err := admin.QueryRow(cleanupCtx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", databaseName).Scan(&exists); err != nil {
			t.Errorf("verify disposable database cleanup for %s: %v", databaseName, err)
		} else if exists {
			t.Errorf("disposable database %s still exists after DROP DATABASE FORCE", databaseName)
		} else {
			t.Logf("dropped and verified disposable database %s", databaseName)
		}
		if err := admin.Close(cleanupCtx); err != nil {
			t.Errorf("close integration admin connection: %v", err)
		}
	})

	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse integration pool DSN: %v", err)
	}
	poolConfig.ConnConfig.Database = databaseName
	poolConfig.MaxConns = 8
	pool, err = pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		t.Fatalf("create integration pool: %v", err)
	}
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = pool.Ping(pingCtx)
	pingCancel()
	if err != nil {
		t.Fatalf("ping disposable database %s (no skip): %v", databaseName, err)
	}
	t.Logf("using disposable database %s", databaseName)
	return pool
}
