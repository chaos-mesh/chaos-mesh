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

package docker

import (
	"context"
	"fmt"
	"testing"

	"github.com/moby/moby/api/types/container"
	dockerclient "github.com/moby/moby/client"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"

	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/test"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func TestDockerClient(t *testing.T) {
	RegisterFailHandler(Fail)

	RunSpecs(t, "Docker Container Client Test Suit")
}

type sandboxClient struct {
	*test.MockClient
	items []container.Summary
}

func (s *sandboxClient) ContainerList(_ context.Context, opts dockerclient.ContainerListOptions) (dockerclient.ContainerListResult, error) {
	Expect(opts.All).To(BeFalse())
	Expect(opts.Filters["label"]).To(HaveKey("io.kubernetes.docker.type=podsandbox"))
	Expect(opts.Filters["label"]).To(HaveKey("io.kubernetes.pod.uid=pod"))
	return dockerclient.ContainerListResult{Items: s.items}, nil
}

var _ = Describe("docker client", func() {
	It("finds only the running sandbox of the requested Pod", func() {
		m := &sandboxClient{items: []container.Summary{
			{ID: "app", Labels: map[string]string{containerKindLabel: "container", "io.kubernetes.pod.uid": "pod"}},
			{ID: "other", Labels: map[string]string{containerKindLabel: "podsandbox", "io.kubernetes.pod.uid": "other"}},
		}}
		c := Client{client: m}
		Expect(c.GetSandboxID(context.Background(), "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
		m.items = append(m.items, container.Summary{ID: "sandbox", Labels: map[string]string{containerKindLabel: "podsandbox", "io.kubernetes.pod.uid": "pod"}})
		Expect(c.GetSandboxID(context.Background(), "pod")).To(Equal("sandbox"))
	})

	It("inspects, lists and kills a container", func(ctx SpecContext) {
		const id = "valid-container-id"
		const containerID = dockerProtocolPrefix + id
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

	Context("DockerClient GetPidFromContainerID", func() {
		It("should error with wrong protocol", func() {
			m := &test.MockClient{}
			c := Client{client: m}
			_, err := c.GetPidFromContainerID(context.TODO(), "containerd://this-is-a-wrong-protocol")
			Expect(err).NotTo(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring(fmt.Sprintf("expected %s but got", dockerProtocolPrefix)))
		})

		It("should error on ContainerInspectError", func() {
			errorStr := "this is a mocked error"
			defer mock.With("ContainerInspectError", errors.New(errorStr))()
			m := &test.MockClient{}
			c := Client{client: m}
			_, err := c.GetPidFromContainerID(context.TODO(), "docker://valid-container-id")
			Expect(err).NotTo(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(Equal(errorStr))
		})
	})

	Context("DockerClient ContainerKillByContainerID", func() {
		It("should error on ContainerKill", func() {
			errorStr := "this is a mocked error on ContainerKill"
			m := &test.MockClient{}
			c := Client{client: m}
			defer mock.With("ContainerKillError", errors.New(errorStr))()
			err := c.ContainerKillByContainerID(context.TODO(), "docker://valid-container-id")
			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(Equal(errorStr))
		})

		It("should error on wrong protocol", func() {
			m := &test.MockClient{}
			c := Client{client: m}
			err := c.ContainerKillByContainerID(context.TODO(), "containerd://this-is-a-wrong-protocol")
			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring(fmt.Sprintf("expected %s but got", dockerProtocolPrefix)))
		})

		It("should error on short protocol", func() {
			m := &test.MockClient{}
			c := Client{client: m}
			err := c.ContainerKillByContainerID(context.TODO(), "dock:")
			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring("is not a docker container id"))
		})
	})

	Context("DockerClient GetLabelsFromContainerID", func() {
		It("should error on wrong protocol", func() {
			m := &test.MockClient{}
			c := Client{client: m}
			_, err := c.GetLabelsFromContainerID(context.Background(), "containerd://this-is-a-wrong-protocol")

			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring(fmt.Sprintf("expected %s but got", dockerProtocolPrefix)))
		})

		It("should error on short protocol", func() {
			m := &test.MockClient{}
			c := Client{client: m}
			_, err := c.GetLabelsFromContainerID(context.TODO(), "dock:")

			Expect(err).ToNot(BeNil())
			Expect(fmt.Sprintf("%s", err)).To(ContainSubstring("is not a docker container id"))
		})
	})
})
