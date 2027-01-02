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

package common

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/controllers/common/finalizers"
)

var _ = Describe("Finalizer", func() {
	It("adds the record finalizer", func() {
		chaos := createTimeChaos("final1", "1000s")
		key := client.ObjectKeyFromObject(chaos)
		Eventually(func() ([]string, error) {
			err := k8sClient.Get(context.Background(), key, chaos)
			return chaos.GetFinalizers(), err
		}, 10*time.Second, time.Second).Should(ContainElement(finalizers.RecordFinalizer))
	})
})
