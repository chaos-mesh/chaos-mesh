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

package genericwebhook

import (
	"reflect"
	"testing"

	"github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func TestBfs(t *testing.T) {
	t.Run("updates values and pointers", func(t *testing.T) {
		g := gomega.NewGomegaWithT(t)
		type mixed struct {
			A, B int
			C    *int
		}
		obj := &mixed{1, 3, new(4)}
		NewFieldWalker(obj, func(_ *field.Path, value any, _ *reflect.StructField) bool {
			*value.(*int) = 2
			return true
		}).Walk()
		g.Expect(obj).To(gomega.Equal(&mixed{2, 2, new(2)}))
	})

	type inner struct{ A, B int }
	type nested struct {
		A, B int
		C    inner
	}
	for _, tc := range []struct {
		name    string
		descend bool
		want    inner
	}{
		{"stop at nested struct", false, inner{3, 4}},
		{"visit nested fields", true, inner{2, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := gomega.NewGomegaWithT(t)
			obj := &nested{1, 5, inner{3, 4}}
			NewFieldWalker(obj, func(_ *field.Path, value any, _ *reflect.StructField) bool {
				if n, ok := value.(*int); ok {
					*n = 2
					return false
				}
				return tc.descend
			}).Walk()
			g.Expect(obj).To(gomega.Equal(&nested{2, 2, tc.want}))
		})
	}
}
