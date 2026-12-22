// Copyright Chaos Mesh Authors.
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

package controllers

import (
	"testing"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
)

func TestSerialNodeSkipsNextChildOnAbort(t *testing.T) {
	t.Run("aborted status check prevents spawning next child", func(t *testing.T) {
		g := NewWithT(t)
		ctx := t.Context()

		workflow := &v1alpha1.Workflow{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "serial-abort"},
			Spec: v1alpha1.WorkflowSpec{
				Entry: "serial",
				Templates: []v1alpha1.Template{
					{Name: "serial", Type: v1alpha1.TypeSerial, Children: []string{"http-check", "next-step"}},
					{Name: "http-check", Type: v1alpha1.TypeStatusCheck, AbortWithStatusCheck: true},
					{Name: "next-step", Type: v1alpha1.TypeSuspend},
				},
			},
		}
		serial := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "serial-1", UID: "serial-uid"},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "serial",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeSerial,
				Children:     []string{"http-check", "next-step"},
			},
		}
		checkChild := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         workflow.Namespace,
				Name:              "http-check-1",
				UID:               "check-uid",
				CreationTimestamp: metav1.NewTime(time.Unix(10, 0)),
				Labels:            map[string]string{v1alpha1.LabelControlledBy: serial.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(serial, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName:         "http-check",
				WorkflowName:         workflow.Name,
				Type:                 v1alpha1.TypeStatusCheck,
				AbortWithStatusCheck: true,
			},
		}
		SetCondition(&checkChild.Status, v1alpha1.WorkflowNodeCondition{
			Type:   v1alpha1.ConditionAccomplished,
			Status: corev1.ConditionTrue,
			Reason: v1alpha1.StatusCheckCompleted,
		})
		SetCondition(&checkChild.Status, v1alpha1.WorkflowNodeCondition{
			Type:   v1alpha1.ConditionAborted,
			Status: corev1.ConditionTrue,
			Reason: v1alpha1.StatusCheckNotExceedSuccessThreshold,
		})

		kube := workflowUnitClient(t, workflow, serial, checkChild)
		events := recorder.NewDebugRecorder()
		reconciler := NewSerialNodeReconciler(kube, events, logr.Discard())
		key := client.ObjectKeyFromObject(serial)

		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		g.Expect(err).NotTo(HaveOccurred())

		var children v1alpha1.WorkflowNodeList
		g.Expect(kube.List(ctx, &children, client.InNamespace(serial.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: serial.Name})).To(Succeed())
		g.Expect(children.Items).To(HaveLen(1))
		g.Expect(children.Items[0].Name).To(Equal(checkChild.Name))

		g.Expect(kube.Get(ctx, key, serial)).To(Succeed())
		g.Expect(ConditionEqualsTo(serial.Status, v1alpha1.ConditionAccomplished, corev1.ConditionFalse)).To(BeTrue())
		g.Expect(serial.Status.ActiveChildren).To(BeEmpty())
		g.Expect(serial.Status.FinishedChildren).To(Equal([]corev1.LocalObjectReference{{Name: checkChild.Name}}))
		g.Expect(events.Events[key]).To(BeEmpty())
	})

	for _, scenario := range []struct {
		name                 string
		abortWithStatusCheck bool
	}{
		{name: "status check without AbortWithStatusCheck proceeds", abortWithStatusCheck: false},
		{name: "succeeded status check with AbortWithStatusCheck proceeds", abortWithStatusCheck: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			g := NewWithT(t)
			ctx := t.Context()

			workflow := &v1alpha1.Workflow{
				ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "serial-proceed"},
				Spec: v1alpha1.WorkflowSpec{
					Entry: "serial",
					Templates: []v1alpha1.Template{
						{Name: "serial", Type: v1alpha1.TypeSerial, Children: []string{"http-check", "next-step"}},
						{Name: "http-check", Type: v1alpha1.TypeStatusCheck, AbortWithStatusCheck: scenario.abortWithStatusCheck},
						{Name: "next-step", Type: v1alpha1.TypeSuspend},
					},
				},
			}
			serial := &v1alpha1.WorkflowNode{
				ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "serial-1", UID: "serial-uid"},
				Spec: v1alpha1.WorkflowNodeSpec{
					TemplateName: "serial",
					WorkflowName: workflow.Name,
					Type:         v1alpha1.TypeSerial,
					Children:     []string{"http-check", "next-step"},
				},
			}
			checkChild := &v1alpha1.WorkflowNode{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:         workflow.Namespace,
					Name:              "http-check-1",
					UID:               "check-uid",
					CreationTimestamp: metav1.NewTime(time.Unix(10, 0)),
					Labels:            map[string]string{v1alpha1.LabelControlledBy: serial.Name, v1alpha1.LabelWorkflow: workflow.Name},
					OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(serial, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
				},
				Spec: v1alpha1.WorkflowNodeSpec{
					TemplateName:         "http-check",
					WorkflowName:         workflow.Name,
					Type:                 v1alpha1.TypeStatusCheck,
					AbortWithStatusCheck: scenario.abortWithStatusCheck,
				},
			}
			SetCondition(&checkChild.Status, v1alpha1.WorkflowNodeCondition{
				Type:   v1alpha1.ConditionAccomplished,
				Status: corev1.ConditionTrue,
				Reason: v1alpha1.StatusCheckCompleted,
			})
			SetCondition(&checkChild.Status, v1alpha1.WorkflowNodeCondition{
				Type:   v1alpha1.ConditionAborted,
				Status: corev1.ConditionFalse,
			})

			kube := workflowUnitClient(t, workflow, serial, checkChild)
			reconciler := NewSerialNodeReconciler(kube, recorder.NewDebugRecorder(), logr.Discard())
			key := client.ObjectKeyFromObject(serial)

			_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			g.Expect(err).NotTo(HaveOccurred())

			var children v1alpha1.WorkflowNodeList
			g.Expect(kube.List(ctx, &children, client.InNamespace(serial.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: serial.Name})).To(Succeed())
			g.Expect(children.Items).To(HaveLen(2))
			var templates []string
			for _, child := range children.Items {
				templates = append(templates, child.Spec.TemplateName)
			}
			g.Expect(templates).To(ConsistOf("http-check", "next-step"))
		})
	}

	t.Run("aborted last child keeps inner serial unfinished so outer serial does not advance", func(t *testing.T) {
		g := NewWithT(t)
		ctx := t.Context()

		workflow := &v1alpha1.Workflow{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "nested-serial-abort"},
			Spec: v1alpha1.WorkflowSpec{
				Entry: "outer-serial",
				Templates: []v1alpha1.Template{
					{Name: "outer-serial", Type: v1alpha1.TypeSerial, Children: []string{"inner-serial", "next-step"}},
					{Name: "inner-serial", Type: v1alpha1.TypeSerial, Children: []string{"http-check"}},
					{Name: "http-check", Type: v1alpha1.TypeStatusCheck, AbortWithStatusCheck: true},
					{Name: "next-step", Type: v1alpha1.TypeSuspend},
				},
			},
		}
		outer := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "outer-1", UID: "outer-uid"},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "outer-serial",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeSerial,
				Children:     []string{"inner-serial", "next-step"},
			},
		}
		inner := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         workflow.Namespace,
				Name:              "inner-1",
				UID:               "inner-uid",
				CreationTimestamp: metav1.NewTime(time.Unix(10, 0)),
				Labels:            map[string]string{v1alpha1.LabelControlledBy: outer.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(outer, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "inner-serial",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeSerial,
				Children:     []string{"http-check"},
			},
		}
		checkChild := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         workflow.Namespace,
				Name:              "http-check-1",
				UID:               "check-uid",
				CreationTimestamp: metav1.NewTime(time.Unix(11, 0)),
				Labels:            map[string]string{v1alpha1.LabelControlledBy: inner.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(inner, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName:         "http-check",
				WorkflowName:         workflow.Name,
				Type:                 v1alpha1.TypeStatusCheck,
				AbortWithStatusCheck: true,
			},
		}
		SetCondition(&checkChild.Status, v1alpha1.WorkflowNodeCondition{
			Type:   v1alpha1.ConditionAccomplished,
			Status: corev1.ConditionTrue,
			Reason: v1alpha1.StatusCheckCompleted,
		})
		SetCondition(&checkChild.Status, v1alpha1.WorkflowNodeCondition{
			Type:   v1alpha1.ConditionAborted,
			Status: corev1.ConditionTrue,
			Reason: v1alpha1.StatusCheckNotExceedSuccessThreshold,
		})

		kube := workflowUnitClient(t, workflow, outer, inner, checkChild)
		events := recorder.NewDebugRecorder()
		reconciler := NewSerialNodeReconciler(kube, events, logr.Discard())

		innerKey := client.ObjectKeyFromObject(inner)
		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: innerKey})
		g.Expect(err).NotTo(HaveOccurred())

		g.Expect(kube.Get(ctx, innerKey, inner)).To(Succeed())
		g.Expect(ConditionEqualsTo(inner.Status, v1alpha1.ConditionAccomplished, corev1.ConditionFalse)).To(BeTrue())
		g.Expect(WorkflowNodeFinished(inner.Status)).To(BeFalse())
		g.Expect(events.Events[innerKey]).To(BeEmpty())

		outerKey := client.ObjectKeyFromObject(outer)
		_, err = reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: outerKey})
		g.Expect(err).NotTo(HaveOccurred())

		var outerChildren v1alpha1.WorkflowNodeList
		g.Expect(kube.List(ctx, &outerChildren, client.InNamespace(outer.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: outer.Name})).To(Succeed())
		g.Expect(outerChildren.Items).To(HaveLen(1))
		g.Expect(outerChildren.Items[0].Name).To(Equal(inner.Name))
	})

	t.Run("aborted parent workflow prevents spawning next child", func(t *testing.T) {
		g := NewWithT(t)
		ctx := t.Context()

		workflow := &v1alpha1.Workflow{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "manual-abort",
				Annotations: map[string]string{v1alpha1.WorkflowAnnotationAbort: "true"},
			},
			Spec: v1alpha1.WorkflowSpec{
				Entry: "serial",
				Templates: []v1alpha1.Template{
					{Name: "serial", Type: v1alpha1.TypeSerial, Children: []string{"step-1", "step-2"}},
					{Name: "step-1", Type: v1alpha1.TypeSuspend},
					{Name: "step-2", Type: v1alpha1.TypeSuspend},
				},
			},
		}
		serial := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "serial-1", UID: "serial-uid"},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "serial",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeSerial,
				Children:     []string{"step-1", "step-2"},
			},
		}
		step1 := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         workflow.Namespace,
				Name:              "step-1-a",
				UID:               types.UID("step-1-uid"),
				CreationTimestamp: metav1.NewTime(time.Unix(10, 0)),
				Labels:            map[string]string{v1alpha1.LabelControlledBy: serial.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(serial, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "step-1",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeSuspend,
			},
		}
		SetCondition(&step1.Status, v1alpha1.WorkflowNodeCondition{
			Type:   v1alpha1.ConditionAccomplished,
			Status: corev1.ConditionTrue,
		})

		kube := workflowUnitClient(t, workflow, serial, step1)
		reconciler := NewSerialNodeReconciler(kube, recorder.NewDebugRecorder(), logr.Discard())
		key := client.ObjectKeyFromObject(serial)

		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		g.Expect(err).NotTo(HaveOccurred())

		var children v1alpha1.WorkflowNodeList
		g.Expect(kube.List(ctx, &children, client.InNamespace(serial.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: serial.Name})).To(Succeed())
		g.Expect(children.Items).To(HaveLen(1))
		g.Expect(children.Items[0].Name).To(Equal(step1.Name))
	})
}

func TestParallelNodeRespectsAbort(t *testing.T) {
	t.Run("aborted child keeps parallel node unfinished so outer serial does not advance", func(t *testing.T) {
		g := NewWithT(t)
		ctx := t.Context()

		workflow := &v1alpha1.Workflow{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "serial-parallel-abort"},
			Spec: v1alpha1.WorkflowSpec{
				Entry: "outer-serial",
				Templates: []v1alpha1.Template{
					{Name: "outer-serial", Type: v1alpha1.TypeSerial, Children: []string{"pre-checks", "next-step"}},
					{Name: "pre-checks", Type: v1alpha1.TypeParallel, Children: []string{"check-a", "check-b"}},
					{Name: "check-a", Type: v1alpha1.TypeStatusCheck, AbortWithStatusCheck: true},
					{Name: "check-b", Type: v1alpha1.TypeStatusCheck, AbortWithStatusCheck: true},
					{Name: "next-step", Type: v1alpha1.TypeSuspend},
				},
			},
		}
		outer := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "outer-1", UID: "outer-uid"},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "outer-serial",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeSerial,
				Children:     []string{"pre-checks", "next-step"},
			},
		}
		parallel := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:         workflow.Namespace,
				Name:              "pre-checks-1",
				UID:               "parallel-uid",
				CreationTimestamp: metav1.NewTime(time.Unix(10, 0)),
				Labels:            map[string]string{v1alpha1.LabelControlledBy: outer.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(outer, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "pre-checks",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeParallel,
				Children:     []string{"check-a", "check-b"},
			},
		}
		checkA := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:       workflow.Namespace,
				Name:            "check-a-1",
				UID:             "check-a-uid",
				Labels:          map[string]string{v1alpha1.LabelControlledBy: parallel.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(parallel, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName:         "check-a",
				WorkflowName:         workflow.Name,
				Type:                 v1alpha1.TypeStatusCheck,
				AbortWithStatusCheck: true,
			},
		}
		SetCondition(&checkA.Status, v1alpha1.WorkflowNodeCondition{Type: v1alpha1.ConditionAccomplished, Status: corev1.ConditionTrue})
		SetCondition(&checkA.Status, v1alpha1.WorkflowNodeCondition{Type: v1alpha1.ConditionAborted, Status: corev1.ConditionTrue})

		checkB := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:       workflow.Namespace,
				Name:            "check-b-1",
				UID:             "check-b-uid",
				Labels:          map[string]string{v1alpha1.LabelControlledBy: parallel.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(parallel, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName:         "check-b",
				WorkflowName:         workflow.Name,
				Type:                 v1alpha1.TypeStatusCheck,
				AbortWithStatusCheck: true,
			},
		}
		SetCondition(&checkB.Status, v1alpha1.WorkflowNodeCondition{Type: v1alpha1.ConditionAccomplished, Status: corev1.ConditionTrue})
		SetCondition(&checkB.Status, v1alpha1.WorkflowNodeCondition{Type: v1alpha1.ConditionAborted, Status: corev1.ConditionFalse})

		kube := workflowUnitClient(t, workflow, outer, parallel, checkA, checkB)
		events := recorder.NewDebugRecorder()
		parallelReconciler := NewParallelNodeReconciler(kube, events, logr.Discard())
		serialReconciler := NewSerialNodeReconciler(kube, events, logr.Discard())

		parallelKey := client.ObjectKeyFromObject(parallel)
		_, err := parallelReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: parallelKey})
		g.Expect(err).NotTo(HaveOccurred())

		g.Expect(kube.Get(ctx, parallelKey, parallel)).To(Succeed())
		g.Expect(ConditionEqualsTo(parallel.Status, v1alpha1.ConditionAccomplished, corev1.ConditionFalse)).To(BeTrue())
		g.Expect(WorkflowNodeFinished(parallel.Status)).To(BeFalse())
		g.Expect(events.Events[parallelKey]).To(BeEmpty())

		outerKey := client.ObjectKeyFromObject(outer)
		_, err = serialReconciler.Reconcile(ctx, reconcile.Request{NamespacedName: outerKey})
		g.Expect(err).NotTo(HaveOccurred())

		var outerChildren v1alpha1.WorkflowNodeList
		g.Expect(kube.List(ctx, &outerChildren, client.InNamespace(outer.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: outer.Name})).To(Succeed())
		g.Expect(outerChildren.Items).To(HaveLen(1))
		g.Expect(outerChildren.Items[0].Name).To(Equal(parallel.Name))
	})

	t.Run("aborted child prevents spawning missing parallel siblings", func(t *testing.T) {
		g := NewWithT(t)
		ctx := t.Context()

		workflow := &v1alpha1.Workflow{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "parallel-partial-abort"},
			Spec: v1alpha1.WorkflowSpec{
				Entry: "parallel",
				Templates: []v1alpha1.Template{
					{Name: "parallel", Type: v1alpha1.TypeParallel, Children: []string{"check-a", "next-step"}},
					{Name: "check-a", Type: v1alpha1.TypeStatusCheck, AbortWithStatusCheck: true},
					{Name: "next-step", Type: v1alpha1.TypeSuspend},
				},
			},
		}
		parallel := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "parallel-1", UID: "parallel-uid"},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "parallel",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeParallel,
				Children:     []string{"check-a", "next-step"},
			},
		}
		checkA := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:       workflow.Namespace,
				Name:            "check-a-1",
				UID:             "check-a-uid",
				Labels:          map[string]string{v1alpha1.LabelControlledBy: parallel.Name, v1alpha1.LabelWorkflow: workflow.Name},
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(parallel, v1alpha1.SchemeGroupVersion.WithKind(KindWorkflowNode))},
			},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName:         "check-a",
				WorkflowName:         workflow.Name,
				Type:                 v1alpha1.TypeStatusCheck,
				AbortWithStatusCheck: true,
			},
		}
		SetCondition(&checkA.Status, v1alpha1.WorkflowNodeCondition{Type: v1alpha1.ConditionAccomplished, Status: corev1.ConditionTrue})
		SetCondition(&checkA.Status, v1alpha1.WorkflowNodeCondition{Type: v1alpha1.ConditionAborted, Status: corev1.ConditionTrue})

		kube := workflowUnitClient(t, workflow, parallel, checkA)
		reconciler := NewParallelNodeReconciler(kube, recorder.NewDebugRecorder(), logr.Discard())
		key := client.ObjectKeyFromObject(parallel)

		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		g.Expect(err).NotTo(HaveOccurred())

		var children v1alpha1.WorkflowNodeList
		g.Expect(kube.List(ctx, &children, client.InNamespace(parallel.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: parallel.Name})).To(Succeed())
		g.Expect(children.Items).To(HaveLen(1))
		g.Expect(children.Items[0].Name).To(Equal(checkA.Name))
	})

	t.Run("aborted parent workflow prevents spawning parallel children", func(t *testing.T) {
		g := NewWithT(t)
		ctx := t.Context()

		workflow := &v1alpha1.Workflow{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "parallel-workflow-abort",
				Annotations: map[string]string{v1alpha1.WorkflowAnnotationAbort: "true"},
			},
			Spec: v1alpha1.WorkflowSpec{
				Entry: "parallel",
				Templates: []v1alpha1.Template{
					{Name: "parallel", Type: v1alpha1.TypeParallel, Children: []string{"step-1", "step-2"}},
					{Name: "step-1", Type: v1alpha1.TypeSuspend},
					{Name: "step-2", Type: v1alpha1.TypeSuspend},
				},
			},
		}
		parallel := &v1alpha1.WorkflowNode{
			ObjectMeta: metav1.ObjectMeta{Namespace: workflow.Namespace, Name: "parallel-1", UID: "parallel-uid"},
			Spec: v1alpha1.WorkflowNodeSpec{
				TemplateName: "parallel",
				WorkflowName: workflow.Name,
				Type:         v1alpha1.TypeParallel,
				Children:     []string{"step-1", "step-2"},
			},
		}

		kube := workflowUnitClient(t, workflow, parallel)
		reconciler := NewParallelNodeReconciler(kube, recorder.NewDebugRecorder(), logr.Discard())
		key := client.ObjectKeyFromObject(parallel)

		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		g.Expect(err).NotTo(HaveOccurred())

		var children v1alpha1.WorkflowNodeList
		g.Expect(kube.List(ctx, &children, client.InNamespace(parallel.Namespace), client.MatchingLabels{v1alpha1.LabelControlledBy: parallel.Name})).To(Succeed())
		g.Expect(children.Items).To(BeEmpty())
	})
}
