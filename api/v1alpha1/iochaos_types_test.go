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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

// These tests are written in BDD-style using Ginkgo framework. Refer to
// http://onsi.github.io/ginkgo to learn more.

var _ = Describe("IOChaos", func() {
	var (
		key              types.NamespacedName
		created, fetched *IOChaos
	)

	BeforeEach(func() {
		// Add any setup steps that needs to be executed before each test
	})

	AfterEach(func() {
		// Add any teardown steps that needs to be executed after each test
	})

	Context("Create API", func() {

		It("rejects an empty volume path", func(ctx SpecContext) {
			experiment := &IOChaos{
				ObjectMeta: metav1.ObjectMeta{Name: "io-empty-volume", Namespace: "default"},
				Spec: IOChaosSpec{
					Action:            IoLatency,
					ContainerSelector: ContainerSelector{PodSelector: PodSelector{Mode: OneMode}},
				},
			}
			err := k8sClient.Create(ctx, experiment)
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected API validation error, got %v", err)
			Expect(err.Error()).To(ContainSubstring("spec.volumePath"))
		})

		It("preserves zero percent across a typed update", func() {
			obj := &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": SchemeGroupVersion.String(), "kind": "IOChaos",
				"metadata": map[string]any{"name": "io-zero-percent", "namespace": "default"},
				"spec": map[string]any{
					"mode": "one", "selector": map[string]any{}, "action": "latency",
					"volumePath": "/data", "percent": int64(0),
				},
			}}
			ctx := context.Background()
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())
			DeferCleanup(k8sClient.Delete, ctx, obj)
			key := types.NamespacedName{Namespace: obj.GetNamespace(), Name: obj.GetName()}
			var experiment IOChaos
			Expect(k8sClient.Get(ctx, key, &experiment)).To(Succeed())
			experiment.Labels = map[string]string{"updated": "true"}
			Expect(k8sClient.Update(ctx, &experiment)).To(Succeed())
			Expect(k8sClient.Get(ctx, key, obj)).To(Succeed())
			Expect(obj.Object["spec"]).To(HaveKeyWithValue("percent", int64(0)))
		})

		It("should create an object successfully", func() {
			key = types.NamespacedName{
				Name:      "foo",
				Namespace: "default",
			}

			created = &IOChaos{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "foo",
					Namespace: "default",
				},
				Spec: IOChaosSpec{
					Action:     IoLatency,
					VolumePath: "/data",
					ContainerSelector: ContainerSelector{
						PodSelector: PodSelector{
							Mode: OneMode,
						},
					},
				},
			}

			By("creating an API obj")
			Expect(k8sClient.Create(context.TODO(), created)).To(Succeed())

			fetched = &IOChaos{}
			Expect(k8sClient.Get(context.TODO(), key, fetched)).To(Succeed())
			Expect(fetched).To(Equal(created))
			Expect(fetched.Spec.Percent).To(HaveValue(Equal(100)))

			By("deleting the created object")
			Expect(k8sClient.Delete(context.TODO(), created)).To(Succeed())
			Expect(k8sClient.Get(context.TODO(), key, created)).ToNot(Succeed())
		})
	})
})
