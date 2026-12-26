package placementextender

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
	"github.com/SNU-RTOS/RTACC/pkg/placement"
)

const leaseDurationSeconds int32 = 15

type BindingArgs struct {
	PodName      string    `json:"podName"`
	PodNamespace string    `json:"podNamespace"`
	PodUID       types.UID `json:"podUID"`
	Node         string    `json:"node"`
}
type BindingResult struct {
	Error string `json:"error,omitempty"`
}

type Server struct {
	Client         client.Client
	Clientset      kubernetes.Interface
	CandidateCPUs  []int
	LeaseNamespace string
	Holder         string
	leaseSequence  uint64
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/bind", s.handleBind)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return mux
}

func (s *Server) handleBind(w http.ResponseWriter, r *http.Request) {
	result := BindingResult{}
	if r.Method != http.MethodPost {
		result.Error = "method must be POST"
		writeJSON(w, result)
		return
	}
	var args BindingArgs
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&args); err != nil {
		result.Error = "decode binding request: " + err.Error()
		writeJSON(w, result)
		return
	}
	if err := s.bind(r.Context(), args); err != nil {
		result.Error = err.Error()
	}
	writeJSON(w, result)
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) bind(ctx context.Context, args BindingArgs) error {
	if args.PodName == "" || args.PodNamespace == "" || args.PodUID == "" || args.Node == "" {
		return fmt.Errorf("incomplete binding request")
	}
	pod := &corev1.Pod{}
	if err := s.Client.Get(ctx, types.NamespacedName{Namespace: args.PodNamespace, Name: args.PodName}, pod); err != nil {
		return fmt.Errorf("get Pod: %w", err)
	}
	if pod.UID != args.PodUID {
		return fmt.Errorf("Pod UID changed")
	}
	if pod.Labels[rtaccv1alpha1.ManagedLabel] != "true" {
		return fmt.Errorf("refusing to bind Pod without %s=true", rtaccv1alpha1.ManagedLabel)
	}
	task, err := taskFromPod(pod)
	if err != nil {
		return err
	}

	release, err := s.acquireLease(ctx, args.Node)
	if err != nil {
		return err
	}
	defer release()
	state, err := s.ensureNodeState(ctx, args.Node)
	if err != nil {
		return err
	}
	assignment, cpu, err := s.reserve(ctx, state, pod, task)
	if err != nil {
		return err
	}

	base := pod.DeepCopy()
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[rtaccv1alpha1.CoreAnnotation] = strconv.Itoa(cpu)
	pod.Annotations[rtaccv1alpha1.PriorityAnnotation] = strconv.Itoa(int(assignment.FIFOPriority))
	pod.Annotations[rtaccv1alpha1.NodeEpochAnnotation] = strconv.FormatInt(state.Status.AnalysisEpoch, 10)
	if err := s.Client.Patch(ctx, pod, client.MergeFrom(base)); err != nil {
		return fmt.Errorf("patch placement annotations: %w", err)
	}

	if pod.Spec.NodeName == "" {
		binding := &corev1.Binding{ObjectMeta: metav1.ObjectMeta{Name: pod.Name, Namespace: pod.Namespace, UID: pod.UID}, Target: corev1.ObjectReference{Kind: "Node", Name: args.Node}}
		if err := s.Clientset.CoreV1().Pods(pod.Namespace).Bind(ctx, binding, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("bind Pod: %w", err)
		}
	} else if pod.Spec.NodeName != args.Node {
		return fmt.Errorf("Pod is already bound to unexpected node %s", pod.Spec.NodeName)
	}
	if err := s.markBound(ctx, args.Node, assignment.RuntimeID, string(pod.UID)); err != nil {
		return fmt.Errorf("Pod bound but node-state finalization failed: %w", err)
	}
	return nil
}

func taskFromPod(pod *corev1.Pod) (placement.Task, error) {
	ann := pod.Annotations
	id := pod.Labels[rtaccv1alpha1.RuntimeIDLabel]
	period, err := positiveUint(ann[rtaccv1alpha1.PeriodAnnotation])
	if err != nil {
		return placement.Task{}, fmt.Errorf("invalid period annotation: %w", err)
	}
	wcet, err := positiveUint(ann[rtaccv1alpha1.WCETAnnotation])
	if err != nil {
		return placement.Task{}, fmt.Errorf("invalid WCET annotation: %w", err)
	}
	deadline, err := positiveUint(ann[rtaccv1alpha1.DeadlineAnnotation])
	if err != nil {
		return placement.Task{}, fmt.Errorf("invalid deadline annotation: %w", err)
	}
	if id == "" {
		return placement.Task{}, fmt.Errorf("missing runtime ID")
	}
	return placement.Task{ID: id, PeriodUs: period, WCETUs: wcet, DeadlineUs: deadline}, nil
}
func positiveUint(value string) (uint64, error) {
	v, err := strconv.ParseUint(value, 10, 64)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("expected positive integer, got %q", value)
	}
	return v, nil
}

func (s *Server) ensureNodeState(ctx context.Context, node string) (*rtaccv1alpha1.RealtimeNodeState, error) {
	state := &rtaccv1alpha1.RealtimeNodeState{}
	err := s.Client.Get(ctx, types.NamespacedName{Name: node}, state)
	if apierrors.IsNotFound(err) {
		cpus := make([]int32, len(s.CandidateCPUs))
		for i, cpu := range s.CandidateCPUs {
			cpus[i] = int32(cpu)
		}
		state = &rtaccv1alpha1.RealtimeNodeState{ObjectMeta: metav1.ObjectMeta{Name: node}, Spec: rtaccv1alpha1.RealtimeNodeStateSpec{NodeName: node, CandidateCPUs: cpus}}
		if err := s.Client.Create(ctx, state); err != nil && !apierrors.IsAlreadyExists(err) {
			return nil, fmt.Errorf("create node state: %w", err)
		}
		if err := s.Client.Get(ctx, types.NamespacedName{Name: node}, state); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return state, nil
}

func (s *Server) reserve(ctx context.Context, state *rtaccv1alpha1.RealtimeNodeState, pod *corev1.Pod, incoming placement.Task) (rtaccv1alpha1.RealtimeTaskAssignment, int, error) {
	var result rtaccv1alpha1.RealtimeTaskAssignment
	cpu := -1
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := s.Client.Get(ctx, types.NamespacedName{Name: state.Name}, state); err != nil {
			return err
		}
		rttcUID := pod.Annotations[rtaccv1alpha1.RTTCUIDLabel]
		taskName := pod.Annotations[rtaccv1alpha1.TaskNameLabel]
		revision := pod.Annotations[rtaccv1alpha1.SpecRevisionLabel]
		if rttcUID == "" || taskName == "" || revision == "" {
			return fmt.Errorf("missing task identity annotations")
		}
		// Reuse the exact logical workload revision for self-healing. Remove an old
		// revision of the same logical task before computing a fresh placement.
		for ci := range state.Status.Cores {
			for ai := range state.Status.Cores[ci].Tasks {
				a := &state.Status.Cores[ci].Tasks[ai]
				if a.RTTCUID == rttcUID && a.TaskName == taskName && a.SpecRevision == revision {
					a.State = rtaccv1alpha1.AssignmentReserved
					a.BoundPodName = pod.Name
					a.BoundPodUID = string(pod.UID)
					result = *a
					cpu = int(state.Status.Cores[ci].LogicalCPU)
					state.Status.AnalysisEpoch++
					return s.Client.Status().Update(ctx, state)
				}
			}
		}
		for ci := range state.Status.Cores {
			filtered := state.Status.Cores[ci].Tasks[:0]
			for _, a := range state.Status.Cores[ci].Tasks {
				if a.RTTCUID == rttcUID && a.TaskName == taskName {
					continue
				}
				filtered = append(filtered, a)
			}
			state.Status.Cores[ci].Tasks = filtered
		}
		candidateCPUs := make([]int, len(state.Spec.CandidateCPUs))
		for i, cpu := range state.Spec.CandidateCPUs {
			candidateCPUs[i] = int(cpu)
		}
		cores := make([]placement.Core, 0, len(state.Status.Cores))
		for _, c := range state.Status.Cores {
			pc := placement.Core{CPU: int(c.LogicalCPU)}
			for _, a := range c.Tasks {
				pc.Tasks = append(pc.Tasks, placement.Task{ID: a.RuntimeID, PeriodUs: uint64(a.PeriodUs), WCETUs: uint64(a.WCETUs), DeadlineUs: uint64(a.DeadlineUs), Priority: int(a.FIFOPriority)})
			}
			cores = append(cores, pc)
		}
		placementResult, err := placement.Place(candidateCPUs, cores, incoming)
		if err != nil {
			return err
		}
		cpu = placementResult.CPU
		for ci := range state.Status.Cores {
			for ai := range state.Status.Cores[ci].Tasks {
				a := &state.Status.Cores[ci].Tasks[ai]
				if w, ok := placementResult.WCRT[a.RuntimeID]; ok {
					a.AnalyticalWCRTUs = int64(w)
				}
			}
		}
		result = rtaccv1alpha1.RealtimeTaskAssignment{RuntimeID: incoming.ID, Namespace: pod.Namespace, RTTCUID: rttcUID, TaskName: taskName, SpecRevision: revision, PeriodUs: int64(incoming.PeriodUs), WCETUs: int64(incoming.WCETUs), DeadlineUs: int64(incoming.DeadlineUs), FIFOPriority: int32(placementResult.Priority), AnalyticalWCRTUs: int64(placementResult.WCRT[incoming.ID]), State: rtaccv1alpha1.AssignmentReserved, BoundPodName: pod.Name, BoundPodUID: string(pod.UID)}
		found := false
		for ci := range state.Status.Cores {
			if int(state.Status.Cores[ci].LogicalCPU) == cpu {
				state.Status.Cores[ci].Tasks = append(state.Status.Cores[ci].Tasks, result)
				found = true
				break
			}
		}
		if !found {
			state.Status.Cores = append(state.Status.Cores, rtaccv1alpha1.RealtimeCoreState{LogicalCPU: int32(cpu), Tasks: []rtaccv1alpha1.RealtimeTaskAssignment{result}})
		}
		state.Status.AnalysisEpoch++
		return s.Client.Status().Update(ctx, state)
	})
	return result, cpu, err
}

func (s *Server) markBound(ctx context.Context, node, runtimeID, podUID string) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		state := &rtaccv1alpha1.RealtimeNodeState{}
		if err := s.Client.Get(ctx, types.NamespacedName{Name: node}, state); err != nil {
			return err
		}
		found := false
		for ci := range state.Status.Cores {
			for ai := range state.Status.Cores[ci].Tasks {
				a := &state.Status.Cores[ci].Tasks[ai]
				if a.RuntimeID == runtimeID && a.BoundPodUID == podUID {
					a.State = rtaccv1alpha1.AssignmentBound
					found = true
				}
			}
		}
		if !found {
			return fmt.Errorf("reserved assignment disappeared")
		}
		state.Status.AnalysisEpoch++
		return s.Client.Status().Update(ctx, state)
	})
}

func (s *Server) acquireLease(ctx context.Context, node string) (func(), error) {
	name := "rtacc-placement-" + node
	key := types.NamespacedName{Namespace: s.LeaseNamespace, Name: name}
	// A process-level holder ID is not sufficient because net/http can run
	// multiple Bind requests concurrently in the same extender process.
	// Give every critical-section attempt a distinct identity so the Lease also
	// serializes those requests, not only requests from different replicas.
	holder := s.Holder + "-" + strconv.FormatUint(atomic.AddUint64(&s.leaseSequence, 1), 10)
	now := metav1.NewMicroTime(time.Now())
	lease := &coordinationv1.Lease{}
	err := s.Client.Get(ctx, key, lease)
	if apierrors.IsNotFound(err) {
		lease = &coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: s.LeaseNamespace}, Spec: coordinationv1.LeaseSpec{HolderIdentity: &holder, LeaseDurationSeconds: int32Ptr(leaseDurationSeconds), AcquireTime: &now, RenewTime: &now}}
		if err := s.Client.Create(ctx, lease); err != nil {
			return nil, fmt.Errorf("acquire placement Lease: %w", err)
		}
	} else if err != nil {
		return nil, err
	} else {
		expired := lease.Spec.RenewTime == nil || lease.Spec.LeaseDurationSeconds == nil || time.Now().After(lease.Spec.RenewTime.Add(time.Duration(*lease.Spec.LeaseDurationSeconds)*time.Second))
		if lease.Spec.HolderIdentity != nil && *lease.Spec.HolderIdentity != "" && *lease.Spec.HolderIdentity != holder && !expired {
			return nil, fmt.Errorf("placement Lease for node %s is busy", node)
		}
		lease.Spec.HolderIdentity = &holder
		lease.Spec.LeaseDurationSeconds = int32Ptr(leaseDurationSeconds)
		lease.Spec.RenewTime = &now
		if err := s.Client.Update(ctx, lease); err != nil {
			return nil, fmt.Errorf("acquire placement Lease: %w", err)
		}
	}
	return func() {
		current := &coordinationv1.Lease{}
		if err := s.Client.Get(context.Background(), key, current); err == nil && current.Spec.HolderIdentity != nil && *current.Spec.HolderIdentity == holder {
			empty := ""
			current.Spec.HolderIdentity = &empty
			_ = s.Client.Update(context.Background(), current)
		}
	}, nil
}

func int32Ptr(v int32) *int32 { return &v }

func DefaultHolder() string {
	host, _ := os.Hostname()
	return strings.TrimSpace(host) + "-" + strconv.Itoa(os.Getpid())
}
