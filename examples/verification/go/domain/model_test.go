package domain

import (
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
)

func TestSetValueDomainContract(t *testing.T) {
	id := uuid.New()
	initial := EmptyModel(id)
	if initial.ID() != id || initial.Version() != 0 {
		t.Fatalf("EmptyModel() identity = (%s, %d), want (%s, 0)", initial.ID(), initial.Version(), id)
	}

	invalid := initial.SetValue(-1, uuid.New())
	if invalid.ResultStatus != result.Exception || invalid.Reason() != "value must be non-negative" {
		t.Fatalf("negative SetValue() = (%v, %q), want Exception and validation reason", invalid.ResultStatus, invalid.Reason())
	}
	if initial.Version() != 0 || len(initial.GetValueObjects()) != 0 {
		t.Fatalf("negative SetValue() mutated initial model: %#v", initial)
	}

	firstToken := uuid.New()
	first := initial.SetValue(7, firstToken)
	if first.ResultStatus != result.Success {
		t.Fatalf("first SetValue() status = %v, want Success", first.ResultStatus)
	}
	firstModel, ok := first.OperationData.Model.(*Model)
	if !ok {
		t.Fatalf("first model type = %T, want *domain.Model", first.OperationData.Model)
	}
	if firstModel.ID() != id || firstModel.CorrelationToken() != firstToken || firstModel.Version() <= 0 {
		t.Fatalf("first model metadata = (%s, %s, %d)", firstModel.ID(), firstModel.CorrelationToken(), firstModel.Version())
	}
	if firstModel.CommandName() != SetValueCommand || firstModel.SubjectName() != CounterSubject {
		t.Fatalf("first command metadata = %q/%q", firstModel.CommandName(), firstModel.SubjectName())
	}
	firstValue, ok := firstModel.GetValueObjects()[CounterValueObjectKey].(CounterValue)
	if !ok || firstValue.Value != 7 {
		t.Fatalf("first counter value = %#v, want 7", firstModel.GetValueObjects()[CounterValueObjectKey])
	}

	second := firstModel.SetValue(11, uuid.New())
	secondModel, ok := second.OperationData.Model.(*Model)
	if !ok || secondModel.Version() <= firstModel.Version() {
		t.Fatalf("second model = %#v, want version greater than %d", secondModel, firstModel.Version())
	}
	secondValue, ok := secondModel.GetValueObjects()[CounterValueObjectKey].(CounterValue)
	if !ok || secondValue.Value != 11 {
		t.Fatalf("second counter value = %#v, want 11", secondModel.GetValueObjects()[CounterValueObjectKey])
	}
}
