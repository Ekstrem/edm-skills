package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/edm-skills/verification/go/domain"
)

type setValueExecutor interface {
	SetValue(ctx context.Context, id uuid.UUID, value int, correlationToken uuid.UUID) (*result.AggregateResult, error)
}

type counterReadRepository interface {
	GetByIDAsync(ctx context.Context, id uuid.UUID) (CounterReadModel, error)
}

type counterHTTPHandler struct {
	executor setValueExecutor
	reader   counterReadRepository
}

// NewHTTPHandler exposes only the fixture's SetValue command and counter query.
// It is an http.Handler for embedding or httptest; it does not open a listener.
func NewHTTPHandler(executor setValueExecutor, reader counterReadRepository) http.Handler {
	handler := &counterHTTPHandler{executor: executor, reader: reader}
	mux := http.NewServeMux()
	mux.HandleFunc("/counters/", handler.counter)
	return mux
}

func (h *counterHTTPHandler) counter(w http.ResponseWriter, r *http.Request) {
	id, ok := counterIDFromPath(w, r.URL.Path)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodPost:
		h.setValue(w, r, id)
	case http.MethodGet:
		h.getValue(w, r, id)
	default:
		w.Header().Set("Allow", http.MethodGet+", "+http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *counterHTTPHandler) setValue(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var request struct {
		Value *int `json:"value"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid command JSON"})
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command must contain one JSON value"})
		return
	}
	if request.Value == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "value is required"})
		return
	}

	operation, err := h.executor.SetValue(r.Context(), id, *request.Value, uuid.New())
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, commandpostgres.ErrVersionConflict) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": "command was not durably applied"})
		return
	}
	if operation == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "command returned no result"})
		return
	}
	if operation.ResultStatus == result.Exception {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": operation.Reason()})
		return
	}
	if operation.ResultStatus != result.Success && operation.ResultStatus != result.WithWarnings {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unexpected command result"})
		return
	}
	if operation.OperationData == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "command returned no model"})
		return
	}
	model, ok := operation.OperationData.Model.(*domain.Model)
	if !ok || model == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "command returned an invalid model"})
		return
	}
	value, ok := model.GetValueObjects()[domain.CounterValueObjectKey].(domain.CounterValue)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "command returned no counter value"})
		return
	}
	writeJSON(w, http.StatusOK, CounterReadModel{ID: model.ID(), Version: model.Version(), Value: value.Value})
}

func (h *counterHTTPHandler) getValue(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	model, err := h.reader.GetByIDAsync(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, pgx.ErrNoRows) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": "counter query failed"})
		return
	}
	writeJSON(w, http.StatusOK, model)
}

func counterIDFromPath(w http.ResponseWriter, path string) (uuid.UUID, bool) {
	value := strings.TrimPrefix(path, "/counters/")
	if value == "" || value == path || strings.Contains(value, "/") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "counter ID is required"})
		return uuid.Nil, false
	}
	id, err := uuid.Parse(value)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "counter ID must be a UUID"})
		return uuid.Nil, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	encoded, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "JSON encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(encoded, '\n'))
}
