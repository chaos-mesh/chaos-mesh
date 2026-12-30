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
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var _ = Describe("HTTPChaos Webhook", func() {
	Context("webhook.Validator of httpchaos", func() {
		DescribeTable("validates HTTP request and response fields",
			func(ctx SpecContext, spec HTTPChaosSpec, wantErr string) {
				chaos := &HTTPChaos{Spec: spec}
				_, err := chaos.ValidateCreate(ctx, chaos)
				if wantErr == "" {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(MatchError(ContainSubstring(wantErr)))
				}
			},
			Entry("missing port", HTTPChaosSpec{Target: PodHttpRequest}, "port 0 is not supported"),
			Entry("negative port", HTTPChaosSpec{Target: PodHttpRequest, Port: -1}, "port -1 is not supported"),
			Entry("missing target", HTTPChaosSpec{Port: 80}, "target  is not supported"),
			Entry("case-sensitive target", HTTPChaosSpec{Port: 80, Target: "request"}, "target request is not supported"),
			Entry("GET request", HTTPChaosSpec{Port: 80, Target: PodHttpRequest, Method: new(http.MethodGet)}, ""),
			Entry("response ignores method", HTTPChaosSpec{Port: 80, Target: PodHttpResponse, Method: new("gET")}, ""),
			Entry("case-sensitive request method", HTTPChaosSpec{Port: 80, Target: PodHttpRequest, Method: new("gET")}, "method gET is not supported"),
			Entry("valid delay", HTTPChaosSpec{Port: 80, Target: PodHttpRequest, Delay: new("1s")}, ""),
			Entry("delay without unit", HTTPChaosSpec{Port: 80, Target: PodHttpRequest, Delay: new("1")}, "invalid duration 1"),
		)

		DescribeTable("validates patch actions",
			func(patch *PodHttpChaosPatchActions, wantErr string) {
				chaos := &HTTPChaos{
					ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault, Name: "patch-test"},
					Spec: HTTPChaosSpec{
						Port:                80,
						Target:              PodHttpRequest,
						PodHttpChaosActions: PodHttpChaosActions{Patch: patch},
					},
				}
				_, err := chaos.ValidateCreate(context.Background(), chaos)
				if wantErr == "" {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(MatchError(ContainSubstring(wantErr)))
				}
			},
			Entry("valid JSON object body, headers and queries", &PodHttpChaosPatchActions{
				Body:    &PodHttpChaosPatchBodyAction{Type: "JSON", Value: `{"status":"Failed"}`},
				Headers: [][]string{{"X-Test", "1"}, {"X-Empty-Val", ""}},
				Queries: [][]string{{"foo", "bar"}},
			}, ""),
			Entry("valid non-object RFC 7396 JSON value", &PodHttpChaosPatchActions{
				Body: &PodHttpChaosPatchBodyAction{Type: "JSON", Value: `["a", "b"]`},
			}, ""),
			Entry("empty patch body type", &PodHttpChaosPatchActions{
				Body: &PodHttpChaosPatchBodyAction{Type: "", Value: `{"a":1}`},
			}, "only JSON is supported"),
			Entry("unsupported patch body type", &PodHttpChaosPatchActions{
				Body: &PodHttpChaosPatchBodyAction{Type: "TEXT", Value: `{"a":1}`},
			}, "only JSON is supported"),
			Entry("empty patch body value", &PodHttpChaosPatchActions{
				Body: &PodHttpChaosPatchBodyAction{Type: "JSON", Value: ""},
			}, "patch body value must be valid JSON"),
			Entry("malformed patch body JSON", &PodHttpChaosPatchActions{
				Body: &PodHttpChaosPatchBodyAction{Type: "JSON", Value: `{invalid`},
			}, "patch body value must be valid JSON"),
			Entry("invalid patch header pair length", &PodHttpChaosPatchActions{
				Headers: [][]string{{"OnlyKey"}},
			}, "patch header must be a [key, value] pair"),
			Entry("empty patch header key", &PodHttpChaosPatchActions{
				Headers: [][]string{{"", "value"}},
			}, "patch header key cannot be empty"),
			Entry("invalid patch query pair length", &PodHttpChaosPatchActions{
				Queries: [][]string{{"k", "v", "extra"}},
			}, "patch query must be a [key, value] pair"),
			Entry("empty patch query key", &PodHttpChaosPatchActions{
				Queries: [][]string{{"", "bar"}},
			}, "patch query key cannot be empty"),
		)
	})
})
