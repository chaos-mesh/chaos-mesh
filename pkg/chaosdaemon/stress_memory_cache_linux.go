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
	"bufio"
	"context"
	"io/fs"
	"math/bits"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	"golang.org/x/sys/unix"
	grpccodes "google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/cgroups"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

const maxTrackedRecoveredMemoryHigh = 4096

type memoryHighCGroupState struct {
	baseline uint64            // 0 means "max" (unlimited)
	active   map[string]uint64 // injectionID -> requested limit bytes
}

type memoryHighRegistry struct {
	mu        sync.Mutex
	cgroups   map[string]*memoryHighCGroupState
	byID      map[string]string
	recovered map[string]struct{}
}

func (r *memoryHighRegistry) initLocked() {
	if r.cgroups == nil {
		r.cgroups = make(map[string]*memoryHighCGroupState)
	}
	if r.byID == nil {
		r.byID = make(map[string]string)
	}
	if r.recovered == nil {
		r.recovered = make(map[string]struct{})
	}
}

func (r *memoryHighRegistry) markRecoveredLocked(id string) {
	if len(r.recovered) >= maxTrackedRecoveredMemoryHigh {
		r.recovered = make(map[string]struct{})
	}
	r.recovered[id] = struct{}{}
}

func (r *memoryHighRegistry) dropInjectionLocked(id string) {
	if cgPath, ok := r.byID[id]; ok {
		if st, exists := r.cgroups[cgPath]; exists {
			delete(st.active, id)
			if len(st.active) == 0 {
				delete(r.cgroups, cgPath)
			}
		}
		delete(r.byID, id)
	}
	r.markRecoveredLocked(id)
}

type pageCacheWorker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type pageCacheRegistry struct {
	mu      sync.Mutex
	workers map[string]*pageCacheWorker
}

type processMonitor interface {
	Alive() bool
	Close()
}

type pidfdMonitor struct {
	fd int
}

func (m *pidfdMonitor) Alive() bool {
	if m.fd < 0 {
		return false
	}
	fds := []unix.PollFd{{Fd: int32(m.fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, 0)
	if err != nil {
		if errors.Is(err, unix.EINTR) {
			return true
		}
		return false
	}
	// A Linux pidfd becomes readable (POLLIN) as soon as the bound process exits.
	return n == 0
}

func (m *pidfdMonitor) Close() {
	if m.fd >= 0 {
		_ = unix.Close(m.fd)
		m.fd = -1
	}
}

type procStartTimeMonitor struct {
	statPath  string
	startTime string
}

func (m *procStartTimeMonitor) Alive() bool {
	current, err := readProcStartTime(m.statPath)
	return err == nil && current == m.startTime
}

func (m *procStartTimeMonitor) Close() {}

type stressMemoryCacheEnv struct {
	procRoot          string
	cgroupRoot        string
	resolveCGroupPath func(pid int) (string, error)
	fadvise           func(fd int) error
	openProcess       func(pid int, procRoot string) (processMonitor, error)
}

func defaultStressMemoryCacheEnv() stressMemoryCacheEnv {
	if fixture := mock.On("MockStressMemoryCacheEnv"); fixture != nil {
		env := fixture.(stressMemoryCacheEnv)
		if env.fadvise == nil {
			env.fadvise = defaultFadviseDontNeed
		}
		if env.openProcess == nil {
			env.openProcess = defaultOpenProcessMonitor
		}
		return env
	}
	cgroupRoot := "/host-sys/fs/cgroup"
	if _, err := os.Stat(cgroupRoot); err != nil {
		cgroupRoot = "/sys/fs/cgroup"
	}
	return stressMemoryCacheEnv{
		procRoot:          "/proc",
		cgroupRoot:        cgroupRoot,
		resolveCGroupPath: cgroups.V2PidGroupPath,
		fadvise:           defaultFadviseDontNeed,
		openProcess:       defaultOpenProcessMonitor,
	}
}

func defaultFadviseDontNeed(fd int) error {
	return unix.Fadvise(fd, 0, 0, unix.FADV_DONTNEED)
}

func defaultOpenProcessMonitor(pid int, procRoot string) (processMonitor, error) {
	pidfd, err := unix.PidfdOpen(pid, 0)
	if err == nil {
		return &pidfdMonitor{fd: pidfd}, nil
	}
	if !errors.Is(err, unix.ENOSYS) && !errors.Is(err, unix.EINVAL) {
		return nil, errors.Wrapf(err, "open pidfd for pid %d", pid)
	}
	statPath := filepath.Join(procRoot, strconv.Itoa(pid), "stat")
	startTime, statErr := readProcStartTime(statPath)
	if statErr != nil {
		return nil, statErr
	}
	return &procStartTimeMonitor{statPath: statPath, startTime: startTime}, nil
}

func readProcStartTime(statPath string) (string, error) {
	raw, err := os.ReadFile(statPath)
	if err != nil {
		return "", err
	}
	s := string(raw)
	rparen := strings.LastIndexByte(s, ')')
	if rparen < 0 || rparen+2 >= len(s) {
		return "", errors.Errorf("malformed proc stat %s", statPath)
	}
	// Field 22 (starttime) is index 19 after the closing ')' of comm (field 2).
	fields := strings.Fields(s[rparen+2:])
	if len(fields) < 20 {
		return "", errors.Errorf("short proc stat %s", statPath)
	}
	return fields[19], nil
}

func parseMemoryHighValue(raw string) (uint64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "max" {
		return 0, nil
	}
	v, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return 0, errors.Wrapf(err, "parse cgroup v2 memory.high value %q", trimmed)
	}
	return v, nil
}

func formatMemoryHighValue(v uint64) string {
	if v == 0 {
		return "max"
	}
	return strconv.FormatUint(v, 10)
}

func minPositiveUint64(a, b uint64) uint64 {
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

func composeMemoryHigh(base uint64, active map[string]uint64) uint64 {
	eff := base
	for _, limit := range active {
		eff = minPositiveUint64(eff, limit)
	}
	return eff
}

func isStressContainerGoneError(err error) bool {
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

func stressMemoryHighID(reqInjectionID, target string) string {
	if reqInjectionID != "" {
		return reqInjectionID
	}
	return target
}

func (s *DaemonServer) applyMemoryHigh(ctx context.Context, req *pb.ExecStressRequest) (bool, string, error) {
	if req.MemoryHigh == nil {
		return false, "", nil
	}
	spec := req.MemoryHigh
	hasBytes := spec.LimitBytes > 0
	hasPercent := spec.LimitPercent > 0
	if hasBytes == hasPercent {
		return false, "", errors.New("memoryHigh requires exactly one of limit_bytes or limit_percent to be set")
	}
	if hasPercent && spec.LimitPercent > 100 {
		return false, "", errors.Errorf("memoryHigh limit_percent must be in 1..100, got %d", spec.LimitPercent)
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.Target)
	if err != nil {
		return false, "", err
	}

	env := defaultStressMemoryCacheEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return false, "", errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	cgroupDir := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"))
	memoryHighPath := filepath.Join(cgroupDir, "memory.high")

	targetBytes := spec.LimitBytes
	if hasPercent {
		baseBytes, err := resolveMemoryHighBaseBytes(cgroupDir, env.procRoot)
		if err != nil {
			return false, "", err
		}
		hi, lo := bits.Mul64(baseBytes, uint64(spec.LimitPercent))
		targetBytes, _ = bits.Div64(hi, lo, 100)
		// Align down to page size (4 KiB) while preserving a minimum of 1 page.
		const pageSize = 4096
		targetBytes = (targetBytes / pageSize) * pageSize
		if targetBytes < pageSize {
			targetBytes = pageSize
		}
	}

	injectionID := stressMemoryHighID(req.InjectionId, req.Target)

	s.memoryHigh.mu.Lock()
	defer s.memoryHigh.mu.Unlock()
	s.memoryHigh.initLocked()

	existingRaw, err := os.ReadFile(memoryHighPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, "", errors.Wrapf(err, "cgroup v2 memory.high not found at %s: ensure host uses cgroup v2 with the memory controller enabled", memoryHighPath)
		}
		return false, "", errors.Wrapf(err, "read cgroup v2 memory.high at %s", memoryHighPath)
	}

	state, exists := s.memoryHigh.cgroups[memoryHighPath]
	var baseline uint64
	nextActive := make(map[string]uint64)
	if exists {
		baseline = state.baseline
		for id, lim := range state.active {
			nextActive[id] = lim
		}
	} else {
		baseline, err = parseMemoryHighValue(string(existingRaw))
		if err != nil {
			return false, "", err
		}
	}
	nextActive[injectionID] = targetBytes

	// Compose with baseline so injection never raises an existing finite memory.high
	// and overlapping StressChaos resources preserve the strictest active threshold.
	effective := composeMemoryHigh(baseline, nextActive)
	value := formatMemoryHighValue(effective) + "\n"
	log := s.getLoggerFromContext(ctx)
	log.Info("Applying cgroup v2 memory.high pressure", "memoryHighPath", memoryHighPath, "injectionId", injectionID, "requestedBytes", targetBytes, "effectiveValue", strings.TrimSpace(value))
	if err := os.WriteFile(memoryHighPath, []byte(value), 0644); err != nil {
		return false, "", errors.Wrapf(err, "write cgroup v2 memory.high %q to %s", strings.TrimSpace(value), memoryHighPath)
	}

	if !exists {
		s.memoryHigh.cgroups[memoryHighPath] = &memoryHighCGroupState{
			baseline: baseline,
			active:   nextActive,
		}
	} else {
		state.active = nextActive
	}
	s.memoryHigh.byID[injectionID] = memoryHighPath
	delete(s.memoryHigh.recovered, injectionID)

	return true, formatMemoryHighValue(baseline), nil
}

func (s *DaemonServer) recoverMemoryHigh(ctx context.Context, req *pb.CancelStressRequest) error {
	if req.Target == "" {
		return errors.New("container ID is required to recover cgroup v2 memory.high")
	}

	injectionID := stressMemoryHighID(req.InjectionId, req.Target)

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.Target)
	if err != nil {
		if isStressContainerGoneError(err) {
			s.memoryHigh.mu.Lock()
			s.memoryHigh.initLocked()
			s.memoryHigh.dropInjectionLocked(injectionID)
			s.memoryHigh.mu.Unlock()
			s.getLoggerFromContext(ctx).Info("target container already gone during memory.high recovery", "target", req.Target, "injectionId", injectionID)
			return nil
		}
		return err
	}

	env := defaultStressMemoryCacheEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	memoryHighPath := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"), "memory.high")
	if _, err := os.Stat(memoryHighPath); os.IsNotExist(err) {
		s.memoryHigh.mu.Lock()
		s.memoryHigh.initLocked()
		s.memoryHigh.dropInjectionLocked(injectionID)
		s.memoryHigh.mu.Unlock()
		return nil
	} else if err != nil {
		return errors.Wrapf(err, "stat cgroup v2 memory.high at %s", memoryHighPath)
	}

	s.memoryHigh.mu.Lock()
	defer s.memoryHigh.mu.Unlock()
	s.memoryHigh.initLocked()

	state, exists := s.memoryHigh.cgroups[memoryHighPath]
	if exists {
		if _, active := state.active[injectionID]; active {
			remaining := make(map[string]uint64, len(state.active)-1)
			for id, lim := range state.active {
				if id != injectionID {
					remaining[id] = lim
				}
			}
			target := composeMemoryHigh(state.baseline, remaining)
			restoreValue := formatMemoryHighValue(target) + "\n"
			log := s.getLoggerFromContext(ctx)
			log.Info("Recovering cgroup v2 memory.high", "memoryHighPath", memoryHighPath, "injectionId", injectionID, "value", strings.TrimSpace(restoreValue))
			if err := os.WriteFile(memoryHighPath, []byte(restoreValue), 0644); err != nil && !os.IsNotExist(err) {
				return errors.Wrapf(err, "restore cgroup v2 memory.high %q to %s", strings.TrimSpace(restoreValue), memoryHighPath)
			}

			state.active = remaining
			delete(s.memoryHigh.byID, injectionID)
			if len(state.active) == 0 {
				delete(s.memoryHigh.cgroups, memoryHighPath)
			}
			s.memoryHigh.markRecoveredLocked(injectionID)
			return nil
		}
	}

	// Idempotent no-op if this injection was already recovered.
	if _, alreadyRecovered := s.memoryHigh.recovered[injectionID]; alreadyRecovered {
		return nil
	}

	// Do not clobber another active injection on this cgroup (e.g. after daemon restart).
	if exists && len(state.active) > 0 {
		s.memoryHigh.markRecoveredLocked(injectionID)
		return nil
	}

	// Without persisted original threshold metadata, avoid blindly clearing existing limits to max.
	if !req.HasMemoryHighOriginal {
		s.memoryHigh.markRecoveredLocked(injectionID)
		return nil
	}

	origVal, err := parseMemoryHighValue(req.MemoryHighOriginal)
	if err != nil {
		return errors.Wrapf(err, "parse persisted memoryHighOriginal %q", req.MemoryHighOriginal)
	}
	restoreValue := formatMemoryHighValue(origVal) + "\n"
	log := s.getLoggerFromContext(ctx)
	log.Info("Recovering cgroup v2 memory.high from persisted baseline", "memoryHighPath", memoryHighPath, "injectionId", injectionID, "value", strings.TrimSpace(restoreValue))
	if err := os.WriteFile(memoryHighPath, []byte(restoreValue), 0644); err != nil && !os.IsNotExist(err) {
		return errors.Wrapf(err, "restore cgroup v2 memory.high %q to %s", strings.TrimSpace(restoreValue), memoryHighPath)
	}
	s.memoryHigh.markRecoveredLocked(injectionID)
	return nil
}

func resolveMemoryHighBaseBytes(cgroupDir, procRoot string) (uint64, error) {
	memoryMaxPath := filepath.Join(cgroupDir, "memory.max")
	raw, err := os.ReadFile(memoryMaxPath)
	if err != nil {
		return 0, errors.Wrapf(err, "read cgroup v2 memory.max at %s", memoryMaxPath)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "max" {
		return readProcMemTotalBytes(filepath.Join(procRoot, "meminfo"))
	}
	val, parseErr := strconv.ParseUint(trimmed, 10, 64)
	if parseErr != nil {
		return 0, errors.Wrapf(parseErr, "parse cgroup v2 memory.max %q", trimmed)
	}
	if val == 0 {
		return 0, errors.Errorf("cgroup v2 memory.max at %s is 0", memoryMaxPath)
	}
	return val, nil
}

func readProcMemTotalBytes(meminfoPath string) (uint64, error) {
	f, err := os.Open(meminfoPath)
	if err != nil {
		return 0, errors.Wrapf(err, "open %s", meminfoPath)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, errors.Errorf("malformed MemTotal line in %s: %q", meminfoPath, line)
		}
		kib, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, errors.Wrapf(err, "parse MemTotal in %s", meminfoPath)
		}
		return kib * 1024, nil
	}
	if err := scanner.Err(); err != nil {
		return 0, errors.Wrapf(err, "read %s", meminfoPath)
	}
	return 0, errors.Errorf("MemTotal not found in %s", meminfoPath)
}

func (s *DaemonServer) applyPageCacheEviction(ctx context.Context, req *pb.ExecStressRequest) (bool, string, error) {
	if req.PageCache == nil {
		return false, "", nil
	}
	if len(req.PageCache.Paths) == 0 {
		return false, "", errors.New("pageCache requires at least one path")
	}
	cleanPaths := make([]string, 0, len(req.PageCache.Paths))
	for _, p := range req.PageCache.Paths {
		cleaned, err := sanitizeContainerPath(p)
		if err != nil {
			return false, "", err
		}
		cleanPaths = append(cleanPaths, cleaned)
	}

	// Idempotency for periodic workers: if an apply retry arrives with the same injection ID
	// and a worker is already active, reuse it rather than leaking a duplicate goroutine.
	if req.PageCache.IntervalNs > 0 && req.InjectionId != "" {
		s.pageCache.mu.Lock()
		if s.pageCache.workers != nil {
			if _, exists := s.pageCache.workers[req.InjectionId]; exists {
				s.pageCache.mu.Unlock()
				return true, req.InjectionId, nil
			}
		}
		s.pageCache.mu.Unlock()
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.Target)
	if err != nil {
		return false, "", err
	}

	env := defaultStressMemoryCacheEnv()
	procMon, err := env.openProcess(int(pid), env.procRoot)
	if err != nil {
		return false, "", errors.Wrapf(err, "pin container process %d", pid)
	}

	containerRoot := filepath.Join(env.procRoot, strconv.FormatUint(uint64(pid), 10), "root")
	rootFD, err := unix.Open(containerRoot, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		procMon.Close()
		return false, "", errors.Wrapf(err, "open container root %s", containerRoot)
	}

	// Verify the pinned process is still alive after opening rootFD to close PID-reuse races.
	if !procMon.Alive() {
		_ = unix.Close(rootFD)
		procMon.Close()
		return false, "", errors.Errorf("container process %d exited while opening root filesystem", pid)
	}

	evicted, err := evictContainerPageCacheAt(ctx, rootFD, cleanPaths, env.fadvise)
	if err != nil {
		_ = unix.Close(rootFD)
		procMon.Close()
		return false, "", err
	}

	if err := ctx.Err(); err != nil {
		_ = unix.Close(rootFD)
		procMon.Close()
		return false, "", err
	}

	log := s.getLoggerFromContext(ctx)
	log.Info("Evicted container page cache", "pid", pid, "paths", cleanPaths, "filesEvicted", evicted)

	if req.PageCache.IntervalNs <= 0 {
		_ = unix.Close(rootFD)
		procMon.Close()
		return true, "", nil
	}

	workerUID := req.InjectionId
	if workerUID == "" {
		workerUID = uuid.NewString()
	}

	interval := time.Duration(req.PageCache.IntervalNs)
	workerCtx, cancel := context.WithCancel(context.Background())
	worker := &pageCacheWorker{
		cancel: cancel,
		done:   make(chan struct{}),
	}

	s.pageCache.mu.Lock()
	if s.pageCache.workers == nil {
		s.pageCache.workers = make(map[string]*pageCacheWorker)
	}
	if _, exists := s.pageCache.workers[workerUID]; exists {
		s.pageCache.mu.Unlock()
		cancel()
		_ = unix.Close(rootFD)
		procMon.Close()
		return true, workerUID, nil
	}
	if err := ctx.Err(); err != nil {
		s.pageCache.mu.Unlock()
		cancel()
		_ = unix.Close(rootFD)
		procMon.Close()
		return false, "", err
	}
	s.pageCache.workers[workerUID] = worker
	s.pageCache.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			_ = unix.Close(rootFD)
			procMon.Close()
			s.pageCache.mu.Lock()
			if current, ok := s.pageCache.workers[workerUID]; ok && current == worker {
				delete(s.pageCache.workers, workerUID)
			}
			s.pageCache.mu.Unlock()
			close(worker.done)
		}()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				if !procMon.Alive() {
					return
				}
				if _, evictErr := evictContainerPageCacheAt(workerCtx, rootFD, cleanPaths, env.fadvise); evictErr != nil && workerCtx.Err() == nil {
					log.V(1).Info("periodic page cache eviction pass encountered error", "uid", workerUID, "error", evictErr)
				}
			}
		}
	}()

	return true, workerUID, nil
}

func (s *DaemonServer) cancelPageCacheEviction(ctx context.Context, uid string) error {
	s.pageCache.mu.Lock()
	worker, ok := s.pageCache.workers[uid]
	if ok {
		delete(s.pageCache.workers, uid)
	}
	s.pageCache.mu.Unlock()

	if !ok {
		return nil
	}
	worker.cancel()
	select {
	case <-worker.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func sanitizeContainerPath(raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') {
		return "", errors.Errorf("invalid container path %q", raw)
	}
	if !strings.HasPrefix(raw, "/") {
		return "", errors.Errorf("container path %q must be absolute", raw)
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", errors.Errorf("container path %q must not contain '..'", raw)
		}
	}
	return path.Clean(raw), nil
}

// evictContainerPageCacheAt resolves every path segment and directory entry relative to
// the pinned container rootFD using openat + O_NOFOLLOW so symlinks in intermediate or leaf
// path components can never escape the target container's filesystem.
func evictContainerPageCacheAt(ctx context.Context, rootFD int, containerPaths []string, fadvise func(fd int) error) (int, error) {
	evicted := 0
	for _, rel := range containerPaths {
		if err := ctx.Err(); err != nil {
			return evicted, err
		}
		targetFD, isDir, err := openContainedPath(rootFD, rel)
		if err != nil {
			return evicted, err
		}
		if !isDir {
			err := fadvise(targetFD)
			_ = unix.Close(targetFD)
			if err != nil {
				return evicted, err
			}
			evicted++
			continue
		}

		n, walkErr := walkContainedDirFD(ctx, targetFD, fadvise)
		_ = unix.Close(targetFD)
		evicted += n
		if walkErr != nil {
			if errors.Is(walkErr, context.Canceled) || errors.Is(walkErr, context.DeadlineExceeded) {
				return evicted, walkErr
			}
			return evicted, errors.Wrapf(walkErr, "walk page cache directory %s", rel)
		}
	}
	return evicted, nil
}

func openContainedPath(rootFD int, rel string) (fd int, isDir bool, err error) {
	trimmed := strings.TrimPrefix(rel, "/")
	if trimmed == "" {
		dupFD, err := unix.FcntlInt(uintptr(rootFD), unix.F_DUPFD_CLOEXEC, 0)
		if err != nil {
			return -1, false, errors.Wrap(err, "dup container root fd")
		}
		return dupFD, true, nil
	}

	segments := strings.Split(trimmed, "/")
	curFD := rootFD
	ownedCur := false
	defer func() {
		if ownedCur && curFD >= 0 {
			_ = unix.Close(curFD)
		}
	}()

	for i := 0; i < len(segments)-1; i++ {
		seg := segments[i]
		nextFD, openErr := unix.Openat(curFD, seg, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			if errors.Is(openErr, unix.ELOOP) {
				return -1, false, errors.Errorf("page cache target %s traverses a symlink at component %q", rel, seg)
			}
			if errors.Is(openErr, unix.ENOTDIR) {
				var st unix.Stat_t
				if statErr := unix.Fstatat(curFD, seg, &st, unix.AT_SYMLINK_NOFOLLOW); statErr == nil && (st.Mode&unix.S_IFMT) == unix.S_IFLNK {
					return -1, false, errors.Errorf("page cache target %s traverses a symlink at component %q", rel, seg)
				}
			}
			return -1, false, errors.Wrapf(openErr, "open page cache parent component %q of %s", seg, rel)
		}
		if ownedCur {
			_ = unix.Close(curFD)
		}
		curFD = nextFD
		ownedCur = true
	}

	leaf := segments[len(segments)-1]
	targetFD, openErr := unix.Openat(curFD, leaf, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if openErr != nil {
		if errors.Is(openErr, unix.ELOOP) {
			return -1, false, errors.Errorf("page cache target %s must not be a symlink", rel)
		}
		return -1, false, errors.Wrapf(openErr, "open page cache target %s", rel)
	}

	var st unix.Stat_t
	if statErr := unix.Fstat(targetFD, &st); statErr != nil {
		_ = unix.Close(targetFD)
		return -1, false, errors.Wrapf(statErr, "fstat page cache target %s", rel)
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFREG:
		return targetFD, false, nil
	case unix.S_IFDIR:
		return targetFD, true, nil
	default:
		_ = unix.Close(targetFD)
		return -1, false, errors.Errorf("page cache target %s must be a regular file or directory", rel)
	}
}

func walkContainedDirFD(ctx context.Context, dirFD int, fadvise func(fd int) error) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	dupFD, err := unix.FcntlInt(uintptr(dirFD), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return 0, err
	}
	dirFile := os.NewFile(uintptr(dupFD), "")
	entries, readErr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return 0, nil
		}
		return 0, readErr
	}

	evicted := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return evicted, err
		}
		name := entry.Name()
		if name == "" || name == "." || name == ".." || strings.ContainsRune(name, '/') {
			continue
		}
		typ := entry.Type()
		if typ&fs.ModeSymlink != 0 {
			continue
		}
		if typ != 0 && !typ.IsRegular() && !typ.IsDir() {
			continue
		}

		childFD, openErr := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if openErr != nil {
			if errors.Is(openErr, unix.ENOENT) || errors.Is(openErr, unix.ELOOP) || errors.Is(openErr, unix.ENXIO) {
				continue
			}
			return evicted, openErr
		}

		var st unix.Stat_t
		if statErr := unix.Fstat(childFD, &st); statErr != nil {
			_ = unix.Close(childFD)
			if errors.Is(statErr, unix.ENOENT) {
				continue
			}
			return evicted, statErr
		}

		switch st.Mode & unix.S_IFMT {
		case unix.S_IFREG:
			advErr := fadvise(childFD)
			_ = unix.Close(childFD)
			if advErr != nil {
				if errors.Is(advErr, unix.ENOENT) {
					continue
				}
				return evicted, advErr
			}
			evicted++
		case unix.S_IFDIR:
			n, subErr := walkContainedDirFD(ctx, childFD, fadvise)
			_ = unix.Close(childFD)
			evicted += n
			if subErr != nil {
				return evicted, subErr
			}
		default:
			_ = unix.Close(childFD)
		}
	}
	return evicted, nil
}
