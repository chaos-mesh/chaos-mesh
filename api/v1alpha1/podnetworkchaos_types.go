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

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// EDIT THIS FILE!  THIS IS SCAFFOLDING FOR YOU TO OWN!
// NOTE: json tags are required.  Any new fields you add must have json tags for the fields to be serialized.

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +chaos-mesh:base
// +chaos-mesh:webhook:enableUpdate
// +genclient

// PodNetworkChaos is the Schema for the PodNetworkChaos API
type PodNetworkChaos struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// Spec defines the behavior of a pod chaos experiment
	Spec PodNetworkChaosSpec `json:"spec"`

	// +optional
	// Most recently observed status of the chaos experiment about pods
	Status PodNetworkChaosStatus `json:"status,omitempty"`
}

// PodNetworkChaosSpec defines the desired state of PodNetworkChaos
type PodNetworkChaosSpec struct {
	// The ipset on the pod
	// +optional
	IPSets []RawIPSet `json:"ipsets,omitempty"`

	// The iptables rules on the pod
	// +optional
	Iptables []RawIptables `json:"iptables,omitempty"`

	// The tc rules on the pod
	// +optional
	TrafficControls []RawTrafficControl `json:"tcs,omitempty"`
}

// IPSetType represents the type of IP set
type IPSetType string

const (
	SetIPSet       IPSetType = "list:set"
	NetPortIPSet   IPSetType = "hash:net,port"
	NetIPSet       IPSetType = "hash:net"
	NetPortIPSetV6 IPSetType = "hash:net,port6"
	NetIPSetV6     IPSetType = "hash:net6"
)

// RawIPSet represents an ipset on specific pod
type RawIPSet struct {
	// The name of ipset
	Name string `json:"name"`

	IPSetType IPSetType `json:"ipsetType"`

	// The contents of ipset.
	// Only available when IPSetType is NetIPSet or NetIPSetV6.
	// +optional
	Cidrs []string `json:"cidrs,omitempty"`

	// The contents of ipset.
	// Only available when IPSetType is NetPortIPSet or NetPortIPSetV6.
	// +optional
	CidrAndPorts []CidrAndPort `json:"cidrAndPorts,omitempty"`

	// The contents of ipset.
	// Only available when IPSetType is SetIPSet.
	// +optional
	SetNames []string `json:"setNames,omitempty"`

	// The name and namespace of the source network chaos
	RawRuleSource `json:",inline"`
}

// CidrAndPort represents CIDR and port pair
type CidrAndPort struct {
	Cidr string `json:"cidr"`

	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port uint16 `json:"port"`
}

// ChainDirection represents the direction of chain
type ChainDirection string

const (
	// Input means this chain is linked with INPUT chain
	Input ChainDirection = "input"

	// Output means this chain is linked with OUTPUT chain
	Output ChainDirection = "output"
)

// IPVersion identifies the IPv4 or IPv6 address family.
type IPVersion string

const (
	// IPv4 means this chain is a ipv4 chain
	IPv4 IPVersion = "ipv4"

	// IPv6 means this chain is a ipv6 chain
	IPv6 IPVersion = "ipv6"
)

// RawIptables represents the iptables rules on specific pod
type RawIptables struct {
	// The name of iptables chain
	Name string `json:"name"`

	// The name of related ipset
	// +optional
	// +nullable
	IPSets []string `json:"ipsets,omitempty"`

	// The block direction of this iptables rule
	Direction ChainDirection `json:"direction"`

	// PartitionBehavior defines whether matching packets are dropped or rejected.
	// Reject resets TCP connections and rejects remaining traffic with the
	// platform-default response. An empty value preserves the legacy drop behavior.
	// +optional
	// +kubebuilder:validation:Enum=drop;reject
	PartitionBehavior NetworkChaosPartitionBehavior `json:"partitionBehavior,omitempty"`

	// Device represents the network device to be affected.
	// +optional
	Device string `json:"device,omitempty"`

	// IPVersion is the address family of the iptables chain.
	// +optional
	// +kubebuilder:validation:Enum=ipv4;ipv6
	IPVersion IPVersion `json:"ipVersion,omitempty"`

	// Optional allows skipping the rule when the firewall table for its IP version is unavailable.
	// +optional
	Optional bool `json:"optional,omitempty"`

	// Protocol represents the transport protocol matched by SourcePorts and
	// DestinationPorts. Ports can only be matched when a protocol is set.
	// +optional
	// +kubebuilder:validation:Enum=tcp;udp
	Protocol string `json:"protocol,omitempty"`

	// SourcePorts restricts this rule to packets whose source port is in
	// this list. Each port must be between 1 and 65535.
	// +optional
	SourcePorts []uint16 `json:"sourcePorts,omitempty"`

	// DestinationPorts restricts this rule to packets whose destination
	// port is in this list. Each port must be between 1 and 65535.
	// +optional
	DestinationPorts []uint16 `json:"destinationPorts,omitempty"`

	RawRuleSource `json:",inline"`
}

// TcType the type of traffic control
type TcType string

const (
	// Netem represents netem traffic control
	Netem TcType = "netem"

	// Bandwidth represents bandwidth shape traffic control
	Bandwidth TcType = "bandwidth"
)

// RawTrafficControl represents the traffic control chaos on specific pod
type RawTrafficControl struct {
	// The type of traffic control
	Type TcType `json:"type"`

	TcParameter `json:",inline"`

	// The name of target IPv4 ipset
	// +optional
	IPSet string `json:"ipset,omitempty"`

	// The name of target IPv6 ipset
	// +optional
	IPSetV6 string `json:"ipsetV6,omitempty"`

	// The name and namespace of the source network chaos
	Source string `json:"source"`

	// Device represents the network device to be affected.
	// +optional
	Device string `json:"device,omitempty"`

	// IPSetOptional allows skipping the IPv4 filter when the IPv4 firewall table is unavailable.
	// +optional
	IPSetOptional bool `json:"ipsetOptional,omitempty"`

	// IPSetV6Optional allows skipping the IPv6 filter when the IPv6 firewall table is unavailable.
	// +optional
	IPSetV6Optional bool `json:"ipsetV6Optional,omitempty"`
}

// TcParameter represents the parameters for a traffic control chaos
type TcParameter struct {
	// Delay represents the detail about delay action
	// +ui:form:when=action=='delay'
	// +optional
	Delay *DelaySpec `json:"delay,omitempty"`

	// Loss represents the detail about loss action
	// +ui:form:when=action=='loss'
	// +optional
	Loss *LossSpec `json:"loss,omitempty"`

	// DuplicateSpec represents the detail about loss action
	// +ui:form:when=action=='duplicate'
	// +optional
	Duplicate *DuplicateSpec `json:"duplicate,omitempty"`

	// Corrupt represents the detail about corrupt action
	// +ui:form:when=action=='corrupt'
	// +optional
	Corrupt *CorruptSpec `json:"corrupt,omitempty"`

	// Bandwidth represents the detail about bandwidth control action
	// +ui:form:when=action=='bandwidth'
	// +optional
	Bandwidth *BandwidthSpec `json:"bandwidth,omitempty"`

	// Rate represents the detail about rate control action
	// +ui:form:ignore
	// +optional
	Rate *RateSpec `json:"rate,omitempty"`
}

// RawRuleSource represents the name and namespace of the source network chaos
type RawRuleSource struct {
	Source string `json:"source"`
}

// PodNetworkChaosStatus defines the observed state of PodNetworkChaos
type PodNetworkChaosStatus struct {
	FailedMessage string `json:"failedMessage,omitempty"`

	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

// +kubebuilder:object:root=true

// PodNetworkChaosList contains a list of PodNetworkChaos
type PodNetworkChaosList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []PodNetworkChaos `json:"items"`
}
