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
	"encoding/json"
	"fmt"
	"net/http"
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
	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

const (
	maxTrackedRecoveredThrottles = 4096
	maxContainerSymlinkDepth     = 40
)

type ioMaxLimits struct {
	rbps  uint64 // 0 means "max" (unlimited)
	wbps  uint64
	riops uint64
	wiops uint64
}

type persistedIOMaxLimits struct {
	RBPS  uint64 `json:"rbps,omitempty"`
	WBPS  uint64 `json:"wbps,omitempty"`
	RIOPS uint64 `json:"riops,omitempty"`
	WIOPS uint64 `json:"wiops,omitempty"`
}

func toPersistedLimits(l ioMaxLimits) persistedIOMaxLimits {
	return persistedIOMaxLimits{
		RBPS:  l.rbps,
		WBPS:  l.wbps,
		RIOPS: l.riops,
		WIOPS: l.wiops,
	}
}

func fromPersistedLimits(l persistedIOMaxLimits) ioMaxLimits {
	return ioMaxLimits{
		rbps:  l.RBPS,
		wbps:  l.WBPS,
		riops: l.RIOPS,
		wiops: l.WIOPS,
	}
}

type persistedThrottleDeviceState struct {
	Baseline persistedIOMaxLimits            `json:"baseline"`
	Active   map[string]persistedIOMaxLimits `json:"active,omitempty"`
}

type persistedThrottleRegistry struct {
	Devices   map[string]persistedThrottleDeviceState `json:"devices,omitempty"`
	Recovered []string                                `json:"recovered,omitempty"`
}

type throttleDeviceState struct {
	baseline ioMaxLimits
	active   map[string]ioMaxLimits
}

type blockThrottleRegistry struct {
	mu         sync.Mutex
	loadedPath string
	devices    map[string]*throttleDeviceState
	byID       map[string]string
	recovered  map[string]struct{}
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

func (r *blockThrottleRegistry) markRecoveredAndSaveLocked(id, statePath string) error {
	var prevRecovered map[string]struct{}
	replaced := false
	_, hadID := r.recovered[id]
	if len(r.recovered) >= maxTrackedRecoveredThrottles {
		prevRecovered = r.recovered
		r.recovered = make(map[string]struct{}, 1)
		replaced = true
	}
	r.recovered[id] = struct{}{}
	if err := r.saveLocked(statePath); err != nil {
		if replaced {
			r.recovered = prevRecovered
		} else if !hadID {
			delete(r.recovered, id)
		}
		return err
	}
	return nil
}

func (r *blockThrottleRegistry) pruneStaleLocked() bool {
	changed := false
	for key, st := range r.devices {
		ioMaxPath, _, ok := splitThrottleStateKey(key)
		if !ok {
			continue
		}
		if _, err := os.Stat(ioMaxPath); os.IsNotExist(err) {
			for id := range st.active {
				delete(r.byID, id)
			}
			delete(r.devices, key)
			changed = true
		}
	}
	for id, key := range r.byID {
		if _, exists := r.devices[key]; !exists {
			delete(r.byID, id)
			changed = true
		}
	}
	return changed
}

func (r *blockThrottleRegistry) loadLocked(statePath string) error {
	r.initLocked()
	if statePath == "" || r.loadedPath == statePath {
		return nil
	}

	raw, err := os.ReadFile(statePath)
	if err != nil {
		if os.IsNotExist(err) {
			r.loadedPath = statePath
			return nil
		}
		return errors.Wrapf(err, "read block throttle state file %s", statePath)
	}

	var persisted persistedThrottleRegistry
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &persisted); err != nil {
			return errors.Wrapf(err, "parse block throttle state file %s", statePath)
		}
	}

	r.devices = make(map[string]*throttleDeviceState, len(persisted.Devices))
	r.byID = make(map[string]string)
	r.recovered = make(map[string]struct{}, len(persisted.Recovered))
	for key, devState := range persisted.Devices {
		if len(devState.Active) == 0 {
			continue
		}
		active := make(map[string]ioMaxLimits, len(devState.Active))
		for id, lim := range devState.Active {
			active[id] = fromPersistedLimits(lim)
			r.byID[id] = key
		}
		r.devices[key] = &throttleDeviceState{
			baseline: fromPersistedLimits(devState.Baseline),
			active:   active,
		}
	}
	for _, id := range persisted.Recovered {
		if len(r.recovered) < maxTrackedRecoveredThrottles {
			r.recovered[id] = struct{}{}
		}
	}
	r.loadedPath = statePath
	if r.pruneStaleLocked() {
		_ = r.saveLocked(statePath)
	}
	return nil
}

func (r *blockThrottleRegistry) saveLocked(statePath string) error {
	if statePath == "" {
		return nil
	}
	persisted := persistedThrottleRegistry{
		Devices:   make(map[string]persistedThrottleDeviceState, len(r.devices)),
		Recovered: make([]string, 0, len(r.recovered)),
	}
	for key, st := range r.devices {
		if len(st.active) == 0 {
			continue
		}
		active := make(map[string]persistedIOMaxLimits, len(st.active))
		for id, lim := range st.active {
			active[id] = toPersistedLimits(lim)
		}
		persisted.Devices[key] = persistedThrottleDeviceState{
			Baseline: toPersistedLimits(st.baseline),
			Active:   active,
		}
	}
	for id := range r.recovered {
		persisted.Recovered = append(persisted.Recovered, id)
	}

	data, err := json.Marshal(persisted)
	if err != nil {
		return errors.Wrap(err, "marshal block throttle state")
	}

	dir := filepath.Dir(statePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.Wrapf(err, "create block throttle state dir %s", dir)
	}
	tmpFile, err := os.CreateTemp(dir, ".block-throttle-state-*.tmp")
	if err != nil {
		return errors.Wrapf(err, "create temp block throttle state file in %s", dir)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return errors.Wrapf(err, "write temp block throttle state file %s", tmpPath)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return errors.Wrapf(err, "sync temp block throttle state file %s", tmpPath)
	}
	if err := tmpFile.Close(); err != nil {
		return errors.Wrapf(err, "close temp block throttle state file %s", tmpPath)
	}
	if err := os.Rename(tmpPath, statePath); err != nil {
		return errors.Wrapf(err, "replace block throttle state file %s", statePath)
	}
	cleanupTmp = false
	r.loadedPath = statePath
	return nil
}

type blockThrottleEnv struct {
	procRoot          string
	devRoot           string
	sysBlock          string
	sysClassBlock     string
	sysDevBlock       string
	cgroupRoot        string
	statePath         string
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
	statePath := "/host-run/chaos-mesh-block-throttle-state.json"
	if info, err := os.Stat("/host-run"); err != nil || !info.IsDir() {
		statePath = "/run/chaos-mesh/block-throttle-state.json"
	}
	return blockThrottleEnv{
		procRoot:          "/proc",
		devRoot:           "/dev",
		sysBlock:          "/sys/block",
		sysClassBlock:     "/sys/class/block",
		sysDevBlock:       "/sys/dev/block",
		cgroupRoot:        cgroupRoot,
		statePath:         statePath,
		resolveCGroupPath: cgroups.V2PidGroupPath,
	}
}

func throttleStateKey(ioMaxPath, dev string) string {
	return ioMaxPath + "\x00" + dev
}

func splitThrottleStateKey(key string) (string, string, bool) {
	return strings.Cut(key, "\x00")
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
	if errors.Is(err, crerrors.ErrContainerNotFound) {
		return true
	}
	var httpErr *crerrors.HTTPStatusError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusNotFound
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
		return nil, grpcstatus.Error(grpccodes.InvalidArgument, "block IO throttle specification is required")
	}
	if req.Throttle.ReadBytesPerSecond == 0 &&
		req.Throttle.WriteBytesPerSecond == 0 &&
		req.Throttle.ReadIops == 0 &&
		req.Throttle.WriteIops == 0 {
		return nil, grpcstatus.Error(grpccodes.InvalidArgument, "at least one block IO throttle limit must be greater than 0")
	}
	if req.VolumePath == "" {
		return nil, grpcstatus.Error(grpccodes.InvalidArgument, "volume path is required")
	}

	throttleID := req.ThrottleId
	if throttleID == "" {
		throttleID = fallbackThrottleID(req.ContainerId, req.VolumePath)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		log.Error(err, "error while getting PID")
		return nil, err
	}
	if pid == 0 {
		return nil, grpcstatus.Errorf(grpccodes.FailedPrecondition, "container %s is not running (pid=0)", req.ContainerId)
	}

	env := defaultBlockThrottleEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return nil, grpcstatus.Errorf(grpccodes.FailedPrecondition, "resolve cgroup v2 path for pid %d: %v", pid, err)
	}
	ioMaxPath := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"), "io.max")

	dev, err := resolveBlockDeviceMajorMinor(ctx, env, pid, req.VolumePath, req.VolumePathInContainer)
	if err != nil {
		log.Error(err, "resolve block device major:minor", "volumePath", req.VolumePath, "inContainer", req.VolumePathInContainer, "pid", pid)
		return nil, grpcstatus.Error(grpccodes.FailedPrecondition, err.Error())
	}

	reqLimits := ioMaxLimits{
		rbps:  req.Throttle.ReadBytesPerSecond,
		wbps:  req.Throttle.WriteBytesPerSecond,
		riops: req.Throttle.ReadIops,
		wiops: req.Throttle.WriteIops,
	}

	s.blockThrottle.mu.Lock()
	defer s.blockThrottle.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.blockThrottle.loadLocked(env.statePath); err != nil {
		return nil, err
	}
	s.blockThrottle.pruneStaleLocked()

	existingContent, err := os.ReadFile(ioMaxPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, grpcstatus.Errorf(grpccodes.FailedPrecondition, "cgroup v2 io.max not found at %s: ensure host uses cgroup v2 with the io controller enabled: %v", ioMaxPath, err)
		}
		return nil, errors.Wrapf(err, "read cgroup v2 io.max at %s", ioMaxPath)
	}

	key := throttleStateKey(ioMaxPath, dev)
	if prevKey, hadByID := s.blockThrottle.byID[throttleID]; hadByID && prevKey != key {
		// Reconcile the previous device binding before rebinding throttleID to a
		// different cgroup+device so one ID can never own two active device entries.
		if _, err := s.recoverTrackedThrottleLocked(env.statePath, throttleID, func(oldPath, oldDev, oldRule string) {
			log.Info("Releasing previous cgroup v2 block IO throttle before rebinding", "ioMaxPath", oldPath, "device", oldDev, "throttleId", throttleID, "rule", oldRule)
		}); err != nil {
			return nil, err
		}
	}

	state, exists := s.blockThrottle.devices[key]
	var prevActive map[string]ioMaxLimits
	var baseline ioMaxLimits
	nextActive := make(map[string]ioMaxLimits)
	if exists {
		baseline = state.baseline
		prevActive = state.active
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

	prevByID, hadByID := s.blockThrottle.byID[throttleID]
	_, wasRecovered := s.blockThrottle.recovered[throttleID]

	rollback := func() {
		if !exists {
			delete(s.blockThrottle.devices, key)
		} else {
			state.active = prevActive
		}
		if hadByID {
			s.blockThrottle.byID[throttleID] = prevByID
		} else {
			delete(s.blockThrottle.byID, throttleID)
		}
		if wasRecovered {
			s.blockThrottle.recovered[throttleID] = struct{}{}
		}
	}

	// Persist baseline and active throttle contribution before mutating io.max so a
	// daemon restart or lost RPC response cannot lose the original baseline or
	// clobber overlapping injections.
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

	if err := s.blockThrottle.saveLocked(env.statePath); err != nil {
		rollback()
		return nil, err
	}

	effective := composeIOMaxLimits(baseline, nextActive)
	line := formatIOMaxLine(dev, effective)
	log.Info("Applying cgroup v2 block IO throttle", "ioMaxPath", ioMaxPath, "device", dev, "throttleId", throttleID, "rule", strings.TrimSpace(line))
	if err := os.WriteFile(ioMaxPath, []byte(line), 0644); err != nil {
		rollback()
		_ = s.blockThrottle.saveLocked(env.statePath)
		return nil, errors.Wrapf(err, "write cgroup v2 io.max rule %q to %s", strings.TrimSpace(line), ioMaxPath)
	}

	return &pb.ApplyBlockChaosResponse{
		InjectionId:  1,
		Device:       dev,
		OriginalRule: formatIOMaxRule(baseline),
	}, nil
}

func (s *DaemonServer) recoverTrackedThrottleLocked(statePath, throttleID string, logFn func(ioMaxPath, dev, rule string)) (bool, error) {
	devKey, tracked := s.blockThrottle.byID[throttleID]
	if !tracked {
		return false, nil
	}
	state, exists := s.blockThrottle.devices[devKey]
	if !exists {
		delete(s.blockThrottle.byID, throttleID)
		return false, nil
	}
	if _, active := state.active[throttleID]; !active {
		delete(s.blockThrottle.byID, throttleID)
		return false, nil
	}

	ioMaxPath, dev, ok := splitThrottleStateKey(devKey)
	if !ok {
		return false, errors.Errorf("invalid block throttle state key %q", devKey)
	}

	remaining := make(map[string]ioMaxLimits, len(state.active)-1)
	for id, lim := range state.active {
		if id != throttleID {
			remaining[id] = lim
		}
	}
	targetLimits := composeIOMaxLimits(state.baseline, remaining)
	restoreLine := formatIOMaxLine(dev, targetLimits)
	logFn(ioMaxPath, dev, strings.TrimSpace(restoreLine))
	if err := os.WriteFile(ioMaxPath, []byte(restoreLine), 0644); err != nil && !os.IsNotExist(err) {
		return true, errors.Wrapf(err, "restore cgroup v2 io.max rule %q to %s", strings.TrimSpace(restoreLine), ioMaxPath)
	}

	prevActive := state.active
	prevRecovered := s.blockThrottle.recovered
	_, wasRecovered := s.blockThrottle.recovered[throttleID]

	state.active = remaining
	delete(s.blockThrottle.byID, throttleID)
	if len(state.active) == 0 {
		delete(s.blockThrottle.devices, devKey)
	}
	if len(s.blockThrottle.recovered) >= maxTrackedRecoveredThrottles {
		s.blockThrottle.recovered = make(map[string]struct{}, 1)
	}
	s.blockThrottle.recovered[throttleID] = struct{}{}

	if err := s.blockThrottle.saveLocked(statePath); err != nil {
		// Roll back in-memory removal so a subsequent retry re-persists cleanly
		// rather than short-circuiting on alreadyRecovered.
		state.active = prevActive
		s.blockThrottle.devices[devKey] = state
		s.blockThrottle.byID[throttleID] = devKey
		s.blockThrottle.recovered = prevRecovered
		if !wasRecovered {
			delete(s.blockThrottle.recovered, throttleID)
		}
		return true, err
	}
	return true, nil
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

	env := defaultBlockThrottleEnv()
	logRecover := func(ioMaxPath, dev, rule string) {
		log.Info("Recovering cgroup v2 block IO throttle", "ioMaxPath", ioMaxPath, "device", dev, "throttleId", throttleID, "rule", rule)
	}

	// Consult the persisted throttle registry first so pending recoveries from
	// failed device resolutions (e.g. NFS/tmpfs) or changed mounts do not fail
	// or resolve the wrong device before checking persisted state.
	s.blockThrottle.mu.Lock()
	if err := s.blockThrottle.loadLocked(env.statePath); err != nil {
		s.blockThrottle.mu.Unlock()
		return nil, err
	}
	pruned := s.blockThrottle.pruneStaleLocked()

	if handled, err := s.recoverTrackedThrottleLocked(env.statePath, throttleID, logRecover); handled {
		s.blockThrottle.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return &empty.Empty{}, nil
	}

	if _, alreadyRecovered := s.blockThrottle.recovered[throttleID]; alreadyRecovered {
		if pruned {
			_ = s.blockThrottle.saveLocked(env.statePath)
		}
		s.blockThrottle.mu.Unlock()
		return &empty.Empty{}, nil
	}

	// Without persisted baseline metadata and with no tracked active entry in the
	// durable registry, this throttle was never applied (or its cgroup already
	// disappeared and was pruned). Confirm no-op recovery without requiring writes
	// to state storage or re-resolving the volume.
	if !req.HasOriginalRule {
		s.blockThrottle.mu.Unlock()
		return &empty.Empty{}, nil
	}
	s.blockThrottle.mu.Unlock()

	markGoneRecovered := func() error {
		s.blockThrottle.mu.Lock()
		defer s.blockThrottle.mu.Unlock()
		if err := s.blockThrottle.loadLocked(env.statePath); err != nil {
			return err
		}
		s.blockThrottle.pruneStaleLocked()
		return s.blockThrottle.markRecoveredAndSaveLocked(throttleID, env.statePath)
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		if isContainerGoneError(err) {
			if saveErr := markGoneRecovered(); saveErr != nil {
				return nil, saveErr
			}
			log.Info("target container already gone during block throttle recovery", "containerId", req.ContainerId, "throttleId", throttleID)
			return &empty.Empty{}, nil
		}
		log.Error(err, "error while getting PID for block throttle recovery")
		return nil, err
	}
	if pid == 0 {
		if saveErr := markGoneRecovered(); saveErr != nil {
			return nil, saveErr
		}
		log.Info("target container is not running (pid=0) during block throttle recovery", "containerId", req.ContainerId, "throttleId", throttleID)
		return &empty.Empty{}, nil
	}

	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return nil, errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	ioMaxPath := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"), "io.max")
	if _, err := os.Stat(ioMaxPath); os.IsNotExist(err) {
		if saveErr := markGoneRecovered(); saveErr != nil {
			return nil, saveErr
		}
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
	if err := s.blockThrottle.loadLocked(env.statePath); err != nil {
		return nil, err
	}
	pruned = s.blockThrottle.pruneStaleLocked()

	if handled, err := s.recoverTrackedThrottleLocked(env.statePath, throttleID, logRecover); handled {
		if err != nil {
			return nil, err
		}
		return &empty.Empty{}, nil
	}
	if _, alreadyRecovered := s.blockThrottle.recovered[throttleID]; alreadyRecovered {
		if pruned {
			_ = s.blockThrottle.saveLocked(env.statePath)
		}
		return &empty.Empty{}, nil
	}

	// Do not clobber another active injection on the same cgroup+device (e.g. if state was rebuilt).
	key := throttleStateKey(ioMaxPath, dev)
	if state, exists := s.blockThrottle.devices[key]; exists && len(state.active) > 0 {
		if err := s.blockThrottle.markRecoveredAndSaveLocked(throttleID, env.statePath); err != nil {
			return nil, err
		}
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
	if err := s.blockThrottle.markRecoveredAndSaveLocked(throttleID, env.statePath); err != nil {
		return nil, err
	}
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
	pidStr := strconv.FormatUint(uint64(pid), 10)
	mountInfoPath := filepath.Join(env.procRoot, pidStr, "mountinfo")
	file, err := os.Open(mountInfoPath)
	if err != nil {
		return "", errors.Wrapf(err, "open container mountinfo %s", mountInfoPath)
	}
	defer file.Close()

	containerRoot := filepath.Join(env.procRoot, pidStr, "root")
	resolvedPath := resolvePathInContainerRoot(containerRoot, volumePath)

	mounts, err := mountinfo.GetMountsFromReader(file, nil)
	if err != nil {
		return "", errors.Wrapf(err, "parse container mountinfo %s", mountInfoPath)
	}
	best := selectVisibleMount(mounts, resolvedPath)
	if best == nil {
		return "", errors.Errorf("no mount found in container pid %d for volume path %s", pid, volumePath)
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

// resolvePathInContainerRoot resolves symlinks in volumePath confined to containerRoot
// (e.g. /proc/<pid>/root) so container-relative symlinks like /var/run -> /run match
// mountinfo mountpoints without escaping to the host filesystem.
func resolvePathInContainerRoot(containerRoot, volumePath string) string {
	cleanPath := filepath.Clean("/" + strings.TrimPrefix(volumePath, "/"))
	if containerRoot == "" {
		return cleanPath
	}
	if _, err := os.Stat(containerRoot); err != nil {
		return cleanPath
	}

	trimmed := strings.TrimPrefix(cleanPath, "/")
	if trimmed == "" {
		return "/"
	}
	parts := strings.Split(trimmed, "/")
	resolved := "/"
	expansions := 0

	for len(parts) > 0 {
		comp := parts[0]
		parts = parts[1:]
		if comp == "" || comp == "." {
			continue
		}
		if comp == ".." {
			resolved = filepath.Dir(resolved)
			continue
		}

		candidate := filepath.Join(resolved, comp)
		hostPath := filepath.Join(containerRoot, strings.TrimPrefix(candidate, "/"))
		fi, err := os.Lstat(hostPath)
		if err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if expansions >= maxContainerSymlinkDepth {
				return cleanPath
			}
			target, readErr := os.Readlink(hostPath)
			if readErr == nil {
				expansions++
				if strings.HasPrefix(target, "/") {
					resolved = "/"
				}
				targetParts := strings.Split(strings.TrimPrefix(target, "/"), "/")
				parts = append(targetParts, parts...)
				continue
			}
		}
		resolved = candidate
	}

	return filepath.Clean(resolved)
}

func mountContainsPath(mountpoint, targetPath string) bool {
	mp := filepath.Clean(mountpoint)
	return targetPath == mp || mp == "/" || strings.HasPrefix(targetPath, mp+"/")
}

// selectVisibleMount walks the mountinfo mount-ID/parent tree from the root mount
// to find the visible mount covering targetPath, handling stacked overmounts and
// hidden submounts regardless of mountinfo line order.
func selectVisibleMount(mounts []*mountinfo.Info, targetPath string) *mountinfo.Info {
	if len(mounts) == 0 {
		return nil
	}
	byID := make(map[int]*mountinfo.Info, len(mounts))
	children := make(map[int][]*mountinfo.Info, len(mounts))
	for _, m := range mounts {
		byID[m.ID] = m
		children[m.Parent] = append(children[m.Parent], m)
	}

	var root *mountinfo.Info
	for _, m := range mounts {
		if filepath.Clean(m.Mountpoint) == "/" {
			if _, hasParent := byID[m.Parent]; !hasParent {
				root = m
			} else if root == nil {
				root = m
			}
		}
	}

	if root != nil {
		cur := root
		visited := map[int]bool{cur.ID: true}
		for {
			curMP := filepath.Clean(cur.Mountpoint)

			// Follow any overmount stacked directly on cur's mountpoint.
			var overmount *mountinfo.Info
			for _, child := range children[cur.ID] {
				if visited[child.ID] {
					continue
				}
				if filepath.Clean(child.Mountpoint) == curMP {
					overmount = child
				}
			}
			if overmount != nil {
				cur = overmount
				visited[cur.ID] = true
				continue
			}

			// Cross into the first mount boundary encountered along targetPath.
			var next *mountinfo.Info
			nextLen := 0
			for _, child := range children[cur.ID] {
				if visited[child.ID] {
					continue
				}
				childMP := filepath.Clean(child.Mountpoint)
				if len(childMP) <= len(curMP) || !mountContainsPath(childMP, targetPath) {
					continue
				}
				if next == nil || len(childMP) <= nextLen {
					next = child
					nextLen = len(childMP)
				}
			}
			if next == nil {
				return cur
			}
			cur = next
			visited[cur.ID] = true
		}
	}

	// Fallback if mountinfo has no root "/" entry.
	var best *mountinfo.Info
	for _, m := range mounts {
		mp := filepath.Clean(m.Mountpoint)
		if !mountContainsPath(mp, targetPath) {
			continue
		}
		shadowed := false
		for _, child := range children[m.ID] {
			if filepath.Clean(child.Mountpoint) == mp {
				shadowed = true
				break
			}
		}
		if shadowed {
			continue
		}
		if best == nil || len(mp) >= len(filepath.Clean(best.Mountpoint)) {
			best = m
		}
	}
	return best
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
