// Copyright 2021 Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +kubebuilder:object:root=true
// +kubebuilder:printcolumn:name="action",type=string,JSONPath=`.spec.action`
// +kubebuilder:printcolumn:name="duration",type=string,JSONPath=`.spec.duration`
// +chaos-mesh:experiment
// +genclient

// BlockChaos is the Schema for the blockchaos API
type BlockChaos struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   BlockChaosSpec   `json:"spec"`
	Status BlockChaosStatus `json:"status,omitempty"`
}

type BlockChaosAction string

const (
	BlockDelay    BlockChaosAction = "delay"
	BlockThrottle BlockChaosAction = "throttle"
)

// BlockChaosSpec is the content of the specification for a BlockChaos
// +kubebuilder:validation:XValidation:rule="self.action != 'delay' || has(self.delay)",message="delay should be set on delay action"
// +kubebuilder:validation:XValidation:rule="self.action != 'throttle' || has(self.throttle)",message="throttle should be set on throttle action"
type BlockChaosSpec struct {
	// Action defines the specific block chaos action.
	// Supported actions: delay, throttle
	// +kubebuilder:validation:Enum=delay;throttle
	Action BlockChaosAction `json:"action"`

	// Delay defines the delay distribution.
	// +optional
	Delay *BlockDelaySpec `json:"delay,omitempty"`

	// Throttle defines cgroup v2 io.max block I/O throttling limits.
	// +optional
	Throttle *BlockThrottleSpec `json:"throttle,omitempty"`

	ContainerNodeVolumePathSelector `json:",inline"`

	// Duration represents the duration of the chaos action.
	// +optional
	Duration *string `json:"duration,omitempty" webhook:"Duration"`

	// RemoteCluster represents the remote cluster where the chaos will be deployed
	// +optional
	RemoteCluster string `json:"remoteCluster,omitempty"`
}

// BlockDelaySpec describes the block delay specification
type BlockDelaySpec struct {
	// Latency defines the latency of every io request.
	Latency string `json:"latency,omitempty" webhook:"Duration"`

	// +optional
	Correlation string `json:"correlation,omitempty" default:"0" webhook:"FloatStr"`

	// +optional
	Jitter string `json:"jitter,omitempty" default:"0ms" webhook:"Duration"`
}

// BlockThrottleSpec describes cgroup v2 io.max block I/O throttling limits.
// At least one of ReadBytesPerSecond, WriteBytesPerSecond, ReadIOPS, or WriteIOPS must be set.
// +kubebuilder:validation:MinProperties=1
type BlockThrottleSpec struct {
	// ReadBytesPerSecond limits read bandwidth in bytes per second (cgroup v2 io.max rbps).
	// Accepts byte-size strings without spaces such as "10MB", "10MiB", or "1048576".
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	ReadBytesPerSecond string `json:"readBytesPerSecond,omitempty"`

	// WriteBytesPerSecond limits write bandwidth in bytes per second (cgroup v2 io.max wbps).
	// Accepts byte-size strings without spaces such as "10MB", "10MiB", or "1048576".
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	WriteBytesPerSecond string `json:"writeBytesPerSecond,omitempty"`

	// ReadIOPS limits read I/O operations per second (cgroup v2 io.max riops).
	// +optional
	// +kubebuilder:validation:Minimum=1
	ReadIOPS *uint64 `json:"readIOPS,omitempty"`

	// WriteIOPS limits write I/O operations per second (cgroup v2 io.max wiops).
	// +optional
	// +kubebuilder:validation:Minimum=1
	WriteIOPS *uint64 `json:"writeIOPS,omitempty"`
}

// ContainerNodeVolumePathSelector is the selector to select a node and a PV on it
type ContainerNodeVolumePathSelector struct {
	ContainerSelector `json:",inline"`

	VolumeName string `json:"volumeName"`
}

// BlockThrottleState stores immutable target metadata for an active block throttle injection.
type BlockThrottleState struct {
	// ContainerID is the runtime container ID that was throttled at apply time.
	ContainerID string `json:"containerId"`

	// Device is the resolved whole-disk major:minor identifier (e.g. "259:0").
	Device string `json:"device"`

	// OriginalRule is the pre-existing cgroup v2 io.max rule for Device before Chaos Mesh injection.
	// +optional
	OriginalRule string `json:"originalRule,omitempty"`
}

// BlockChaosCustomStatus holds BlockChaos-specific custom status fields persisted by records.Reconciler.
type BlockChaosCustomStatus struct {
	// InjectionIds always specifies the number of injected chaos action
	// +optional
	InjectionIds map[string]int `json:"ids,omitempty"`

	// ThrottleStates stores immutable target metadata for active block throttle injections.
	// +optional
	ThrottleStates map[string]BlockThrottleState `json:"throttleStates,omitempty"`
}

// BlockChaosStatus represents the status of a BlockChaos
type BlockChaosStatus struct {
	ChaosStatus            `json:",inline"`
	BlockChaosCustomStatus `json:",inline"`
}

func (obj *BlockChaos) GetSelectorSpecs() map[string]any {
	return map[string]any{
		".": &obj.Spec.ContainerNodeVolumePathSelector,
	}
}

func (obj *BlockChaos) GetCustomStatus() any {
	return &obj.Status.BlockChaosCustomStatus
}
