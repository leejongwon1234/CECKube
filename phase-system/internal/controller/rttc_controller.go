package controller

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
)

type RTTCReconciler struct {
	client.Client
	Scheme                *runtime.Scheme
	RequireInfrastructure bool
}

const rttcFinalizer = "scheduling.rtacc.io/node-state-cleanup"

// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimetaskchains,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=scheduling.rtacc.io,resources=realtimetaskchains/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps,resources=daemonsets,verbs=get;list;watch

func RuntimeID(namespace string, uid types.UID, taskName string) string {
	sum := sha256.Sum256([]byte(namespace + "\x00" + string(uid) + "\x00" + taskName))
	encoded := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))
	return "r" + encoded[:30]
}

func SpecRevision(task rtaccv1alpha1.RealtimeTaskSpec) string {
	b, _ := json.Marshal(task)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func validateRTTC(ts *rtaccv1alpha1.RealtimeTaskChain) error {
	if ts.Spec.SchedulerPolicy != "" && ts.Spec.SchedulerPolicy != "fifo" {
		return fmt.Errorf("only fifo schedulerPolicy is supported")
	}
	if ts.Spec.UpdateStrategy != "" && ts.Spec.UpdateStrategy != appsv1.RecreateDeploymentStrategyType {
		return fmt.Errorf("only Recreate updateStrategy is supported")
	}
	if len(ts.Spec.Tasks) == 0 {
		return fmt.Errorf("at least one task is required")
	}
	names := map[string]bool{}
	for _, task := range ts.Spec.Tasks {
		if names[task.Name] {
			return fmt.Errorf("duplicate task %q", task.Name)
		}
		names[task.Name] = true
		if task.Image == "" {
			return fmt.Errorf("task %s image is empty", task.Name)
		}
		if task.Timing.PeriodUs <= 0 || task.Timing.WCETUs <= 0 || task.Timing.DeadlineUs <= 0 {
			return fmt.Errorf("task %s timing must be positive", task.Name)
		}
		if task.Timing.DeadlineUs != task.Timing.PeriodUs {
			return fmt.Errorf("task %s requires deadlineUs == periodUs", task.Name)
		}
		if task.Timing.PeriodUs%1000 != 0 {
			return fmt.Errorf("task %s periodUs must be a whole millisecond for the current daemon ABI", task.Name)
		}
		if task.Timing.WCETUs > task.Timing.DeadlineUs {
			return fmt.Errorf("task %s wcetUs exceeds deadlineUs", task.Name)
		}
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	byName := map[string]rtaccv1alpha1.RealtimeTaskSpec{}
	for _, t := range ts.Spec.Tasks {
		byName[t.Name] = t
	}
	visit = func(name string) error {
		if visiting[name] {
			return fmt.Errorf("dependency cycle at %s", name)
		}
		if done[name] {
			return nil
		}
		visiting[name] = true
		seenPredecessor := map[string]bool{}
		for _, pred := range byName[name].Predecessors {
			if seenPredecessor[pred] {
				return fmt.Errorf("task %s repeats predecessor %s", name, pred)
			}
			seenPredecessor[pred] = true
			if _, ok := byName[pred]; !ok {
				return fmt.Errorf("task %s has unknown predecessor %s", name, pred)
			}
			if err := visit(pred); err != nil {
				return err
			}
		}
		visiting[name] = false
		done[name] = true
		return nil
	}
	for name := range byName {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func (r *RTTCReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ts := &rtaccv1alpha1.RealtimeTaskChain{}
	if err := r.Get(ctx, req.NamespacedName, ts); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !ts.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(ts, rttcFinalizer) {
			return ctrl.Result{}, nil
		}
		owned := &appsv1.DeploymentList{}
		if err := r.List(ctx, owned, client.InNamespace(ts.Namespace), client.MatchingLabels{"rtacc.io/rttc": ts.Name}); err != nil {
			return ctrl.Result{}, err
		}
		if len(owned.Items) > 0 {
			for i := range owned.Items {
				if err := r.Delete(ctx, &owned.Items[i]); err != nil && !apierrors.IsNotFound(err) {
					return ctrl.Result{}, err
				}
			}
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		if err := r.removeAssignments(ctx, string(ts.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(ts, rttcFinalizer)
		return ctrl.Result{}, r.Update(ctx, ts)
	}
	if !controllerutil.ContainsFinalizer(ts, rttcFinalizer) {
		controllerutil.AddFinalizer(ts, rttcFinalizer)
		return ctrl.Result{}, r.Update(ctx, ts)
	}
	if err := validateRTTC(ts); err != nil {
		return ctrl.Result{}, r.setReady(ctx, ts, metav1.ConditionFalse, "InvalidSpec", err.Error())
	}
	if r.RequireInfrastructure {
		if err := r.infrastructureReady(ctx, ts.Namespace); err != nil {
			if statusErr := r.setReady(ctx, ts, metav1.ConditionFalse, "FrameworkNotReady", err.Error()); statusErr != nil {
				return ctrl.Result{}, statusErr
			}
			return ctrl.Result{RequeueAfter: 2 * time.Second}, nil
		}
	}

	wanted := map[string]bool{}
	for i := range ts.Spec.Tasks {
		task := ts.Spec.Tasks[i]
		name := deploymentName(ts.Name, task.Name)
		wanted[name] = true
		dep := &appsv1.Deployment{}
		err := r.Get(ctx, types.NamespacedName{Namespace: ts.Namespace, Name: name}, dep)
		if apierrors.IsNotFound(err) {
			dep = r.deploymentFor(ts, task)
			if err := controllerutil.SetControllerReference(ts, dep, r.Scheme); err != nil {
				return ctrl.Result{}, err
			}
			if err := r.Create(ctx, dep); err != nil {
				return ctrl.Result{}, err
			}
		} else if err != nil {
			return ctrl.Result{}, err
		} else {
			desired := r.deploymentFor(ts, task)
			if !equality.Semantic.DeepEqual(dep.Labels, desired.Labels) || !equality.Semantic.DeepDerivative(desired.Spec, dep.Spec) {
				dep.Labels = desired.Labels
				dep.Spec = desired.Spec
				if err := r.Update(ctx, dep); err != nil {
					return ctrl.Result{}, err
				}
			}
		}
	}
	owned := &appsv1.DeploymentList{}
	if err := r.List(ctx, owned, client.InNamespace(ts.Namespace), client.MatchingLabels{"rtacc.io/rttc": ts.Name}); err != nil {
		return ctrl.Result{}, err
	}
	for i := range owned.Items {
		if !wanted[owned.Items[i].Name] {
			if err := r.Delete(ctx, &owned.Items[i]); err != nil && !apierrors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
		}
	}
	return ctrl.Result{}, r.setReady(ctx, ts, metav1.ConditionTrue, "DeploymentsReady", "all task Deployments are reconciled")
}

func (r *RTTCReconciler) infrastructureReady(ctx context.Context, namespace string) error {
	for _, name := range []string{"nri-phase-hook", "phase-daemon"} {
		ds := &appsv1.DaemonSet{}
		if err := r.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, ds); err != nil {
			return fmt.Errorf("required DaemonSet %s is unavailable: %w", name, err)
		}
		if ds.Status.DesiredNumberScheduled == 0 || ds.Status.NumberReady != ds.Status.DesiredNumberScheduled {
			return fmt.Errorf("required DaemonSet %s is not ready (%d/%d)", name, ds.Status.NumberReady, ds.Status.DesiredNumberScheduled)
		}
	}
	return nil
}

func (r *RTTCReconciler) removeAssignments(ctx context.Context, uid string) error {
	states := &rtaccv1alpha1.RealtimeNodeStateList{}
	if err := r.List(ctx, states); err != nil {
		return err
	}
	for i := range states.Items {
		name := states.Items[i].Name
		if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			state := &rtaccv1alpha1.RealtimeNodeState{}
			if err := r.Get(ctx, types.NamespacedName{Name: name}, state); err != nil {
				return client.IgnoreNotFound(err)
			}
			changed := false
			for ci := range state.Status.Cores {
				kept := state.Status.Cores[ci].Tasks[:0]
				for _, a := range state.Status.Cores[ci].Tasks {
					if a.RTTCUID == uid {
						changed = true
						continue
					}
					kept = append(kept, a)
				}
				state.Status.Cores[ci].Tasks = kept
			}
			if !changed {
				return nil
			}
			state.Status.AnalysisEpoch++
			return r.Status().Update(ctx, state)
		}); err != nil {
			return err
		}
	}
	return nil
}

func deploymentName(setName, taskName string) string {
	name := setName + "-" + taskName
	if len(name) <= 63 {
		return name
	}
	s := sha256.Sum256([]byte(name))
	return name[:54] + "-" + hex.EncodeToString(s[:4])
}

func (r *RTTCReconciler) deploymentFor(ts *rtaccv1alpha1.RealtimeTaskChain, task rtaccv1alpha1.RealtimeTaskSpec) *appsv1.Deployment {
	runtimeID := RuntimeID(ts.Namespace, ts.UID, task.Name)
	revision := SpecRevision(task)
	labels := map[string]string{"app": task.Name, "type": "task", "rtacc.io/rttc": ts.Name, rtaccv1alpha1.ManagedLabel: "true", rtaccv1alpha1.RuntimeIDLabel: runtimeID}
	annotations := map[string]string{rtaccv1alpha1.RTTCUIDLabel: string(ts.UID), rtaccv1alpha1.TaskNameLabel: task.Name, rtaccv1alpha1.SpecRevisionLabel: revision, rtaccv1alpha1.PeriodAnnotation: strconv.FormatInt(task.Timing.PeriodUs, 10), rtaccv1alpha1.WCETAnnotation: strconv.FormatInt(task.Timing.WCETUs, 10), rtaccv1alpha1.DeadlineAnnotation: strconv.FormatInt(task.Timing.DeadlineUs, 10)}
	pull := task.ImagePullPolicy
	if pull == "" {
		pull = corev1.PullIfNotPresent
	}
	container := corev1.Container{Name: task.Name, Image: task.Image, ImagePullPolicy: pull, Command: append([]string(nil), task.Command...), Args: append([]string(nil), task.Args...), Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceName(rtaccv1alpha1.InterestResource): resource.MustParse("1")}}, SecurityContext: &corev1.SecurityContext{Privileged: boolPtr(true), RunAsUser: int64Ptr(0), Capabilities: &corev1.Capabilities{Add: []corev1.Capability{"SYS_NICE", "SYS_ADMIN", "SYS_RESOURCE"}}}}
	container.Resources.Limits = corev1.ResourceList{corev1.ResourceName(rtaccv1alpha1.InterestResource): resource.MustParse("1")}
	volumes := []corev1.Volume{}
	if ts.Spec.Runtime.EnvConfigMap != "" {
		container.EnvFrom = []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: ts.Spec.Runtime.EnvConfigMap}}}}
	}
	if ts.Spec.Runtime.ConfigPVC != "" {
		volumes = append(volumes, corev1.Volume{Name: "config", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: ts.Spec.Runtime.ConfigPVC}}})
		container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{Name: "config", MountPath: "/app/config", ReadOnly: true})
	}
	if ts.Spec.Runtime.SharedMemoryPVC != "" {
		volumes = append(volumes, corev1.Volume{Name: "shm", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: ts.Spec.Runtime.SharedMemoryPVC}}})
		container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{Name: "shm", MountPath: "/dev/shm/rtacc"})
	}
	// Retain the runtime-created Pod/container cgroups. Node RT preparation is
	// external to task startup; applications need no host CPU/sysctl write mounts.
	replicas := int32(1)
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: deploymentName(ts.Name, task.Name), Namespace: ts.Namespace, Labels: map[string]string{"rtacc.io/rttc": ts.Name, "rtacc.io/task": task.Name}}, Spec: appsv1.DeploymentSpec{Replicas: &replicas, Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType}, Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"rtacc.io/runtime-id": runtimeID}}, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: annotations}, Spec: corev1.PodSpec{HostPID: true, Containers: []corev1.Container{container}, Volumes: volumes}}}}
}

func (r *RTTCReconciler) setReady(ctx context.Context, ts *rtaccv1alpha1.RealtimeTaskChain, status metav1.ConditionStatus, reason, message string) error {
	before := ts.DeepCopy()
	ts.Status.ObservedGeneration = ts.Generation
	meta.SetStatusCondition(&ts.Status.Conditions, metav1.Condition{Type: "DeploymentsReady", Status: status, ObservedGeneration: ts.Generation, Reason: reason, Message: message})
	if equalConditions(before.Status, ts.Status) {
		return nil
	}
	return r.Status().Patch(ctx, ts, client.MergeFrom(before))
}

func equalConditions(a, b rtaccv1alpha1.RealtimeTaskChainStatus) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
func boolPtr(v bool) *bool    { return &v }
func int64Ptr(v int64) *int64 { return &v }

func (r *RTTCReconciler) SetupWithManager(mgr ctrl.Manager) error {
	rttcEvents := predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return true },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return true },
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldSet, oldOK := e.ObjectOld.(*rtaccv1alpha1.RealtimeTaskChain)
			newSet, newOK := e.ObjectNew.(*rtaccv1alpha1.RealtimeTaskChain)
			if !oldOK || !newOK {
				return true
			}
			return oldSet.Generation != newSet.Generation ||
				!equality.Semantic.DeepEqual(oldSet.Finalizers, newSet.Finalizers) ||
				!equality.Semantic.DeepEqual(oldSet.DeletionTimestamp, newSet.DeletionTimestamp)
		},
	}
	return ctrl.NewControllerManagedBy(mgr).
		For(&rtaccv1alpha1.RealtimeTaskChain{}, builder.WithPredicates(rttcEvents)).
		Owns(&appsv1.Deployment{}).
		Named("rttc").
		Complete(r)
}
