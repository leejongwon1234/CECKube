package v1alpha1

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	ManagedLabel        = "rtacc.io/managed"
	RTTCUIDLabel        = "rtacc.io/rttc-uid"
	TaskNameLabel       = "rtacc.io/task-name"
	RuntimeIDLabel      = "rtacc.io/runtime-id"
	SpecRevisionLabel   = "rtacc.io/spec-revision"
	CoreAnnotation      = "rtacc.io/core-id"
	PriorityAnnotation  = "rtacc.io/fifo-priority"
	NodeEpochAnnotation = "rtacc.io/node-state-epoch"
	PeriodAnnotation    = "rtacc.io/period-us"
	WCETAnnotation      = "rtacc.io/wcet-us"
	DeadlineAnnotation  = "rtacc.io/deadline-us"
	InterestResource    = "scheduling.rtacc.io/core"
)

// TaskTiming is intrinsic user input. All values are integer microseconds.
// +kubebuilder:validation:XValidation:rule="self.periodUs == oldSelf.periodUs",message="periodUs is immutable for an existing task"
// +kubebuilder:validation:XValidation:rule="self.deadlineUs == oldSelf.deadlineUs",message="deadlineUs is immutable for an existing task"
// +kubebuilder:validation:XValidation:rule="self.periodUs % 1000 == 0",message="periodUs must be a whole millisecond for the current daemon ABI"
type TaskTiming struct {
	// +kubebuilder:validation:Minimum=1
	PeriodUs int64 `json:"periodUs"`
	// WCET is the suspension-oblivious worst-case job span, including simulated GPU sleeps.
	// +kubebuilder:validation:Minimum=1
	WCETUs int64 `json:"wcetUs"`
	// V1 supports implicit deadlines only.
	// +kubebuilder:validation:Minimum=1
	DeadlineUs int64 `json:"deadlineUs"`
}

// RealtimeTaskSpec describes one task without framework-derived placement or phase fields.
type RealtimeTaskSpec struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Name  string `json:"name"`
	Image string `json:"image"`
	// +optional
	// +kubebuilder:validation:Enum=Always;IfNotPresent;Never
	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`
	// +optional
	Command []string `json:"command,omitempty"`
	// +optional
	Args   []string   `json:"args,omitempty"`
	Timing TaskTiming `json:"timing"`
	// +optional
	Predecessors []string `json:"predecessors,omitempty"`
}

// TaskRuntimeSpec contains common functional launch configuration, not timing placement.
type TaskRuntimeSpec struct {
	// +optional
	EnvConfigMap string `json:"envConfigMap,omitempty"`
	// +optional
	ConfigPVC string `json:"configPVC,omitempty"`
	// +optional
	SharedMemoryPVC string `json:"sharedMemoryPVC,omitempty"`
}

type RealtimeTaskChainSpec struct {
	// +kubebuilder:validation:Enum=fifo
	// +kubebuilder:default=fifo
	SchedulerPolicy string `json:"schedulerPolicy,omitempty"`
	// +kubebuilder:validation:Enum=Recreate
	// +kubebuilder:default=Recreate
	UpdateStrategy appsv1.DeploymentStrategyType `json:"updateStrategy,omitempty"`
	// +optional
	Runtime TaskRuntimeSpec `json:"runtime,omitempty"`
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +listType=map
	// +listMapKey=name
	Tasks []RealtimeTaskSpec `json:"tasks"`
}

type RealtimeTaskChainStatus struct {
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=rttc
// +kubebuilder:validation:XValidation:rule="self.spec.tasks.all(t, t.timing.deadlineUs == t.timing.periodUs)",message="V1 requires implicit deadlines (deadlineUs == periodUs)"
type RealtimeTaskChain struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              RealtimeTaskChainSpec   `json:"spec"`
	Status            RealtimeTaskChainStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true
type RealtimeTaskChainList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RealtimeTaskChain `json:"items"`
}

func init() { SchemeBuilder.Register(&RealtimeTaskChain{}, &RealtimeTaskChainList{}) }
