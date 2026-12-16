package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/edm-skills/verification/go/domain"
)

type stubSetValueExecutor struct {
	operation *result.AggregateResult
	err       error
	calls     int
	id        uuid.UUID
	value     int
}

func (e *stubSetValueExecutor) SetValue(_ context.Context, id uuid.UUID, value int, _ uuid.UUID) (*result.AggregateResult, error) {
	e.calls++
	e.id = id
	e.value = value
	return e.operation, e.err
}

type stubCounterReader struct {
	model CounterReadModel
	err   error
}

func (r stubCounterReader) GetByIDAsync(context.Context, uuid.UUID) (CounterReadModel, error) {
	return r.model, r.err
}

func TestHTTPSetValueAndQuery(t *testing.T) {
	id := uuid.New()
	operation := domain.EmptyModel(id).SetValue(7, uuid.New())
	executor := &stubSetValueExecutor{operation: operation}
	want := CounterReadModel{ID: id, Version: operation.OperationData.Model.Version(), Value: 7}
	handler := NewHTTPHandler(executor, stubCounterReader{model: want})
	path := "/counters/" + id.String()

	command := performCounterRequest(t, handler, http.MethodPost, path, `{"value":7}`)
	if command.Code != http.StatusOK {
		t.Fatalf("POST status = %d, body = %s", command.Code, command.Body.String())
	}
	if executor.calls != 1 || executor.id != id || executor.value != 7 {
		t.Fatalf("SetValue call = (%d, %s, %d)", executor.calls, executor.id, executor.value)
	}
	var got CounterReadModel
	if err := json.Unmarshal(command.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode command response: %v", err)
	}
	if got != want {
		t.Fatalf("command response = %#v, want %#v", got, want)
	}

	query := performCounterRequest(t, handler, http.MethodGet, path, "")
	if query.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", query.Code, query.Body.String())
	}
	if err := json.Unmarshal(query.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode query response: %v", err)
	}
	if got != want {
		t.Fatalf("query response = %#v, want %#v", got, want)
	}
}

func TestHTTPMapsValidationDurabilityAndMissingQuery(t *testing.T) {
	id := uuid.New()
	path := "/counters/" + id.String()

	t.Run("domain validation", func(t *testing.T) {
		executor := &stubSetValueExecutor{operation: domain.EmptyModel(id).SetValue(-1, uuid.New())}
		handler := NewHTTPHandler(executor, stubCounterReader{})
		response := performCounterRequest(t, handler, http.MethodPost, path, `{"value":-1}`)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "value must be non-negative") {
			t.Fatalf("response = %d %s, want 400 and domain reason", response.Code, response.Body.String())
		}
	})

	t.Run("durable failure", func(t *testing.T) {
		executor := &stubSetValueExecutor{err: errors.New("forced")}
		handler := NewHTTPHandler(executor, stubCounterReader{})
		response := performCounterRequest(t, handler, http.MethodPost, path, `{"value":8}`)
		if response.Code != http.StatusInternalServerError {
			t.Fatalf("response = %d %s, want 500", response.Code, response.Body.String())
		}
	})

	t.Run("malformed command", func(t *testing.T) {
		executor := &stubSetValueExecutor{}
		handler := NewHTTPHandler(executor, stubCounterReader{})
		response := performCounterRequest(t, handler, http.MethodPost, path, `{"other":8}`)
		if response.Code != http.StatusBadRequest || executor.calls != 0 {
			t.Fatalf("response = %d, executor calls = %d; want 400 and 0", response.Code, executor.calls)
		}
	})

	t.Run("missing projection", func(t *testing.T) {
		handler := NewHTTPHandler(&stubSetValueExecutor{}, stubCounterReader{err: pgx.ErrNoRows})
		response := performCounterRequest(t, handler, http.MethodGet, path, "")
		if response.Code != http.StatusNotFound {
			t.Fatalf("response = %d %s, want 404", response.Code, response.Body.String())
		}
	})
}

func performCounterRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
