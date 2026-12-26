package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
)

func phasingFixture(t *testing.T, bound bool) (*PhasingReconciler, *rtaccv1alpha1.RealtimeTaskChain, string) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := rtaccv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	ts := &rtaccv1alpha1.RealtimeTaskChain{ObjectMeta: metav1.ObjectMeta{Name: "robot", Namespace: "rtacc", UID: types.UID("set-uid"), Generation: 1}, Spec: rtaccv1alpha1.RealtimeTaskChainSpec{Tasks: []rtaccv1alpha1.RealtimeTaskSpec{{Name: "sensor", Image: "image:v1", Timing: rtaccv1alpha1.TaskTiming{PeriodUs: 10000, WCETUs: 1000, DeadlineUs: 10000}}}}}
	runtimeID := RuntimeID(ts.Namespace, ts.UID, "sensor")
	state := rtaccv1alpha1.AssignmentReserved
	if bound {
		state = rtaccv1alpha1.AssignmentBound
	}
	node := &rtaccv1alpha1.RealtimeNodeState{ObjectMeta: metav1.ObjectMeta{Name: "node"}, Spec: rtaccv1alpha1.RealtimeNodeStateSpec{NodeName: "node", CandidateCPUs: []int32{2}}, Status: rtaccv1alpha1.RealtimeNodeStateStatus{AnalysisEpoch: 7, Cores: []rtaccv1alpha1.RealtimeCoreState{{LogicalCPU: 2, Tasks: []rtaccv1alpha1.RealtimeTaskAssignment{{RuntimeID: runtimeID, Namespace: "rtacc", RTTCUID: string(ts.UID), TaskName: "sensor", SpecRevision: SpecRevision(ts.Spec.Tasks[0]), PeriodUs: 10000, WCETUs: 1000, DeadlineUs: 10000, FIFOPriority: 44, AnalyticalWCRTUs: 1000, State: state}}}}}}
	manual := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "task-phases", Namespace: "rtacc"}, Data: map[string]string{"sensor.period": "10", "sensor.phase": "3"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&rtaccv1alpha1.RealtimeTaskChain{}, &rtaccv1alpha1.RealtimeNodeState{}).WithObjects(ts, node, manual).Build()
	return &PhasingReconciler{Client: c, Scheme: scheme}, ts, runtimeID
}

func TestPhasingReconcileOverwritesManualConfigOnAutomaticEvent(t *testing.T) {
	r, ts, runtimeID := phasingFixture(t, true)
	ctx := context.Background()
	if _, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}}); err != nil {
		t.Fatal(err)
	}
	cm := &corev1.ConfigMap{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: "rtacc", Name: "task-phases"}, cm); err != nil {
		t.Fatal(err)
	}
	if len(cm.Data) != 2 || cm.Data[runtimeID+".period"] != "10" || cm.Data[runtimeID+".phase"] != "0" {
		t.Fatalf("unexpected automatic projection: %#v", cm.Data)
	}
	if cm.Annotations["rtacc.io/input-epoch"] != "7" {
		t.Fatalf("annotations=%v", cm.Annotations)
	}
}

func TestPhasingReconcileKeepsLastKnownGoodUntilAssignmentsComplete(t *testing.T) {
	r, ts, _ := phasingFixture(t, false)
	ctx := context.Background()
	if _, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}}); err != nil {
		t.Fatal(err)
	}
	cm := &corev1.ConfigMap{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: "rtacc", Name: "task-phases"}, cm); err != nil {
		t.Fatal(err)
	}
	if cm.Data["sensor.phase"] != "3" || len(cm.Data) != 2 {
		t.Fatalf("incomplete state overwrote ConfigMap: %#v", cm.Data)
	}
}

func TestValidateRTTCRejectsCycleAndNonImplicitDeadline(t *testing.T) {
	ts := &rtaccv1alpha1.RealtimeTaskChain{Spec: rtaccv1alpha1.RealtimeTaskChainSpec{Tasks: []rtaccv1alpha1.RealtimeTaskSpec{{Name: "a", Image: "i", Timing: rtaccv1alpha1.TaskTiming{PeriodUs: 10, WCETUs: 1, DeadlineUs: 10}, Predecessors: []string{"b"}}, {Name: "b", Image: "i", Timing: rtaccv1alpha1.TaskTiming{PeriodUs: 10, WCETUs: 1, DeadlineUs: 10}, Predecessors: []string{"a"}}}}}
	if err := validateRTTC(ts); err == nil {
		t.Fatal("expected DAG cycle rejection")
	}
	ts.Spec.Tasks = []rtaccv1alpha1.RealtimeTaskSpec{{Name: "a", Image: "i", Timing: rtaccv1alpha1.TaskTiming{PeriodUs: 10, WCETUs: 1, DeadlineUs: 9}}}
	if err := validateRTTC(ts); err == nil {
		t.Fatal("expected implicit deadline rejection")
	}
}
