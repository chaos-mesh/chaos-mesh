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

package schedule

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func createSchedule(schedule *v1alpha1.Schedule) *v1alpha1.Schedule {
	GinkgoHelper()
	ctx := context.Background()
	Expect(k8sClient.Create(ctx, schedule)).To(Succeed())
	key := client.ObjectKeyFromObject(schedule)
	DeferCleanup(func() {
		Expect(k8sClient.Delete(ctx, schedule)).To(Succeed())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, key, schedule))).To(BeTrue())
	})
	return schedule
}

func createTimeChaosSchedule(name, interval, duration string, policy v1alpha1.ConcurrencyPolicy) *v1alpha1.Schedule {
	GinkgoHelper()
	return createSchedule(&v1alpha1.Schedule{
		Name:      name,
		Namespace: "default",
		Spec: v1alpha1.ScheduleSpec{
			Schedule:          "@every " + interval,
			ConcurrencyPolicy: policy,
			HistoryLimit:      2,
			Type:              v1alpha1.ScheduleTypeTimeChaos,
			TimeChaos: &v1alpha1.TimeChaosSpec{
				TimeOffset: "100ms",
				ClockIds:   []string{"CLOCK_REALTIME"},
				Duration:   &duration,
				Mode:       v1alpha1.OneMode,
			},
		},
		Status: v1alpha1.ScheduleStatus{LastScheduleTime: metav1.Now()},
	})
}

func createWorkflowSchedule(name string, policy v1alpha1.ConcurrencyPolicy, templates ...v1alpha1.Template) *v1alpha1.Schedule {
	GinkgoHelper()
	return createSchedule(&v1alpha1.Schedule{
		Name:      name,
		Namespace: "default",
		Spec: v1alpha1.ScheduleSpec{
			Schedule:          "@every 3s",
			ConcurrencyPolicy: policy,
			HistoryLimit:      2,
			Type:              v1alpha1.ScheduleTypeWorkflow,
			Workflow:          &v1alpha1.WorkflowSpec{Entry: "the-entry", Templates: templates},
		},
	})
}

func activeJobs(schedule *v1alpha1.Schedule) func() ([]corev1.ObjectReference, error) {
	key := client.ObjectKeyFromObject(schedule)
	return func() ([]corev1.ObjectReference, error) {
		err := k8sClient.Get(context.Background(), key, schedule)
		return schedule.Status.Active, err
	}
}

func expectNoOverlap(schedule *v1alpha1.Schedule, window time.Duration) {
	GinkgoHelper()
	active := activeJobs(schedule)
	Eventually(active, time.Minute, time.Second).Should(HaveLen(1))
	Consistently(active, window, time.Second).Should(HaveLen(1))
}

func expectGarbageCollection(schedule *v1alpha1.Schedule) {
	GinkgoHelper()
	active := activeJobs(schedule)
	Eventually(active, time.Minute, time.Second).ShouldNot(BeEmpty())
	first := schedule.Status.Active[0].Name

	// A full history alone can pass before the first collection.
	Eventually(active, time.Minute, time.Second).Should(And(
		HaveLen(2),
		Not(ContainElement(HaveField("Name", first))),
	))
}

var _ = Describe("Schedule", func() {
	Context("TimeChaos", func() {
		It("forbids concurrent experiments", func() {
			schedule := createTimeChaosSchedule("foo1", "1s", "100s", v1alpha1.ForbidConcurrent)
			expectNoOverlap(schedule, 5*time.Second)
		})

		It("keeps running experiments beyond the history limit", func() {
			schedule := createTimeChaosSchedule("foo2", "2s", "100s", v1alpha1.AllowConcurrent)
			Eventually(activeJobs(schedule), time.Minute, 5*time.Second).Should(
				WithTransform(func(jobs []corev1.ObjectReference) int { return len(jobs) }, BeNumerically(">=", 4)),
			)
		})

		It("collects finished experiments beyond the history limit", func() {
			schedule := createTimeChaosSchedule("foo3", "3s", "1s", v1alpha1.AllowConcurrent)
			expectGarbageCollection(schedule)
		})
	})

	Context("Workflow", func() {
		It("forbids concurrent workflows", func() {
			schedule := createWorkflowSchedule("foo10", v1alpha1.ForbidConcurrent,
				v1alpha1.Template{Name: "the-entry", Type: v1alpha1.TypeSerial, Deadline: new("10000s"), Children: []string{"hardwork"}},
				v1alpha1.Template{Name: "hardwork", Type: v1alpha1.TypeSuspend, Deadline: new("10000s")},
			)
			expectNoOverlap(schedule, 10*time.Second)
		})

		It("collects finished workflows beyond the history limit", func() {
			schedule := createWorkflowSchedule("foo11", v1alpha1.AllowConcurrent,
				v1alpha1.Template{Name: "the-entry", Type: v1alpha1.TypeSerial, Deadline: new("1s")},
			)
			expectGarbageCollection(schedule)
		})
	})
})
