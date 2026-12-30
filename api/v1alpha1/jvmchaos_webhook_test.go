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

var _ = Describe("jvmchaos_webhook", func() {
	Context("Defaulter", func() {
		It("set default namespace selector", func() {
			jvmchaos := &JVMChaos{
				Namespace: metav1.NamespaceDefault,
			}
			jvmchaos.Default(context.Background(), jvmchaos)
			Expect(jvmchaos.Spec.Selector.Namespaces[0]).To(Equal(metav1.NamespaceDefault))
		})
	})

	method := JVMParameter{Class: "Main", Method: "print"}
	DescribeTable("validates JVM action parameters",
		func(ctx SpecContext, action JVMChaosAction, params JVMParameter, wantErr string) {
			chaos := &JVMChaos{Spec: JVMChaosSpec{Action: action, JVMParameter: params}}
			_, err := chaos.ValidateCreate(ctx, chaos)
			if wantErr == "" {
				Expect(err).NotTo(HaveOccurred())
			} else {
				Expect(err).To(MatchError(ContainSubstring(wantErr)))
			}
		},
		Entry("valid latency", JVMLatencyAction, JVMParameter{Class: "Main", Method: "print", LatencyDuration: 1000}, ""),
		Entry("missing latency", JVMLatencyAction, method, "latency not provided"),
		Entry("missing return value", JVMReturnAction, method, "value not provided"),
		Entry("missing exception", JVMExceptionAction, method, "exception not provided"),
		Entry("missing class", JVMLatencyAction, JVMParameter{Method: "print", LatencyDuration: 1000}, "class not provided"),
		Entry("missing method", JVMLatencyAction, JVMParameter{Class: "Main", LatencyDuration: 1000}, "method not provided"),
		Entry("missing rule data", JVMRuleDataAction, JVMParameter{}, "rule data not provide"),
		Entry("missing stress target", JVMStressAction, JVMParameter{}, "must set one of cpu-count and mem-type"),
	)
})
