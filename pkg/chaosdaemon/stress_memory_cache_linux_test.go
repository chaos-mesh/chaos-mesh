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
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/containerd/errdefs"
	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/unix"

	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

type stubProcessMonitor struct {
	alive atomic.Bool
}

func (m *stubProcessMonitor) Alive() bool {
	return m.alive.Load()
}

func (m *stubProcessMonitor) Close() {}

func countResidentPages(t *testing.T, filePath string) (resident, total int) {
	t.Helper()
	f, err := os.Open(filePath)
	if err != nil {
		t.Fatalf("open %s: %v", filePath, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		t.Fatalf("stat %s: %v", filePath, err)
	}
	size := int(st.Size())
	data, err := unix.Mmap(int(f.Fd()), 0, size, unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		t.Fatalf("mmap %s: %v", filePath, err)
	}
	defer unix.Munmap(data)

	pageSize := os.Getpagesize()
	numPages := (size + pageSize - 1) / pageSize
	vec := make([]byte, numPages)
	_, _, errno := unix.Syscall(
		unix.SYS_MINCORE,
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(size),
		uintptr(unsafe.Pointer(&vec[0])),
	)
	if errno != 0 {
		t.Fatalf("mincore failed: %v", errno)
	}
	for _, b := range vec {
		if b&1 != 0 {
			resident++
		}
	}
	return resident, numPages
}

func TestStressChaosMemoryHighAndPageCacheLifecycle(t *testing.T) {
	g := NewWithT(t)
	ctx := t.Context()

	tmp := t.TempDir()
	procRoot := filepath.Join(tmp, "proc")
	cgroupRoot := filepath.Join(tmp, "cgroup")
	cgroupRel := "/kubepods.slice/pod-test.slice/cri-containerd-mem.scope"
	cgroupDir := filepath.Join(cgroupRoot, cgroupRel)
	containerRoot := filepath.Join(procRoot, "5151", "root")
	dataDir := filepath.Join(containerRoot, "milvus", "data")
	outsideDir := filepath.Join(tmp, "outside-host")

	g.Expect(os.MkdirAll(cgroupDir, 0755)).To(Succeed())
	g.Expect(os.MkdirAll(dataDir, 0755)).To(Succeed())
	g.Expect(os.MkdirAll(outsideDir, 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.max"), []byte("1073741824\n"), 0644)).To(Succeed())
	// Pre-existing finite memory.high baseline of 768 MiB (805306368 bytes).
	const baselineHigh = "805306368"
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.high"), []byte(baselineHigh+"\n"), 0644)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(procRoot, "meminfo"), []byte("MemTotal:        8388608 kB\n"), 0644)).To(Succeed())

	dataFile := filepath.Join(dataDir, "segment.bin")
	g.Expect(os.WriteFile(dataFile, make([]byte, 64*1024), 0644)).To(Succeed())
	var dataStat unix.Stat_t
	g.Expect(unix.Stat(dataFile, &dataStat)).To(Succeed())

	outsideFile := filepath.Join(outsideDir, "secret.bin")
	g.Expect(os.WriteFile(outsideFile, []byte("host-data"), 0644)).To(Succeed())
	// Leaf symlink inside dataDir and intermediate symlink escaping container root.
	g.Expect(os.Symlink(outsideFile, filepath.Join(dataDir, "skip-link"))).To(Succeed())
	g.Expect(os.Symlink(outsideDir, filepath.Join(containerRoot, "milvus", "escape"))).To(Succeed())

	var mu sync.Mutex
	evictedInodes := map[uint64]int{}
	var fadviseCount atomic.Int32
	var blockNextPass atomic.Bool
	passStarted := make(chan struct{}, 4)
	releasePass := make(chan struct{})

	procMon := &stubProcessMonitor{}
	procMon.alive.Store(true)

	cleanup := mock.With("MockStressMemoryCacheEnv", stressMemoryCacheEnv{
		procRoot:   procRoot,
		cgroupRoot: cgroupRoot,
		resolveCGroupPath: func(pid int) (string, error) {
			g.Expect(pid).To(Equal(5151))
			return cgroupRel, nil
		},
		openProcess: func(pid int, _ string) (processMonitor, error) {
			g.Expect(pid).To(Equal(5151))
			return procMon, nil
		},
		fadvise: func(fd int) error {
			var st unix.Stat_t
			if err := unix.Fstat(fd, &st); err != nil {
				return err
			}
			mu.Lock()
			evictedInodes[st.Ino]++
			mu.Unlock()
			fadviseCount.Add(1)
			if blockNextPass.Swap(false) {
				passStarted <- struct{}{}
				<-releasePass
			}
			return nil
		},
	})
	t.Cleanup(func() { g.Expect(cleanup()).To(Succeed()) })
	g.Expect(mock.On("MockStressMemoryCacheEnv")).NotTo(BeNil(), "run the suite with failpoint instrumentation")

	runtime := &httpChaosRuntimeClientStub{containerPID: 5151}
	server := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}

	// Reject malformed memoryHigh modes (both set, neither set, or > 100%).
	_, err := server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:      pb.ExecStressRequest_CONTAINER,
		Target:     "containerd://mem",
		MemoryHigh: &pb.MemoryHighSpec{LimitBytes: 1024, LimitPercent: 50},
	})
	g.Expect(err).To(MatchError(ContainSubstring("exactly one")))

	_, err = server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:      pb.ExecStressRequest_CONTAINER,
		Target:     "containerd://mem",
		MemoryHigh: &pb.MemoryHighSpec{LimitPercent: 150},
	})
	g.Expect(err).To(MatchError(ContainSubstring("1..100")))

	// Reject intermediate symlink traversal escaping container root.
	_, err = server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-escape",
		PageCache:   &pb.PageCacheSpec{Paths: []string{"/milvus/escape/secret.bin"}},
	})
	g.Expect(err).To(MatchError(ContainSubstring("traverses a symlink")))

	// Experiment A requests 90% (921 MiB) > existing finite baseline 768 MiB:
	// daemon must NOT raise the existing finite memory.high.
	respA, err := server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-a",
		MemoryHigh:  &pb.MemoryHighSpec{LimitPercent: 90},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(respA.MemoryHighApplied).To(BeTrue())
	g.Expect(respA.MemoryHighOriginal).To(Equal(baselineHigh))
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte(baselineHigh + "\n")))

	// Experiment B requests 50% (512 MiB) + periodic pageCache eviction.
	respB, err := server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-b",
		MemoryHigh:  &pb.MemoryHighSpec{LimitPercent: 50},
		PageCache: &pb.PageCacheSpec{
			Paths:      []string{"/milvus/data"},
			IntervalNs: int64(30 * time.Millisecond),
		},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(respB.MemoryHighApplied).To(BeTrue())
	g.Expect(respB.MemoryHighOriginal).To(Equal(baselineHigh))
	g.Expect(respB.PageCacheApplied).To(BeTrue())
	g.Expect(respB.PageCacheInstanceUid).To(Equal("exp-b"))
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("536870912\n")))

	// Idempotent apply retry with same InjectionId reuses the existing periodic worker.
	respBRetry, err := server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-b",
		MemoryHigh:  &pb.MemoryHighSpec{LimitPercent: 50},
		PageCache: &pb.PageCacheSpec{
			Paths:      []string{"/milvus/data"},
			IntervalNs: int64(30 * time.Millisecond),
		},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(respBRetry.PageCacheInstanceUid).To(Equal("exp-b"))

	// Periodic worker evicts segment.bin repeatedly and never touches outsideFile via skip-link.
	g.Eventually(func() int {
		mu.Lock()
		defer mu.Unlock()
		return evictedInodes[dataStat.Ino]
	}, time.Second, 15*time.Millisecond).Should(BeNumerically(">=", 2))
	mu.Lock()
	g.Expect(evictedInodes).To(HaveLen(1))
	mu.Unlock()

	// Cancel waits for an in-flight eviction pass to stop before returning.
	blockNextPass.Store(true)
	g.Eventually(passStarted, time.Second).Should(Receive())
	cancelDone := make(chan error, 1)
	go func() {
		_, cancelErr := server.CancelStressors(ctx, &pb.CancelStressRequest{
			Target:                "containerd://mem",
			InjectionId:           "exp-b",
			RecoverMemoryHigh:     true,
			MemoryHighOriginal:    respB.MemoryHighOriginal,
			HasMemoryHighOriginal: true,
			PageCacheInstanceUid:  respB.PageCacheInstanceUid,
		})
		cancelDone <- cancelErr
	}()
	g.Consistently(cancelDone, 80*time.Millisecond).ShouldNot(Receive())
	close(releasePass)
	g.Eventually(cancelDone, time.Second).Should(Receive(BeNil()))

	// After recovering exp-b, exp-a still holds baselineHigh (768 MiB).
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte(baselineHigh + "\n")))

	// Recover exp-a restores baselineHigh; repeated recovery is an idempotent no-op.
	_, err = server.CancelStressors(ctx, &pb.CancelStressRequest{
		Target:                "containerd://mem",
		InjectionId:           "exp-a",
		RecoverMemoryHigh:     true,
		MemoryHighOriginal:    respA.MemoryHighOriginal,
		HasMemoryHighOriginal: true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte(baselineHigh + "\n")))

	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.high"), []byte("900000000\n"), 0644)).To(Succeed())
	_, err = server.CancelStressors(ctx, &pb.CancelStressRequest{
		Target:                "containerd://mem",
		InjectionId:           "exp-a",
		RecoverMemoryHigh:     true,
		MemoryHighOriginal:    respA.MemoryHighOriginal,
		HasMemoryHighOriginal: true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("900000000\n")))

	// Recovery after daemon restart restores persisted MemoryHighOriginal instead of max.
	restarted := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.high"), []byte("536870912\n"), 0644)).To(Succeed())
	_, err = restarted.CancelStressors(ctx, &pb.CancelStressRequest{
		Target:                "containerd://mem",
		InjectionId:           "exp-restarted",
		RecoverMemoryHigh:     true,
		MemoryHighOriginal:    baselineHigh,
		HasMemoryHighOriginal: true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte(baselineHigh + "\n")))

	// Periodic worker stops automatically when the bound process exits (even if root dir remains).
	respExit, err := restarted.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-proc-exit",
		PageCache: &pb.PageCacheSpec{
			Paths:      []string{"/milvus/data"},
			IntervalNs: int64(20 * time.Millisecond),
		},
	})
	g.Expect(err).NotTo(HaveOccurred())
	procMon.alive.Store(false)
	g.Eventually(func() bool {
		restarted.pageCache.mu.Lock()
		defer restarted.pageCache.mu.Unlock()
		_, exists := restarted.pageCache.workers[respExit.PageCacheInstanceUid]
		return exists
	}, time.Second, 15*time.Millisecond).Should(BeFalse())

	// Propagate memory.max read errors instead of falling back to host MemTotal.
	g.Expect(os.Remove(filepath.Join(cgroupDir, "memory.max"))).To(Succeed())
	_, err = restarted.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-no-memmax",
		MemoryHigh:  &pb.MemoryHighSpec{LimitPercent: 50},
	})
	g.Expect(err).To(MatchError(ContainSubstring("read cgroup v2 memory.max")))

	// Explicit memory.max == "max" falls back to host MemTotal (8 GiB -> 50% = 4 GiB).
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.max"), []byte("max\n"), 0644)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.high"), []byte("max\n"), 0644)).To(Succeed())
	_, err = restarted.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-host-memtotal",
		MemoryHigh:  &pb.MemoryHighSpec{LimitPercent: 50},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("4294967296\n")))

	// Rollback when pageCache fails after memoryHigh succeeded.
	_, err = restarted.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:       pb.ExecStressRequest_CONTAINER,
		Target:      "containerd://mem",
		InjectionId: "exp-rollback",
		MemoryHigh:  &pb.MemoryHighSpec{LimitBytes: 128 * 1024 * 1024},
		PageCache:   &pb.PageCacheSpec{Paths: []string{"/nonexistent"}},
	})
	g.Expect(err).To(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("4294967296\n")))

	// Recovery finishes cleanly when the target container has already exited.
	runtime.containerErr = errdefs.ErrNotFound
	_, err = restarted.CancelStressors(ctx, &pb.CancelStressRequest{
		Target:                "containerd://exited",
		InjectionId:           "exp-host-memtotal",
		RecoverMemoryHigh:     true,
		MemoryHighOriginal:    "max",
		HasMemoryHighOriginal: true,
	})
	g.Expect(err).NotTo(HaveOccurred())
}

func TestEvictContainerPageCacheRealFadvise(t *testing.T) {
	g := NewWithT(t)
	tmp := t.TempDir()

	var statfs unix.Statfs_t
	if err := unix.Statfs(tmp, &statfs); err == nil && statfs.Type == unix.TMPFS_MAGIC {
		t.Skip("TempDir is on tmpfs where POSIX_FADV_DONTNEED is a kernel no-op")
	}

	dataDir := filepath.Join(tmp, "data")
	g.Expect(os.MkdirAll(dataDir, 0755)).To(Succeed())
	dataFile := filepath.Join(dataDir, "segment.bin")

	payload := make([]byte, 256*1024)
	for i := range payload {
		payload[i] = byte(i%251 + 1)
	}
	f, err := os.Create(dataFile)
	g.Expect(err).NotTo(HaveOccurred())
	_, err = f.Write(payload)
	g.Expect(err).NotTo(HaveOccurred())
	// Sync dirty pages so POSIX_FADV_DONTNEED can reclaim clean file pages deterministically.
	g.Expect(f.Sync()).To(Succeed())
	g.Expect(f.Close()).To(Succeed())

	readBack, err := os.ReadFile(dataFile)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(readBack).To(HaveLen(len(payload)))
	residentBefore, totalPages := countResidentPages(t, dataFile)
	g.Expect(residentBefore).To(Equal(totalPages))

	rootFD, err := unix.Open(tmp, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	g.Expect(err).NotTo(HaveOccurred())
	defer unix.Close(rootFD)

	evicted, err := evictContainerPageCacheAt(context.Background(), rootFD, []string{"/data"}, defaultFadviseDontNeed)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(evicted).To(Equal(1))

	residentAfter, _ := countResidentPages(t, dataFile)
	g.Expect(residentAfter).To(Equal(0))
}
