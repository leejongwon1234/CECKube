package controller

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
)

// AssignmentRecoveryReconciler closes the crash window between a successful
// Pod Binding and the extender's Reserved -> Bound status update.
type AssignmentRecoveryReconciler struct{ client.Client }

// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimenodestates,verbs=get;list;watch
// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimenodestates/status,verbs=get;update;patch
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch

func (r *AssignmentRecoveryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		state := &rtaccv1alpha1.RealtimeNodeState{}
		if err := r.Get(ctx, types.NamespacedName{Name: req.Name}, state); err != nil {
			return client.IgnoreNotFound(err)
		}
		pods := &corev1.PodList{}
		if err := r.List(ctx, pods, client.MatchingLabels{rtaccv1alpha1.ManagedLabel: "true"}); err != nil {
			return err
		}
		byUID := map[string]*corev1.Pod{}
		for i := range pods.Items {
			byUID[string(pods.Items[i].UID)] = &pods.Items[i]
		}
		changed := false
		for ci := range state.Status.Cores {
			for ai := range state.Status.Cores[ci].Tasks {
				a := &state.Status.Cores[ci].Tasks[ai]
				if a.State != rtaccv1alpha1.AssignmentReserved {
					continue
				}
				pod := byUID[a.BoundPodUID]
				if pod != nil && pod.Name == a.BoundPodName && pod.Spec.NodeName == state.Spec.NodeName {
					a.State = rtaccv1alpha1.AssignmentBound
					changed = true
				}
			}
		}
		if !changed {
			return nil
		}
		state.Status.AnalysisEpoch++
		return r.Status().Update(ctx, state)
	})
	return ctrl.Result{}, err
}

func (r *AssignmentRecoveryReconciler) podToNode(_ context.Context, obj client.Object) []reconcile.Request {
	pod, ok := obj.(*corev1.Pod)
	if !ok || pod.Labels[rtaccv1alpha1.ManagedLabel] != "true" || pod.Spec.NodeName == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: pod.Spec.NodeName}}}
}

func (r *AssignmentRecoveryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&rtaccv1alpha1.RealtimeNodeState{}).
		Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(r.podToNode)).
		Named("assignment-recovery").Complete(r)
}
