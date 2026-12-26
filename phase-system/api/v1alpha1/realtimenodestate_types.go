package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

type RealtimeNodeStateSpec struct {
	NodeName string `json:"nodeName"`
	// Candidate logical CPUs are framework policy, not application input.
	// +kubebuilder:validation:MinItems=1
	CandidateCPUs []int32 `json:"candidateCPUs"`
}

type AssignmentState string

const (
	AssignmentReserved AssignmentState = "Reserved"
	AssignmentBound    AssignmentState = "Bound"
)

type RealtimeTaskAssignment struct {
	RuntimeID        string          `json:"runtimeID"`
	Namespace        string          `json:"namespace"`
	RTTCUID          string          `json:"rttcUID"`
	TaskName         string          `json:"taskName"`
	SpecRevision     string          `json:"specRevision"`
	PeriodUs         int64           `json:"periodUs"`
	WCETUs           int64           `json:"wcetUs"`
	DeadlineUs       int64           `json:"deadlineUs"`
	FIFOPriority     int32           `json:"fifoPriority"`
	AnalyticalWCRTUs int64           `json:"analyticalWcrtUs"`
	State            AssignmentState `json:"state"`
	// +optional
	BoundPodName string `json:"boundPodName,omitempty"`
	// +optional
	BoundPodUID string `json:"boundPodUID,omitempty"`
}

type RealtimeCoreState struct {
	LogicalCPU int32 `json:"logicalCPU"`
	// +optional
	// +listType=map
	// +listMapKey=runtimeID
	Tasks []RealtimeTaskAssignment `json:"tasks,omitempty"`
}

type RealtimeNodeStateStatus struct {
	AnalysisEpoch int64 `json:"analysisEpoch,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=logicalCPU
	Cores []RealtimeCoreState `json:"cores,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=rtns
type RealtimeNodeState struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              RealtimeNodeStateSpec   `json:"spec"`
	Status            RealtimeNodeStateStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true
type RealtimeNodeStateList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RealtimeNodeState `json:"items"`
}

func init() { SchemeBuilder.Register(&RealtimeNodeState{}, &RealtimeNodeStateList{}) }
