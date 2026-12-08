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
	"time"

	"github.com/google/uuid"
	"github.com/pkg/errors"
	"golang.org/x/sys/unix"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/cgroups"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

type stressMemoryCacheEnv struct {
	procRoot          string
	cgroupRoot        string
	resolveCGroupPath func(pid int) (string, error)
}

func defaultStressMemoryCacheEnv() stressMemoryCacheEnv {
	if fixture := mock.On("MockStressMemoryCacheEnv"); fixture != nil {
		return fixture.(stressMemoryCacheEnv)
	}
	cgroupRoot := "/host-sys/fs/cgroup"
	if _, err := os.Stat(cgroupRoot); err != nil {
		cgroupRoot = "/sys/fs/cgroup"
	}
	return stressMemoryCacheEnv{
		procRoot:          "/proc",
		cgroupRoot:        cgroupRoot,
		resolveCGroupPath: cgroups.V2PidGroupPath,
	}
}

func (s *DaemonServer) applyMemoryHigh(ctx context.Context, req *pb.ExecStressRequest) (bool, error) {
	if req.MemoryHigh == nil {
		return false, nil
	}
	spec := req.MemoryHigh
	if spec.LimitBytes == 0 && (spec.LimitPercent == 0 || spec.LimitPercent > 100) {
		return false, errors.New("memoryHigh requires either positive limit_bytes or limit_percent in 1..100")
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.Target)
	if err != nil {
		return false, err
	}

	env := defaultStressMemoryCacheEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return false, errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	cgroupDir := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"))
	memoryHighPath := filepath.Join(cgroupDir, "memory.high")

	existingRaw, err := os.ReadFile(memoryHighPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, errors.Wrapf(err, "cgroup v2 memory.high not found at %s: ensure host uses cgroup v2 with the memory controller enabled", memoryHighPath)
		}
		return false, errors.Wrapf(err, "read cgroup v2 memory.high at %s", memoryHighPath)
	}

	targetBytes := spec.LimitBytes
	if spec.LimitPercent > 0 {
		baseBytes, err := resolveMemoryHighBaseBytes(cgroupDir, env.procRoot)
		if err != nil {
			return false, err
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

	s.memoryHighOriginals.LoadOrStore(memoryHighPath, strings.TrimSpace(string(existingRaw)))

	value := strconv.FormatUint(targetBytes, 10) + "\n"
	log := s.getLoggerFromContext(ctx)
	log.Info("Applying cgroup v2 memory.high pressure", "memoryHighPath", memoryHighPath, "limitBytes", targetBytes)
	if err := os.WriteFile(memoryHighPath, []byte(value), 0644); err != nil {
		return false, errors.Wrapf(err, "write cgroup v2 memory.high %q to %s", strings.TrimSpace(value), memoryHighPath)
	}

	return true, nil
}

func (s *DaemonServer) recoverMemoryHigh(ctx context.Context, containerID string) error {
	if containerID == "" {
		return errors.New("container ID is required to recover cgroup v2 memory.high")
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, containerID)
	if err != nil {
		return err
	}

	env := defaultStressMemoryCacheEnv()
	cgroupRelPath, err := env.resolveCGroupPath(int(pid))
	if err != nil {
		return errors.Wrapf(err, "resolve cgroup v2 path for pid %d", pid)
	}
	memoryHighPath := filepath.Join(env.cgroupRoot, strings.TrimPrefix(cgroupRelPath, "/"), "memory.high")
	if _, err := os.Stat(memoryHighPath); os.IsNotExist(err) {
		s.memoryHighOriginals.Delete(memoryHighPath)
		return nil
	} else if err != nil {
		return errors.Wrapf(err, "stat cgroup v2 memory.high at %s", memoryHighPath)
	}

	restoreValue := "max\n"
	if orig, ok := s.memoryHighOriginals.LoadAndDelete(memoryHighPath); ok {
		if origStr, valid := orig.(string); valid && origStr != "" {
			restoreValue = origStr + "\n"
		}
	}

	log := s.getLoggerFromContext(ctx)
	log.Info("Recovering cgroup v2 memory.high", "memoryHighPath", memoryHighPath, "value", strings.TrimSpace(restoreValue))
	if err := os.WriteFile(memoryHighPath, []byte(restoreValue), 0644); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return errors.Wrapf(err, "restore cgroup v2 memory.high %q to %s", strings.TrimSpace(restoreValue), memoryHighPath)
	}

	return nil
}

func resolveMemoryHighBaseBytes(cgroupDir, procRoot string) (uint64, error) {
	memoryMaxPath := filepath.Join(cgroupDir, "memory.max")
	raw, err := os.ReadFile(memoryMaxPath)
	if err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed != "" && trimmed != "max" {
			val, parseErr := strconv.ParseUint(trimmed, 10, 64)
			if parseErr != nil {
				return 0, errors.Wrapf(parseErr, "parse cgroup v2 memory.max %q", trimmed)
			}
			if val > 0 {
				return val, nil
			}
		}
	}
	return readProcMemTotalBytes(filepath.Join(procRoot, "meminfo"))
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

func (s *DaemonServer) applyPageCacheEviction(ctx context.Context, req *pb.ExecStressRequest) (string, error) {
	if req.PageCache == nil {
		return "", nil
	}
	if len(req.PageCache.Paths) == 0 {
		return "", errors.New("pageCache requires at least one path")
	}
	cleanPaths := make([]string, 0, len(req.PageCache.Paths))
	for _, p := range req.PageCache.Paths {
		cleaned, err := sanitizeContainerPath(p)
		if err != nil {
			return "", err
		}
		cleanPaths = append(cleanPaths, cleaned)
	}

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.Target)
	if err != nil {
		return "", err
	}

	env := defaultStressMemoryCacheEnv()
	containerRoot := filepath.Join(env.procRoot, strconv.FormatUint(uint64(pid), 10), "root")

	evicted, err := evictContainerPageCache(containerRoot, cleanPaths)
	if err != nil {
		return "", err
	}

	log := s.getLoggerFromContext(ctx)
	log.Info("Evicted container page cache", "pid", pid, "paths", cleanPaths, "filesEvicted", evicted)

	if req.PageCache.IntervalNs <= 0 {
		return "", nil
	}

	interval := time.Duration(req.PageCache.IntervalNs)
	workerUID := uuid.NewString()
	workerCtx, cancel := context.WithCancel(context.Background())
	s.pageCacheWorkers.Store(workerUID, cancel)

	go func() {
		defer func() {
			cancel()
			s.pageCacheWorkers.Delete(workerUID)
		}()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				if _, statErr := os.Stat(containerRoot); os.IsNotExist(statErr) {
					return
				}
				if _, evictErr := evictContainerPageCache(containerRoot, cleanPaths); evictErr != nil {
					log.V(1).Info("periodic page cache eviction pass encountered error", "uid", workerUID, "error", evictErr)
				}
			}
		}
	}()

	return workerUID, nil
}

func (s *DaemonServer) cancelPageCacheEviction(uid string) {
	if cancelFn, ok := s.pageCacheWorkers.LoadAndDelete(uid); ok {
		if cancel, valid := cancelFn.(context.CancelFunc); valid {
			cancel()
		}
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

func evictContainerPageCache(containerRoot string, containerPaths []string) (int, error) {
	evicted := 0
	for _, rel := range containerPaths {
		target := filepath.Join(containerRoot, strings.TrimPrefix(rel, "/"))
		info, err := os.Lstat(target)
		if err != nil {
			return evicted, errors.Wrapf(err, "stat page cache target %s", rel)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return evicted, errors.Errorf("page cache target %s must not be a symlink", rel)
		}
		if info.Mode().IsRegular() {
			if err := fadviseDontNeedFile(target); err != nil {
				return evicted, err
			}
			evicted++
			continue
		}
		if !info.IsDir() {
			return evicted, errors.Errorf("page cache target %s must be a regular file or directory", rel)
		}

		walkErr := filepath.WalkDir(target, func(entryPath string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if err := fadviseDontNeedFile(entryPath); err != nil {
				if os.IsNotExist(err) || errors.Is(err, unix.ELOOP) {
					return nil
				}
				return err
			}
			evicted++
			return nil
		})
		if walkErr != nil {
			return evicted, errors.Wrapf(walkErr, "walk page cache directory %s", rel)
		}
	}
	return evicted, nil
}

func fadviseDontNeedFile(filePath string) error {
	fd, err := unix.Open(filePath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil
	}
	return unix.Fadvise(fd, 0, 0, unix.FADV_DONTNEED)
}
