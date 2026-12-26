package placement

import (
	"errors"
	"testing"
)

func task(id string, period, wcet uint64, priority int) Task {
	return Task{ID: id, PeriodUs: period, WCETUs: wcet, DeadlineUs: period, Priority: priority}
}

func TestPlaceUsesLowestUtilizationThenCPU(t *testing.T) {
	existing := []Core{{CPU: 2, Tasks: []Task{task("a", 10000, 1000, 44)}}}
	r, err := Place([]int{2, 3, 4}, existing, task("new", 20000, 1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if r.CPU != 3 || r.Priority != 44 {
		t.Fatalf("got CPU=%d priority=%d", r.CPU, r.Priority)
	}
}

func TestMidpointRMAndRTA(t *testing.T) {
	existing := []Core{{CPU: 2, Tasks: []Task{task("slow", 20000, 2000, 44)}}}
	r, err := Place([]int{2}, existing, task("fast", 10000, 1000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if r.Priority != 62 {
		t.Fatalf("priority=%d", r.Priority)
	}
	if r.WCRT["fast"] != 1000 || r.WCRT["slow"] != 3000 {
		t.Fatalf("WCRT=%v", r.WCRT)
	}
}

func TestUnschedulableFailsClosed(t *testing.T) {
	existing := []Core{{CPU: 2, Tasks: []Task{task("a", 10000, 7000, 44)}}}
	_, err := Place([]int{2}, existing, task("b", 10000, 7000, 0))
	if !errors.Is(err, ErrNoSchedulableCore) {
		t.Fatalf("err=%v", err)
	}
}

func TestImplicitDeadlineRequired(t *testing.T) {
	bad := Task{ID: "bad", PeriodUs: 10, WCETUs: 1, DeadlineUs: 9}
	if _, err := Analyze([]Task{bad}); err == nil {
		t.Fatal("expected error")
	}
}
