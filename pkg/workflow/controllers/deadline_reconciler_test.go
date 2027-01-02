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

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"k8s.io/utils/pointer"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
)

func TestDeadlineReconcilerCorrectsPrematureDeadline(t *testing.T) {
	for _, tc := range []struct {
		reason     string
		wantStatus corev1.ConditionStatus
		wantReason string
	}{
		{v1alpha1.NodeDeadlineExceed, corev1.ConditionFalse, v1alpha1.NodeDeadlineNotExceed},
		{v1alpha1.ParentNodeDeadlineExceed, corev1.ConditionTrue, v1alpha1.ParentNodeDeadlineExceed},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			g := NewWithT(t)
			ctx := t.Context()
			deadline := metav1.NewTime(time.Now().Add(time.Hour))
			node := &v1alpha1.WorkflowNode{
				ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "pod-chaos"},
				Spec:       v1alpha1.WorkflowNodeSpec{Type: v1alpha1.TypePodChaos, Deadline: &deadline},
			}
			SetCondition(&node.Status, v1alpha1.WorkflowNodeCondition{
				Type: v1alpha1.ConditionDeadlineExceed, Status: corev1.ConditionTrue, Reason: tc.reason,
			})
			kube := workflowUnitClient(t, node)

			// #2120: the deadline condition becomes visible only on the re-read before the status update.
			firstRead := true
			c := interceptor.NewClient(kube, interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil {
						return err
					}
					if firstRead {
						firstRead = false
						obj.(*v1alpha1.WorkflowNode).Status.Conditions = nil
					}
					return nil
				},
			})
			r := NewDeadlineReconciler(c, recorder.NewDebugRecorder(), logr.Discard())
			req := reconcile.Request{NamespacedName: client.ObjectKeyFromObject(node)}
			result, err := r.Reconcile(ctx, req)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(result.RequeueAfter).To(BeNumerically(">", 0))
			g.Expect(kube.Get(ctx, req.NamespacedName, node)).To(Succeed())
			g.Expect(GetCondition(node.Status, v1alpha1.ConditionDeadlineExceed)).To(Equal(&v1alpha1.WorkflowNodeCondition{
				Type: v1alpha1.ConditionDeadlineExceed, Status: tc.wantStatus, Reason: tc.wantReason,
			}))

			// Move the deadline into the past to exercise the next reconciliation without sleeping.
			past := metav1.NewTime(time.Now().Add(-time.Hour))
			node.Spec.Deadline = &past
			g.Expect(kube.Update(ctx, node)).To(Succeed())
			_, err = r.Reconcile(ctx, req)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(kube.Get(ctx, req.NamespacedName, node)).To(Succeed())
			g.Expect(GetCondition(node.Status, v1alpha1.ConditionDeadlineExceed)).To(Equal(&v1alpha1.WorkflowNodeCondition{
				Type: v1alpha1.ConditionDeadlineExceed, Status: corev1.ConditionTrue, Reason: tc.reason,
			}))
		})
	}
}

func waitForWorkflowNode(ctx context.Context, ns, prefix string, timeout time.Duration) client.ObjectKey {
	GinkgoHelper()
	var key client.ObjectKey
	Eventually(func(g Gomega) {
		var nodes v1alpha1.WorkflowNodeList
		g.Expect(kubeClient.List(ctx, &nodes, client.InNamespace(ns))).To(Succeed())
		for _, node := range nodes.Items {
			if strings.HasPrefix(node.Name, prefix) {
				key = client.ObjectKeyFromObject(&node)
				break
			}
		}
		g.Expect(key.Name).NotTo(BeEmpty())
	}, timeout, 200*time.Millisecond).Should(Succeed(), "waiting for node %s in %s", prefix, ns)
	return key
}

func waitForDeadlineExceeded(ctx context.Context, key client.ObjectKey, reason string, timeout time.Duration) *v1alpha1.WorkflowNode {
	GinkgoHelper()
	var node v1alpha1.WorkflowNode
	Eventually(func(g Gomega) {
		g.Expect(kubeClient.Get(ctx, key, &node)).To(Succeed())
		condition := GetCondition(node.Status, v1alpha1.ConditionDeadlineExceed)
		g.Expect(condition).NotTo(BeNil())
		g.Expect(condition.Status).To(Equal(corev1.ConditionTrue))
		g.Expect(condition.Reason).To(Equal(reason))
	}, timeout, 200*time.Millisecond).Should(Succeed(), "waiting for deadline on %s", key)
	return &node
}

// integration tests
var _ = Describe("Workflow", func() {
	Context("with deadline", func() {
		Context("on suspend", func() {
			It("should do nothing except waiting", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				now := time.Now()
				duration := 5 * time.Second
				toleratedJitter := 3 * time.Second

				By("create simple suspend node")
				startTime := metav1.NewTime(now)
				deadline := metav1.NewTime(now.Add(duration))
				node := v1alpha1.WorkflowNode{
					Namespace:    ns,
					GenerateName: "suspend-node-",
					Spec: v1alpha1.WorkflowNodeSpec{
						WorkflowName: "",
						Type:         v1alpha1.TypeSuspend,
						StartTime:    &startTime,
						Deadline:     &deadline,
					},
				}
				Expect(kubeClient.Create(ctx, &node)).To(Succeed())

				// TODO: no other side effects

				By("assert this node is finished")
				Eventually(func() bool {
					updatedNode := v1alpha1.WorkflowNode{}
					Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: node.Name}, &updatedNode)).To(Succeed())
					return ConditionEqualsTo(updatedNode.Status, v1alpha1.ConditionDeadlineExceed, corev1.ConditionTrue)
				}, duration+toleratedJitter, time.Second).Should(BeTrue())

				Eventually(func() bool {
					updatedNode := v1alpha1.WorkflowNode{}
					Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: node.Name}, &updatedNode)).To(Succeed())
					return WorkflowNodeFinished(updatedNode.Status)
				}, toleratedJitter, time.Second).Should(BeTrue())
			})
		})

		Context("on chaos node with chaos", func() {
			It("should delete chaos as soon as deadline exceed", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				now := time.Now()
				duration := 5 * time.Second
				toleratedJitter := 3 * time.Second

				By("create simple chaos node with pod chaos")
				startTime := metav1.NewTime(now)
				deadline := metav1.NewTime(now.Add(duration))
				node := v1alpha1.WorkflowNode{
					Namespace:    ns,
					GenerateName: "chaos-node-with-chaos-",
					Spec: v1alpha1.WorkflowNodeSpec{
						WorkflowName: "",
						Type:         v1alpha1.TypePodChaos,
						StartTime:    &startTime,
						Deadline:     &deadline,
						EmbedChaos: &v1alpha1.EmbedChaos{
							PodChaos: &v1alpha1.PodChaosSpec{
								Selector: v1alpha1.PodSelectorSpec{
									GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
										Namespaces: []string{ns},
										LabelSelectors: map[string]string{
											"app": "not-actually-exist",
										},
									},
								},
								Mode:           v1alpha1.AllMode,
								ContainerNames: nil,
								Action:         v1alpha1.PodKillAction,
							},
						},
					},
				}
				Expect(kubeClient.Create(ctx, &node)).To(Succeed())

				By("assert that pod chaos CR is created")
				Eventually(func(g Gomega) {
					var updatedNode v1alpha1.WorkflowNode
					g.Expect(kubeClient.Get(ctx, client.ObjectKeyFromObject(&node), &updatedNode)).To(Succeed())
					g.Expect(ConditionEqualsTo(updatedNode.Status, v1alpha1.ConditionChaosInjected, corev1.ConditionTrue)).To(BeTrue())
					g.Expect(updatedNode.Status.ChaosResource).NotTo(BeNil())
					var chaos v1alpha1.PodChaos
					key := client.ObjectKey{Namespace: ns, Name: updatedNode.Status.ChaosResource.Name}
					g.Expect(kubeClient.Get(ctx, key, &chaos)).To(Succeed())
					g.Expect(chaos.Name).To(HavePrefix(node.GenerateName))
				}, toleratedJitter, time.Second).Should(Succeed())

				By("assert that pod chaos should be purged")
				Eventually(func() bool {
					podChaosList := v1alpha1.PodChaosList{}
					Expect(kubeClient.List(ctx, &podChaosList, client.InNamespace(ns))).To(Succeed())
					return len(podChaosList.Items) == 0
				}, duration+toleratedJitter, time.Second).Should(BeTrue())
			})
		})

		Context("on chaos node with schedule", func() {
			It("should delete schedule as soon as deadline exceed", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				now := time.Now()
				duration := 5 * time.Second
				toleratedJitter := 3 * time.Second

				By("create simple chaos node with schedule")
				startTime := metav1.NewTime(now)
				deadline := metav1.NewTime(now.Add(duration))
				node := v1alpha1.WorkflowNode{
					Namespace:    ns,
					GenerateName: "chaos-node-schedule-",
					Spec: v1alpha1.WorkflowNodeSpec{
						WorkflowName: "",
						Type:         v1alpha1.TypeSchedule,
						StartTime:    &startTime,
						Deadline:     &deadline,
						Schedule: &v1alpha1.ScheduleSpec{
							Schedule:                "@every 1s",
							StartingDeadlineSeconds: nil,
							ConcurrencyPolicy:       v1alpha1.AllowConcurrent,
							HistoryLimit:            5,
							Type:                    v1alpha1.ScheduleTypePodChaos,
							PodChaos: &v1alpha1.PodChaosSpec{
								Selector: v1alpha1.PodSelectorSpec{
									GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
										Namespaces: []string{ns},
										LabelSelectors: map[string]string{
											"app": "not-actually-exist",
										},
									},
								},
								Mode:           v1alpha1.AllMode,
								ContainerNames: nil,
								Action:         v1alpha1.PodKillAction,
							},
						},
					},
				}
				Expect(kubeClient.Create(ctx, &node)).To(Succeed())

				By("assert that schedule CR is created")
				Eventually(func(g Gomega) {
					var updatedNode v1alpha1.WorkflowNode
					g.Expect(kubeClient.Get(ctx, client.ObjectKeyFromObject(&node), &updatedNode)).To(Succeed())
					g.Expect(ConditionEqualsTo(updatedNode.Status, v1alpha1.ConditionChaosInjected, corev1.ConditionTrue)).To(BeTrue())
					g.Expect(updatedNode.Status.ChaosResource).NotTo(BeNil())
					var schedule v1alpha1.Schedule
					key := client.ObjectKey{Namespace: ns, Name: updatedNode.Status.ChaosResource.Name}
					g.Expect(kubeClient.Get(ctx, key, &schedule)).To(Succeed())
					g.Expect(schedule.Name).To(HavePrefix(node.GenerateName))
				}, toleratedJitter, time.Second).Should(Succeed())

				By("assert that schedule should be purged")
				Eventually(func() bool {
					scheduleList := v1alpha1.ScheduleList{}
					Expect(kubeClient.List(ctx, &scheduleList, client.InNamespace(ns))).To(Succeed())
					return len(scheduleList.Items) == 0
				}, duration+toleratedJitter, time.Second).Should(BeTrue())
			})
		})

		Context("on serial", func() {
			It("should shutdown all children of serial", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				serialDuration := 3 * time.Second
				durationOfSubTask1 := time.Second
				durationOfSubTask2 := 5 * time.Second
				durationOfSubTask3 := 5 * time.Second
				toleratedJitter := 2 * time.Second

				maxConsisting := durationOfSubTask1 + durationOfSubTask2 + durationOfSubTask3

				workflow := v1alpha1.Workflow{
					Namespace:    ns,
					GenerateName: "fake-workflow-serial-",
					Spec: v1alpha1.WorkflowSpec{
						Entry: "entry-serial",
						Templates: []v1alpha1.Template{{
							Name:     "entry-serial",
							Type:     v1alpha1.TypeSerial,
							Deadline: pointer.String(serialDuration.String()),
							Children: []string{
								"serial-task-1",
								"serial-task-2",
								"serial-task-3",
							},
						}, {
							Name:     "serial-task-1",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSubTask1.String()),
						}, {
							Name:     "serial-task-2",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSubTask2.String()),
						}, {
							Name:     "serial-task-3",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSubTask3.String()),
						}},
					},
					Status: v1alpha1.WorkflowStatus{},
				}

				By("create workflow with serial entry")
				Expect(kubeClient.Create(ctx, &workflow)).To(Succeed())

				By("task 1 should be created")
				task1 := waitForWorkflowNode(ctx, ns, "serial-task-1", toleratedJitter)

				By("task 1 will be DeadlineExceed by itself")
				waitForDeadlineExceeded(ctx, task1, v1alpha1.NodeDeadlineExceed, durationOfSubTask1+toleratedJitter)

				By("task 2 should be created")
				task2 := waitForWorkflowNode(ctx, ns, "serial-task-2", toleratedJitter)

				By("task 2 should be DeadlineExceed by parent")
				taskNode2 := waitForDeadlineExceeded(ctx, task2, v1alpha1.ParentNodeDeadlineExceed, durationOfSubTask1+toleratedJitter)

				By("entry serial should also be DeadlineExceed by itself")
				entryNode := v1alpha1.WorkflowNode{}
				entryNodeName := taskNode2.Labels[v1alpha1.LabelControlledBy]
				Expect(entryNodeName).NotTo(BeEmpty())
				Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: entryNodeName}, &entryNode)).To(Succeed())
				condition := GetCondition(entryNode.Status, v1alpha1.ConditionDeadlineExceed)
				Expect(condition).NotTo(BeNil())
				Expect(condition.Status).To(Equal(corev1.ConditionTrue))
				Expect(condition.Reason).To(Equal(v1alpha1.NodeDeadlineExceed))

				By("task 3 should NEVER be created")
				Consistently(
					func() bool {
						workflowNodes := v1alpha1.WorkflowNodeList{}
						Expect(kubeClient.List(ctx, &workflowNodes, client.InNamespace(ns))).To(Succeed())
						for _, item := range workflowNodes.Items {
							if strings.HasPrefix(item.Name, "serial-task-3") {
								return false
							}
						}
						return true
					},
					maxConsisting+toleratedJitter, time.Second).Should(BeTrue())
			})
		})

		Context("on parallel", func() {
			It("should shutdown all children of parallel", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				parallelDuration := 3 * time.Second
				durationOfSubTask1 := time.Second
				durationOfSubTask2 := 5 * time.Second
				durationOfSubTask3 := 5 * time.Second
				toleratedJitter := 2 * time.Second

				workflow := v1alpha1.Workflow{
					Namespace:    ns,
					GenerateName: "fake-workflow-parallel-",
					Spec: v1alpha1.WorkflowSpec{
						Entry: "entry-parallel",
						Templates: []v1alpha1.Template{{
							Name:     "entry-parallel",
							Type:     v1alpha1.TypeParallel,
							Deadline: pointer.String(parallelDuration.String()),
							Children: []string{
								"parallel-task-1",
								"parallel-task-2",
								"parallel-task-3",
							},
						}, {
							Name:     "parallel-task-1",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSubTask1.String()),
						}, {
							Name:     "parallel-task-2",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSubTask2.String()),
						}, {
							Name:     "parallel-task-3",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSubTask3.String()),
						}},
					},
					Status: v1alpha1.WorkflowStatus{},
				}

				By("create workflow with parallel entry")
				Expect(kubeClient.Create(ctx, &workflow)).To(Succeed())

				By("all three tasks should be created")
				task1 := waitForWorkflowNode(ctx, ns, "parallel-task-1", toleratedJitter)
				task2 := waitForWorkflowNode(ctx, ns, "parallel-task-2", toleratedJitter)
				task3 := waitForWorkflowNode(ctx, ns, "parallel-task-3", toleratedJitter)

				By("task 1 should be DeadlineExceed by itself")
				waitForDeadlineExceeded(ctx, task1, v1alpha1.NodeDeadlineExceed, durationOfSubTask1+toleratedJitter)

				By("task 2 and task 3 should be DeadlineExceed by parent")
				for _, task := range []client.ObjectKey{task2, task3} {
					waitForDeadlineExceeded(ctx, task, v1alpha1.ParentNodeDeadlineExceed, parallelDuration+toleratedJitter)
				}

				By("entry parallel should also be DeadlineExceed by itself")
				updateWorkflow := v1alpha1.Workflow{}
				Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: workflow.Name}, &updateWorkflow)).To(Succeed())
				entryNodeName := updateWorkflow.Status.EntryNode
				Expect(entryNodeName).NotTo(BeNil())
				Expect(*entryNodeName).NotTo(BeEmpty())
				entryNode := v1alpha1.WorkflowNode{}
				Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: *entryNodeName}, &entryNode)).To(Succeed())
				condition := GetCondition(entryNode.Status, v1alpha1.ConditionDeadlineExceed)
				Expect(condition).NotTo(BeNil())
				Expect(condition.Status).To(Equal(corev1.ConditionTrue))
				Expect(condition.Reason).To(Equal(v1alpha1.NodeDeadlineExceed))
			})
		})

		Context("nested serial or parallel", func() {
			It("should shutdown children recursively", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				parallelDuration := 3 * time.Second
				durationOfSuspend := 10 * time.Second
				toleratedJitter := 2 * time.Second

				workflow := v1alpha1.Workflow{
					Namespace:    ns,
					GenerateName: "fake-workflow-parallel-",
					Spec: v1alpha1.WorkflowSpec{
						Entry: "entry-parallel",
						Templates: []v1alpha1.Template{{
							Name:     "entry-parallel",
							Type:     v1alpha1.TypeParallel,
							Deadline: pointer.String(parallelDuration.String()),
							Children: []string{
								"parallel-level-1",
							},
						}, {
							Name: "parallel-level-1",
							Type: v1alpha1.TypeParallel,
							Children: []string{
								"parallel-level-2",
							},
						}, {
							Name: "parallel-level-2",
							Type: v1alpha1.TypeParallel,
							Children: []string{
								"suspend-task",
							},
						}, {
							Name:     "suspend-task",
							Type:     v1alpha1.TypeSuspend,
							Deadline: pointer.String(durationOfSuspend.String()),
						}},
					},
					Status: v1alpha1.WorkflowStatus{},
				}

				By("create workflow with parallel entry")
				Expect(kubeClient.Create(ctx, &workflow)).To(Succeed())

				By("all the nodes should be created")
				level1 := waitForWorkflowNode(ctx, ns, "parallel-level-1", toleratedJitter)
				level2 := waitForWorkflowNode(ctx, ns, "parallel-level-2", toleratedJitter)
				suspend := waitForWorkflowNode(ctx, ns, "suspend-task", toleratedJitter)

				By("parallel level 1, parallel level 2 and suspend task should be DeadlineExceed by parent")
				for _, task := range []client.ObjectKey{level1, level2, suspend} {
					waitForDeadlineExceeded(ctx, task, v1alpha1.ParentNodeDeadlineExceed, parallelDuration+toleratedJitter)
				}

				By("entry parallel should also be DeadlineExceed by itself")
				updateWorkflow := v1alpha1.Workflow{}
				Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: workflow.Name}, &updateWorkflow)).To(Succeed())
				entryNodeName := updateWorkflow.Status.EntryNode
				Expect(entryNodeName).NotTo(BeNil())
				Expect(*entryNodeName).NotTo(BeEmpty())
				entryNode := v1alpha1.WorkflowNode{}
				Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: *entryNodeName}, &entryNode)).To(Succeed())
				condition := GetCondition(entryNode.Status, v1alpha1.ConditionDeadlineExceed)
				Expect(condition).NotTo(BeNil())
				Expect(condition.Status).To(Equal(corev1.ConditionTrue))
				Expect(condition.Reason).To(Equal(v1alpha1.NodeDeadlineExceed))

			})
		})

		Context("if this node is already in DeadlineExceed because of ParentNodeDeadlineExceed", func() {
			It("should omit the next coming deadline", func() {
				ns := newWorkflowNamespace()
				ctx := context.TODO()
				now := time.Now()
				duration := 5 * time.Second
				toleratedJitter := 3 * time.Second

				startTime := metav1.NewTime(now)
				deadline := metav1.NewTime(now.Add(duration))

				By("create one empty podchaos workflow node, with deadline: 3s")
				node := v1alpha1.WorkflowNode{
					Namespace:    ns,
					GenerateName: "pod-chaos-",
					Spec: v1alpha1.WorkflowNodeSpec{
						WorkflowName: "",
						Type:         v1alpha1.TypePodChaos,
						StartTime:    &startTime,
						Deadline:     &deadline,
						EmbedChaos: &v1alpha1.EmbedChaos{
							PodChaos: &v1alpha1.PodChaosSpec{
								Selector: v1alpha1.PodSelectorSpec{
									GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
										Namespaces: []string{ns},
										LabelSelectors: map[string]string{
											"app": "not-actually-exist",
										},
									},
								},
								Mode:           v1alpha1.AllMode,
								ContainerNames: nil,
								Action:         v1alpha1.PodKillAction,
							},
						},
					},
					Status: v1alpha1.WorkflowNodeStatus{},
				}
				Expect(kubeClient.Create(ctx, &node)).To(Succeed())
				By("manually set condition ConditionDeadlineExceed to true, because of v1alpha1.ParentNodeDeadlineExceed")
				updateError := retry.RetryOnConflict(retry.DefaultRetry, func() error {
					deadlineExceedNode := v1alpha1.WorkflowNode{}

					err := kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: node.Name}, &deadlineExceedNode)
					if err != nil {
						return err
					}
					deadlineExceedNode.Status.Conditions = []v1alpha1.WorkflowNodeCondition{
						{
							Type:   v1alpha1.ConditionDeadlineExceed,
							Status: corev1.ConditionTrue,
							Reason: v1alpha1.ParentNodeDeadlineExceed,
						},
					}
					err = kubeClient.Status().Update(ctx, &deadlineExceedNode)
					if err != nil {
						return err
					}
					return nil
				})
				Expect(updateError).To(BeNil())
				By("after 3 seconds, the condition ConditionDeadlineExceed should not be modified")
				Consistently(func() bool {
					updatedNode := v1alpha1.WorkflowNode{}
					Expect(kubeClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: node.Name}, &updatedNode)).To(Succeed())

					condition := GetCondition(updatedNode.Status, v1alpha1.ConditionDeadlineExceed)
					if condition == nil {
						return false
					}
					if condition.Status != corev1.ConditionTrue {
						return false
					}
					if condition.Reason != v1alpha1.ParentNodeDeadlineExceed {
						return false
					}
					return true
				},
					duration+toleratedJitter, time.Second,
				).Should(BeTrue())
			})
		})
	})
})
