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

package common

import (
	"context"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func createTimeChaos(name, duration string) *v1alpha1.TimeChaos {
	GinkgoHelper()
	chaos := &v1alpha1.TimeChaos{
		Name:      name,
		Namespace: "default",
		Spec: v1alpha1.TimeChaosSpec{
			TimeOffset: "100ms",
			ClockIds:   []string{"CLOCK_REALTIME"},
			Duration:   &duration,
			Mode:       v1alpha1.OneMode,
		},
	}
	Expect(k8sClient.Create(context.Background(), chaos)).To(Succeed())
	DeferCleanup(func() error { return k8sClient.Delete(context.Background(), chaos) })
	return chaos
}

func waitForPhase(chaos *v1alpha1.TimeChaos, phase v1alpha1.DesiredPhase, timeout, interval time.Duration) {
	GinkgoHelper()
	key := client.ObjectKeyFromObject(chaos)
	Eventually(func() (v1alpha1.DesiredPhase, error) {
		err := k8sClient.Get(context.Background(), key, chaos)
		return chaos.Status.Experiment.DesiredPhase, err
	}, timeout, interval).Should(Equal(phase))
}

func setPaused(chaos *v1alpha1.TimeChaos, paused bool) {
	GinkgoHelper()
	ctx := context.Background()
	key := client.ObjectKeyFromObject(chaos)
	Expect(retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := k8sClient.Get(ctx, key, chaos); err != nil {
			return err
		}
		if chaos.Annotations == nil {
			chaos.Annotations = make(map[string]string)
		}
		chaos.Annotations[v1alpha1.PauseAnnotationKey] = strconv.FormatBool(paused)
		return k8sClient.Update(ctx, chaos)
	})).To(Succeed())
}

var _ = Describe("Desired phase", func() {
	It("runs the experiment and stops it after its duration", func() {
		chaos := createTimeChaos("foo1", "10s")
		waitForPhase(chaos, v1alpha1.RunningPhase, 10*time.Second, time.Second)
		waitForPhase(chaos, v1alpha1.StoppedPhase, 30*time.Second, time.Second)
	})

	It("stops and resumes the experiment when the pause annotation changes", func() {
		chaos := createTimeChaos("foo2", "1000s")
		waitForPhase(chaos, v1alpha1.RunningPhase, 10*time.Second, time.Second)

		setPaused(chaos, true)
		waitForPhase(chaos, v1alpha1.StoppedPhase, time.Minute, 5*time.Second)

		setPaused(chaos, false)
		waitForPhase(chaos, v1alpha1.RunningPhase, time.Minute, 5*time.Second)
	})
})
