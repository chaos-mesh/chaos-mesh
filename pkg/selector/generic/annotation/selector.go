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

// Package annotation matches Kubernetes objects against annotation selectors.
package annotation

import (
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/generic"
)

const Name = "annotation"

type annotationSelector struct {
	annotations map[string]string
}

var _ generic.Selector = &annotationSelector{}

func (s *annotationSelector) ListOption() client.ListOption {
	return nil
}

func (s *annotationSelector) ListFunc(_ client.Reader) generic.ListFunc {
	return nil
}

func (s *annotationSelector) Match(obj client.Object) bool {
	if len(s.annotations) == 0 {
		return true
	}
	annotations := obj.GetAnnotations()
	for k, expected := range s.annotations {
		actual, ok := annotations[k]
		if !ok || actual != expected {
			return false
		}
	}
	return true
}

func New(spec v1alpha1.GenericSelectorSpec, _ generic.Option) (generic.Selector, error) {
	annotations := make(map[string]string, len(spec.AnnotationSelectors))
	for k, v := range spec.AnnotationSelectors {
		if len(k) == 0 {
			continue
		}
		annotations[k] = v
	}
	return &annotationSelector{annotations: annotations}, nil
}
