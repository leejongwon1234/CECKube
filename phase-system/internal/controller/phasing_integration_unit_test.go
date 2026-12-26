package controller

import (
	"context"
	rt "github.com/SNU-RTOS/RTACC/api/v1alpha1"
	"github.com/SNU-RTOS/RTACC/pkg/phasing"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"testing"
)

func chainFixture(t *testing.T) (*PhasingReconciler, *rt.RealtimeTaskChain, string) {
	r, ts, id := phasingFixture(t, true)
	ctx := context.Background()
	ts.Spec.Tasks = append(ts.Spec.Tasks, rt.RealtimeTaskSpec{Name: "control", Image: "image:v1", Timing: rt.TaskTiming{PeriodUs: 10000, WCETUs: 1000, DeadlineUs: 10000}, Predecessors: []string{"sensor"}})
	if err := r.Update(ctx, ts); err != nil {
		t.Fatal(err)
	}
	node := &rt.RealtimeNodeState{}
	if err := r.Get(ctx, types.NamespacedName{Name: "node"}, node); err != nil {
		t.Fatal(err)
	}
	a := node.Status.Cores[0].Tasks[0]
	a.RuntimeID = RuntimeID(ts.Namespace, ts.UID, "control")
	a.TaskName = "control"
	a.SpecRevision = SpecRevision(ts.Spec.Tasks[1])
	node.Status.Cores = append(node.Status.Cores, rt.RealtimeCoreState{LogicalCPU: 3, Tasks: []rt.RealtimeTaskAssignment{a}})
	if err := r.Status().Update(ctx, node); err != nil {
		t.Fatal(err)
	}
	return r, ts, id
}
func TestPhasingUsesWCRTAndRepublishesOnChange(t *testing.T) {
	r, ts, id := chainFixture(t)
	ctx := context.Background()
	req := reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}}
	for _, want := range []string{"9000", "8000"} {
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatal(err)
		}
		cm := &corev1.ConfigMap{}
		if err := r.Get(ctx, types.NamespacedName{Namespace: "rtacc", Name: "task-phases"}, cm); err != nil {
			t.Fatal(err)
		}
		if cm.Data[id+".phase"] != want || cm.Annotations["rtacc.io/algorithm"] != phasing.Algorithm {
			t.Fatalf("wrong plan %+v", cm)
		}
		stored := &rt.RealtimeTaskChain{}
		if err := r.Get(ctx, req.NamespacedName, stored); err != nil {
			t.Fatal(err)
		}
		for _, c := range stored.Status.Conditions {
			if c.Type == "PhasePublished" && c.Status != metav1.ConditionTrue {
				t.Fatal(c)
			}
		}
		node := &rt.RealtimeNodeState{}
		if err := r.Get(ctx, types.NamespacedName{Name: "node"}, node); err != nil {
			t.Fatal(err)
		}
		node.Status.Cores[0].Tasks[0].AnalyticalWCRTUs = 2000
		node.Status.AnalysisEpoch++
		if err := r.Status().Update(ctx, node); err != nil {
			t.Fatal(err)
		}
	}
}

type changingReader struct {
	client.Client
	calls int
}

func (c *changingReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if _, ok := list.(*rt.RealtimeNodeStateList); ok {
		c.calls++
		if c.calls == 2 {
			n := &rt.RealtimeNodeState{}
			if err := c.Get(ctx, types.NamespacedName{Name: "node"}, n); err != nil {
				return err
			}
			n.Status.AnalysisEpoch++
			if err := c.Status().Update(ctx, n); err != nil {
				return err
			}
		}
	}
	return c.Client.List(ctx, list, opts...)
}
func TestPhasingDiscardsChangedSnapshot(t *testing.T) {
	r, ts, _ := chainFixture(t)
	r.APIReader = &changingReader{Client: r.Client}
	result, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}})
	if err != nil || !result.Requeue {
		t.Fatalf("expected requeue: %+v %v", result, err)
	}
	cm := &corev1.ConfigMap{}
	if err := r.Get(context.Background(), types.NamespacedName{Namespace: "rtacc", Name: "task-phases"}, cm); err != nil {
		t.Fatal(err)
	}
	if cm.Data["sensor.phase"] != "3" {
		t.Fatal("published stale computation")
	}
}
func TestPhasingRejectsRevisionMismatch(t *testing.T) {
	r, ts, _ := chainFixture(t)
	ctx := context.Background()
	node := &rt.RealtimeNodeState{}
	if err := r.Get(ctx, types.NamespacedName{Name: "node"}, node); err != nil {
		t.Fatal(err)
	}
	node.Status.Cores[0].Tasks[0].SpecRevision = "old"
	if err := r.Status().Update(ctx, node); err != nil {
		t.Fatal(err)
	}
	res, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}})
	if err != nil || res.RequeueAfter == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	cm := &corev1.ConfigMap{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: "rtacc", Name: "task-phases"}, cm); err != nil {
		t.Fatal(err)
	}
	if cm.Data["sensor.phase"] != "3" {
		t.Fatal("overwrote LKG")
	}
}
