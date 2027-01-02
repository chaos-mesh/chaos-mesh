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

package v1alpha1

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	webhookadmission "sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

var _ = Describe("Workflow admission", func() {
	ctx := context.Background()
	admission := &Workflow{}

	It("accepts a serial workflow containing tasks, a schedule and a status check", func() {
		deadline := "5s"
		workflow := &Workflow{Spec: WorkflowSpec{
			Entry: "entry",
			Templates: []Template{
				{Name: "entry", Type: TypeSerial, Children: []string{"task", "schedule", "check", "wait"}},
				{Name: "task", Type: TypeTask, Task: &Task{Container: &corev1.Container{Name: "job", Image: "test-image"}}},
				{Name: "schedule", Type: TypeSchedule, Schedule: &ChaosOnlyScheduleSpec{
					Schedule: "*/5 * * * *",
					Type:     ScheduleTypePodChaos,
					EmbedChaos: EmbedChaos{PodChaos: &PodChaosSpec{
						Action:            PodKillAction,
						ContainerSelector: ContainerSelector{PodSelector: PodSelector{Mode: OneMode}},
					}},
				}},
				{Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{
					Type: TypeHTTP,
					EmbedStatusCheck: &EmbedStatusCheck{HTTPStatusCheck: &HTTPStatusCheck{
						RequestUrl: "http://example.com/healthz",
						Criteria:   HTTPCriteria{StatusCode: "200"},
					}},
				}},
				{Name: "wait", Type: TypeSuspend, Deadline: &deadline},
			},
		}}
		Expect(admission.ValidateCreate(ctx, workflow)).Error().NotTo(HaveOccurred())
		Expect(admission.ValidateUpdate(ctx, workflow, workflow.DeepCopy())).Error().NotTo(HaveOccurred())
		Expect(admission.ValidateDelete(ctx, workflow)).Error().NotTo(HaveOccurred())

		invalid := workflow.DeepCopy()
		invalid.Spec.Templates[0].Children = []string{"removed"}
		Expect(admission.ValidateCreate(ctx, invalid)).Error().To(MatchError(ContainSubstring("spec.templates[0].children[0]")))
	})

	It("rejects changes to the entry or a pending template even when the new spec is valid", func() {
		workflow := &Workflow{Spec: WorkflowSpec{
			Entry: "sequence",
			Templates: []Template{
				{Name: "sequence", Type: TypeSerial, Children: []string{"a", "b"}},
				{Name: "a", Type: TypeSuspend, Deadline: new("1s")},
				{Name: "b", Type: TypeSuspend, Deadline: new("2s")},
			},
		}}
		changedEntry := workflow.DeepCopy()
		changedEntry.Spec.Entry = "b"
		changedStep := workflow.DeepCopy()
		changedStep.Spec.Templates[2].Deadline = new("3s")
		for _, changed := range []*Workflow{changedEntry, changedStep} {
			Expect(admission.ValidateCreate(ctx, changed)).Error().NotTo(HaveOccurred())
			Expect(admission.ValidateUpdate(ctx, workflow, changed)).Error().To(MatchError("spec: Forbidden: spec is immutable; create a new Workflow to change it"))
		}
	})

	It("allows abort and status updates without changing the spec", func() {
		workflow := &Workflow{Spec: WorkflowSpec{
			Entry:     "wait",
			Templates: []Template{{Name: "wait", Type: TypeSuspend, Deadline: new("1s")}},
		}}
		next := workflow.DeepCopy()
		next.Annotations = map[string]string{WorkflowAnnotationAbort: "true"}
		next.Status.EntryNode = new("wait-123")
		Expect(admission.ValidateUpdate(ctx, workflow, next)).Error().NotTo(HaveOccurred())
	})

	It("allows finalizer removal without defaulting or revalidating a legacy workflow", func() {
		legacy := &Workflow{Spec: WorkflowSpec{
			Entry: "check",
			Templates: []Template{{
				Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{Type: TypeHTTP},
			}},
		}}
		legacy.Finalizers = []string{"example.com/finalizer"}
		asNew := legacy.DeepCopy()
		Expect(admission.Default(ctx, asNew)).To(Succeed())
		Expect(asNew.Spec.Templates[0].StatusCheck.Mode).To(Equal(StatusCheckSynchronous))
		Expect(admission.ValidateCreate(ctx, asNew)).Error().To(HaveOccurred())

		updateCtx := webhookadmission.NewContextWithRequest(ctx, webhookadmission.Request{
			AdmissionRequest: admissionv1.AdmissionRequest{Operation: admissionv1.Update},
		})
		cleaned := legacy.DeepCopy()
		cleaned.Finalizers = nil
		Expect(admission.Default(updateCtx, cleaned)).To(Succeed())
		Expect(cleaned.Spec).To(Equal(legacy.Spec))
		Expect(admission.ValidateUpdate(updateCtx, legacy, cleaned)).Error().NotTo(HaveOccurred())
	})

	DescribeTable("rejects malformed templates during creation",
		func(template Template, message string) {
			workflow := &Workflow{Spec: WorkflowSpec{Entry: template.Name, Templates: []Template{template}}}
			Expect(admission.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring(message)))
		},
		Entry("invalid name", Template{Name: "Invalid_Name", Type: TypeTask}, "DNS-1123 subdomain"),
		Entry("suspend without deadline", Template{Name: "wait", Type: TypeSuspend}, "deadline in template with type Suspend"),
		Entry("unrecognized type", Template{Name: "step", Type: "Unsupported"}, "unrecognized template type"),
		Entry("missing embedded chaos", Template{Name: "experiment", Type: TypePodChaos}, "the value of chaos PodChaos is required"),
		Entry("missing spec for the selected chaos", Template{Name: "experiment", Type: TypePodChaos, EmbedChaos: &EmbedChaos{}}, "missing chaos spec PodChaos"),
		Entry("status check without a spec", Template{Name: "check", Type: TypeStatusCheck}, "the value of statusCheck is required"),
		Entry("status check with an unknown type", Template{
			Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{Type: "TCP"},
		}, "unrecognized type: TCP"),
		Entry("http status check without http details", Template{
			Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{Type: TypeHTTP},
		}, "the detail of http status check is required"),
		Entry("http status check with an invalid url", Template{
			Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{
				Type: TypeHTTP,
				EmbedStatusCheck: &EmbedStatusCheck{HTTPStatusCheck: &HTTPStatusCheck{
					RequestUrl: "not a url",
					Criteria:   HTTPCriteria{StatusCode: "200"},
				}},
			},
		}, "invalid http request url"),
		Entry("http status check with an invalid status code", Template{
			Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{
				Type: TypeHTTP,
				EmbedStatusCheck: &EmbedStatusCheck{HTTPStatusCheck: &HTTPStatusCheck{
					RequestUrl: "http://example.com/healthz",
					Criteria:   HTTPCriteria{StatusCode: "abc"},
				}},
			},
		}, "incorrect status code format"),
		Entry("container kill without a container name", Template{
			Name: "experiment", Type: TypePodChaos,
			EmbedChaos: &EmbedChaos{PodChaos: &PodChaosSpec{Action: ContainerKillAction}},
		}, "containerNames"),
		Entry("task without a task spec", Template{
			Name: "task", Type: TypeTask,
		}, "spec.templates[0].task: Required value: task is required"),
		Entry("task without a container", Template{
			Name: "task", Type: TypeTask, Task: &Task{},
		}, "spec.templates[0].task.container: Required value: container is required"),
	)

	It("reports status check errors under the template's statusCheck path", func() {
		workflow := &Workflow{Spec: WorkflowSpec{Entry: "entry", Templates: []Template{
			{Name: "entry", Type: TypeSerial, Children: []string{"check"}},
			{Name: "check", Type: TypeStatusCheck, StatusCheck: &StatusCheckSpec{Type: TypeHTTP}},
		}}}
		_, err := admission.ValidateCreate(ctx, workflow)
		Expect(err).To(MatchError(ContainSubstring("spec.templates[1].statusCheck.http")))
		Expect(err).NotTo(MatchError(ContainSubstring("Spec.http")))
	})

	It("rejects objects of the wrong kind for every admission operation", func() {
		pod := &corev1.Pod{}
		Expect(admission.ValidateCreate(ctx, pod)).Error().To(MatchError(ContainSubstring("expected type *Workflow")))
		Expect(admission.ValidateUpdate(ctx, pod, admission)).Error().To(MatchError(ContainSubstring("expected type *Workflow")))
		Expect(admission.ValidateUpdate(ctx, admission, pod)).Error().To(MatchError(ContainSubstring("expected type *Workflow")))
		Expect(admission.ValidateDelete(ctx, pod)).Error().To(MatchError(ContainSubstring("expected type *Workflow")))
	})
})
