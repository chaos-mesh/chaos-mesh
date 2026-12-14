// Copyright 2026 Chaos Mesh Authors.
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
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// These specs exercise the CRD schemas against the envtest API server,
// without the validating webhook.
var _ = Describe("CRD validation rules", func() {
	for _, kind := range []string{"HTTPChaos", "IOChaos", "JVMChaos"} {
		It("rejects "+kind+" without a spec", func(ctx SpecContext) {
			obj := &unstructured.Unstructured{}
			obj.SetGroupVersionKind(SchemeGroupVersion.WithKind(kind))
			obj.SetNamespace("default")
			obj.SetName("missing-spec")
			Expect(k8sClient.Create(ctx, obj)).To(MatchError(ContainSubstring("spec: Required value")))
		})
	}
})
