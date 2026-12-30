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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = DescribeTable("GCPChaos rejects invalid specifications",
	func(ctx SpecContext, spec GCPChaosSpec, wantErr string) {
		chaos := &GCPChaos{Spec: spec}
		Expect(chaos.ValidateCreate(ctx, chaos)).Error().To(MatchError(ContainSubstring(wantErr)))
	},
	Entry("missing device names", GCPChaosSpec{Action: DiskLoss}, "at least one device name is required"),
	Entry("unknown action", GCPChaosSpec{Action: "unknown"}, "unknown action"),
)
