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

package annotation

import (
	"testing"

	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/generic"
	"github.com/chaos-mesh/chaos-mesh/pkg/testutils"
)

func TestMatch(t *testing.T) {
	g := NewGomegaWithT(t)

	p2Selector, err := New(v1alpha1.GenericSelectorSpec{AnnotationSelectors: map[string]string{"p2": "p2"}}, generic.Option{})
	g.Expect(err).ShouldNot(HaveOccurred())

	emptySelector, err := New(v1alpha1.GenericSelectorSpec{}, generic.Option{})
	g.Expect(err).ShouldNot(HaveOccurred())

	pathSelector, err := New(v1alpha1.GenericSelectorSpec{AnnotationSelectors: map[string]string{
		"prometheus.io/path": "/metrics",
	}}, generic.Option{})
	g.Expect(err).ShouldNot(HaveOccurred())

	richValue := `{"url":"https://example.com/v1/health?a=1,b=2","note":"value longer than 63 characters with spaces and punctuation"}`
	richSelector, err := New(v1alpha1.GenericSelectorSpec{AnnotationSelectors: map[string]string{
		"prometheus.io/path": "/metrics",
		"example.com/config": richValue,
	}}, generic.Option{})
	g.Expect(err).ShouldNot(HaveOccurred())

	emptyValSelector, err := New(v1alpha1.GenericSelectorSpec{AnnotationSelectors: map[string]string{
		"example.com/flag": "",
	}}, generic.Option{})
	g.Expect(err).ShouldNot(HaveOccurred())

	tcs := []struct {
		name     string
		pod      v1.Pod
		selector generic.Selector
		match    bool
	}{
		{
			name:     "filter p2, exist p2 annotations",
			pod:      testutils.NewPod(testutils.PodArg{Name: "p2", Ans: map[string]string{"p2": "p2"}}),
			selector: p2Selector,
			match:    true,
		}, {
			name:     "filter p2, not exist p2 annotations",
			pod:      testutils.NewPod(testutils.PodArg{Name: "p1", Ans: map[string]string{"p1": "p1"}}),
			selector: p2Selector,
			match:    false,
		}, {
			name:     "empty filter",
			pod:      testutils.NewPod(testutils.PodArg{Name: "p1", Ans: map[string]string{"p1": "p1"}}),
			selector: emptySelector,
			match:    true,
		}, {
			name:     "filter slash path annotation, matched",
			pod:      testutils.NewPod(testutils.PodArg{Name: "prom", Ans: map[string]string{"prometheus.io/path": "/metrics"}}),
			selector: pathSelector,
			match:    true,
		}, {
			name:     "filter slash path annotation, mismatched value",
			pod:      testutils.NewPod(testutils.PodArg{Name: "prom", Ans: map[string]string{"prometheus.io/path": "/healthz"}}),
			selector: pathSelector,
			match:    false,
		}, {
			name: "filter multiple non-label annotation values, matched",
			pod: testutils.NewPod(testutils.PodArg{Name: "rich", Ans: map[string]string{
				"prometheus.io/path": "/metrics",
				"example.com/config": richValue,
			}}),
			selector: richSelector,
			match:    true,
		}, {
			name:     "filter multiple annotations, missing one key",
			pod:      testutils.NewPod(testutils.PodArg{Name: "partial", Ans: map[string]string{"prometheus.io/path": "/metrics"}}),
			selector: richSelector,
			match:    false,
		}, {
			name:     "filter empty string annotation value, key exists with empty value",
			pod:      testutils.NewPod(testutils.PodArg{Name: "empty-val", Ans: map[string]string{"example.com/flag": ""}}),
			selector: emptyValSelector,
			match:    true,
		}, {
			name:     "filter empty string annotation value, key absent",
			pod:      testutils.NewPod(testutils.PodArg{Name: "no-key", Ans: map[string]string{"other": "value"}}),
			selector: emptyValSelector,
			match:    false,
		}, {
			name:     "filter empty string annotation value, nil annotations",
			pod:      testutils.NewPod(testutils.PodArg{Name: "nil-ans"}),
			selector: emptyValSelector,
			match:    false,
		},
	}

	for _, tc := range tcs {
		g.Expect(tc.selector.Match(&tc.pod)).To(Equal(tc.match), tc.name)
	}
}
