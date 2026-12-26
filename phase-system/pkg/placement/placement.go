package placement

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
)

const (
	MinPriority      = 8
	MaxPriority      = 80
	MaxTasksPerCore  = 4
	MaxRTAIterations = 1000
)

type Task struct {
	ID         string
	PeriodUs   uint64
	WCETUs     uint64
	DeadlineUs uint64
	Priority   int
}

type Core struct {
	CPU   int
	Tasks []Task
}

type Result struct {
	CPU      int
	Priority int
	WCRT     map[string]uint64
}

var ErrNoSchedulableCore = errors.New("no schedulable candidate core")

// Place applies Worst-Fit ordering, stable RM midpoint priority assignment and
// suspension-oblivious fixed-priority response-time analysis.
func Place(candidateCPUs []int, existing []Core, task Task) (Result, error) {
	if err := validateTask(task); err != nil {
		return Result{}, err
	}
	byCPU := make(map[int][]Task, len(candidateCPUs))
	for _, cpu := range candidateCPUs {
		if _, duplicate := byCPU[cpu]; duplicate {
			return Result{}, fmt.Errorf("duplicate candidate CPU %d", cpu)
		}
		byCPU[cpu] = nil
	}
	for _, core := range existing {
		if _, candidate := byCPU[core.CPU]; !candidate {
			continue
		}
		byCPU[core.CPU] = append([]Task(nil), core.Tasks...)
	}
	type candidate struct {
		cpu   int
		tasks []Task
	}
	candidates := make([]candidate, 0, len(candidateCPUs))
	for _, cpu := range candidateCPUs {
		if len(byCPU[cpu]) < MaxTasksPerCore {
			candidates = append(candidates, candidate{cpu: cpu, tasks: byCPU[cpu]})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		cmp := compareUtilization(candidates[i].tasks, candidates[j].tasks)
		if cmp != 0 {
			return cmp < 0
		}
		return candidates[i].cpu < candidates[j].cpu
	})
	for _, c := range candidates {
		priority, err := midpointPriority(c.tasks, task)
		if err != nil {
			continue
		}
		trial := append(append([]Task(nil), c.tasks...), task)
		trial[len(trial)-1].Priority = priority
		wcrt, err := Analyze(trial)
		if err == nil {
			return Result{CPU: c.cpu, Priority: priority, WCRT: wcrt}, nil
		}
	}
	return Result{}, ErrNoSchedulableCore
}

func validateTask(t Task) error {
	if t.ID == "" {
		return errors.New("task ID is empty")
	}
	if t.PeriodUs == 0 || t.WCETUs == 0 || t.DeadlineUs == 0 {
		return fmt.Errorf("task %s has zero timing value", t.ID)
	}
	if t.DeadlineUs != t.PeriodUs {
		return fmt.Errorf("task %s violates implicit deadline", t.ID)
	}
	if t.WCETUs > t.DeadlineUs {
		return fmt.Errorf("task %s WCET exceeds deadline", t.ID)
	}
	return nil
}

func compareUtilization(a, b []Task) int {
	ua, ub := new(big.Rat), new(big.Rat)
	for _, t := range a {
		ua.Add(ua, new(big.Rat).SetFrac(new(big.Int).SetUint64(t.WCETUs), new(big.Int).SetUint64(t.PeriodUs)))
	}
	for _, t := range b {
		ub.Add(ub, new(big.Rat).SetFrac(new(big.Int).SetUint64(t.WCETUs), new(big.Int).SetUint64(t.PeriodUs)))
	}
	return ua.Cmp(ub)
}

func rmLess(a, b Task) bool {
	if a.PeriodUs != b.PeriodUs {
		return a.PeriodUs < b.PeriodUs
	}
	return a.ID < b.ID
}

func midpointPriority(existing []Task, incoming Task) (int, error) {
	tasks := append([]Task(nil), existing...)
	for _, t := range tasks {
		if err := validateTask(t); err != nil {
			return 0, err
		}
		if t.Priority < MinPriority || t.Priority > MaxPriority {
			return 0, fmt.Errorf("task %s priority out of range", t.ID)
		}
		if t.ID == incoming.ID {
			return 0, fmt.Errorf("task %s already assigned", incoming.ID)
		}
	}
	sort.Slice(tasks, func(i, j int) bool { return rmLess(tasks[i], tasks[j]) })
	idx := sort.Search(len(tasks), func(i int) bool { return !rmLess(tasks[i], incoming) })
	high, low := MaxPriority, MinPriority
	if idx > 0 {
		high = tasks[idx-1].Priority
	}
	if idx < len(tasks) {
		low = tasks[idx].Priority
	}
	if high <= low+1 {
		return 0, errors.New("no integer midpoint priority")
	}
	p := (high + low) / 2
	if p <= low || p >= high {
		return 0, errors.New("midpoint priority collision")
	}
	return p, nil
}

// Analyze returns analytical WCRT for every task. Higher numeric priority wins.
func Analyze(tasks []Task) (map[string]uint64, error) {
	ordered := append([]Task(nil), tasks...)
	seenID := map[string]bool{}
	seenPriority := map[int]bool{}
	for _, t := range ordered {
		if err := validateTask(t); err != nil {
			return nil, err
		}
		if seenID[t.ID] {
			return nil, fmt.Errorf("duplicate task %s", t.ID)
		}
		if seenPriority[t.Priority] {
			return nil, fmt.Errorf("duplicate priority %d", t.Priority)
		}
		seenID[t.ID] = true
		seenPriority[t.Priority] = true
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Priority > ordered[j].Priority })
	result := make(map[string]uint64, len(ordered))
	for i, t := range ordered {
		r := t.WCETUs
		converged := false
		for iteration := 0; iteration < MaxRTAIterations; iteration++ {
			next := t.WCETUs
			for _, hp := range ordered[:i] {
				jobs := r / hp.PeriodUs
				if r%hp.PeriodUs != 0 {
					jobs++
				}
				if jobs != 0 && hp.WCETUs > math.MaxUint64/jobs {
					return nil, fmt.Errorf("RTA overflow for %s", t.ID)
				}
				interference := jobs * hp.WCETUs
				if next > math.MaxUint64-interference {
					return nil, fmt.Errorf("RTA overflow for %s", t.ID)
				}
				next += interference
			}
			if next > t.DeadlineUs {
				return nil, fmt.Errorf("task %s unschedulable: R=%d D=%d", t.ID, next, t.DeadlineUs)
			}
			if next == r {
				converged = true
				break
			}
			r = next
		}
		if !converged {
			return nil, fmt.Errorf("RTA did not converge for %s", t.ID)
		}
		result[t.ID] = r
	}
	return result, nil
}
