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
	"sync"
	"syscall"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/golang/protobuf/ptypes/empty"
	"github.com/moby/sys/mountinfo"
	"github.com/pkg/errors"
	"golang.org/x/sys/unix"
	grpccodes "google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/cgroups"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

const maxTrackedRecoveredThrottles = 4096

type ioMaxLimits struct {
	rbps  uint64 // 0 means "max" (unlimited)
	wbps  uint64
	riops uint64
	wiops uint64
}

type throttleDeviceState struct {
	baseline ioMaxLimits
	active   map[string]ioMaxLimits
}

type blockThrottleRegistry struct {
	mu        sync.Mutex
	devices   map[string]*throttleDeviceState
	byID      map[string]string
	recovered map[string]struct{}
}

func (r *blockThrottleRegistry) initLocked() {
	if r.devices == nil {
		r.devices = make(map[string]*throttleDeviceState)
	}
	if r.byID == nil {
		r.byID = make(map[string]string)
	}
	if r.recovered == nil {
		r.recovered = make(map[string]struct{})
	}
}

func (r *blockThrottleRegistry) markRecoveredLocked(id string) {
	if len(r.recovered) >= maxTrackedRecoveredThrottles {
		r.recovered = make(map[string]struct{})
	}
	r.recovered[id] = struct{}{}
}

func (r *blockThrottleRegistry) dropThrottleLocked(id string) {
	if devKey, ok := r.byID[id]; ok {
		if st, exists := r.devices[devKey]; exists {
			delete(st.active, id)
			if len(st.active) == 0 {
				delete(r.devices, devKey)
			}
		}
		delete(r.byID, id)
	}
	r.markRecoveredLocked(id)
}

type blockThrottleEnv struct {
	procRoot          string
	devRoot           string
	sysBlock          string
	sysClassBlock     string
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
		devRoot:           "/dev",
		sysBlock:          "/sys/block",
		sysClassBlock:     "/sys/class/block",
		sysDevBlock:       "/sys/dev/block",
		cgroupRoot:        cgroupRoot,
		resolveCGroupPath: cgroups.V2PidGroupPath,
	}
}

func throttleStateKey(ioMaxPath, dev string) string {
	return ioMaxPath + "\x00" + dev
}

func fallbackThrottleID(containerID, volumePath string) string {
	return containerID + "\x00" + volumePath
}

func formatIOMaxLimit(value uint64) string {
	if value == 0 {
		return "max"
	}
	return strconv.FormatUint(value, 10)
}

func formatIOMaxRule(limits ioMaxLimits) string {
	return fmt.Sprintf(
		"rbps=%s wbps=%s riops=%s wiops=%s",
		formatIOMaxLimit(limits.rbps),
		formatIOMaxLimit(limits.wbps),
		formatIOMaxLimit(limits.riops),
		formatIOMaxLimit(limits.wiops),
	)
}

func formatIOMaxLine(dev string, limits ioMaxLimits) string {
	return fmt.Sprintf("%s %s\n", dev, formatIOMaxRule(limits))
}

func parseIOMaxValue(raw string) (uint64, error) {
	if raw == "max" {
		return 0, nil
	}
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, errors.Wrapf(err, "invalid io.max value %q", raw)
	}
	return v, nil
}

func parseIOMaxRule(raw string) (ioMaxLimits, error) {
	var limits ioMaxLimits
	fields := strings.Fields(raw)
	for i, field := range fields {
		if i == 0 && strings.Contains(field, ":") && !strings.Contains(field, "=") {
			continue
		}
		k, v, ok := strings.Cut(field, "=")
		if !ok {
			return ioMaxLimits{}, errors.Errorf("invalid io.max token %q", field)
		}
		parsed, err := parseIOMaxValue(v)
		if err != nil {
			return ioMaxLimits{}, err
		}
		switch k {
		case "rbps":
			limits.rbps = parsed
		case "wbps":
			limits.wbps = parsed
		case "riops":
			limits.riops = parsed
		case "wiops":
			limits.wiops = parsed
		}
	}
	return limits, nil
}

func minPositiveLimit(a, b uint64) uint64 {
	if a == 0 {
		return b
	}
	if b == 0 {
		return a
	}
	if a < b {
		return a
	}
	return b
}

func composeIOMaxLimits(base ioMaxLimits, active map[string]ioMaxLimits) ioMaxLimits {
	eff := base
	for _, req := range active {
		eff.rbps = minPositiveLimit(eff.rbps, req.rbps)
		eff.wbps = minPositiveLimit(eff.wbps, req.wbps)
		eff.riops = minPositiveLimit(eff.riops, req.riops)
		eff.wiops = minPositiveLimit(eff.wiops, req.wiops)
	}
	return eff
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

func validateMajorMinor(dev string) error {
	parts := strings.Split(dev, ":")
	if len(parts) != 2 {
		return errors.Errorf("invalid major:minor %q", dev)
	}
	if _, err := strconv.Atoi(parts[0]); err != nil {
		return errors.Errorf("invalid major number in %q", dev)
	}
	if _, err := strconv.Atoi(parts[1]); err != nil {
		return errors.Errorf("invalid minor number in %q", dev)
	}
	return nil
}

func isContainerGoneError(err error) bool {
	if err == nil {
		return false
	}
	if cerrdefs.IsNotFound(err) {
		return true
	}
	if st, ok := grpcstatus.FromError(err); ok && st.Code() == grpccodes.NotFound {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") ||
		strings.Contains(msg, "no such container") ||
		strings.Contains(msg, "container is not running")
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

	throttleID := req.ThrottleId
	if throttleID == "" {
		throttleID = fallbackThrottleID(req.ContainerId, req.VolumePath)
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

	dev, err := resolveBlockDeviceMajorMinor(ctx, env, pid, req.VolumePath, req.VolumePathInContainer)
	if err != nil {
		log.Error(err, "resolve block device major:minor", "volumePath", req.VolumePath, "inContainer", req.VolumePathInContainer, "pid", pid)
		return nil, err
	}

	reqLimits := ioMaxLimits{
		rbps:  req.Throttle.ReadBytesPerSecond,
		wbps:  req.Throttle.WriteBytesPerSecond,
		riops: req.Throttle.ReadIops,
		wiops: req.Throttle.WriteIops,
	}

	s.blockThrottle.mu.Lock()
	defer s.blockThrottle.mu.Unlock()
	s.blockThrottle.initLocked()

	existingContent, err := os.ReadFile(ioMaxPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.Wrapf(err, "cgroup v2 io.max not found at %s: ensure host uses cgroup v2 with the io controller enabled", ioMaxPath)
		}
		return nil, errors.Wrapf(err, "read cgroup v2 io.max at %s", ioMaxPath)
	}

	key := throttleStateKey(ioMaxPath, dev)
	state, exists := s.blockThrottle.devices[key]
	var baseline ioMaxLimits
	nextActive := make(map[string]ioMaxLimits)
	if exists {
		baseline = state.baseline
		for id, lim := range state.active {
			nextActive[id] = lim
		}
	} else {
		baseline, err = parseIOMaxRule(findIOMaxLine(string(existingContent), dev))
		if err != nil {
			return nil, errors.Wrapf(err, "parse existing cgroup v2 io.max line for %s", dev)
		}
	}
	nextActive[throttleID] = reqLimits

	effective := composeIOMaxLimits(baseline, nextActive)
	line := formatIOMaxLine(dev, effective)
	log.Info("Applying cgroup v2 block IO throttle", "ioMaxPath", ioMaxPath, "device", dev, "throttleId", throttleID, "rule", strings.TrimSpace(line))
	if err := os.WriteFile(ioMaxPath, []byte(line), 0644); err != nil {
		return nil, errors.Wrapf(err, "write cgroup v2 io.max rule %q to %s", strings.TrimSpace(line), ioMaxPath)
	}

	if !exists {
		state = &throttleDeviceState{
			baseline: baseline,
			active:   nextActive,
		}
		s.blockThrottle.devices[key] = state
	} else {
		state.active = nextActive
	}
	s.blockThrottle.byID[throttleID] = key
	delete(s.blockThrottle.recovered, throttleID)

	return &pb.ApplyBlockChaosResponse{
		InjectionId:  1,
		Device:       dev,
		OriginalRule: formatIOMaxRule(baseline),
	}, nil
}

func (s *DaemonServer) recoverBlockThrottle(ctx context.Context, req *pb.RecoverBlockChaosRequest) (*empty.Empty, error) {
	log := s.getLoggerFromContext(ctx)

	if req.ContainerId == "" {
		return nil, errors.New("container ID is required to recover block IO throttle")
	}
	if req.Device == "" && req.VolumePath == "" {
		return nil, errors.New("device or volume path is required to recover block IO throttle")
	}

	throttleID := req.ThrottleId
	if throttleID == "" {
		throttleID = fallbackThrottleID(req.ContainerId, req.VolumePath)
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		if isContainerGoneError(err) {
			s.blockThrottle.mu.Lock()
			s.blockThrottle.initLocked()
			s.blockThrottle.dropThrottleLocked(throttleID)
			s.blockThrottle.mu.Unlock()
			log.Info("target container already gone during block throttle recovery", "containerId", req.ContainerId, "throttleId", throttleID)
			return &empty.Empty{}, nil
		}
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
		s.blockThrottle.mu.Lock()
		s.blockThrottle.initLocked()
		s.blockThrottle.dropThrottleLocked(throttleID)
		s.blockThrottle.mu.Unlock()
		return &empty.Empty{}, nil
	} else if err != nil {
		return nil, errors.Wrapf(err, "stat cgroup v2 io.max at %s", ioMaxPath)
	}

	dev := req.Device
	if dev != "" {
		if err := validateMajorMinor(dev); err != nil {
			return nil, err
		}
	} else {
		dev, err = resolveBlockDeviceMajorMinor(ctx, env, pid, req.VolumePath, req.VolumePathInContainer)
		if err != nil {
			return nil, err
		}
	}

	s.blockThrottle.mu.Lock()
	defer s.blockThrottle.mu.Unlock()
	s.blockThrottle.initLocked()

	key := throttleStateKey(ioMaxPath, dev)
	state, exists := s.blockThrottle.devices[key]
	if exists {
		if _, active := state.active[throttleID]; active {
			remaining := make(map[string]ioMaxLimits, len(state.active)-1)
			for id, lim := range state.active {
				if id != throttleID {
					remaining[id] = lim
				}
			}
			targetLimits := composeIOMaxLimits(state.baseline, remaining)
			restoreLine := formatIOMaxLine(dev, targetLimits)
			log.Info("Recovering cgroup v2 block IO throttle", "ioMaxPath", ioMaxPath, "device", dev, "throttleId", throttleID, "rule", strings.TrimSpace(restoreLine))
			if err := os.WriteFile(ioMaxPath, []byte(restoreLine), 0644); err != nil && !os.IsNotExist(err) {
				return nil, errors.Wrapf(err, "restore cgroup v2 io.max rule %q to %s", strings.TrimSpace(restoreLine), ioMaxPath)
			}

			state.active = remaining
			delete(s.blockThrottle.byID, throttleID)
			if len(state.active) == 0 {
				delete(s.blockThrottle.devices, key)
			}
			s.blockThrottle.markRecoveredLocked(throttleID)
			return &empty.Empty{}, nil
		}
	}

	// Idempotent no-op when this injection was already recovered.
	if _, alreadyRecovered := s.blockThrottle.recovered[throttleID]; alreadyRecovered {
		return &empty.Empty{}, nil
	}

	// Do not clobber another active injection on the same cgroup+device (e.g. after daemon restart).
	if exists && len(state.active) > 0 {
		s.blockThrottle.markRecoveredLocked(throttleID)
		return &empty.Empty{}, nil
	}

	// Without persisted baseline metadata, avoid blindly clearing pre-existing limits to max.
	if !req.HasOriginalRule {
		s.blockThrottle.markRecoveredLocked(throttleID)
		return &empty.Empty{}, nil
	}

	origLimits, err := parseIOMaxRule(req.OriginalRule)
	if err != nil {
		return nil, errors.Wrapf(err, "parse persisted original io.max rule %q", req.OriginalRule)
	}
	restoreLine := formatIOMaxLine(dev, origLimits)
	log.Info("Recovering cgroup v2 block IO throttle from persisted baseline", "ioMaxPath", ioMaxPath, "device", dev, "throttleId", throttleID, "rule", strings.TrimSpace(restoreLine))
	if err := os.WriteFile(ioMaxPath, []byte(restoreLine), 0644); err != nil && !os.IsNotExist(err) {
		return nil, errors.Wrapf(err, "restore cgroup v2 io.max rule %q to %s", strings.TrimSpace(restoreLine), ioMaxPath)
	}
	s.blockThrottle.markRecoveredLocked(throttleID)
	return &empty.Empty{}, nil
}

func resolveBlockDeviceMajorMinor(ctx context.Context, env blockThrottleEnv, pid uint32, volumePath string, inContainer bool) (string, error) {
	if inContainer {
		return resolveContainerMountMajorMinor(env, pid, volumePath)
	}
	volumeName, err := normalizeVolumeName(ctx, volumePath)
	if err != nil {
		return "", err
	}
	return readSysBlockDev(filepath.Join(env.sysBlock, volumeName, "dev"))
}

func resolveContainerMountMajorMinor(env blockThrottleEnv, pid uint32, volumePath string) (string, error) {
	mountInfoPath := filepath.Join(env.procRoot, strconv.FormatUint(uint64(pid), 10), "mountinfo")
	file, err := os.Open(mountInfoPath)
	if err != nil {
		return "", errors.Wrapf(err, "open container mountinfo %s", mountInfoPath)
	}
	defer file.Close()

	cleanPath := filepath.Clean(volumePath)
	mounts, err := mountinfo.GetMountsFromReader(file, func(info *mountinfo.Info) (bool, bool) {
		if cleanPath == info.Mountpoint || info.Mountpoint == "/" || strings.HasPrefix(cleanPath, info.Mountpoint+"/") {
			return false, false
		}
		return true, false
	})
	if err != nil {
		return "", errors.Wrapf(err, "parse container mountinfo %s", mountInfoPath)
	}
	if len(mounts) == 0 {
		return "", errors.Errorf("no mount found in container pid %d for volume path %s", pid, volumePath)
	}

	best := mounts[0]
	for _, m := range mounts[1:] {
		if len(m.Mountpoint) > len(best.Mountpoint) {
			best = m
		}
	}
	if best.Major == 0 {
		if dev, ok, err := resolveAnonymousBlockSource(env, best); err != nil {
			return "", err
		} else if ok {
			return dev, nil
		}
		return "", errors.Errorf("volume path %s (mount %s, fstype %s) is not backed by a block device", volumePath, best.Mountpoint, best.FSType)
	}

	return resolveWholeDiskMajorMinor(env.sysDevBlock, best.Major, best.Minor)
}

// resolveAnonymousBlockSource resolves block-backed filesystems that report an anonymous
// major number 0 in mountinfo (such as Btrfs subvolumes whose Source is /dev/...).
func resolveAnonymousBlockSource(env blockThrottleEnv, info *mountinfo.Info) (string, bool, error) {
	if !strings.HasPrefix(info.Source, "/dev/") {
		return "", false, nil
	}

	devRoot := env.devRoot
	if devRoot == "" {
		devRoot = "/dev"
	}
	relSource := strings.TrimPrefix(info.Source, "/dev/")
	sourcePath := filepath.Join(devRoot, relSource)
	if resolved, err := filepath.EvalSymlinks(sourcePath); err == nil {
		sourcePath = resolved
	}

	// Prefer real block device node stat when available on a live host.
	var st syscall.Stat_t
	if err := syscall.Stat(sourcePath, &st); err == nil && (st.Mode&syscall.S_IFMT) == syscall.S_IFBLK {
		major := int(unix.Major(uint64(st.Rdev)))
		minor := int(unix.Minor(uint64(st.Rdev)))
		dev, err := resolveWholeDiskMajorMinor(env.sysDevBlock, major, minor)
		if err != nil {
			return "", true, err
		}
		return dev, true, nil
	}

	// Fallback to /sys/class/block/<name>/dev (handles block device symlinks and mock sysfs fixtures).
	sysClassBlock := env.sysClassBlock
	if sysClassBlock == "" {
		sysClassBlock = "/sys/class/block"
	}
	devID, err := readSysBlockDev(filepath.Join(sysClassBlock, filepath.Base(sourcePath), "dev"))
	if err != nil {
		return "", false, nil
	}
	parts := strings.Split(devID, ":")
	major, _ := strconv.Atoi(parts[0])
	minor, _ := strconv.Atoi(parts[1])
	dev, err := resolveWholeDiskMajorMinor(env.sysDevBlock, major, minor)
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
	if err := validateMajorMinor(dev); err != nil {
		return "", errors.Wrapf(err, "in %s", devPath)
	}
	return dev, nil
}
