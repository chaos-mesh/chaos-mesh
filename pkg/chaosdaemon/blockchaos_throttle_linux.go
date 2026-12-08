// Copyright 2026 Chaos Mesh Authors.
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
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/golang/protobuf/ptypes/empty"
	"github.com/moby/sys/mountinfo"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/cgroups"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

type blockThrottleEnv struct {
	procRoot          string
	sysBlock          string
	sysDevBlock       string
	cgroupRoot        string
	resolveCGroupPath func(pid int) (string, error)
}

func defaultBlockThrottleEnv() blockThrottleEnv {
	if fixture := mock.On("MockBlockThrottleEnv"); fixture != nil {
		return fixture.(blockThrottleEnv)
	}
	cgroupRoot := "/host-sys/fs/cgroup"
	if _, err := os.Stat(cgroupRoot); err != nil {
		cgroupRoot = "/sys/fs/cgroup"
	}
	return blockThrottleEnv{
		procRoot:          "/proc",
		sysBlock:          "/sys/block",
		sysDevBlock:       "/sys/dev/block",
		cgroupRoot:        cgroupRoot,
		resolveCGroupPath: cgroups.V2PidGroupPath,
	}
}

func throttleStateKey(ioMaxPath, dev string) string {
	return ioMaxPath + "\x00" + dev
}

func formatIOMaxLimit(value uint64) string {
	if value == 0 {
		return "max"
	}
	return strconv.FormatUint(value, 10)
}

func formatIOMaxLine(dev string, throttle *pb.BlockThrottleSpec) string {
	if throttle == nil {
		return fmt.Sprintf("%s rbps=max wbps=max riops=max wiops=max\n", dev)
	}
	return fmt.Sprintf(
		"%s rbps=%s wbps=%s riops=%s wiops=%s\n",
		dev,
		formatIOMaxLimit(throttle.ReadBytesPerSecond),
		formatIOMaxLimit(throttle.WriteBytesPerSecond),
		formatIOMaxLimit(throttle.ReadIops),
		formatIOMaxLimit(throttle.WriteIops),
	)
}

func findIOMaxLine(content, dev string) string {
	prefix := dev + " "
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return trimmed
		}
	}
	return ""
}

func (s *DaemonServer) applyBlockThrottle(ctx context.Context, req *pb.ApplyBlockChaosRequest) (*pb.ApplyBlockChaosResponse, error) {
	log := s.getLoggerFromContext(ctx)

	if req.Throttle == nil {
		return nil, errors.New("block IO throttle specification is required")
	}
	if req.Throttle.ReadBytesPerSecond == 0 &&
		req.Throttle.WriteBytesPerSecond == 0 &&
		req.Throttle.ReadIops == 0 &&
		req.Throttle.WriteIops == 0 {
		return nil, errors.New("at least one block IO throttle limit must be greater than 0")
	}
	if req.VolumePath == "" {
		return nil, errors.New("volume path is required")
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		log.Error(err, "error while getting PID")
		return nil, err
	}

	env := defaultBlockThrottleEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return nil, errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	ioMaxPath := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"), "io.max")
	existingContent, err := os.ReadFile(ioMaxPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.Wrapf(err, "cgroup v2 io.max not found at %s: ensure host uses cgroup v2 with the io controller enabled", ioMaxPath)
		}
		return nil, errors.Wrapf(err, "read cgroup v2 io.max at %s", ioMaxPath)
	}

	dev, err := resolveBlockDeviceMajorMinor(ctx, env, pid, req.VolumePath)
	if err != nil {
		log.Error(err, "resolve block device major:minor", "volumePath", req.VolumePath, "pid", pid)
		return nil, err
	}

	key := throttleStateKey(ioMaxPath, dev)
	s.blockThrottleOriginals.LoadOrStore(key, findIOMaxLine(string(existingContent), dev))

	line := formatIOMaxLine(dev, req.Throttle)
	log.Info("Applying cgroup v2 block IO throttle", "ioMaxPath", ioMaxPath, "device", dev, "rule", strings.TrimSpace(line))
	if err := os.WriteFile(ioMaxPath, []byte(line), 0644); err != nil {
		return nil, errors.Wrapf(err, "write cgroup v2 io.max rule %q to %s", strings.TrimSpace(line), ioMaxPath)
	}

	return &pb.ApplyBlockChaosResponse{InjectionId: 1}, nil
}

func (s *DaemonServer) recoverBlockThrottle(ctx context.Context, req *pb.RecoverBlockChaosRequest) (*empty.Empty, error) {
	log := s.getLoggerFromContext(ctx)

	if req.ContainerId == "" {
		return nil, errors.New("container ID is required to recover block IO throttle")
	}
	if req.VolumePath == "" {
		return nil, errors.New("volume path is required to recover block IO throttle")
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		log.Error(err, "error while getting PID for block throttle recovery")
		return nil, err
	}

	env := defaultBlockThrottleEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return nil, errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	ioMaxPath := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"), "io.max")
	if _, err := os.Stat(ioMaxPath); os.IsNotExist(err) {
		return &empty.Empty{}, nil
	} else if err != nil {
		return nil, errors.Wrapf(err, "stat cgroup v2 io.max at %s", ioMaxPath)
	}

	dev, err := resolveBlockDeviceMajorMinor(ctx, env, pid, req.VolumePath)
	if err != nil {
		return nil, err
	}

	restoreLine := formatIOMaxLine(dev, nil)
	if orig, ok := s.blockThrottleOriginals.LoadAndDelete(throttleStateKey(ioMaxPath, dev)); ok {
		if origLine, valid := orig.(string); valid && origLine != "" {
			restoreLine = origLine + "\n"
		}
	}

	log.Info("Recovering cgroup v2 block IO throttle", "ioMaxPath", ioMaxPath, "device", dev, "rule", strings.TrimSpace(restoreLine))
	if err := os.WriteFile(ioMaxPath, []byte(restoreLine), 0644); err != nil {
		if os.IsNotExist(err) {
			return &empty.Empty{}, nil
		}
		return nil, errors.Wrapf(err, "restore cgroup v2 io.max rule %q to %s", strings.TrimSpace(restoreLine), ioMaxPath)
	}

	return &empty.Empty{}, nil
}

func resolveBlockDeviceMajorMinor(ctx context.Context, env blockThrottleEnv, pid uint32, volumePath string) (string, error) {
	if dev, matched, err := resolveContainerMountMajorMinor(env, pid, volumePath); err != nil {
		return "", err
	} else if matched {
		return dev, nil
	}

	volumeName, err := normalizeVolumeName(ctx, volumePath)
	if err != nil {
		return "", err
	}
	return readSysBlockDev(filepath.Join(env.sysBlock, volumeName, "dev"))
}

func resolveContainerMountMajorMinor(env blockThrottleEnv, pid uint32, volumePath string) (string, bool, error) {
	mountInfoPath := filepath.Join(env.procRoot, strconv.FormatUint(uint64(pid), 10), "mountinfo")
	file, err := os.Open(mountInfoPath)
	if err != nil {
		return "", false, nil
	}
	defer file.Close()

	cleanPath := filepath.Clean(volumePath)
	mounts, err := mountinfo.GetMountsFromReader(file, func(info *mountinfo.Info) (bool, bool) {
		if info.Mountpoint == "/" {
			return true, false
		}
		if cleanPath == info.Mountpoint || strings.HasPrefix(cleanPath, info.Mountpoint+"/") {
			return false, false
		}
		return true, false
	})
	if err != nil || len(mounts) == 0 {
		return "", false, nil
	}

	best := mounts[0]
	for _, m := range mounts[1:] {
		if len(m.Mountpoint) > len(best.Mountpoint) {
			best = m
		}
	}
	if best.Major == 0 {
		return "", true, errors.Errorf("volume path %s (mount %s, fstype %s) is not backed by a block device", volumePath, best.Mountpoint, best.FSType)
	}

	dev, err := resolveWholeDiskMajorMinor(env.sysDevBlock, best.Major, best.Minor)
	if err != nil {
		return "", true, err
	}
	return dev, true, nil
}

func resolveWholeDiskMajorMinor(sysDevBlock string, major, minor int) (string, error) {
	devID := fmt.Sprintf("%d:%d", major, minor)
	devDir := filepath.Join(sysDevBlock, devID)

	if _, err := os.Stat(filepath.Join(devDir, "partition")); err == nil {
		resolved, err := filepath.EvalSymlinks(devDir)
		if err != nil {
			return "", errors.Wrapf(err, "resolve sysfs block device symlink %s", devDir)
		}
		return readSysBlockDev(filepath.Join(filepath.Dir(resolved), "dev"))
	}

	if dev, err := readSysBlockDev(filepath.Join(devDir, "dev")); err == nil {
		return dev, nil
	}
	return devID, nil
}

func readSysBlockDev(devPath string) (string, error) {
	raw, err := os.ReadFile(devPath)
	if err != nil {
		return "", errors.Wrapf(err, "read block device major:minor from %s", devPath)
	}
	dev := strings.TrimSpace(string(raw))
	parts := strings.Split(dev, ":")
	if len(parts) != 2 {
		return "", errors.Errorf("invalid major:minor %q in %s", dev, devPath)
	}
	if _, err := strconv.Atoi(parts[0]); err != nil {
		return "", errors.Errorf("invalid major number in %q from %s", dev, devPath)
	}
	if _, err := strconv.Atoi(parts[1]); err != nil {
		return "", errors.Errorf("invalid minor number in %q from %s", dev, devPath)
	}
	return dev, nil
}
