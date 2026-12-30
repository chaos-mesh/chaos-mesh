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

package graph

import (
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestGraph(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Graph Suite")
}

var _ = Describe("graph", func() {
	It("iterates over each source's edges in reverse insertion order", func() {
		g := NewGraph()
		g.Insert(1, 2)
		first := &Edge{Source: 1, Target: 2}
		Expect(g.IterFrom(1)).To(Equal(first))

		g.Insert(1, 3)
		g.Insert(4, 5)
		Expect(g.IterFrom(1)).To(Equal(&Edge{Source: 1, Target: 3, Next: first}))
		Expect(g.IterFrom(4)).To(Equal(&Edge{Source: 4, Target: 5}))
		Expect(g.IterFrom(99)).To(BeNil())
	})

	Context("Flatten", func() {
		logger := logr.Discard()

		It("should return empty slice when source has no edges", func() {
			g := NewGraph()
			result := g.Flatten(1, logger)
			Expect(result).To(BeEmpty())
		})

		It("should return all direct children when source has multiple edges", func() {
			g := NewGraph()
			g.Insert(1, 2)
			g.Insert(1, 3)

			result := g.Flatten(1, logger)
			Expect(result).To(ConsistOf(uint32(2), uint32(3)))
		})

		It("should include grandchildren in a multi-level tree", func() {
			g := NewGraph()
			g.Insert(1, 2)
			g.Insert(2, 4)
			g.Insert(2, 5)

			result := g.Flatten(1, logger)
			Expect(result).To(ConsistOf(uint32(2), uint32(4), uint32(5)))
		})

		It("should include all descendants in a deep chain", func() {
			g := NewGraph()
			g.Insert(1, 2)
			g.Insert(2, 3)
			g.Insert(3, 4)

			result := g.Flatten(1, logger)
			Expect(result).To(ConsistOf(uint32(2), uint32(3), uint32(4)))
		})
	})
})
