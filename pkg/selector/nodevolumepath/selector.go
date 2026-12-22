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

// Package nodevolumepath resolves node volume paths for selected containers through host paths and persistent volume claims.
package nodevolumepath

import (
	"context"

	"github.com/pkg/errors"
	"go.uber.org/fx"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/container"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/generic"
)

var errNotSupported = errors.New("not supported")

// ContainerVolumePathPrefix marks volume paths that live in the target container's mount namespace
// (e.g. CSI PVCs and disk-backed emptyDir volumes) rather than the host node's filesystem.
const ContainerVolumePathPrefix = "container:"

type SelectImpl struct {
	c client.Client
	r client.Reader

	containerSelector *container.SelectImpl
	generic.Option
}

type NodeVolumePath struct {
	*container.Container

	// volumePath is a volumePath to the block device or directory on a node
	volumePath string
}

//revive:disable-next-line:var-naming Preserve the selector.Target identity contract.
func (n *NodeVolumePath) Id() string {
	// The path may contain "/", but it doesn't matter
	return n.Container.Id() + "/" + n.volumePath
}

func (impl *SelectImpl) Select(ctx context.Context, selector *v1alpha1.ContainerNodeVolumePathSelector) ([]*NodeVolumePath, error) {
	containers, err := impl.containerSelector.Select(ctx, &selector.ContainerSelector)
	if err != nil {
		return nil, err
	}

	var result []*NodeVolumePath
	for _, container := range containers {
		for _, volume := range container.Spec.Volumes {
			if volume.Name == selector.VolumeName {
				// Find the path of the volume
				// If the volume is a `HostPath`, the path is the `Path` field
				// If the volume is a `PersistentVolumeClaim`, we can get the path from the related `PersistentVolume`
				if volume.HostPath != nil {
					result = append(result, &NodeVolumePath{
						Container:  container,
						volumePath: volume.HostPath.Path,
					})
				} else if volume.PersistentVolumeClaim != nil {
					var pvc v1.PersistentVolumeClaim
					impl.c.Get(ctx, types.NamespacedName{
						Namespace: container.Namespace,
						Name:      volume.PersistentVolumeClaim.ClaimName,
					}, &pvc)
					if pvc.Status.Phase == v1.ClaimBound {
						var pv v1.PersistentVolume
						impl.c.Get(ctx, types.NamespacedName{
							Name: pvc.Spec.VolumeName,
						}, &pv)

						// Support HostPath, LocalVolume, and CSI PersistentVolumes.
						if pv.Spec.HostPath != nil {
							result = append(result, &NodeVolumePath{
								Container:  container,
								volumePath: pv.Spec.HostPath.Path,
							})
						} else if pv.Spec.Local != nil {
							result = append(result, &NodeVolumePath{
								Container:  container,
								volumePath: pv.Spec.Local.Path,
							})
						} else if pv.Spec.CSI != nil {
							mountPath, ok := containerMountPath(container, volume.Name)
							if !ok {
								return nil, errors.Wrapf(errNotSupported, "volume %s is not mounted in container %s", volume.Name, container.ContainerName)
							}
							result = append(result, &NodeVolumePath{
								Container:  container,
								volumePath: ContainerVolumePathPrefix + mountPath,
							})
						} else {
							return nil, errors.Wrap(errNotSupported, "unsupported PersistentVolume source")
						}
					} else {
						return nil, errors.Wrapf(errNotSupported, "PVC is not bounded yet: pvc phase: %s", pvc.Status.Phase)
					}
				} else if volume.EmptyDir != nil {
					if volume.EmptyDir.Medium == v1.StorageMediumMemory {
						return nil, errors.Wrap(errNotSupported, "memory-backed emptyDir volume is not backed by a block device")
					}
					mountPath, ok := containerMountPath(container, volume.Name)
					if !ok {
						return nil, errors.Wrapf(errNotSupported, "volume %s is not mounted in container %s", volume.Name, container.ContainerName)
					}
					result = append(result, &NodeVolumePath{
						Container:  container,
						volumePath: ContainerVolumePathPrefix + mountPath,
					})
				} else {
					return nil, errors.Wrapf(errNotSupported, "volume source is not supported")
				}
			}
		}
	}

	return result, nil
}

func containerMountPath(c *container.Container, volumeName string) (string, bool) {
	for _, spec := range c.Spec.Containers {
		if spec.Name != c.ContainerName {
			continue
		}
		for _, mount := range spec.VolumeMounts {
			if mount.Name == volumeName && mount.MountPath != "" {
				return mount.MountPath, true
			}
		}
	}
	return "", false
}

type Params struct {
	fx.In

	ContainerSelector *container.SelectImpl
	Client            client.Client
	Reader            client.Reader `name:"no-cache"`
}

func New(params Params) *SelectImpl {
	return &SelectImpl{
		params.Client,
		params.Reader,
		params.ContainerSelector,
		generic.Option{
			ClusterScoped:         config.ControllerCfg.ClusterScoped,
			TargetNamespace:       config.ControllerCfg.TargetNamespace,
			EnableFilterNamespace: config.ControllerCfg.EnableFilterNamespace,
		},
	}
}
