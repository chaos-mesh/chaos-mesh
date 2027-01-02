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

var _ = Describe("iochaos_webhook", func() {
	Context("Defaulter", func() {
		It("set default namespace selector", func() {
			iochaos := &IOChaos{
				Namespace: metav1.NamespaceDefault,
			}
			iochaos.Default(context.Background(), iochaos)
			Expect(iochaos.Spec.Selector.Namespaces[0]).To(Equal(metav1.NamespaceDefault))
		})
	})

	DescribeTable("rejects invalid I/O actions",
		func(ctx SpecContext, spec IOChaosSpec, wantErr string) {
			chaos := &IOChaos{Spec: spec}
			Expect(chaos.ValidateCreate(ctx, chaos)).Error().To(MatchError(ContainSubstring(wantErr)))
		},
		Entry("invalid delay", IOChaosSpec{Action: IoLatency, Delay: "1S"}, "parse duration field error"),
		Entry("fault with zero errno", IOChaosSpec{Action: IoFaults, Errno: 0}, "errno 0 is not supported"),
	)
})
