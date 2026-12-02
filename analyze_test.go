package main

import (
	"encoding/json"
	"testing"
)

func TestEmptySectionsAreJSONArrays(t *testing.T) {
	// ОСВ только по счетам 90: раздел затрат на счетах формирования пуст.
	grid := Grid{
		{"Счет", "Показатель", "Обороты"},
		{"", "", "Дебет", "Кредит"},
		{"90.01.1", "БУ", 0.0, 1000.0},
		{"90.03", "БУ", 100.0, 0.0},
		{"90.02", "БУ", 500.0, 0.0},
	}
	a, err := analyzeGrid("sample.xlsx", "Лист1", []string{"Лист1"}, "test", grid)
	if err != nil {
		t.Fatalf("analyzeGrid: %v", err)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	for _, key := range []string{"sheets", "bases", "revenue", "costs", "accumulation", "all", "controls", "notes"} {
		if string(raw[key]) == "null" || len(raw[key]) == 0 {
			t.Errorf("%s must be a JSON array, got %s", key, raw[key])
		}
		if len(raw[key]) == 0 || raw[key][0] != '[' {
			t.Errorf("%s must start with '[', got %s", key, raw[key])
		}
	}
}
