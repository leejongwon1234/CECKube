package phasing

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCPPWorkloadGoldens(t *testing.T) {
	raw, err := os.ReadFile("testdata/cpp-golden.json")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]struct {
		Input  string
		Phases map[string]int64
		Ages   map[string]int64
	}{}
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	for name, f := range fixtures {
		t.Run(name, func(t *testing.T) {
			in := strings.NewReader(f.Input)
			var n int
			fmt.Fscan(in, &n)
			tasks := make([]Task, n)
			preds := make([][]int, n)
			for i := range tasks {
				var k int
				fmt.Fscan(in, &tasks[i].ID, &tasks[i].PeriodUs, &tasks[i].ResponseUs, &k)
				for j := 0; j < k; j++ {
					var p int
					fmt.Fscan(in, &p)
					preds[i] = append(preds[i], p)
				}
			}
			for i := range tasks {
				for _, p := range preds[i] {
					tasks[i].Predecessors = append(tasks[i].Predecessors, tasks[p].ID)
				}
			}
			got, err := Compute(context.Background(), tasks)
			if err != nil {
				t.Fatal(err)
			}
			for id, p := range f.Phases {
				if got.Tasks[id].PhaseUs != p {
					t.Fatalf("phase %s got %d want %d", id, got.Tasks[id].PhaseUs, p)
				}
			}
			for id, a := range f.Ages {
				if got.Tasks[id].AgeUs != a {
					t.Fatalf("age %s got %d want %d", id, got.Tasks[id].AgeUs, a)
				}
			}
		})
	}
}
