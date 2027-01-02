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

package diskloss

import (
	"context"
	"encoding/json"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	compute "google.golang.org/api/compute/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/gcpchaos/utils"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

// partiallyDetached means that only some of the disks are detached. The records controller
// recovers from it before it applies the chaos again or stops the experiment.
const partiallyDetached v1alpha1.Phase = "Injected/PartiallyDetached"

type Impl struct {
	client.Client

	Log logr.Logger
}

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, chaos v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	gcpchaos, ok := chaos.(*v1alpha1.GCPChaos)
	if !ok {
		err := errors.New("chaos is not gcpchaos")
		impl.Log.Error(err, "chaos is not GCPChaos", "chaos", chaos)
		return v1alpha1.NotInjected, err
	}
	computeService, err := utils.GetComputeService(ctx, impl.Client, gcpchaos)
	if err != nil {
		impl.Log.Error(err, "fail to get the compute service")
		return v1alpha1.NotInjected, err
	}

	var selected v1alpha1.GCPSelector
	err = json.Unmarshal([]byte(records[index].Id), &selected)
	if err != nil {
		impl.Log.Error(err, "fail to unmarshal the selector")
		return v1alpha1.NotInjected, err
	}

	instance, err := computeService.Instances.Get(selected.Project, selected.Zone, selected.Instance).Do()
	if err != nil {
		impl.Log.Error(err, "fail to get the instance")
		return v1alpha1.NotInjected, err
	}
	var (
		bytes         []byte
		attachedDisks = make(map[string]string, len(selected.DeviceNames))
		notFound      []string
		marshalErr    []string
	)
	for _, specDeviceName := range selected.DeviceNames {
		haveDisk := false
		for _, disk := range instance.Disks {
			if disk.DeviceName == specDeviceName {
				haveDisk = true
				bytes, err = json.Marshal(disk)
				if err != nil {
					marshalErr = append(marshalErr, err.Error())
				}
				attachedDisks[specDeviceName] = string(bytes)
				break
			}
		}
		if !haveDisk {
			notFound = append(notFound, specDeviceName)
		}
	}
	if len(notFound) != 0 {
		err = errors.Errorf("instance (%s) does not have the disk (%s)", selected.Instance, notFound)
		impl.Log.Error(err, "the instance does not have the disk")
		return v1alpha1.NotInjected, err
	}
	if len(marshalErr) != 0 {
		err = errors.Errorf("instance (%s), marshal disk info error (%s)", selected.Instance, marshalErr)
		impl.Log.Error(err, "marshal disk info error")
		return v1alpha1.NotInjected, err
	}

	// Save only the disks that were detached, so that recovery attaches exactly those.
	gcpchaos.Status.AttachedDisksStrings = nil
	for _, specDeviceName := range selected.DeviceNames {
		_, err = computeService.Instances.DetachDisk(selected.Project, selected.Zone, selected.Instance, specDeviceName).Do()
		if err != nil {
			impl.Log.Error(err, "fail to detach the disk")
			if len(gcpchaos.Status.AttachedDisksStrings) != 0 {
				return partiallyDetached, err
			}
			return v1alpha1.NotInjected, err
		}
		gcpchaos.Status.AttachedDisksStrings = append(gcpchaos.Status.AttachedDisksStrings, attachedDisks[specDeviceName])
	}

	return v1alpha1.Injected, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, chaos v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	gcpchaos, ok := chaos.(*v1alpha1.GCPChaos)
	if !ok {
		err := errors.New("chaos is not gcpchaos")
		impl.Log.Error(err, "chaos is not GCPChaos", "chaos", chaos)
		return records[index].Phase, err
	}
	computeService, err := utils.GetComputeService(ctx, impl.Client, gcpchaos)
	if err != nil {
		impl.Log.Error(err, "fail to get the compute service")
		return records[index].Phase, err
	}
	var selected v1alpha1.GCPSelector
	err = json.Unmarshal([]byte(records[index].Id), &selected)
	if err != nil {
		impl.Log.Error(err, "fail to unmarshal the selector")
		return v1alpha1.NotInjected, err
	}

	phase := records[index].Phase
	for _, attachedDiskString := range gcpchaos.Status.AttachedDisksStrings {
		// Fields omitted from the saved JSON keep their old value, so each disk needs its own variable.
		var disk compute.AttachedDisk
		err = json.Unmarshal([]byte(attachedDiskString), &disk)
		if err != nil {
			impl.Log.Error(err, "fail to unmarshal the disk info")
			return phase, err
		}
		_, err = computeService.Instances.AttachDisk(selected.Project, selected.Zone, selected.Instance, &disk).Do()
		if err != nil {
			impl.Log.Error(err, "fail to attach the disk to the instance")
			return phase, err
		}
		// A retry must not attach this disk again.
		gcpchaos.Status.AttachedDisksStrings = gcpchaos.Status.AttachedDisksStrings[1:]
		phase = partiallyDetached
	}
	return v1alpha1.NotInjected, nil
}

func NewImpl(c client.Client, log logr.Logger) *Impl {
	return &Impl{
		Client: c,
		Log:    log.WithName("diskloss"),
	}
}
