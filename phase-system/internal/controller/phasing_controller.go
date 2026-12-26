package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
	"github.com/SNU-RTOS/RTACC/pkg/phasing"
)

type PhasingReconciler struct {
	client.Client
	Scheme *runtime.Scheme
	// APIReader bypasses the cache for snapshot collection and pre-publication recheck.
	APIReader client.Reader
}
type phaseSnapshot struct {
	sets  []rtaccv1alpha1.RealtimeTaskChain
	nodes []rtaccv1alpha1.RealtimeNodeState
	hash  string
	epoch int64
}

func (r *PhasingReconciler) snapshot(ctx context.Context, ns string) (phaseSnapshot, error) {
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	sets := &rtaccv1alpha1.RealtimeTaskChainList{}
	nodes := &rtaccv1alpha1.RealtimeNodeStateList{}
	if err := reader.List(ctx, sets, client.InNamespace(ns)); err != nil {
		return phaseSnapshot{}, err
	}
	if err := reader.List(ctx, nodes); err != nil {
		return phaseSnapshot{}, err
	}
	sort.Slice(sets.Items, func(i, j int) bool { return sets.Items[i].Name < sets.Items[j].Name })
	sort.Slice(nodes.Items, func(i, j int) bool { return nodes.Items[i].Name < nodes.Items[j].Name })
	// Exclude status written by this reconciler to avoid a self-induced hash change.
	type setInput struct {
		Name       string
		UID        types.UID
		Generation int64
		Spec       rtaccv1alpha1.RealtimeTaskChainSpec
		Deleting   bool
	}
	type nodeInput struct {
		Name   string
		UID    types.UID
		Spec   rtaccv1alpha1.RealtimeNodeStateSpec
		Status rtaccv1alpha1.RealtimeNodeStateStatus
	}
	si := []setInput{}
	ni := []nodeInput{}
	s := phaseSnapshot{sets: sets.Items, nodes: nodes.Items}
	for _, ts := range sets.Items {
		si = append(si, setInput{ts.Name, ts.UID, ts.Generation, ts.Spec, !ts.DeletionTimestamp.IsZero()})
	}
	for _, n := range nodes.Items {
		ni = append(ni, nodeInput{n.Name, n.UID, n.Spec, n.Status})
		if n.Status.AnalysisEpoch > s.epoch {
			s.epoch = n.Status.AnalysisEpoch
		}
	}
	b, err := json.Marshal(struct {
		Sets  []setInput
		Nodes []nodeInput
	}{si, ni})
	if err != nil {
		return s, err
	}
	sum := sha256.Sum256(b)
	s.hash = hex.EncodeToString(sum[:])
	return s, nil
}

// completePlan is a level-triggered barrier: every expected task must have a
// current Bound assignment. Events only request re-evaluation; no event is a token.
func completePlan(ctx context.Context, s phaseSnapshot, ns string) (map[string]string, error) {
	type located struct {
		a    rtaccv1alpha1.RealtimeTaskAssignment
		node string
		core int32
	}
	assignments := map[string]located{}
	for _, n := range s.nodes {
		for _, c := range n.Status.Cores {
			for _, a := range c.Tasks {
				if a.Namespace != ns {
					continue
				}
				if _, exists := assignments[a.RuntimeID]; exists {
					return nil, fmt.Errorf("duplicate assignment %s", a.RuntimeID)
				}
				assignments[a.RuntimeID] = located{a, n.Name, c.LogicalCPU}
			}
		}
	}
	data := map[string]string{}
	selectedNode := ""
	for _, ts := range s.sets {
		if !ts.DeletionTimestamp.IsZero() {
			return nil, fmt.Errorf("RTTC deletion in progress")
		}
		if err := validateRTTC(&ts); err != nil {
			return nil, err
		}
		input := make([]phasing.Task, 0, len(ts.Spec.Tasks))
		for _, t := range ts.Spec.Tasks {
			id := RuntimeID(ns, ts.UID, t.Name)
			loc, ok := assignments[id]
			a := loc.a
			if !ok || a.State != rtaccv1alpha1.AssignmentBound || a.RTTCUID != string(ts.UID) || a.TaskName != t.Name || a.SpecRevision != SpecRevision(t) {
				return nil, fmt.Errorf("waiting for current Bound assignment: %s/%s", ts.Name, t.Name)
			}
			if a.PeriodUs != t.Timing.PeriodUs || a.WCETUs != t.Timing.WCETUs || a.DeadlineUs != t.Timing.DeadlineUs || a.AnalyticalWCRTUs < a.WCETUs || a.AnalyticalWCRTUs > a.DeadlineUs || a.FIFOPriority < 8 || a.FIFOPriority > 80 || loc.core < 0 {
				return nil, fmt.Errorf("invalid analysis assignment: %s/%s", ts.Name, t.Name)
			}
			if selectedNode == "" {
				selectedNode = loc.node
			}
			if loc.node != selectedNode {
				return nil, fmt.Errorf("multi-node phasing is unsupported")
			}
			pred := make([]string, len(t.Predecessors))
			for i, p := range t.Predecessors {
				pred[i] = RuntimeID(ns, ts.UID, p)
			}
			input = append(input, phasing.Task{ID: id, PeriodUs: a.PeriodUs, ResponseUs: a.AnalyticalWCRTUs, Predecessors: pred})
		}
		result, err := phasing.Compute(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("RTTC %s: %w", ts.Name, err)
		}
		for _, t := range input {
			data[t.ID+".period"] = strconv.FormatInt(t.PeriodUs/1000, 10)
			data[t.ID+".phase"] = strconv.FormatInt(result.Tasks[t.ID].PhaseUs, 10)
		}
	}
	return data, nil
}

// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimetaskchains,verbs=get;list;watch
// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimetaskchains/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimenodestates,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;create;update
func (r *PhasingReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	s, err := r.snapshot(ctx, req.Namespace)
	if err != nil {
		return ctrl.Result{}, err
	}
	if len(s.sets) == 0 {
		return ctrl.Result{}, nil
	}
	data, err := completePlan(ctx, s, req.Namespace)
	if err != nil {
		if e := r.phaseConditions(ctx, s, false, false, "PlanUnavailable", err.Error()); e != nil {
			return ctrl.Result{}, e
		}
		return ctrl.Result{RequeueAfter: 2 * time.Second}, nil
	}
	if err = r.phaseConditions(ctx, s, true, false, "Computed", "phase plan computed; publication pending"); err != nil {
		return ctrl.Result{}, err
	}
	latest, err := r.snapshot(ctx, req.Namespace)
	if err != nil {
		return ctrl.Result{}, err
	}
	if latest.hash != s.hash {
		if err = r.phaseConditions(ctx, latest, false, false, "InputsChanged", "analysis inputs changed during computation"); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}
	key := types.NamespacedName{Namespace: req.Namespace, Name: "task-phases"}
	cm := &corev1.ConfigMap{}
	err = r.Get(ctx, key, cm)
	annotations := map[string]string{"rtacc.io/algorithm": phasing.Algorithm, "rtacc.io/input-epoch": strconv.FormatInt(s.epoch, 10), "rtacc.io/input-hash": s.hash}
	if apierrors.IsNotFound(err) {
		err = r.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace, Annotations: annotations}, Data: data})
	} else if err == nil {
		changed := !reflect.DeepEqual(cm.Data, data)
		if cm.Annotations == nil {
			cm.Annotations = map[string]string{}
		}
		for k, v := range annotations {
			if cm.Annotations[k] != v {
				changed = true
			}
			cm.Annotations[k] = v
		}
		if changed {
			cm.Data = data
			err = r.Update(ctx, cm)
		}
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	if err = r.phaseConditions(ctx, s, true, true, "Published", "phase plan published; runtime application is asynchronous and unacknowledged"); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}
func (r *PhasingReconciler) phaseConditions(ctx context.Context, s phaseSnapshot, computed, published bool, reason, message string) error {
	for _, ts := range s.sets {
		current := &rtaccv1alpha1.RealtimeTaskChain{}
		if err := r.Get(ctx, types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}, current); err != nil {
			return client.IgnoreNotFound(err)
		}
		if current.UID != ts.UID || current.Generation != ts.Generation {
			continue
		}
		base := current.DeepCopy()
		for _, item := range []struct {
			name  string
			value bool
		}{{"PhaseComputed", computed}, {"PhasePublished", published}, {"PhaseReady", published}} {
			status := metav1.ConditionFalse
			if item.value {
				status = metav1.ConditionTrue
			}
			meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: item.name, Status: status, ObservedGeneration: ts.Generation, Reason: reason, Message: message})
		}
		if !reflect.DeepEqual(base.Status, current.Status) {
			if err := r.Status().Patch(ctx, current, client.MergeFrom(base)); err != nil {
				return err
			}
		}
	}
	return nil
}
func (r *PhasingReconciler) nodeToRTTCs(ctx context.Context, _ client.Object) []reconcile.Request {
	sets := &rtaccv1alpha1.RealtimeTaskChainList{}
	if err := r.List(ctx, sets); err != nil {
		return nil
	}
	requests := []reconcile.Request{}
	seen := map[string]bool{}
	for _, ts := range sets.Items {
		if !seen[ts.Namespace] {
			seen[ts.Namespace] = true
			requests = append(requests, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ts.Namespace, Name: ts.Name}})
		}
	}
	sort.Slice(requests, func(i, j int) bool { return requests[i].Namespace < requests[j].Namespace })
	return requests
}
func (r *PhasingReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.APIReader = mgr.GetAPIReader()
	return ctrl.NewControllerManagedBy(mgr).
		For(&rtaccv1alpha1.RealtimeTaskChain{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&rtaccv1alpha1.RealtimeNodeState{}, handler.EnqueueRequestsFromMapFunc(r.nodeToRTTCs)).
		Named("phasing").Complete(r)
}
