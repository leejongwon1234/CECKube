package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	rt "github.com/SNU-RTOS/RTACC/api/v1alpha1"
	"github.com/SNU-RTOS/RTACC/internal/placementextender"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/yaml"
)

func TestRTSSSamplePlacementAndPhaseOnRealAPI(t *testing.T) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	env := &envtest.Environment{
		CRDDirectoryPaths: []string{
			"../../config/crd/bases/scheduling.rtacc.io_realtimetaskchains.yaml",
			"../../config/crd/bases/scheduling.rtacc.io_realtimenodestates.yaml",
		},
		ErrorIfCRDPathMissing: true,
	}
	cfg, err := env.Start()
	must(err)
	defer func() { must(env.Stop()) }()
	s := runtime.NewScheme()
	must(scheme.AddToScheme(s))
	must(rt.AddToScheme(s))
	c, err := client.New(cfg, client.Options{Scheme: s})
	must(err)
	kube, err := kubernetes.NewForConfig(cfg)
	must(err)
	must(c.Create(ctx, &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "rtacc"}}))
	must(c.Create(ctx, &core.Node{ObjectMeta: meta.ObjectMeta{Name: "isolated-node"}}))

	data, err := os.ReadFile("../../config/samples/scheduling_v1alpha1_rtss2021.yaml")
	must(err)
	chain := &rt.RealtimeTaskChain{}
	must(yaml.UnmarshalStrict(data, chain))
	must(c.Create(ctx, chain))
	reconciler := &RTTCReconciler{Client: c, Scheme: s}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(chain)}
	for range 2 {
		_, err = reconciler.Reconcile(ctx, request)
		must(err)
	}
	deployments := &apps.DeploymentList{}
	must(c.List(ctx, deployments, client.InNamespace("rtacc")))
	if len(deployments.Items) != 8 {
		t.Fatalf("wanted 8 Deployments, got %d", len(deployments.Items))
	}
	handler := (&placementextender.Server{
		Client: c, Clientset: kube, CandidateCPUs: []int{2, 3, 4, 5, 6, 7, 8, 9},
		LeaseNamespace: "rtacc", Holder: "isolated-verification",
	}).Handler()
	phasing := &PhasingReconciler{Client: c}
	for _, deployment := range deployments.Items {
		template := deployment.Spec.Template
		pod := &core.Pod{ObjectMeta: template.ObjectMeta, Spec: template.Spec}
		pod.Name, pod.Namespace = deployment.Name, deployment.Namespace
		must(c.Create(ctx, pod))
		body, err := json.Marshal(placementextender.BindingArgs{
			PodName: pod.Name, PodNamespace: pod.Namespace,
			PodUID: pod.UID, Node: "isolated-node",
		})
		must(err)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/bind", bytes.NewReader(body)))
		var result placementextender.BindingResult
		must(json.Unmarshal(response.Body.Bytes(), &result))
		if result.Error != "" {
			t.Fatalf("%s: %s", pod.Name, result.Error)
		}
		must(c.Get(ctx, client.ObjectKeyFromObject(pod), pod))
		if pod.Spec.NodeName != "isolated-node" || pod.Annotations[rt.CoreAnnotation] == "" || pod.Annotations[rt.PriorityAnnotation] == "" {
			t.Fatalf("missing placement for %s", pod.Name)
		}
	}
	state := &rt.RealtimeNodeState{}
	must(c.Get(ctx, client.ObjectKey{Name: "isolated-node"}, state))
	count := 0
	for _, cpu := range state.Status.Cores {
		for _, task := range cpu.Tasks {
			if task.State != rt.AssignmentBound || task.AnalyticalWCRTUs > task.DeadlineUs {
				t.Fatalf("invalid assignment for %s: %+v", task.TaskName, task)
			}
			count++
			t.Logf("%s CPU=%d FIFO=%d WCRT=%dus", task.TaskName, cpu.LogicalCPU, task.FIFOPriority, task.AnalyticalWCRTUs)
		}
	}
	if count != 8 {
		t.Fatalf("wanted 8 Bound assignments, got %d", count)
	}
	_, err = phasing.Reconcile(ctx, request)
	must(err)
	cm := &core.ConfigMap{}
	must(c.Get(ctx, client.ObjectKey{Namespace: "rtacc", Name: "task-phases"}, cm))
	if len(cm.Data) != 16 || cm.Annotations["rtacc.io/algorithm"] != "bound-greedy-left-sa-v1" {
		t.Fatalf("invalid phase publication: %+v", cm)
	}
	for _, task := range chain.Spec.Tasks {
		id := RuntimeID(chain.Namespace, chain.UID, task.Name)
		phase, err := strconv.ParseInt(cm.Data[id+".phase"], 10, 64)
		must(err)
		if phase < 0 || phase >= task.Timing.PeriodUs || cm.Data[id+".period"] != strconv.FormatInt(task.Timing.PeriodUs/1000, 10) {
			t.Fatalf("invalid phase or period for %s", task.Name)
		}
		t.Logf("%s phase=%dus", task.Name, phase)
	}
}
