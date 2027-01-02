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

var _ = Describe("networkchaos_webhook", func() {
	Context("Defaulter", func() {
		It("set default namespace selector", func() {
			networkchaos := &NetworkChaos{
				Namespace: metav1.NamespaceDefault,
			}
			networkchaos.Default(context.Background(), networkchaos)
			Expect(networkchaos.Spec.Selector.Namespaces[0]).To(Equal(metav1.NamespaceDefault))
		})

		It("defaults network partitions to drop behavior", func() {
			networkchaos := &NetworkChaos{
				Namespace: metav1.NamespaceDefault,
				Spec: NetworkChaosSpec{
					Action: PartitionAction,
				},
			}
			networkchaos.Default(context.Background(), networkchaos)
			Expect(networkchaos.Spec.PartitionBehavior).To(Equal(DropPartitionBehavior))
		})

		It("set default DelaySpec", func() {
			networkchaos := &NetworkChaos{
				Namespace: metav1.NamespaceDefault,
				Spec: NetworkChaosSpec{
					TcParameter: TcParameter{
						Delay: &DelaySpec{
							Latency: "90ms",
						},
					},
				},
			}
			networkchaos.Default(context.Background(), networkchaos)
			Expect(string(networkchaos.Spec.Delay.Correlation)).To(Equal(DefaultCorrelation))
			Expect(string(networkchaos.Spec.Delay.Jitter)).To(Equal(DefaultJitter))
		})
	})

	DescribeTable("validates traffic control fields",
		func(ctx SpecContext, params TcParameter, fields ...string) {
			chaos := &NetworkChaos{Spec: NetworkChaosSpec{TcParameter: params}}
			_, err := chaos.ValidateCreate(ctx, chaos)
			for _, field := range fields {
				Expect(err).To(MatchError(ContainSubstring("Spec.TcParameter." + field + ":")))
			}
		},
		Entry("delay", TcParameter{Delay: &DelaySpec{Latency: "1S", Jitter: "1S", Correlation: "num"}},
			"Delay.Latency", "Delay.Jitter", "Delay.Correlation"),
		Entry("reorder", TcParameter{Delay: &DelaySpec{Reorder: &ReorderSpec{Reorder: "num", Correlation: "num"}}},
			"Delay.Reorder.Reorder", "Delay.Reorder.Correlation"),
		Entry("loss", TcParameter{Loss: &LossSpec{Loss: "num", Correlation: "num"}}, "Loss.Loss", "Loss.Correlation"),
		Entry("duplicate", TcParameter{Duplicate: &DuplicateSpec{Duplicate: "num", Correlation: "num"}}, "Duplicate.Duplicate", "Duplicate.Correlation"),
		Entry("corrupt", TcParameter{Corrupt: &CorruptSpec{Corrupt: "num", Correlation: "num"}}, "Corrupt.Corrupt", "Corrupt.Correlation"),
		Entry("bandwidth", TcParameter{Bandwidth: &BandwidthSpec{Rate: "10"}}, "Bandwidth.Rate"),
		Entry("rate", TcParameter{Rate: &RateSpec{Rate: "10"}}, "Rate.Rate"),
	)

	It("validates the target selector", func(ctx SpecContext) {
		chaos := &NetworkChaos{Spec: NetworkChaosSpec{Target: &PodSelector{Mode: FixedMode, Value: "0"}}}
		Expect(chaos.ValidateCreate(ctx, chaos)).Error().To(MatchError(ContainSubstring("Spec.Target.value")))
	})

	It("rejects external targets and requires a target for the from direction", func(ctx SpecContext) {
		chaos := &NetworkChaos{Spec: NetworkChaosSpec{Direction: From, ExternalTargets: []string{"8.8.8.8"}}}
		_, err := chaos.ValidateCreate(ctx, chaos)
		Expect(err).To(MatchError(ContainSubstring("external targets cannot be used")))
		Expect(err).To(MatchError(ContainSubstring("cannot be used when targets is empty")))
	})

	DescribeTable("checks rate units",
		func(rate string, valid bool) {
			ok, err := isValidRateUnit(rate)
			Expect(ok).To(Equal(valid))
			if valid {
				Expect(err).NotTo(HaveOccurred())
			} else {
				Expect(err).To(MatchError("invalid unit"))
			}
		},
		Entry("mixed case", "  10   mbPs  ", true),
		Entry("kbit", "  10   kbit  ", true),
		Entry("unknown unit", " 10 cpbs", false),
	)
})
