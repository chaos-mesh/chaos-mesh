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

package containerd

import (
	"testing"

	"github.com/containerd/errdefs"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"

	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/test"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func TestContainerdClient(t *testing.T) {
	RegisterFailHandler(Fail)

	RunSpecs(t, "Containerd Container Client Test Suit")
}

var _ = Describe("containerd client", func() {
	It("inspects, lists and kills a container", func(ctx SpecContext) {
		const id = "valid-container-id"
		const containerID = containerdProtocolPrefix + id
		labels := map[string]string{"app": "busybox"}
		DeferCleanup(mock.With("pid", 9527))
		DeferCleanup(mock.With("labels", labels))
		DeferCleanup(mock.With("containerID", id))

		c := Client{client: &test.MockClient{}}
		Expect(c.GetPidFromContainerID(ctx, containerID)).To(Equal(uint32(9527)))
		Expect(c.GetLabelsFromContainerID(ctx, containerID)).To(Equal(labels))
		Expect(c.ListContainerIDs(ctx)).To(Equal([]string{containerID}))
		Expect(c.ContainerKillByContainerID(ctx, containerID)).To(Succeed())
	})

	DescribeTable("classifies missing containers and tasks", func(ctx SpecContext, point string, want error) {
		DeferCleanup(mock.With(point, errdefs.ErrNotFound))
		c := Client{client: &test.MockClient{}}
		pid, err := c.GetPidFromContainerID(ctx, "containerd://target")
		Expect(pid).To(BeZero())
		Expect(errors.Is(err, want)).To(BeTrue())
		Expect(errdefs.IsNotFound(err)).To(BeTrue())
	},
		Entry("missing container", "LoadContainerError", crerrors.ErrContainerNotFound),
		Entry("missing task", "TaskError", crerrors.ErrContainerNotRunning),
	)

	It("rejects a task with PID zero", func(ctx SpecContext) {
		DeferCleanup(mock.With("pid", 0))
		c := Client{client: &test.MockClient{}}
		Expect(c.GetPidFromContainerID(ctx, "containerd://target")).Error().To(MatchError(crerrors.ErrContainerNotRunning))
	})

	DescribeTable("propagates container operation errors", func(ctx SpecContext, point string) {
		const id = "containerd://valid-container-id"
		want := errors.New(point)
		DeferCleanup(mock.With(point, want))
		c := Client{client: &test.MockClient{}}
		if point != "KillError" {
			Expect(c.GetPidFromContainerID(ctx, id)).Error().To(MatchError(want))
		}
		Expect(c.ContainerKillByContainerID(ctx, id)).To(MatchError(want))
	},
		Entry("loading a container", "LoadContainerError"),
		Entry("getting its task", "TaskError"),
		Entry("killing its task", "KillError"),
	)

	DescribeTable("rejects invalid container IDs", func(ctx SpecContext, id, message string) {
		c := Client{client: &test.MockClient{}}
		want := MatchError(ContainSubstring(message))
		Expect(c.GetPidFromContainerID(ctx, id)).Error().To(want)
		Expect(c.ContainerKillByContainerID(ctx, id)).To(want)
		Expect(c.GetLabelsFromContainerID(ctx, id)).Error().To(want)
	},
		Entry("wrong protocol", "docker://wrong-protocol", "expected containerd:// but got"),
		Entry("short protocol", "dock:", "is not a containerd container id"),
	)

	Context("GetSandboxPidFromPodUID", func() {
		DescribeTable("returns ErrSandboxNotFound", func(ctx SpecContext, point string, value any) {
			DeferCleanup(mock.With(point, value))
			c := Client{client: &test.MockClient{}}
			Expect(c.GetSandboxPidFromPodUID(ctx, "my-pod-uid")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
		},
			Entry("no sandboxes", "emptyContainers", true),
			Entry("different pod", "labels", map[string]string{podUIDLabel: "other-pod-uid"}),
			Entry("unreadable labels", "LabelsError", errors.New("labels unavailable")),
		)

		DescribeTable("propagates sandbox lookup errors", func(ctx SpecContext, point string) {
			want := errors.New(point)
			DeferCleanup(mock.With("labels", map[string]string{podUIDLabel: "my-pod-uid"}))
			DeferCleanup(mock.With(point, want))
			c := Client{client: &test.MockClient{}}
			Expect(c.GetSandboxPidFromPodUID(ctx, "my-pod-uid")).Error().To(MatchError(want))
		},
			Entry("listing containers", "ContainersError"),
			Entry("getting the matching sandbox task", "TaskError"),
		)
	})
})
