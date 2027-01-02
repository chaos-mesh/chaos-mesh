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

package controllers

import (
	"context"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

// unit tests
func Test_getTaskNameFromGeneratedName(t *testing.T) {
	for _, tt := range []struct {
		generated string
		want      string
	}{
		{"name-1", "name"},
		{"name-1-2", "name-1"},
		{"name", "name"},
	} {
		t.Run(tt.generated, func(t *testing.T) {
			if got := getTaskNameFromGeneratedName(tt.generated); got != tt.want {
				t.Errorf("getTaskNameFromGeneratedName(%q) = %q, want %q", tt.generated, got, tt.want)
			}
		})
	}
}

func TestMissingChildTemplates(t *testing.T) {
	g := NewWithT(t)
	legacy := v1alpha1.WorkflowNode{ObjectMeta: metav1.ObjectMeta{Name: "verify-suffix"}}
	named := v1alpha1.WorkflowNode{
		ObjectMeta: metav1.ObjectMeta{Name: "shortened-suffix"},
		Spec:       v1alpha1.WorkflowNodeSpec{TemplateName: "cleanup"},
	}
	desired := []string{"verify", "cleanup", "verify"}
	missing, stale := missingChildTemplates(desired, []v1alpha1.WorkflowNode{legacy, named})
	g.Expect(missing).To(Equal([]string{"verify"}))
	g.Expect(stale).To(BeEmpty())
	missing, stale = missingChildTemplates(desired, []v1alpha1.WorkflowNode{legacy, named, legacy})
	g.Expect(missing).To(BeEmpty())
	g.Expect(stale).To(BeEmpty())
	_, stale = missingChildTemplates([]string{"verify"}, []v1alpha1.WorkflowNode{legacy, named, legacy})
	g.Expect(stale).To(Equal([]v1alpha1.WorkflowNode{named, legacy}))
}

// integration tests
var _ = Describe("Workflow", func() {
	Context("with one parallel node", func() {
		Context("with one simple parallel node", func() {

			It("should spawn all the children at the same time", func() {
				ns := newWorkflowNamespace()
				By("create simple workflow")
				ctx := context.TODO()
				network, pod, stress := chaosTemplates(ns)
				entry := v1alpha1.Template{
					Name:     "parallel",
					Type:     v1alpha1.TypeParallel,
					Children: []string{network.Name, pod.Name, stress.Name},
				}
				simpleParallelWorkflow := v1alpha1.Workflow{
					Name:      "simple-parallel",
					Namespace: ns,
					Spec: v1alpha1.WorkflowSpec{
						Entry:     entry.Name,
						Templates: []v1alpha1.Template{entry, network, pod, stress},
					},
				}
				Expect(kubeClient.Create(ctx, &simpleParallelWorkflow)).To(Succeed())

				By("assert that all resource has been created")

				By("assert that 1 entry node and 3 chaos nodes created")
				Eventually(func() int {
					workflowNodeList := v1alpha1.WorkflowNodeList{}
					Expect(kubeClient.List(ctx, &workflowNodeList, &client.ListOptions{Namespace: ns})).To(Succeed())
					return len(workflowNodeList.Items)
				}, 10*time.Second, time.Second).Should(Equal(4))

				By("assert that network chaos has been created")
				Eventually(func() bool {
					chaosList := v1alpha1.NetworkChaosList{}
					Expect(kubeClient.List(ctx, &chaosList, &client.ListOptions{Namespace: ns})).To(Succeed())
					if len(chaosList.Items) != 1 {
						return false
					}
					return strings.HasPrefix(chaosList.Items[0].Name, "network-chaos")
				}, 10*time.Second, time.Second).Should(BeTrue())

				By("assert that pod chaos has been created")
				Eventually(func() bool {
					chaosList := v1alpha1.PodChaosList{}
					Expect(kubeClient.List(ctx, &chaosList, &client.ListOptions{Namespace: ns})).To(Succeed())
					if len(chaosList.Items) != 1 {
						return false
					}
					return strings.HasPrefix(chaosList.Items[0].Name, "pod-chaos")
				}, 10*time.Second, time.Second).Should(BeTrue())

				By("assert that stress chaos has been created")
				Eventually(func() bool {
					chaosList := v1alpha1.StressChaosList{}
					Expect(kubeClient.List(ctx, &chaosList, &client.ListOptions{Namespace: ns})).To(Succeed())
					if len(chaosList.Items) != 1 {
						return false
					}
					return strings.HasPrefix(chaosList.Items[0].Name, "stress-chaos")
				}, 10*time.Second, time.Second).Should(BeTrue())
			})
		})
	})
})
