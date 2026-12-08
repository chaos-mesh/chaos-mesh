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
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/unix"

	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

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

	g.Expect(os.MkdirAll(cgroupDir, 0755)).To(Succeed())
	g.Expect(os.MkdirAll(dataDir, 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.max"), []byte("1073741824\n"), 0644)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(cgroupDir, "memory.high"), []byte("max\n"), 0644)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(procRoot, "meminfo"), []byte("MemTotal:        8388608 kB\n"), 0644)).To(Succeed())

	// Create a real file in containerRoot and warm it into the Linux OS page cache.
	dataFile := filepath.Join(dataDir, "segment.bin")
	payload := make([]byte, 256*1024)
	for i := range payload {
		payload[i] = byte(i%251 + 1)
	}
	g.Expect(os.WriteFile(dataFile, payload, 0644)).To(Succeed())
	// Read back to ensure pages are resident in the OS page cache.
	readBack, err := os.ReadFile(dataFile)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(len(readBack)).To(Equal(len(payload)))
	residentBefore, totalPages := countResidentPages(t, dataFile)
	g.Expect(residentBefore).To(Equal(totalPages))

	// Create a symlink inside dataDir to verify symlinks are safely skipped.
	g.Expect(os.Symlink("/etc/hosts", filepath.Join(dataDir, "skip-link"))).To(Succeed())

	cleanup := mock.With("MockStressMemoryCacheEnv", stressMemoryCacheEnv{
		procRoot:   procRoot,
		cgroupRoot: cgroupRoot,
		resolveCGroupPath: func(pid int) (string, error) {
			g.Expect(pid).To(Equal(5151))
			return cgroupRel, nil
		},
	})
	t.Cleanup(func() { g.Expect(cleanup()).To(Succeed()) })

	runtime := &httpChaosRuntimeClientStub{containerPID: 5151}
	server := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}

	// Apply memoryHigh (50% of 1GiB = 512MiB) + periodic pageCache eviction.
	resp, err := server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:      pb.ExecStressRequest_CONTAINER,
		Target:     "containerd://mem",
		MemoryHigh: &pb.MemoryHighSpec{LimitPercent: 50},
		PageCache: &pb.PageCacheSpec{
			Paths:      []string{"/milvus/data"},
			IntervalNs: int64(50 * time.Millisecond),
		},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(resp.MemoryHighApplied).To(BeTrue())
	g.Expect(resp.PageCacheInstanceUid).NotTo(BeEmpty())

	// Verify cgroup v2 memory.high was lowered to 50% of 1 GiB (536870912 bytes).
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("536870912\n")))

	// Verify real OS page cache pages for segment.bin were evicted via posix_fadvise(FADV_DONTNEED).
	residentAfter, _ := countResidentPages(t, dataFile)
	g.Expect(residentAfter).To(Equal(0))

	// Re-warm the file and verify periodic worker evicts it again.
	_, err = os.ReadFile(dataFile)
	g.Expect(err).NotTo(HaveOccurred())
	g.Eventually(func() int {
		res, _ := countResidentPages(t, dataFile)
		return res
	}, time.Second, 20*time.Millisecond).Should(Equal(0))

	// Cancel stressors restores memory.high and stops the periodic page cache worker.
	_, err = server.CancelStressors(ctx, &pb.CancelStressRequest{
		Target:               "containerd://mem",
		RecoverMemoryHigh:    true,
		PageCacheInstanceUid: resp.PageCacheInstanceUid,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("max\n")))

	// Verify rollback if pageCache fails after memoryHigh succeeded.
	_, err = server.ExecStressors(ctx, &pb.ExecStressRequest{
		Scope:      pb.ExecStressRequest_CONTAINER,
		Target:     "containerd://mem",
		MemoryHigh: &pb.MemoryHighSpec{LimitBytes: 128 * 1024 * 1024},
		PageCache:  &pb.PageCacheSpec{Paths: []string{"/nonexistent"}},
	})
	g.Expect(err).To(HaveOccurred())
	g.Expect(os.ReadFile(filepath.Join(cgroupDir, "memory.high"))).To(Equal([]byte("max\n")))
}
