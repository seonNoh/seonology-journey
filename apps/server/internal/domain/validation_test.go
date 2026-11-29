package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestUUIDv7WireFormat(t *testing.T) {
	const canonical = "0193a2f0-0000-7000-8000-000000000001"
	id, err := ParseID(canonical)
	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(id)
	if err != nil || string(data) != "\""+canonical+"\"" {
		t.Fatalf("encoded ID = %s, %v", data, err)
	}

	for _, invalid := range []string{
		"0193a2f0-0000-4000-8000-000000000001",
		"0193a2f0-0000-7000-7000-000000000001",
		"0193a2f0-0000-7000-8000-0000000000gg",
	} {
		if _, err := ParseID(invalid); !errors.Is(err, ErrValidation) {
			t.Errorf("ParseID(%q) = %v, want ErrValidation", invalid, err)
		}
	}
}

func TestPlanCardDetailValidation(t *testing.T) {
	id, err := ParseID("0193a2f0-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	walk := TransitWalk
	unknownMode := TransitMode("teleport")

	tests := []struct {
		name      string
		card      PlanCard
		wantError bool
	}{
		{"valid transit", PlanCard{Category: CategoryTransit, Status: CardPlanned, DayID: &id, Details: &TransitDetails{Mode: &walk}}, false},
		{"transit with no day", PlanCard{Category: CategoryTransit, Status: CardPlanned, Details: &TransitDetails{}}, true},
		{"wrong details", PlanCard{Category: CategoryTransit, Status: CardPlanned, DayID: &id, Details: &LodgingDetails{}}, true},
		{"unknown mode", PlanCard{Category: CategoryTransit, Status: CardPlanned, DayID: &id, Details: &TransitDetails{Mode: &unknownMode}}, true},
		{"nil details", PlanCard{Category: CategorySchedule, Status: CardPlanned, Details: (*ScheduleDetails)(nil)}, true},
		{"confirmed schedule with no day", PlanCard{Category: CategorySchedule, Status: CardConfirmed, Details: &ScheduleDetails{}}, true},
		{"unassigned candidate", PlanCard{Category: CategoryVisitCandidate, Status: CardCandidate, Details: &VisitCandidateDetails{}}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.card.Validate()
			if test.wantError && !errors.Is(err, ErrValidation) || !test.wantError && err != nil {
				t.Fatalf("Validate() = %v, want validation error: %t", err, test.wantError)
			}
		})
	}
}

func TestAmountJSONUsesMajorUnits(t *testing.T) {
	for _, test := range []struct {
		value Amount
		wire  string
	}{
		{12345, "123.45"},
		{-1, "-0.01"},
		{0, "0.00"},
	} {
		data, err := json.Marshal(test.value)
		if err != nil || string(data) != test.wire {
			t.Errorf("Marshal(%d) = %s, %v", test.value, data, err)
		}
		var amount Amount
		if err := json.Unmarshal([]byte(test.wire), &amount); err != nil || amount != test.value {
			t.Errorf("Unmarshal(%s) = %d, %v", test.wire, amount, err)
		}
	}

	var amount Amount
	if err := json.Unmarshal([]byte("123.456"), &amount); !errors.Is(err, ErrValidation) {
		t.Errorf("Unmarshal with extra precision = %v, want ErrValidation", err)
	}
}
