package main

import "testing"

func TestEarliestFutureActivationUs(t *testing.T) {
	tests := []struct {
		now, phase, period, want int64
	}{
		{90, 100, 1000, 100},
		{100, 100, 1000, 1100},
		{1099, 100, 1000, 1100},
		{1100, 100, 1000, 2100},
	}
	for _, test := range tests {
		if got := earliestFutureActivationUs(test.now, test.phase, test.period); got != test.want {
			t.Fatalf("now=%d phase=%d period=%d: got %d want %d",
				test.now, test.phase, test.period, got, test.want)
		}
	}
}

func TestParseConfigDataRejectsIncompleteAndOutOfRange(t *testing.T) {
	if _, _, err := parseConfigData(map[string]string{"a.phase": "1"}); err == nil {
		t.Fatal("incomplete pair was accepted")
	}
	if _, _, err := parseConfigData(map[string]string{
		"a.phase": "1000", "a.period": "1",
	}); err == nil {
		t.Fatal("phase equal to period was accepted")
	}
}
