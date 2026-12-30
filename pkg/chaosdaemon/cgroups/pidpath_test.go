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

package cgroups

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = DescribeTable("Parsing a cgroup v2 path", func(input, want string) {
	got, err := parseCgroupFromReader(strings.NewReader(input))
	if want == "" {
		Expect(err).To(MatchError("cgroup path not found"))
	} else {
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(got).To(Equal(want))
},
	Entry("valid path", "0::/user.slice/session-1.scope\n", "/user.slice/session-1.scope"),
	Entry("root path", "0::/\n", "/"),
	Entry("mixed controllers", "11:blkio:/system.slice\n10:memory:/system.slice\n0::/test.scope\n", "/test.scope"),
	Entry("colon in path", "0::/system.slice/test:worker.scope\n", "/system.slice/test:worker.scope"),
	Entry("skips malformed and unrelated lines", "invalidline\n0:/only-two-parts\n10::/other\n0:memory:/other\n0::/valid\n", "/valid"),
	Entry("missing v2 line", "11:blkio:/system.slice\n10:memory:/system.slice\n", ""),
	Entry("empty input", "", ""),
)
