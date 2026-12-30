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

	It("rejects an invalid duration unit", func() {
		duration := Duration("400S")
		errs := duration.Validate(nil, field.NewPath("spec", "duration"))
		Expect(errs).To(ConsistOf(HaveField("Field", "spec.duration")))
	})

	DescribeTable("rejects invalid pod selector values",
		func(mode SelectorMode, value, detail string) {
			selector := PodSelector{Mode: mode, Value: value}
			errs := selector.Validate(nil, field.NewPath("spec"))
			Expect(errs).To(HaveLen(1))
			Expect(errs[0].Field).To(Equal("spec.value"))
			Expect(errs[0].Detail).To(ContainSubstring(detail))
		},
		Entry("zero count", FixedMode, "0", "greater than 0"),
		Entry("non-numeric count", FixedMode, "num", "parse value"),
		Entry("zero percentage", FixedPercentMode, "0", "(0,100]"),
		Entry("non-numeric percentage", FixedPercentMode, "num", "parse value"),
		Entry("percentage above 100", FixedPercentMode, "101", "(0,100]"),
		Entry("zero maximum", RandomMaxPercentMode, "0", "(0,100]"),
		Entry("non-numeric maximum", RandomMaxPercentMode, "num", "parse value"),
		Entry("maximum above 100", RandomMaxPercentMode, "101", "(0,100]"),
	)
})
