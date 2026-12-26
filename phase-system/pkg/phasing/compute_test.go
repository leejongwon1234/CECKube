package phasing

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"testing"
)

// The oracle materializes every control job and exhaustively tries every
// integer phase in the GCD domain. It does not use the candidate/SA score formula.
func brute(tasks []Task) map[string]Value {
	by := map[string]Task{}
	succ := map[string]string{}
	for _, v := range tasks {
		by[v.ID] = v
		for _, p := range v.Predecessors {
			succ[p] = v.ID
		}
	}
	root := ""
	for _, v := range tasks {
		if succ[v.ID] == "" {
			root = v.ID
		}
	}
	out := map[string]Value{root: {AgeUs: by[root].ResponseUs}}
	age := func(id string) int64 {
		h := int64(1)
		for v := id; v != ""; v = succ[v] {
			h = h / gcd(h, by[v].PeriodUs) * by[v].PeriodUs
		}
		path := []string{}
		for v := id; v != root; v = succ[v] {
			path = append(path, v)
		}
		maximum := int64(0)
		for j := int64(0); j < h/by[root].PeriodUs; j++ {
			read := j * by[root].PeriodUs
			write := read + by[root].ResponseUs
			for k := len(path) - 1; k >= 0; k-- {
				v := by[path[k]]
				phi := out[v.ID].PhaseUs
				read -= mod(read-phi-v.ResponseUs, v.PeriodUs) + v.ResponseUs
			}
			if write-read > maximum {
				maximum = write - read
			}
		}
		return maximum
	}
	var visit func(string, int64)
	visit = func(id string, h int64) {
		for _, pid := range by[id].Predecessors {
			p := by[pid]
			g := gcd(h, p.PeriodUs)
			best, chosen := int64(math.MaxInt64), int64(-1)
			for phi := int64(0); phi < g; phi++ {
				out[pid] = Value{PhaseUs: phi}
				a := age(pid)
				if a < best {
					best, chosen = a, phi
				}
			}
			out[pid] = Value{chosen, best}
			visit(pid, h/g*p.PeriodUs)
		}
	}
	visit(root, by[root].PeriodUs)
	return out
}
func TestGreedyAgainstExhaustiveBackwardOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(26))
	sa, exact := 0, 0
	for trial := 0; trial < 600; trial++ {
		n := 2 + rng.Intn(5)
		tasks := make([]Task, n)
		for i := range tasks {
			period := int64(2 + rng.Intn(7))
			tasks[i] = Task{ID: fmt.Sprint(i), PeriodUs: period, ResponseUs: 1 + int64(rng.Intn(int(period)))}
		}
		for i := 1; i < n; i++ {
			parent := rng.Intn(i)
			tasks[parent].Predecessors = append(tasks[parent].Predecessors, tasks[i].ID)
		}
		got, err := Compute(context.Background(), tasks)
		if err != nil {
			t.Fatal(err)
		}
		want := brute(tasks)
		for id, v := range want {
			if got.Tasks[id] != v {
				t.Fatalf("trial %d task %s got %v want %v input %+v", trial, id, got.Tasks[id], v, tasks)
			}
		}
		sa += got.SingletonSteps
		exact += got.ExactSteps
	}
	if sa == 0 || exact == 0 {
		t.Fatal("missing SA/fallback coverage")
	}
}
func TestRejectInvalidAndResourceInputs(t *testing.T) {
	cases := [][]Task{
		nil,
		{{ID: "a", PeriodUs: 10, ResponseUs: 11}},
		{{ID: "a", PeriodUs: 10, ResponseUs: 1}, {ID: "b", PeriodUs: 10, ResponseUs: 1}},
		{{ID: "a", PeriodUs: 10, ResponseUs: 1, Predecessors: []string{"b"}}, {ID: "b", PeriodUs: 10, ResponseUs: 1, Predecessors: []string{"a"}}},
		{{ID: "a", PeriodUs: math.MaxInt64, ResponseUs: 1}},
		{{ID: "c", PeriodUs: 2, ResponseUs: 1, Predecessors: []string{"b"}}, {ID: "b", PeriodUs: 1000003, ResponseUs: 1, Predecessors: []string{"a"}}, {ID: "a", PeriodUs: 1000033, ResponseUs: 1, Predecessors: []string{"d"}}, {ID: "d", PeriodUs: 1000037, ResponseUs: 1}},
	}
	for i, input := range cases {
		if _, err := Compute(context.Background(), input); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Compute(ctx, []Task{{ID: "a", PeriodUs: 10, ResponseUs: 1}}); err == nil {
		t.Fatal("ignored cancellation")
	}
}
