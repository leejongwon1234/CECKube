package placementextender

import (
	"context"
	"strconv"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientfake "k8s.io/client-go/kubernetes/fake"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
)

func managedPod(name string, uid types.UID, runtimeID, taskName string, period, wcet int64) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "rtacc", UID: uid, Labels: map[string]string{rtaccv1alpha1.ManagedLabel: "true", rtaccv1alpha1.RuntimeIDLabel: runtimeID}, Annotations: map[string]string{rtaccv1alpha1.RTTCUIDLabel: "set", rtaccv1alpha1.TaskNameLabel: taskName, rtaccv1alpha1.SpecRevisionLabel: "rev", rtaccv1alpha1.PeriodAnnotation: strconv.FormatInt(period, 10), rtaccv1alpha1.WCETAnnotation: strconv.FormatInt(wcet, 10), rtaccv1alpha1.DeadlineAnnotation: strconv.FormatInt(period, 10)}}}
}

func TestBindReservesPatchesAndFinalizes(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := rtaccv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	pod := managedPod("p", types.UID("pod-uid"), "runtime", "task", 10000, 1000)
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&rtaccv1alpha1.RealtimeNodeState{}).WithObjects(pod).Build()
	server := &Server{Client: c, Clientset: clientfake.NewSimpleClientset(pod.DeepCopy()), CandidateCPUs: []int{2, 3}, LeaseNamespace: "kube-system", Holder: "test"}
	if err := server.bind(context.Background(), BindingArgs{PodName: "p", PodNamespace: "rtacc", PodUID: pod.UID, Node: "node"}); err != nil {
		t.Fatal(err)
	}
	actual := &corev1.Pod{}
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "rtacc", Name: "p"}, actual); err != nil {
		t.Fatal(err)
	}
	if actual.Annotations[rtaccv1alpha1.CoreAnnotation] != "2" || actual.Annotations[rtaccv1alpha1.PriorityAnnotation] != "44" {
		t.Fatalf("annotations=%v", actual.Annotations)
	}
	state := &rtaccv1alpha1.RealtimeNodeState{}
	if err := c.Get(context.Background(), types.NamespacedName{Name: "node"}, state); err != nil {
		t.Fatal(err)
	}
	if len(state.Status.Cores) != 1 || len(state.Status.Cores[0].Tasks) != 1 || state.Status.Cores[0].Tasks[0].State != rtaccv1alpha1.AssignmentBound {
		t.Fatalf("status=%+v", state.Status)
	}
}

func TestBindFailsClosedWithoutManagedTiming(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = rtaccv1alpha1.AddToScheme(scheme)
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "rtacc", UID: types.UID("uid"), Labels: map[string]string{rtaccv1alpha1.ManagedLabel: "true"}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pod).Build()
	server := &Server{Client: c, Clientset: clientfake.NewSimpleClientset(), CandidateCPUs: []int{2}, LeaseNamespace: "kube-system", Holder: "test"}
	if err := server.bind(context.Background(), BindingArgs{PodName: "p", PodNamespace: "rtacc", PodUID: pod.UID, Node: "node"}); err == nil {
		t.Fatal("expected fail-closed error")
	}
}

func TestLeaseSerializesRequestsFromSameProcess(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	server := &Server{
		Client:         fake.NewClientBuilder().WithScheme(scheme).Build(),
		LeaseNamespace: "kube-system",
		Holder:         "same-process",
	}
	release, err := server.acquireLease(context.Background(), "node")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.acquireLease(context.Background(), "node"); err == nil {
		t.Fatal("second request from the same process acquired a busy node Lease")
	}
	release()
	releaseAgain, err := server.acquireLease(context.Background(), "node")
	if err != nil {
		t.Fatalf("Lease was not reusable after release: %v", err)
	}
	releaseAgain()
}
