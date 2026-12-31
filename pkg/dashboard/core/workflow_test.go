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

package core

import (
	"reflect"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func Test_convertWorkflow(t *testing.T) {
	base := v1alpha1.Workflow{
		ObjectMeta: metav1.ObjectMeta{Namespace: "fake-namespace", Name: "fake-workflow-0"},
		Spec:       v1alpha1.WorkflowSpec{Entry: "an-entry"},
	}
	scheduled := v1alpha1.WorkflowCondition{Type: v1alpha1.WorkflowConditionScheduled, Status: corev1.ConditionTrue}
	accomplished := v1alpha1.WorkflowCondition{Type: v1alpha1.WorkflowConditionAccomplished, Status: corev1.ConditionTrue}
	tests := []struct {
		name       string
		conditions []v1alpha1.WorkflowCondition
		uid        types.UID
		want       WorkflowStatus
	}{
		{name: "simple workflow", want: WorkflowUnknown},
		{
			name:       "running workflow",
			conditions: []v1alpha1.WorkflowCondition{scheduled},
			want:       WorkflowRunning,
		},
		{
			name:       "succeed workflow",
			conditions: []v1alpha1.WorkflowCondition{scheduled, accomplished},
			uid:        "uid-of-workflow",
			want:       WorkflowSucceed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflow := base
			workflow.UID = tt.uid
			workflow.Status.Conditions = tt.conditions
			want := WorkflowMeta{
				Namespace: base.Namespace,
				Name:      base.Name,
				Entry:     base.Spec.Entry,
				UID:       string(tt.uid),
				Status:    tt.want,
			}
			if got := convertWorkflow(workflow); !reflect.DeepEqual(got, want) {
				t.Errorf("convertWorkflow() = %v, want %v", got, want)
			}
		})
	}
}

func Test_convertWorkflowDetail(t *testing.T) {
	type args struct {
		kubeWorkflow v1alpha1.Workflow
		kubeNodes    []v1alpha1.WorkflowNode
	}
	tests := []struct {
		name    string
		args    args
		want    WorkflowDetail
		wantErr bool
	}{
		{
			name: "simple workflow detail with no nodes",
			args: args{
				kubeWorkflow: v1alpha1.Workflow{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "another-namespace",
						Name:      "another-fake-workflow",
					},
					Spec: v1alpha1.WorkflowSpec{
						Entry:     "another-entry",
						Templates: nil,
					},
					Status: v1alpha1.WorkflowStatus{},
				},
				kubeNodes: nil,
			},
			want: WorkflowDetail{
				WorkflowMeta: WorkflowMeta{
					Namespace: "another-namespace",
					Name:      "another-fake-workflow",
					Entry:     "another-entry",
					Status:    WorkflowUnknown,
				},
				Topology: Topology{
					Nodes: []Node{},
				},
				KubeObject: KubeObjectDesc{
					Meta: KubeObjectMeta{
						Name:      "another-fake-workflow",
						Namespace: "another-namespace",
					},
					Spec: v1alpha1.WorkflowSpec{
						Entry: "another-entry",
					},
				},
			},
		},
		{
			name: "unsupported node type returns error",
			args: args{
				kubeWorkflow: v1alpha1.Workflow{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "fake-namespace",
						Name:      "fake-workflow",
					},
					Spec: v1alpha1.WorkflowSpec{
						Entry: "entry",
					},
					Status: v1alpha1.WorkflowStatus{},
				},
				kubeNodes: []v1alpha1.WorkflowNode{
					{
						Name:      "node-with-bad-type",
						Namespace: "fake-namespace",
						Spec: v1alpha1.WorkflowNodeSpec{
							TemplateName: "bad-template",
							WorkflowName: "fake-workflow",
							Type:         v1alpha1.TemplateType("UnknownType"),
						},
					},
				},
			},
			wantErr: true,
		},
		{
			name: "status check node converts successfully",
			args: args{
				kubeWorkflow: v1alpha1.Workflow{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "fake-namespace",
						Name:      "workflow-with-status-check",
					},
					Spec: v1alpha1.WorkflowSpec{
						Entry: "entry",
					},
					Status: v1alpha1.WorkflowStatus{},
				},
				kubeNodes: []v1alpha1.WorkflowNode{
					{
						Name:      "status-check-node-0",
						Namespace: "fake-namespace",
						Spec: v1alpha1.WorkflowNodeSpec{
							TemplateName: "check-health",
							WorkflowName: "workflow-with-status-check",
							Type:         v1alpha1.TypeStatusCheck,
						},
						Status: v1alpha1.WorkflowNodeStatus{},
					},
				},
			},
			want: WorkflowDetail{
				WorkflowMeta: WorkflowMeta{
					Namespace: "fake-namespace",
					Name:      "workflow-with-status-check",
					Entry:     "entry",
					Status:    WorkflowUnknown,
				},
				Topology: Topology{
					Nodes: []Node{
						{
							Name:     "status-check-node-0",
							Type:     StatusCheckNode,
							State:    NodeRunning,
							Template: "check-health",
						},
					},
				},
				KubeObject: KubeObjectDesc{
					Meta: KubeObjectMeta{
						Name:      "workflow-with-status-check",
						Namespace: "fake-namespace",
					},
					Spec: v1alpha1.WorkflowSpec{
						Entry: "entry",
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := convertWorkflowDetail(tt.args.kubeWorkflow, tt.args.kubeNodes)
			if (err != nil) != tt.wantErr {
				t.Errorf("convertWorkflowDetail() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("convertWorkflowDetail() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_convertWorkflowNode(t *testing.T) {
	type args struct {
		kubeWorkflowNode v1alpha1.WorkflowNode
	}
	tests := []struct {
		name    string
		args    args
		want    Node
		wantErr bool
	}{
		{
			name: "simple node",
			args: args{kubeWorkflowNode: v1alpha1.WorkflowNode{
				TypeMeta: metav1.TypeMeta{},
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "fake-namespace",
					Name:      "fake-node-0",
				},
				Spec: v1alpha1.WorkflowNodeSpec{
					WorkflowName: "fake-workflow-0",
					TemplateName: "fake-template-0",
					Type:         v1alpha1.TypeJVMChaos,
				},
				Status: v1alpha1.WorkflowNodeStatus{},
			}},
			want: Node{
				Name:     "fake-node-0",
				Type:     ChaosNode,
				Serial:   nil,
				Parallel: nil,
				Template: "fake-template-0",
				State:    NodeRunning,
			},
		}, {
			name: "serial node",
			args: args{
				kubeWorkflowNode: v1alpha1.WorkflowNode{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "fake-namespace",
						Name:      "fake-serial-node-0",
					},
					Spec: v1alpha1.WorkflowNodeSpec{
						TemplateName: "fake-serial-node",
						WorkflowName: "fake-workflow-0",
						Type:         v1alpha1.TypeSerial,
						Children:     []string{"child-0", "child-1"},
					},
					Status: v1alpha1.WorkflowNodeStatus{},
				},
			},
			want: Node{
				Name: "fake-serial-node-0",
				Type: SerialNode,
				Serial: []NodeNameWithTemplate{
					{Name: "", Template: "child-0"},
					{Name: "", Template: "child-1"},
				},
				Parallel: nil,
				Template: "fake-serial-node",
				State:    NodeRunning,
			},
		},
		{
			name: "parallel node",
			args: args{
				kubeWorkflowNode: v1alpha1.WorkflowNode{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "fake-namespace",
						Name:      "parallel-node-0",
					},
					Spec: v1alpha1.WorkflowNodeSpec{
						TemplateName: "parallel-node",
						WorkflowName: "another-fake-workflow",
						Type:         v1alpha1.TypeParallel,
						Children:     []string{"child-1", "child-0"},
					},
					Status: v1alpha1.WorkflowNodeStatus{},
				},
			},
			want: Node{
				Name:   "parallel-node-0",
				Type:   ParallelNode,
				Serial: nil,
				Parallel: []NodeNameWithTemplate{
					{Name: "", Template: "child-1"},
					{Name: "", Template: "child-0"},
				},
				Template: "parallel-node",
				State:    NodeRunning,
			},
		},
		{
			name: "some chaos",
			args: args{
				kubeWorkflowNode: v1alpha1.WorkflowNode{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "fake-namespace",
						Name:      "io-chaos-0",
					},
					Spec: v1alpha1.WorkflowNodeSpec{
						TemplateName: "io-chaos",
						WorkflowName: "another-workflow-0",
						Type:         v1alpha1.TypeIOChaos,
					},
					Status: v1alpha1.WorkflowNodeStatus{},
				},
			},
			want: Node{
				Name:     "io-chaos-0",
				Type:     ChaosNode,
				Serial:   nil,
				Parallel: nil,
				Template: "io-chaos",
				State:    NodeRunning,
			},
		},
		{
			name: "accomplished node",
			args: args{
				kubeWorkflowNode: v1alpha1.WorkflowNode{
					TypeMeta: metav1.TypeMeta{},
					ObjectMeta: metav1.ObjectMeta{
						Namespace: "fake-namespace",
						Name:      "the-entry-0",
						UID:       "uid-of-workflow-node",
					},
					Spec: v1alpha1.WorkflowNodeSpec{
						TemplateName: "the-entry",
						WorkflowName: "fake-workflow-0",
						Type:         v1alpha1.TypeSerial,
						Children:     []string{"unimportant-task-0"},
					},
					Status: v1alpha1.WorkflowNodeStatus{
						Conditions: []v1alpha1.WorkflowNodeCondition{
							{
								Type:   v1alpha1.ConditionAccomplished,
								Status: corev1.ConditionTrue,
								Reason: "unit test mocked true",
							},
						},
					},
				},
			},
			want: Node{
				Name:  "the-entry-0",
				UID:   "uid-of-workflow-node",
				Type:  SerialNode,
				State: NodeSucceed,
				Serial: []NodeNameWithTemplate{
					{Name: "", Template: "unimportant-task-0"},
				},
				Parallel: nil,
				Template: "the-entry",
			},
		},
		{
			name: "deadline exceed node",
			args: args{kubeWorkflowNode: v1alpha1.WorkflowNode{
				TypeMeta: metav1.TypeMeta{},
				ObjectMeta: metav1.ObjectMeta{
					Namespace: "fake-namespace",
					Name:      "deadline-exceed-node-0",
				},
				Spec: v1alpha1.WorkflowNodeSpec{
					TemplateName: "deadline-exceed-node",
					WorkflowName: "some-workflow",
					Type:         v1alpha1.TypePodChaos,
				},
				Status: v1alpha1.WorkflowNodeStatus{
					Conditions: []v1alpha1.WorkflowNodeCondition{
						{
							Type:   v1alpha1.ConditionDeadlineExceed,
							Status: corev1.ConditionTrue,
							Reason: "unit test mocked true",
						},
					},
				},
			}},
			want: Node{
				Name:     "deadline-exceed-node-0",
				Type:     ChaosNode,
				State:    NodeSucceed,
				Serial:   nil,
				Parallel: nil,
				Template: "deadline-exceed-node",
			},
		},
		{
			name: "task node",
			args: args{
				kubeWorkflowNode: v1alpha1.WorkflowNode{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "mocking-task-node-0",
						Namespace: "mocked-namespace",
					},
					Spec: v1alpha1.WorkflowNodeSpec{
						TemplateName: "mocking-task-node",
						WorkflowName: "fake-workflow-0",
						Type:         v1alpha1.TypeTask,
						ConditionalBranches: []v1alpha1.ConditionalBranch{
							{
								Target:     "one-node",
								Expression: "exitCode == 0",
							},
							{
								Target:     "another-node",
								Expression: "exitCode != 0",
							},
						},
					},
					Status: v1alpha1.WorkflowNodeStatus{
						ActiveChildren: []corev1.LocalObjectReference{
							{
								Name: "another-node-0",
							},
						},
					},
				},
			},
			want: Node{
				Name:  "mocking-task-node-0",
				Type:  TaskNode,
				State: NodeRunning,
				ConditionalBranches: []ConditionalBranch{
					{
						Template:   "one-node",
						Name:       "",
						Expression: "exitCode == 0",
					},
					{
						Template:   "another-node",
						Name:       "another-node-0",
						Expression: "exitCode != 0",
					},
				},
				Template: "mocking-task-node",
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := convertWorkflowNode(tt.args.kubeWorkflowNode, nil)
			if (err != nil) != tt.wantErr {
				t.Errorf("convertWorkflowNode() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("convertWorkflowNode() got = %v, want %v", got, tt.want)
			}
		})
	}
}

var _ = Describe("Workflow topology", func() {
	// Kubernetes keeps 58 characters before appending the generated suffix.
	// The remaining hyphen belongs to the template, not the suffix.
	template := "check-" + strings.Repeat("a", 52)
	name := template + "bcdfg"

	DescribeTable("matches truncated generated names using the child's template",
		func(kind v1alpha1.TemplateType) {
			parent := v1alpha1.WorkflowNode{
				Name:   "parent",
				Spec:   v1alpha1.WorkflowNodeSpec{Type: kind},
				Status: v1alpha1.WorkflowNodeStatus{ActiveChildren: []corev1.LocalObjectReference{{Name: name}}},
			}
			if kind == v1alpha1.TypeParallel {
				parent.Spec.Children = []string{"check", template}
			} else {
				parent.Spec.ConditionalBranches = []v1alpha1.ConditionalBranch{
					{Target: "check", Expression: "exitCode == 0"},
					{Target: template, Expression: "exitCode != 0"},
				}
			}
			child := v1alpha1.WorkflowNode{
				Name: name,
				Spec: v1alpha1.WorkflowNodeSpec{Type: v1alpha1.TypeSuspend, TemplateName: template},
			}

			detail, err := convertWorkflowDetail(v1alpha1.Workflow{}, []v1alpha1.WorkflowNode{parent, child})
			Expect(err).NotTo(HaveOccurred())
			node := detail.Topology.Nodes[0]
			if kind == v1alpha1.TypeParallel {
				Expect(node.Parallel).To(Equal([]NodeNameWithTemplate{{Template: "check"}, {Template: template, Name: name}}))
			} else {
				Expect(node.ConditionalBranches).To(Equal([]ConditionalBranch{
					{Template: "check", Expression: "exitCode == 0"},
					{Template: template, Expression: "exitCode != 0", Name: name},
				}))
			}
		},
		Entry("parallel children", v1alpha1.TypeParallel),
		Entry("conditional branches", v1alpha1.TypeTask),
	)
})

func Test_composeTaskAndNodes(t *testing.T) {
	children := []string{"node-0", "node-1", "node-0", "node-2", "node-3"}
	nodes := []string{"node-0-instance", "node-1-instance", "node-0-another_instance"}
	want := []NodeNameWithTemplate{
		{Name: "node-0-instance", Template: "node-0"},
		{Name: "node-1-instance", Template: "node-1"},
		{Name: "node-0-another_instance", Template: "node-0"},
		{Template: "node-2"},
		{Template: "node-3"},
	}
	if got := composeSerialTaskAndNodes(children, nodes, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("composeSerialTaskAndNodes() = %v, want %v", got, want)
	}
}

func Test_composeParallelTaskAndNodes(t *testing.T) {
	children := []string{"node-a", "node-b", "node-a", "node-c", "node-d"}
	nodes := []string{"node-a-instance", "node-a-another_instance", "node-d-instance"}
	want := []NodeNameWithTemplate{
		{Name: "node-a-instance", Template: "node-a"},
		{Template: "node-b"},
		{Name: "node-a-another_instance", Template: "node-a"},
		{Template: "node-c"},
		{Name: "node-d-instance", Template: "node-d"},
	}
	if got := composeParallelTaskAndNodes(children, nodes, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("composeParallelTaskAndNodes() = %v, want %v", got, want)
	}
}

func Test_composeTaskConditionalBranches(t *testing.T) {
	branches := []v1alpha1.ConditionalBranch{
		{Target: "template-a", Expression: "exitCode == 0"},
		{Target: "template-b", Expression: "exitCode == 1"},
		{Target: "template-c", Expression: "exitCode == 2"},
	}
	tests := []struct {
		name      string
		nodes     []string
		wantNames [3]string
	}{
		{
			name:      "all branches selected",
			nodes:     []string{"template-a-0", "template-b-0", "template-c-0"},
			wantNames: [3]string{"template-a-0", "template-b-0", "template-c-0"},
		},
		{name: "no branches selected", nodes: []string{}},
		{
			name:      "one branch selected",
			nodes:     []string{"template-a-0"},
			wantNames: [3]string{"template-a-0", "", ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := []ConditionalBranch{
				{Name: tt.wantNames[0], Template: "template-a", Expression: "exitCode == 0"},
				{Name: tt.wantNames[1], Template: "template-b", Expression: "exitCode == 1"},
				{Name: tt.wantNames[2], Template: "template-c", Expression: "exitCode == 2"},
			}
			if got := composeTaskConditionalBranches(branches, tt.nodes, nil); !reflect.DeepEqual(got, want) {
				t.Errorf("composeTaskConditionalBranches() = %v, want %v", got, want)
			}
		})
	}
}
