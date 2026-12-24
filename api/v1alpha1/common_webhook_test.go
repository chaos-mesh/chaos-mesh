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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

var _ = Describe("common_webhook", func() {
	Context("Defaulter", func() {
		It("set default namespace selector", func() {
			selector := &PodSelectorSpec{}
			selector.DefaultNamespace(metav1.NamespaceDefault)
			Expect(selector.Namespaces[0]).To(Equal(metav1.NamespaceDefault))
		})
	})
	Context("FloatStr validator", func() {
		It("accepts percentages in 0-100", func() {
			for _, v := range []string{"0", "0.5", "50", "100"} {
				value := FloatStr(v)
				Expect(value.Validate(nil, field.NewPath("loss"))).To(BeEmpty(), v)
			}
		})

		It("rejects percentages outside 0-100 and non-finite values", func() {
			for _, v := range []string{"150", "100.1", "-5", "-0.1", "NaN", "+Inf", "-Inf", "Inf", "abc", ""} {
				value := FloatStr(v)
				Expect(value.Validate(nil, field.NewPath("loss"))).NotTo(BeEmpty(), v)
			}
		})
	})
})
