// Copyright 2022 Chaos Mesh Authors.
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

package chaosdaemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/chaos-mesh/chaos-driver/pkg/client"
	"github.com/golang/protobuf/ptypes/empty"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

const chaosDaemonHelperCommand = "cdh"

type blockChaosDriver interface {
	InjectIOEMDelay(string, int, uint, int64, int64, float64) (int, error)
	Recover(int) error
	Close() error
}

func newBlockChaosDriver() (blockChaosDriver, error) {
	if fixture := mock.On("MockBlockChaosDriver"); fixture != nil {
		return fixture.(func() (blockChaosDriver, error))()
	}
	return client.New()
}

type blockDeviceRoots struct {
	dev, sysBlock string
}

func (s *DaemonServer) ApplyBlockChaos(ctx context.Context, req *pb.ApplyBlockChaosRequest) (*pb.ApplyBlockChaosResponse, error) {
	log := s.getLoggerFromContext(ctx)

	switch req.Action {
	case pb.ApplyBlockChaosRequest_Delay:
		return s.applyBlockDelay(ctx, req)
	case pb.ApplyBlockChaosRequest_Throttle:
		return s.applyBlockThrottle(ctx, req)
	default:
		log.Info("unknown block chaos action", "action", req.Action)
		return nil, errors.New("unknown action")
	}
}

func (s *DaemonServer) applyBlockDelay(ctx context.Context, req *pb.ApplyBlockChaosRequest) (*pb.ApplyBlockChaosResponse, error) {
	log := s.getLoggerFromContext(ctx)

	if req.Delay == nil {
		return nil, errors.New("block IO delay specification is required")
	}
	if req.VolumePathInContainer {
		return nil, errors.New("container mount volume paths are only supported for block throttle action")
	}

	volumeName, err := normalizeVolumeName(ctx, req.VolumePath)
	if err != nil {
		log.Error(err, "normalize volume name", "volumePath", req.VolumePath)
		return nil, err
	}

	roots := blockDeviceRoots{dev: "/dev", sysBlock: "/sys/block"}
	if fixture := mock.On("MockBlockDeviceRoots"); fixture != nil {
		roots = fixture.(blockDeviceRoots)
	}
	volumePath := filepath.Join(roots.dev, volumeName)
	err = enableIOEMElevator(filepath.Join(roots.sysBlock, volumeName, "queue", "scheduler"))
	if err != nil {
		log.Error(err, "error while enabling ioem elevator", "volumeName", volumeName)
		return nil, errors.Wrapf(err, "enable ioem elevator for volume %s", volumeName)
	}

	if _, err := os.Stat(volumePath); err != nil {
		log.Error(err, "error while getting stat of volume", "volumePath", volumePath)
		return nil, errors.Wrapf(err, "volume path %s does not exist", volumePath)
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		log.Error(err, "error while getting PID")
		return nil, err
	}

	c, err := newBlockChaosDriver()
	if err != nil {
		log.Error(err, "create chaos-driver client")
		return nil, err
	}
	defer c.Close()

	log.Info("Injecting IOEM Delay", "delay", req.Delay.Delay, "jitter", req.Delay.Jitter, "corr", req.Delay.Correlation)
	id, err := c.InjectIOEMDelay(volumePath, 0, uint(pid), req.Delay.Delay, req.Delay.Jitter, float64(req.Delay.Correlation))
	if err != nil {
		log.Error(err, "inject ioem delay")
		return nil, err
	}
	return &pb.ApplyBlockChaosResponse{InjectionId: int32(id)}, nil
}

func normalizeVolumeName(ctx context.Context, volumePath string) (string, error) {
	volumeName, err := bpm.DefaultProcessBuilder(chaosDaemonHelperCommand, "normalize-volume-name", volumePath).
		SetContext(ctx).
		SetNS(1, bpm.MountNS).
		EnableLocalMnt().
		Build(ctx).
		Output()
	if err != nil {
		return "", errors.Wrapf(err, "normalize volume name %s", volumePath)
	}

	return strings.Trim(string(volumeName), "\n\x00"), nil
}

func enableIOEMElevator(schedulerPath string) error {
	rawSchedulers, err := os.ReadFile(schedulerPath)
	if err != nil {
		return errors.Wrapf(err, "reading schedulers %s", schedulerPath)
	}

	schedulers := strings.Split(strings.Trim(string(rawSchedulers), " \x00\n"), " ")
	choosenScheduler := ""
	for _, scheduler := range schedulers {
		// TODO: record the current scheduler, and recover in the future
		// Bue it's hard to decide whether a block device is affected by chaos

		// The ioem scheduler without fault injection is only a simple FIFO,
		// which is nearly the same with none scheduler. But for HDD, the
		// none scheduler is much slower than other schedulers. For NVMe,
		// the default scheduler is none, and it's fine to keep ioem without
		// significant overhead.

		if strings.Contains(scheduler, "ioem") {
			choosenScheduler = scheduler // it's either ioem or ioem-mq
		}
	}

	if len(choosenScheduler) == 0 {
		return errors.New("ioem scheduler not found")
	}

	if choosenScheduler[0] == '[' && choosenScheduler[len(choosenScheduler)-1] == ']' {
		// it has aleady been enabled
		return nil
	}

	// it doesn't matter to pass any permission, because the file must exist
	err = os.WriteFile(schedulerPath, []byte(choosenScheduler), 0000)
	if err != nil {
		return errors.Wrapf(err, "writing %s to %s", choosenScheduler, schedulerPath)
	}

	return nil
}

func (s *DaemonServer) RecoverBlockChaos(ctx context.Context, req *pb.RecoverBlockChaosRequest) (*empty.Empty, error) {
	log := s.getLoggerFromContext(ctx)

	switch req.Action {
	case pb.ApplyBlockChaosRequest_Delay:
		c, err := newBlockChaosDriver()
		if err != nil {
			log.Error(err, "create chaos-driver client")
			return nil, err
		}
		defer c.Close()

		log.Info("Recovering IOEM", "injectionId", req.InjectionId)
		err = c.Recover(int(req.InjectionId))
		if err != nil {
			log.Error(err, "recover injection", "id", req.InjectionId)
			return nil, err
		}

		return &empty.Empty{}, nil
	case pb.ApplyBlockChaosRequest_Throttle:
		return s.recoverBlockThrottle(ctx, req)
	default:
		return nil, errors.New("unknown action")
	}
}
