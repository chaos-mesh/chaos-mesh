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
	"context"
	"fmt"
	"testing"

	"github.com/containerd/containerd"
	"github.com/containerd/containerd/cio"
	"github.com/containerd/containerd/errdefs"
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

type stoppedSandbox struct{ test.MockContainer }

func (*stoppedSandbox) Task(context.Context, cio.Attach) (containerd.Task, error) {
	return nil, errdefs.ErrNotFound
}

type sandboxList struct{ test.MockClient }

func (*sandboxList) Containers(_ context.Context, filters ...string) ([]containerd.Container, error) {
	Expect(filters).To(ConsistOf(`labels."io.cri-containerd.kind"=="sandbox",labels."io.kubernetes.pod.uid"=="pod"`))
	return []containerd.Container{&stoppedSandbox{}, &test.MockContainer{}}, nil
}

var _ = Describe("containerd client", func() {
	DescribeTable("classifies missing containers and tasks", func(ctx SpecContext, point string, want error) {
		DeferCleanup(mock.With(point, errdefs.ErrNotFound))
		c := ContainerdClient{client: &test.MockClient{}}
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
		c := ContainerdClient{client: &test.MockClient{}}
		Expect(c.GetPidFromContainerID(ctx, "containerd://target")).Error().To(MatchError(crerrors.ErrContainerNotRunning))
	})

	Context("ContainerdClient GetPidFromContainerID", func() {
		It("should return the magic number 9527", func() {
			defer mock.With("pid", int(9527))()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			pid, err := c.GetPidFromContainerID(context.TODO(), "containerd://valid-container-id")
			Expect(err).To(BeNil())
			Expect(pid).To(Equal(uint32(9527)))
		})

		It("should error with wrong protocol", func() {
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetPidFromContainerID(context.TODO(), "docker://this-is-a-wrong-protocol")
			Expect(err).NotTo(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring(fmt.Sprintf("expected %s but got", containerdProtocolPrefix)))
		})

		It("should error with specified string", func() {
			errorStr := "this is a mocked error"
			mock.With("LoadContainerError", errors.New(errorStr))
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetPidFromContainerID(context.TODO(), "containerd://valid-container-id")
			Expect(err).NotTo(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(Equal(errorStr))
			mock.Reset("LoadContainerError")

			mock.With("TaskError", errors.New(errorStr))
			m = &test.MockClient{}
			c = ContainerdClient{client: m}
			_, err = c.GetPidFromContainerID(context.TODO(), "containerd://valid-container-id")
			Expect(err).NotTo(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(Equal(errorStr))
			mock.Reset("TaskError")
		})
	})

	Context("ContainerdClient ContainerKillByContainerID", func() {
		It("should work", func() {
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			err := c.ContainerKillByContainerID(context.TODO(), "containerd://valid-container-id")
			Expect(err).To(BeNil())
		})

		errorPoints := []string{"LoadContainer", "Task", "Kill"}
		for _, e := range errorPoints {
			It(fmt.Sprintf("should error on %s", e), func() {
				errorStr := fmt.Sprintf("this is a mocked error on %s", e)
				m := &test.MockClient{}
				c := ContainerdClient{client: m}
				defer mock.With(e+"Error", errors.New(errorStr))()
				err := c.ContainerKillByContainerID(context.TODO(), "containerd://valid-container-id")
				Expect(err).ToNot(BeNil())
				Expect(fmt.Sprintf("%s", err)).To(Equal(errorStr))
			})
		}

		It("should error on wrong protocol", func() {
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			err := c.ContainerKillByContainerID(context.TODO(), "docker://this-is-a-wrong-protocol")
			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring(fmt.Sprintf("expected %s but got", containerdProtocolPrefix)))
		})

		It("should error on short protocol", func() {
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			err := c.ContainerKillByContainerID(context.TODO(), "dock:")
			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring("is not a containerd container id"))
		})
	})

	Context("ContainerdClient ListContainerIDs", func() {
		It("should work", func() {
			containerID := "valid-container-id"
			containerIDWithPrefix := fmt.Sprintf("%s%s", containerdProtocolPrefix, containerID)
			defer mock.With("containerID", containerID)()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			containerIDs, err := c.ListContainerIDs(context.Background())

			Expect(err).To(BeNil())
			Expect(containerIDs).To(Equal([]string{containerIDWithPrefix}))
		})
	})

	Context("ContainerdClient GetLabelsFromContainerID", func() {
		It("should work", func() {
			sampleLabels := map[string]string{
				"io.kubernetes.pod.namespace":  "default",
				"io.kubernetes.pod.name":       "busybox-5f8dd756dd-6rjzw",
				"io.kubernetes.container.name": "busybox",
			}
			defer mock.With("labels", sampleLabels)()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			labels, err := c.GetLabelsFromContainerID(context.Background(), "containerd://valid-container-id")

			Expect(err).To(BeNil())
			Expect(labels).To(Equal(sampleLabels))
		})

		It("should error on wrong protocol", func() {
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetLabelsFromContainerID(context.Background(), "docker://this-is-a-wrong-protocol")

			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring(fmt.Sprintf("expected %s but got", containerdProtocolPrefix)))
		})

		It("should error on short protocol", func() {
			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetLabelsFromContainerID(context.TODO(), "dock:")

			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring("is not a containerd container id"))
		})
	})

	Context("ContainerdClient GetSandboxPidFromPodUID", func() {
		It("skips a stopped sandbox for the same pod", func() {
			defer mock.With("labels", map[string]string{podUIDLabel: "pod"})()
			defer mock.With("pid", 9527)()
			c := ContainerdClient{client: &sandboxList{}}
			Expect(c.GetSandboxPidFromPodUID(context.Background(), "pod")).To(Equal(uint32(9527)))
		})

		It("preserves both sandbox and task errors when only a stopped sandbox remains", func(ctx SpecContext) {
			DeferCleanup(mock.With("labels", map[string]string{podUIDLabel: "pod"}))
			DeferCleanup(mock.With("TaskError", errdefs.ErrNotFound))
			c := ContainerdClient{client: &test.MockClient{}}
			pid, err := c.GetSandboxPidFromPodUID(ctx, "pod")
			Expect(pid).To(BeZero())
			Expect(errors.Is(err, crerrors.ErrSandboxNotFound)).To(BeTrue())
			Expect(errdefs.IsNotFound(err)).To(BeTrue())
		})

		It("should return ErrSandboxNotFound when no sandbox exists", func() {
			defer mock.With("emptyContainers", true)()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetSandboxPidFromPodUID(context.TODO(), "nonexistent-pod-uid")

			Expect(err).NotTo(BeNil())
			Expect(errors.Is(err, crerrors.ErrSandboxNotFound)).To(BeTrue())
		})

		It("should return error when Containers() fails", func() {
			defer mock.With("ContainersError", errors.New("containerd connection failed"))()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetSandboxPidFromPodUID(context.TODO(), "test-pod-uid")

			Expect(err).NotTo(BeNil())
			Expect(err.Error()).To(ContainSubstring("containerd connection failed"))
		})

		It("should return ErrSandboxNotFound when pod UID does not match", func() {
			defer mock.With("labels", map[string]string{
				"io.kubernetes.pod.uid": "other-pod-uid",
			})()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetSandboxPidFromPodUID(context.TODO(), "my-pod-uid")

			Expect(err).NotTo(BeNil())
			Expect(errors.Is(err, crerrors.ErrSandboxNotFound)).To(BeTrue())
		})

		It("should skip container when Labels() fails", func() {
			defer mock.With("LabelsError", errors.New("labels unavailable"))()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetSandboxPidFromPodUID(context.TODO(), "my-pod-uid")

			Expect(err).NotTo(BeNil())
			Expect(errors.Is(err, crerrors.ErrSandboxNotFound)).To(BeTrue())
		})

		It("should return error when Task() fails after pod UID match", func() {
			defer mock.With("labels", map[string]string{
				"io.kubernetes.pod.uid": "my-pod-uid",
			})()
			defer mock.With("TaskError", errors.New("task crashed"))()

			m := &test.MockClient{}
			c := ContainerdClient{client: m}
			_, err := c.GetSandboxPidFromPodUID(context.TODO(), "my-pod-uid")

			Expect(err).NotTo(BeNil())
			Expect(err.Error()).To(ContainSubstring("task crashed"))
		})
	})
})
