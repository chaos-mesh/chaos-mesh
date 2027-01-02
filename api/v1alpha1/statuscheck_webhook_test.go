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

package v1alpha1

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("statuscheck_webhook", func() {
	Context("webhook.Defaultor of statuscheck", func() {
		It("Default", func() {
			statusCheck := &StatusCheck{}
			statusCheck.Default(context.Background(), statusCheck)
			Expect(statusCheck.Spec.Mode).To(Equal(StatusCheckSynchronous))
		})
	})

	It("rejects an unknown type", func(ctx SpecContext) {
		check := &StatusCheck{Spec: StatusCheckSpec{Type: "CMD"}}
		Expect(check.ValidateCreate(ctx, check)).Error().To(MatchError(ContainSubstring("unrecognized type")))
	})

	It("rejects spec changes while allowing metadata-only updates", func(ctx SpecContext) {
		check := &StatusCheck{Spec: StatusCheckSpec{Type: TypeHTTP, Mode: StatusCheckSynchronous}}
		updated := check.DeepCopy()
		updated.Annotations = map[string]string{"note": "unchanged-spec"}
		Expect(check.ValidateUpdate(ctx, check, updated)).Error().NotTo(HaveOccurred())

		updated.Spec.Mode = StatusCheckContinuous
		Expect(check.ValidateUpdate(ctx, check, updated)).Error().To(MatchError("spec: Forbidden: spec is immutable; create a new StatusCheck to change it"))
	})

	const url = "http://1.1.1.1"
	DescribeTable("validates HTTP status checks",
		func(ctx SpecContext, requestURL, code, expression, wantErr string) {
			check := &StatusCheck{Spec: StatusCheckSpec{
				Type: TypeHTTP,
				EmbedStatusCheck: &EmbedStatusCheck{HTTPStatusCheck: &HTTPStatusCheck{
					RequestUrl: requestURL,
					Criteria:   HTTPCriteria{StatusCode: code, Expression: expression},
				}},
			}}
			_, err := check.ValidateCreate(ctx, check)
			if wantErr == "" {
				Expect(err).NotTo(HaveOccurred())
			} else {
				Expect(err).To(MatchError(ContainSubstring(wantErr)))
			}
		},
		Entry("single code", url, "200", "", ""),
		Entry("code range", url, "200-400", "", ""),
		Entry("invalid URL", "1.1.1.1", "200", "", "invalid http request url"),
		Entry("invalid code", url, "-1", "", "invalid status code"),
		Entry("invalid range", url, "200-x", "", "incorrect status code format"),
		Entry("boolean expression", url, "200", `double(response.data.result[0].value[1]) < 0.15`, ""),
		Entry("syntax error", url, "200", `response.status ==`, "invalid expression"),
		Entry("non-boolean expression", url, "200", `"ok"`, "expression must evaluate to a bool"),
	)
})
