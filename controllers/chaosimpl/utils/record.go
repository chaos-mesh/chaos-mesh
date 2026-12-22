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

package utils

import (
	"context"

	"github.com/pkg/errors"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/chaosdaemon"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
	chaosdaemonclient "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/client"
)

type ContainerRecordDecoder struct {
	client.Client
	*chaosdaemon.ClientBuilder
}

func NewContainerRecordDecoder(c client.Client, builder *chaosdaemon.ClientBuilder) *ContainerRecordDecoder {
	return &ContainerRecordDecoder{
		Client:        c,
		ClientBuilder: builder,
	}
}

type DecodedContainerRecord struct {
	PbClient      chaosdaemonclient.ChaosDaemonClientInterface
	ContainerID   string
	ContainerName string
	Pod           *v1.Pod
}

func (d *ContainerRecordDecoder) DecodeContainerRecord(ctx context.Context, record *v1alpha1.Record, obj v1alpha1.InnerObject) (decoded DecodedContainerRecord, err error) {
	var pod v1.Pod
	podID, containerName, err := controller.ParseNamespacedNameContainer(record.Id)
	if err != nil {
		err = errors.Wrapf(ErrContainerNotFound, "container with id %s not found", record.Id)
		return
	}
	err = d.Client.Get(ctx, podID, &pod)
	if err != nil {
		if apierrors.IsNotFound(err) {
			err = errors.Wrapf(ErrContainerNotFound, "container with id %s not found", record.Id)
		}
		return
	}
	decoded.Pod = &pod
	statuses := pod.Status.ContainerStatuses
	if podChaos, ok := obj.(*v1alpha1.PodChaos); ok && podChaos.Spec.Action == v1alpha1.ContainerKillAction {
		for _, container := range pod.Spec.InitContainers {
			if container.Name == containerName && container.RestartPolicy != nil && *container.RestartPolicy == v1.ContainerRestartPolicyAlways {
				statuses = pod.Status.InitContainerStatuses
				break
			}
		}
	}

	for _, status := range statuses {
		if status.Name == containerName {
			decoded.ContainerID = status.ContainerID
			decoded.ContainerName = containerName
			break
		}
	}
	if len(decoded.ContainerID) == 0 {
		err = errors.Wrapf(ErrContainerNotFound, "container with id %s not found", record.Id)
		return
	}

	decoded.PbClient, err = d.ClientBuilder.Build(ctx, &pod, &types.NamespacedName{
		Namespace: obj.GetNamespace(),
		Name:      obj.GetName(),
	})
	if err != nil {
		return
	}

	return
}
