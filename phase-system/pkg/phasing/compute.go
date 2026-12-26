// Package phasing implements bound-greedy-left-sa-v1 without Kubernetes dependencies.
package phasing

import (
	"context"
	"fmt"
	"math"
)

const Algorithm = "bound-greedy-left-sa-v1"
const maxEndpoints = 1000000
const maxTotalEndpoints = 2000000
const maxWork = 20000000

type Task struct {
	ID                   string
	PeriodUs, ResponseUs int64
	Predecessors         []string
}
type Value struct{ PhaseUs, AgeUs int64 }
type Result struct {
	Control                    string
	Tasks                      map[string]Value
	SingletonSteps, ExactSteps int
}
type endpoint struct{ s, w int64 }
type state struct {
	h, g, a        int64
	singleton, all bool
	q              []endpoint
}

func mod(a, b int64) int64 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}
func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// Compute fixes the terminal control phase to zero. Input predecessor order is preserved.
// Resource and arithmetic limits return errors, never a partial successful plan.
func Compute(ctx context.Context, tasks []Task) (out Result, err error) {
	out.Tasks = map[string]Value{}
	if len(tasks) == 0 || len(tasks) > 64 {
		return out, fmt.Errorf("expected 1..64 tasks")
	}
	by := map[string]Task{}
	successors := map[string]int{}
	// This conservative domain also bounds every signed intermediate and negative READ.
	timingLimit := int64(math.MaxInt64) / (32 * int64(len(tasks)))
	for _, t := range tasks {
		if t.ID == "" || by[t.ID].ID != "" {
			return out, fmt.Errorf("empty or duplicate task ID")
		}
		if t.PeriodUs <= 0 || t.PeriodUs > timingLimit || t.ResponseUs <= 0 || t.ResponseUs > t.PeriodUs {
			return out, fmt.Errorf("invalid timing for %s", t.ID)
		}
		by[t.ID] = t
	}
	for _, t := range tasks {
		seen := map[string]bool{}
		for _, p := range t.Predecessors {
			if by[p].ID == "" || p == t.ID || seen[p] {
				return out, fmt.Errorf("invalid predecessor for %s", t.ID)
			}
			seen[p] = true
			successors[p]++
			if successors[p] > 1 {
				return out, fmt.Errorf("fan-out at %s is outside tree model", p)
			}
		}
	}
	roots := 0
	for _, t := range tasks {
		if successors[t.ID] == 0 {
			out.Control = t.ID
			roots++
		}
	}
	if roots != 1 {
		return out, fmt.Errorf("expected one terminal control, found %d", roots)
	}
	states := map[string]*state{}
	colors := map[string]int{}
	visited := 0
	var plan func(string, int64) error
	plan = func(id string, h int64) error {
		if colors[id] != 0 {
			return fmt.Errorf("cycle or repeated task %s", id)
		}
		colors[id] = 1
		visited++
		v := by[id]
		st := &state{h: h, all: true}
		states[id] = st
		for _, pid := range v.Predecessors {
			p := by[pid]
			g := gcd(h, p.PeriodUs)
			if h/g > int64(math.MaxInt64)/16/p.PeriodUs {
				return fmt.Errorf("hyperperiod overflow at %s", pid)
			}
			if err := plan(pid, (h/g)*p.PeriodUs); err != nil {
				return err
			}
			child := states[pid]
			child.g = g
			child.singleton = v.PeriodUs%g == 0
			st.all = st.all && child.singleton && child.all
		}
		colors[id] = 2
		return nil
	}
	if err = plan(out.Control, by[out.Control].PeriodUs); err != nil {
		return Result{}, err
	}
	if visited != len(tasks) {
		return Result{}, fmt.Errorf("disconnected cycle or graph")
	}
	root := states[out.Control]
	root.a = by[out.Control].ResponseUs
	out.Tasks[out.Control] = Value{AgeUs: root.a}
	work, total := int64(0), int64(0)
	charge := func(n int64) error {
		work += n
		if work > maxWork {
			return fmt.Errorf("computation work limit exceeded")
		}
		return ctx.Err()
	}
	var complete func(string) error
	complete = func(id string) error {
		for _, pid := range by[id].Predecessors {
			if err := charge(1); err != nil {
				return err
			}
			p := by[pid]
			st := states[pid]
			st.a = states[id].a + p.ResponseUs + p.PeriodUs - st.g
			out.Tasks[pid] = Value{mod(out.Tasks[id].PhaseUs-p.ResponseUs, st.g), st.a}
			out.SingletonSteps++
			if err := complete(pid); err != nil {
				return err
			}
		}
		return nil
	}
	var visit func(string) error
	visit = func(id string) error {
		parent := states[id]
		for _, pid := range by[id].Predecessors {
			p := by[pid]
			child := states[pid]
			chosen, best := int64(-1), int64(math.MaxInt64)
			if child.singleton {
				chosen = mod(out.Tasks[id].PhaseUs-p.ResponseUs, child.g)
				best = parent.a + p.ResponseUs + p.PeriodUs - child.g
				out.SingletonSteps++
			} else {
				if len(parent.q) == 0 {
					return fmt.Errorf("missing endpoint state")
				}
				out.ExactSteps++
				candidates := map[int64]bool{}
				for _, e := range parent.q {
					candidates[mod(e.s-p.ResponseUs, child.g)] = true
				}
				for phi := range candidates {
					if err := charge(int64(len(parent.q))); err != nil {
						return err
					}
					score := int64(0)
					for _, e := range parent.q {
						x := e.w - e.s + mod(e.s-phi-p.ResponseUs, child.g)
						if x > score {
							score = x
						}
					}
					score += p.ResponseUs + p.PeriodUs - child.g
					if score < best || (score == best && (chosen < 0 || phi < chosen)) {
						best, chosen = score, phi
					}
				}
			}
			child.a = best
			out.Tasks[pid] = Value{chosen, best}
			if child.all {
				if err := complete(pid); err != nil {
					return err
				}
				continue
			}
			count := child.h / by[out.Control].PeriodUs
			if count > maxEndpoints || total+count > maxTotalEndpoints {
				return fmt.Errorf("endpoint memory limit exceeded at %s", pid)
			}
			if err := charge(count); err != nil {
				return err
			}
			total += count
			child.q = make([]endpoint, 0, int(count))
			checked := int64(0)
			for q := int64(0); q < child.h/parent.h; q++ {
				for _, e := range parent.q {
					s, w := e.s+q*parent.h, e.w+q*parent.h
					next := endpoint{s - mod(s-chosen-p.ResponseUs, p.PeriodUs) - p.ResponseUs, w}
					child.q = append(child.q, next)
					if next.w-next.s > checked {
						checked = next.w - next.s
					}
				}
			}
			if checked != best {
				return fmt.Errorf("endpoint score mismatch at %s", pid)
			}
			if err := visit(pid); err != nil {
				return err
			}
		}
		return nil
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	if root.all {
		err = complete(out.Control)
	} else {
		root.q = []endpoint{{0, root.a}}
		total = 1
		err = visit(out.Control)
	}
	if err != nil {
		return Result{}, err
	}
	return out, nil
}
