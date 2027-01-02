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
//

package statuscheck

import (
	"context"
	"fmt"
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func statusCheckName(prefix string) string {
	return fmt.Sprintf("%s-%x", prefix, uint64(GinkgoRandomSeed()))
}

func createStatusCheck(prefix string, mode v1alpha1.StatusCheckMode, body string, successThreshold int, duration *string) *v1alpha1.StatusCheck {
	GinkgoHelper()
	check := &v1alpha1.StatusCheck{
		Name:      statusCheckName(prefix),
		Namespace: "default",
		Spec: v1alpha1.StatusCheckSpec{
			Mode:                mode,
			Type:                v1alpha1.TypeHTTP,
			IntervalSeconds:     1,
			TimeoutSeconds:      1,
			FailureThreshold:    3,
			SuccessThreshold:    successThreshold,
			RecordsHistoryLimit: 10,
			Duration:            duration,
			EmbedStatusCheck: &v1alpha1.EmbedStatusCheck{
				HTTPStatusCheck: &v1alpha1.HTTPStatusCheck{
					RequestUrl:  "http://123.123.123.123",
					RequestBody: body,
					Criteria:    v1alpha1.HTTPCriteria{StatusCode: "200"},
				},
			},
		},
	}
	Expect(k8sClient.Create(context.Background(), check)).To(Succeed())
	DeferCleanup(func() error { return k8sClient.Delete(context.Background(), check) })
	return check
}

func waitForConditions(check *v1alpha1.StatusCheck, timeout time.Duration, trueConditions ...v1alpha1.StatusCheckConditionType) {
	GinkgoHelper()
	var expected []any
	for _, kind := range []v1alpha1.StatusCheckConditionType{
		v1alpha1.StatusCheckConditionCompleted,
		v1alpha1.StatusCheckConditionSuccessThresholdExceed,
		v1alpha1.StatusCheckConditionFailureThresholdExceed,
		v1alpha1.StatusCheckConditionDurationExceed,
	} {
		status := corev1.ConditionFalse
		if slices.Contains(trueConditions, kind) {
			status = corev1.ConditionTrue
		}
		expected = append(expected, MatchFields(IgnoreExtras, Fields{
			"Type": Equal(kind), "Status": Equal(status),
		}))
	}

	key := client.ObjectKeyFromObject(check)
	Eventually(func() ([]v1alpha1.StatusCheckCondition, error) {
		err := k8sClient.Get(context.Background(), key, check)
		return check.Status.Conditions, err
	}, timeout, time.Second).Should(ConsistOf(expected...))
}

var _ = Describe("StatusCheck", func() {
	Context("Synchronous", func() {
		It("completes at the success threshold", func() {
			check := createStatusCheck("synchronous-success", v1alpha1.StatusCheckSynchronous, "success", 1, nil)
			waitForConditions(check, 5*time.Second,
				v1alpha1.StatusCheckConditionCompleted, v1alpha1.StatusCheckConditionSuccessThresholdExceed)
		})

		It("completes at the failure threshold", func() {
			check := createStatusCheck("synchronous-failure", v1alpha1.StatusCheckSynchronous, "failure", 1, nil)
			waitForConditions(check, 10*time.Second,
				v1alpha1.StatusCheckConditionCompleted, v1alpha1.StatusCheckConditionFailureThresholdExceed)
		})

		It("completes when the duration expires before either threshold", func() {
			check := createStatusCheck("synchronous-duration", v1alpha1.StatusCheckSynchronous, "success", 3, new("100ms"))
			waitForConditions(check, 10*time.Second,
				v1alpha1.StatusCheckConditionCompleted, v1alpha1.StatusCheckConditionDurationExceed)
		})
	})

	Context("Continuous", func() {
		It("keeps running after success until the duration expires", func() {
			check := createStatusCheck("continuous-success", v1alpha1.StatusCheckContinuous, "success", 1, new("10s"))
			waitForConditions(check, 5*time.Second, v1alpha1.StatusCheckConditionSuccessThresholdExceed)
			waitForConditions(check, 15*time.Second, v1alpha1.StatusCheckConditionCompleted,
				v1alpha1.StatusCheckConditionSuccessThresholdExceed, v1alpha1.StatusCheckConditionDurationExceed)
		})

		It("completes at the failure threshold before the duration expires", func() {
			check := createStatusCheck("continuous-failure", v1alpha1.StatusCheckContinuous, "failure", 1, new("10s"))
			waitForConditions(check, 10*time.Second,
				v1alpha1.StatusCheckConditionCompleted, v1alpha1.StatusCheckConditionFailureThresholdExceed)
		})
	})
})
