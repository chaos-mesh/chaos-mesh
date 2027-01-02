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

// Package containerd adapts containerd for container inspection, termination, and pod sandbox PID lookup.
package containerd

import (
	"context"
	"fmt"
	"syscall"
	"time"

	containerd "github.com/containerd/containerd/v2/client"
	"github.com/containerd/errdefs"
	"github.com/pkg/errors"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

const (
	containerdProtocolPrefix = "containerd://"

	// containerKindLabel is a label key indicating container is sandbox container or application container
	// ref: https://github.com/containerd/containerd/blob/131286b17755467322f5fcc2bf90842d4c414b79/internal/cri/labels/labels.go#L31-L35
	containerKindLabel     = "io.cri-containerd.kind"
	containerKindContainer = "container"
	containerKindSandbox   = "sandbox"

	// podUIDLabel is the Kubernetes pod UID label set by CRI
	// ref: https://github.com/containerd/containerd/blob/c51560a662c872a25f130a1634ae75a14a14c9e4/internal/cri/types/labels.go#L39
	podUIDLabel = "io.kubernetes.pod.uid"
)

// ClientInterface represents the ContainerClient, it's used to simply unit test
type ClientInterface interface {
	LoadContainer(ctx context.Context, id string) (containerd.Container, error)
	Containers(ctx context.Context, filters ...string) ([]containerd.Container, error)
}

// Client can get information from containerd
type Client struct {
	client ClientInterface
}

// FormatContainerID strips protocol prefix from the container ID
func (c Client) FormatContainerID(_ context.Context, containerID string) (string, error) {
	if len(containerID) < len(containerdProtocolPrefix) {
		return "", errors.Errorf("container id %s is not a containerd container id", containerID)
	}
	if containerID[0:len(containerdProtocolPrefix)] != containerdProtocolPrefix {
		return "", errors.Errorf("expected %s but got %s", containerdProtocolPrefix, containerID[0:len(containerdProtocolPrefix)])
	}
	return containerID[len(containerdProtocolPrefix):], nil
}

// GetPidFromContainerID fetches PID according to container id
func (c Client) GetPidFromContainerID(ctx context.Context, containerID string) (uint32, error) {
	id, err := c.FormatContainerID(ctx, containerID)
	if err != nil {
		return 0, err
	}
	container, err := c.client.LoadContainer(ctx, id)
	if errdefs.IsNotFound(err) {
		return 0, fmt.Errorf("%w: %w", crerrors.ErrContainerNotFound, err)
	}
	if err != nil {
		return 0, err
	}
	task, err := container.Task(ctx, nil)
	if errdefs.IsNotFound(err) {
		return 0, fmt.Errorf("%w: %w", crerrors.ErrContainerNotRunning, err)
	}
	if err != nil {
		return 0, err
	}
	pid := task.Pid()
	if pid == 0 {
		return 0, crerrors.ErrContainerNotRunning
	}
	return pid, nil
}

// ContainerKillByContainerID kills container according to container id
func (c Client) ContainerKillByContainerID(ctx context.Context, containerID string) error {
	containerID, err := c.FormatContainerID(ctx, containerID)
	if err != nil {
		return err
	}

	container, err := c.client.LoadContainer(ctx, containerID)
	if err != nil {
		return err
	}
	task, err := container.Task(ctx, nil)
	if err != nil {
		return err
	}

	err = task.Kill(ctx, syscall.SIGKILL)

	return err
}

// ListContainerIDs lists all container IDs
func (c Client) ListContainerIDs(ctx context.Context) ([]string, error) {
	// filter sandbox containers
	// ref: https://github.com/containerd/containerd/blob/main/pkg/cri/server/helpers.go#L281-L285
	filter := fmt.Sprintf("labels.%q==%q", containerKindLabel, containerKindContainer)
	containers, err := c.client.Containers(ctx, filter)
	if err != nil {
		return nil, err
	}

	var ids []string
	for _, container := range containers {
		id := fmt.Sprintf("%s%s", containerdProtocolPrefix, container.ID())
		ids = append(ids, id)
	}
	return ids, nil
}

// GetLabelsFromContainerID returns the labels according to container ID
func (c Client) GetLabelsFromContainerID(ctx context.Context, containerID string) (map[string]string, error) {
	id, err := c.FormatContainerID(ctx, containerID)
	if err != nil {
		return nil, err
	}

	container, err := c.client.LoadContainer(ctx, id)
	if err != nil {
		return nil, err
	}

	labels, err := container.Labels(ctx)
	if err != nil {
		return nil, err
	}

	return labels, nil
}

// GetSandboxPidFromPodUID returns the PID of the sandbox (pause) container for the given pod.
// This container is always running, making it reliable for network operations
func (c Client) GetSandboxPidFromPodUID(ctx context.Context, podUID string) (uint32, error) {
	sandboxFilter := fmt.Sprintf("labels.%q==%q,labels.%q==%q", containerKindLabel, containerKindSandbox, podUIDLabel, podUID)

	containers, err := c.client.Containers(ctx, sandboxFilter)
	if err != nil {
		return 0, err
	}

	lookupErr := crerrors.ErrSandboxNotFound
	for _, container := range containers {
		labels, err := container.Labels(ctx)
		if err != nil || labels[podUIDLabel] != podUID {
			continue
		}
		task, err := container.Task(ctx, nil)
		if errdefs.IsNotFound(err) {
			// A previous sandbox for this UID may still be awaiting GC.
			lookupErr = fmt.Errorf("%w: %w", crerrors.ErrSandboxNotFound, err)
			continue
		}
		if err != nil {
			return 0, err
		}
		if task.Pid() != 0 {
			return task.Pid(), nil
		}
	}
	return 0, lookupErr
}

func New(address string, opts ...containerd.Opt) (*Client, error) {
	// Mock point to return error in unit test
	if err := mock.On("NewContainerdClientError"); err != nil {
		return nil, err.(error)
	}
	if client := mock.On("MockContainerdClient"); client != nil {
		return &Client{
			client.(ClientInterface),
		}, nil
	}

	c, err := containerd.New(address, opts...)
	if err != nil {
		return nil, err
	}
	// The SDK connects lazily, but daemon startup must fail if containerd stays unavailable.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.VersionService().Version(ctx, &emptypb.Empty{}, grpc.WaitForReady(true)); err != nil {
		_ = c.Close()
		return nil, errors.Wrap(err, "connect to containerd")
	}
	if ns := c.DefaultNamespace(); ns != "" {
		if _, err := c.NamespaceService().Labels(ctx, ns); err != nil {
			_ = c.Close()
			return nil, errors.Wrap(err, "get containerd namespace")
		}
	}

	return &Client{
		client: c,
	}, nil
}

// WithDefaultNamespace is an alias for the function in containerd with the same name
var WithDefaultNamespace = containerd.WithDefaultNamespace
