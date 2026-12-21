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
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var _ = Describe("schedule_webhook", func() {
	Context("webhook.Validator of schedule", func() {
		It("Validate", func() {
			type TestCase struct {
				name     string
				schedule Schedule
				execute  func(schedule *Schedule) error
				expect   string
			}

			validWorkflow := &WorkflowSpec{
				Entry:     "wait",
				Templates: []Template{{Name: "wait", Type: TypeSuspend, Deadline: new("1s")}},
			}
			tcs := []TestCase{
				{
					name: "validation for normal chaos",
					schedule: Schedule{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: metav1.NamespaceDefault,
							Name:      "foo",
						},
						Spec: ScheduleSpec{
							ScheduleItem: ScheduleItem{EmbedChaos: EmbedChaos{PodChaos: &PodChaosSpec{
								Action: ContainerKillAction,
							}}},
							Type:     ScheduleTypePodChaos,
							Schedule: "@every 5s",
						},
					},
					execute: func(schedule *Schedule) error {
						_, err := schedule.ValidateCreate(context.Background(), schedule)
						return err
					},
					expect: "error",
				},
				{
					name: "validation for workflow",
					schedule: Schedule{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: metav1.NamespaceDefault,
							Name:      "foo3",
						},
						Spec: ScheduleSpec{
							ScheduleItem: ScheduleItem{Workflow: validWorkflow},
							Type:         ScheduleTypeWorkflow,
							Schedule:     "@every 5s",
						},
					},
					execute: func(schedule *Schedule) error {
						_, err := schedule.ValidateCreate(context.Background(), schedule)
						return err
					},
					expect: "",
				},
				{
					name: "validation for cron with second",
					schedule: Schedule{
						ObjectMeta: metav1.ObjectMeta{
							Namespace: metav1.NamespaceDefault,
							Name:      "foo3",
						},
						Spec: ScheduleSpec{
							ScheduleItem: ScheduleItem{Workflow: validWorkflow},
							Type:         ScheduleTypeWorkflow,
							Schedule:     "*/1 * * * * *",
						},
					},
					execute: func(schedule *Schedule) error {
						_, err := schedule.ValidateCreate(context.Background(), schedule)
						return err
					},
					expect: "",
				},
			}

			for _, tc := range tcs {
				err := tc.execute(&tc.schedule)
				if tc.expect == "error" {
					Expect(err).To(HaveOccurred())
				} else {
					Expect(err).NotTo(HaveOccurred())
				}
			}
		})
	})

	Context("webhook.Default of schedule", func() {
		s := Schedule{
			Namespace: metav1.NamespaceDefault,
			Name:      "foo3",
			Spec: ScheduleSpec{
				ScheduleItem: ScheduleItem{Workflow: &WorkflowSpec{}},
				Type:         ScheduleTypeWorkflow,
				Schedule:     "*/1 * * * * *",
			},
		}
		s.Default(context.Background(), &s)
		Expect(s.Spec.ConcurrencyPolicy).To(Equal(ForbidConcurrent))
	})
})

var _ = Describe("PhysicalMachineChaos scheduling", func() {
	ctx := context.Background()
	var spec *PhysicalMachineChaosSpec
	var workflow *Workflow
	var schedule *Schedule

	BeforeEach(func() {
		spec = &PhysicalMachineChaosSpec{
			Action:                  PMStressMemAction,
			PhysicalMachineSelector: PhysicalMachineSelector{Mode: OneMode, Address: []string{"localhost:31767"}},
			ExpInfo:                 ExpInfo{StressMemory: &StressMemorySpec{Size: "1MiB"}},
		}
		embedded := EmbedChaos{PhysicalMachineChaos: spec}
		schedule = &Schedule{Spec: ScheduleSpec{
			Schedule: "@every 1m", Type: ScheduleTypePhysicalMachineChaos,
			ScheduleItem: ScheduleItem{EmbedChaos: embedded},
		}}
		workflow = &Workflow{Spec: WorkflowSpec{Entry: "run", Templates: []Template{{
			Name: "run", Type: TypeSchedule, Schedule: &ChaosOnlyScheduleSpec{
				Schedule: "@every 1m", Type: ScheduleTypePhysicalMachineChaos, EmbedChaos: embedded,
			},
		}}}}
	})

	It("rejects indefinite network shutdown before creating a scheduled experiment", func() {
		spec.Action = PMNetworkDownAction
		spec.ExpInfo = ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0", Duration: "-1"}}
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().To(MatchError(ContainSubstring("duration must be")))
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring("duration must be")))
		spec.NetworkDown.Duration = " 30s "
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().NotTo(HaveOccurred())
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().NotTo(HaveOccurred())
		Expect(spec.NetworkDown.Duration).To(Equal(" 30s "))
	})

	It("validates trimmed experiment settings without changing the schedule template", func() {
		spec.Duration = new(" 30s ")
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().NotTo(HaveOccurred())
		Expect(spec.Duration).To(HaveValue(Equal(" 30s ")))
		Expect(spec.Address).To(Equal([]string{"localhost:31767"}))
		Expect(spec.UID).To(BeNil())
	})

	It("still validates other templates when pausing or aborting an unchanged spec", func() {
		schedule.Spec.Type = ScheduleTypePodChaos
		schedule.Spec.Schedule = "invalid"
		paused := schedule.DeepCopy()
		paused.Annotations = map[string]string{PauseAnnotationKey: "true"}
		Expect(schedule.ValidateUpdate(ctx, schedule, paused)).Error().To(MatchError(ContainSubstring("spec.schedule")))

		workflow.Spec.Templates[0].Schedule.Type = ScheduleTypePodChaos
		workflow.Spec.Templates[0].Schedule.Schedule = "invalid"
		aborted := workflow.DeepCopy()
		aborted.Annotations = map[string]string{WorkflowAnnotationAbort: "true"}
		Expect(workflow.ValidateUpdate(ctx, workflow, aborted)).Error().To(MatchError(ContainSubstring("spec.templates[0].schedule.schedule")))
	})

	It("allows pausing and aborting legacy templates with blank filters", func() {
		spec.Action = PMNetworkDelayAction
		spec.ExpInfo = ExpInfo{NetworkDelay: &NetworkDelaySpec{
			NetworkCommonSpec: NetworkCommonSpec{Device: "eth0", Hostname: " ", IPProtocol: "tcp"},
			Latency:           "1s", AcceptTCPFlags: " ",
		}}
		spec.Address = []string{" "}

		paused := schedule.DeepCopy()
		paused.Annotations = map[string]string{PauseAnnotationKey: "true"}
		Expect(schedule.ValidateUpdate(ctx, schedule, paused)).Error().NotTo(HaveOccurred())

		aborted := workflow.DeepCopy()
		aborted.Annotations = map[string]string{WorkflowAnnotationAbort: "true"}
		Expect(aborted.Default(ctx, aborted)).To(Succeed())
		Expect(workflow.ValidateUpdate(ctx, workflow, aborted)).Error().NotTo(HaveOccurred())
	})

	It("validates a supplied workflow deadline before a node is created", func() {
		for _, invalid := range []string{"", "0s", "-1s"} {
			workflow.Spec.Templates[0].Deadline = new(invalid)
			_, err := workflow.ValidateCreate(ctx, workflow)
			Expect(err).To(MatchError(ContainSubstring("spec.templates[0].deadline")))
		}
		workflow.Spec.Templates[0].Deadline = new("10m")
		_, err := workflow.ValidateCreate(ctx, workflow)
		Expect(err).NotTo(HaveOccurred())
	})

	It("validates a workflow and its nested schedule before the outer schedule runs", func() {
		schedule.Spec.Type = ScheduleTypeWorkflow
		schedule.Spec.ScheduleItem = ScheduleItem{Workflow: &workflow.Spec}
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().NotTo(HaveOccurred())

		Expect(spec.Address).To(Equal([]string{"localhost:31767"}))
		workflow.Spec.Templates[0].Deadline = new("invalid")
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().To(MatchError(ContainSubstring("spec.workflow.templates[0].deadline")))
		workflow.Spec.Templates[0].Deadline = nil
		workflow.Spec.Templates[0].Schedule.Schedule = "invalid"
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring("spec.templates[0].schedule.schedule")))
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().To(MatchError(ContainSubstring("spec.workflow.templates[0].schedule.schedule")))
	})

	It("rejects missing child specifications at admission", func() {
		schedule.Spec.Type = ScheduleTypeWorkflow
		schedule.Spec.ScheduleItem = ScheduleItem{}
		Expect(schedule.ValidateCreate(ctx, schedule)).Error().To(MatchError(ContainSubstring("spec.workflow")))
		workflow.Spec.Templates[0].Schedule = nil
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring("spec.templates[0].schedule")))
		workflow.Spec.Templates[0].Schedule = &ChaosOnlyScheduleSpec{Schedule: "@every 1m", Type: ScheduleTypeWorkflow}
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring("spec.templates[0].schedule.type")))
		workflow.Spec.Templates[0].Schedule = &ChaosOnlyScheduleSpec{Schedule: "@every 1m", Type: ScheduleTypePodChaos}
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring("missing PodChaos spec")))
	})

	It("assigns distinct IDs to scheduled children and keeps the same ID on retry", func() {
		Expect(workflow.Default(ctx, workflow)).To(Succeed())
		_, err := workflow.ValidateCreate(ctx, workflow)
		Expect(err).NotTo(HaveOccurred())
		_, err = schedule.ValidateCreate(ctx, schedule)
		Expect(err).NotTo(HaveOccurred())
		Expect(spec.UID).To(BeNil())
		var previous string
		for range 2 {
			child, err := schedule.Spec.ScheduleItem.SpawnNewObject(schedule.Spec.Type)
			Expect(err).NotTo(HaveOccurred())
			pm := child.(*PhysicalMachineChaos)
			Expect(pm.Default(ctx, pm)).To(Succeed())
			Expect(pm.Spec.UID).To(HaveValue(Not(Equal(previous))))
			previous = *pm.Spec.UID
			Expect(pm.Default(ctx, pm)).To(Succeed())
			Expect(pm.Spec.UID).To(HaveValue(Equal(previous)))
		}
		Expect(spec.UID).To(BeNil())
	})

	It("accepts a valid explicit UUID only for a single experiment", func() {
		pm := &PhysicalMachineChaos{Spec: *spec}
		pm.Spec.UID = new("invalid")
		_, err := pm.ValidateCreate(ctx, pm)
		Expect(err).To(MatchError(ContainSubstring("valid UUID")))
		spec.UID = new("2e5c4aa0-7690-4128-85a7-4267733283f2")
		pm.Spec.UID = spec.UID
		_, err = pm.ValidateCreate(ctx, pm)
		Expect(err).NotTo(HaveOccurred())
		_, err = schedule.ValidateCreate(ctx, schedule)
		Expect(err).To(MatchError(ContainSubstring("physicalmachineChaos.uid")))
		_, err = workflow.ValidateCreate(ctx, workflow)
		Expect(err).To(MatchError(ContainSubstring("physicalmachineChaos.uid")))
	})

	It("rejects fixed IDs in both direct and nested experiments of a scheduled workflow", func() {
		schedule.Spec.Type = ScheduleTypeWorkflow
		schedule.Spec.ScheduleItem = ScheduleItem{Workflow: &workflow.Spec}
		spec.UID = new("2e5c4aa0-7690-4128-85a7-4267733283f2")
		_, err := schedule.ValidateCreate(ctx, schedule)
		Expect(err).To(MatchError(ContainSubstring("spec.workflow.templates[0].schedule.physicalmachineChaos.uid")))

		workflow.Spec.Templates[0] = Template{
			Name: "run", Type: TypePhysicalMachineChaos, EmbedChaos: &EmbedChaos{PhysicalMachineChaos: spec},
		}
		_, err = schedule.ValidateCreate(ctx, schedule)
		Expect(err).To(MatchError(ContainSubstring("spec.workflow.templates[0].physicalmachineChaos.uid")))
		spec.UID = nil
		_, err = schedule.ValidateCreate(ctx, schedule)
		Expect(err).NotTo(HaveOccurred())
		Expect(spec.UID).To(BeNil())
		workflow.Spec.Templates[0].EmbedChaos = nil
		_, err = schedule.ValidateCreate(ctx, schedule)
		Expect(err).To(MatchError(ContainSubstring("spec.workflow.templates[0].physicalmachineChaos")))
	})

	It("assigns IDs to experiments created from a repeated workflow template", func() {
		workflow.Spec.Entry = "parallel"
		workflow.Spec.Templates = []Template{
			{Name: "parallel", Type: TypeParallel, Children: []string{"run", "run"}},
			{Name: "run", Type: TypePhysicalMachineChaos, EmbedChaos: &EmbedChaos{PhysicalMachineChaos: spec}},
		}
		spec.UID = new("2e5c4aa0-7690-4128-85a7-4267733283f2")
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().To(MatchError(ContainSubstring("spec.templates[1].physicalmachineChaos.uid")))
		spec.UID = nil
		Expect(workflow.Default(ctx, workflow)).To(Succeed())
		Expect(workflow.ValidateCreate(ctx, workflow)).Error().NotTo(HaveOccurred())
		var ids []string
		for range workflow.Spec.Templates[0].Children {
			template := workflow.Spec.Templates[1]
			child, err := template.EmbedChaos.SpawnNewObject(template.Type)
			Expect(err).NotTo(HaveOccurred())
			pm := child.(*PhysicalMachineChaos)
			Expect(pm.Default(ctx, pm)).To(Succeed())
			Expect(pm.Spec.UID).NotTo(BeNil())
			ids = append(ids, *pm.Spec.UID)
		}
		Expect(ids[0]).NotTo(Equal(ids[1]))
		Expect(spec.UID).To(BeNil())
	})
})
