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

package crclients

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/test"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func TestCrClients(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Container runtime clients")
}

var _ = Describe("CreateContainerRuntimeInfoClient", func() {
	DescribeTable("creates a Docker client", func(socket string) {
		_, err := CreateContainerRuntimeInfoClient(&CrClientConfig{
			Runtime:    ContainerRuntimeDocker,
			SocketPath: socket,
		})
		Expect(err).NotTo(HaveOccurred())
	},
		Entry("with the default socket", ""),
		Entry("with a custom socket", "/foo/bar/docker.socket"),
	)

	DescribeTable("creates a containerd client", func(socket, namespace string) {
		DeferCleanup(mock.With("MockContainerdClient", &test.MockClient{}))
		_, err := CreateContainerRuntimeInfoClient(&CrClientConfig{
			Runtime:      ContainerRuntimeContainerd,
			SocketPath:   socket,
			ContainerdNS: namespace,
		})
		Expect(err).NotTo(HaveOccurred())
	},
		Entry("with defaults", "", ""),
		Entry("with a custom socket", "/foo/bar/containerd.socket", ""),
		Entry("with a custom socket and namespace", "/foo/bar/containerd.socket", "chaos-mesh.org"),
	)

	It("returns the containerd construction error", func() {
		want := errors.New("containerd unavailable")
		DeferCleanup(mock.With("NewContainerdClientError", want))
		_, err := CreateContainerRuntimeInfoClient(&CrClientConfig{Runtime: ContainerRuntimeContainerd})
		Expect(err).To(MatchError(want))
	})
})
