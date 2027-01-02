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

package provider

import (
	"context"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("UpdatedClient", func() {
	Context("UpdatedClient", func() {
		It("Data should always be updated", func() {
			obj := &corev1.ConfigMap{
				Namespace: "default",
				Name:      "test-configmap-update",
				Data: map[string]string{
					"test": "0",
				},
			}
			err := k8sClient.Create(context.TODO(), obj)
			Expect(err).ToNot(HaveOccurred())

			for i := 0; i <= 200; i++ {
				data := strconv.Itoa(i)

				obj.Data["test"] = data
				err = k8sClient.Update(context.TODO(), obj)
				Expect(err).ToNot(HaveOccurred())

				err = k8sClient.Get(context.TODO(), types.NamespacedName{
					Namespace: "default",
					Name:      "test-configmap-update",
				}, obj)
				Expect(err).ToNot(HaveOccurred())

				Expect(obj.Data["test"]).To(Equal(data))
			}

			err = k8sClient.Delete(context.TODO(), obj)
			Expect(err).ToNot(HaveOccurred())
		})

		It("Newer data should be returned", func() {
			obj := &corev1.ConfigMap{
				Namespace: "default",
				Name:      "test-configmap-another-update",
				Data: map[string]string{
					"test": "0",
				},
			}
			err := k8sClient.Create(context.TODO(), obj)
			Expect(err).ToNot(HaveOccurred())

			obj.Data["test"] = "1"
			err = k8sClient.Update(context.TODO(), obj)
			Expect(err).ToNot(HaveOccurred())

			key := types.NamespacedName{Namespace: obj.Namespace, Name: obj.Name}
			newObj := &corev1.ConfigMap{}
			err = k8sClient.Get(context.TODO(), key, newObj)
			Expect(err).ToNot(HaveOccurred())

			Expect(newObj.Data["test"]).To(Equal("1"))
			newObj.Data["test"] = "2"
			anotherCleanClient := mgr.GetClient()
			err = anotherCleanClient.Update(context.TODO(), newObj)
			Expect(err).ToNot(HaveOccurred())

			Eventually(func(g Gomega) {
				latest := &corev1.ConfigMap{}
				g.Expect(k8sClient.Get(context.TODO(), key, latest)).To(Succeed())
				g.Expect(latest.Data["test"]).To(Equal("2"))
			}, 5*time.Second, 50*time.Millisecond).Should(Succeed())
		})
	})
})
