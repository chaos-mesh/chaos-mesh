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
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/containerd/errdefs"
	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

type blockDelayCall struct {
	path          string
	operation     int
	pid           uint
	delay, jitter int64
	correlation   float64
}

type blockDriverFixture struct {
	delayCalls            []blockDelayCall
	recoveries            []int
	closes                int
	injectErr, recoverErr error
}

func (f *blockDriverFixture) InjectIOEMDelay(path string, op int, pid uint, delay, jitter int64, correlation float64) (int, error) {
	f.delayCalls = append(f.delayCalls, blockDelayCall{path, op, pid, delay, jitter, correlation})
	return 73, f.injectErr
}

func (f *blockDriverFixture) Recover(id int) error {
	f.recoveries = append(f.recoveries, id)
	return f.recoverErr
}

func (f *blockDriverFixture) Close() error {
	f.closes++
	return nil
}

func TestBlockChaosDeviceAndDriverLifecycle(t *testing.T) {
	g := NewWithT(t)
	ctx := t.Context()
	roots := blockDeviceRoots{dev: t.TempDir(), sysBlock: t.TempDir()}
	const disk = "testdisk"
	device := filepath.Join(roots.dev, disk)
	scheduler := filepath.Join(roots.sysBlock, disk, "queue", "scheduler")
	g.Expect(os.MkdirAll(filepath.Dir(scheduler), 0700)).To(Succeed())
	installFixture := func(name string, value any) {
		t.Helper()
		cleanup := mock.With(name, value)
		t.Cleanup(func() { g.Expect(cleanup()).To(Succeed()) })
	}
	installFixture("MockBlockDeviceRoots", roots)
	driver := &blockDriverFixture{}
	var driverErr error
	installFixture("MockBlockChaosDriver", func() (blockChaosDriver, error) { return driver, driverErr })
	normalizeFails := false
	normalizations := 0
	installFixture("MockProcessBuild", func(ctx context.Context, command string, args ...string) *exec.Cmd {
		g.Expect(filepath.Base(command)).To(Equal("nsexec"))
		g.Expect(args).To(Equal([]string{"-l", "-m", "/proc/1/ns/mnt", "--", "cdh", "normalize-volume-name", "/mount/fixture"}))
		normalizations++
		if normalizeFails {
			return daemonTestCommand(ctx, "invalid fixture volume", true)
		}
		return daemonTestCommand(ctx, disk, false)
	})
	runtime := &httpChaosRuntimeClientStub{containerPID: 82}
	server := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}
	req := &pb.ApplyBlockChaosRequest{ContainerId: "containerd://fixture", VolumePath: "/mount/fixture"}
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(ContainSubstring("delay specification is required")))
	req.Action = 99
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError("unknown action"))
	g.Expect(normalizations).To(BeZero())
	req.Action = pb.ApplyBlockChaosRequest_Delay
	req.Delay = &pb.BlockDelaySpec{Delay: 15, Jitter: 2, Correlation: 0.5}

	normalizeFails = true
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(ContainSubstring("normalize volume name")))
	normalizeFails = false
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(ContainSubstring("reading schedulers")))
	g.Expect(os.WriteFile(scheduler, []byte("[none] mq-deadline\n"), 0600)).To(Succeed())
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(ContainSubstring("ioem scheduler not found")))
	g.Expect(runtime.containerCalls).To(BeZero())

	g.Expect(os.WriteFile(scheduler, []byte("[none] ioem-mq\n"), 0600)).To(Succeed())
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(ContainSubstring("does not exist")))
	g.Expect(os.ReadFile(scheduler)).To(Equal([]byte("ioem-mq")))
	g.Expect(os.WriteFile(scheduler, []byte("none [ioem-mq]\n"), 0600)).To(Succeed())
	g.Expect(os.WriteFile(device, nil, 0600)).To(Succeed())
	failure := errors.New("fixture unavailable")
	runtime.containerErr = failure
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(failure))
	runtime.containerErr = nil
	driverErr = failure
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(failure))
	g.Expect(server.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{})).Error().To(MatchError(failure))
	g.Expect(driver.closes).To(BeZero())
	driverErr = nil
	driver.injectErr = failure
	g.Expect(server.ApplyBlockChaos(ctx, req)).Error().To(MatchError(failure))
	driver.injectErr = nil
	g.Expect(server.ApplyBlockChaos(ctx, req)).To(Equal(&pb.ApplyBlockChaosResponse{InjectionId: 73}))
	want := blockDelayCall{device, 0, 82, 15, 2, 0.5}
	g.Expect(driver.delayCalls).To(Equal([]blockDelayCall{want, want}))
	g.Expect(os.ReadFile(scheduler)).To(Equal([]byte("none [ioem-mq]\n")))

	recoverReq := &pb.RecoverBlockChaosRequest{InjectionId: 73}
	driver.recoverErr = failure
	g.Expect(server.RecoverBlockChaos(ctx, recoverReq)).Error().To(MatchError(failure))
	driver.recoverErr = nil
	_, err := server.RecoverBlockChaos(ctx, recoverReq)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(driver.recoveries).To(Equal([]int{73, 73}))
	g.Expect(driver.closes).To(Equal(4))
}

func TestBlockChaosCGroupV2ThrottleLifecycle(t *testing.T) {
	g := NewWithT(t)
	ctx := t.Context()

	tmp := t.TempDir()
	procRoot := filepath.Join(tmp, "proc")
	devRoot := filepath.Join(tmp, "dev")
	sysBlock := filepath.Join(tmp, "sys", "block")
	sysClassBlock := filepath.Join(tmp, "sys", "class", "block")
	sysDevBlock := filepath.Join(tmp, "sys", "dev", "block")
	sysDevices := filepath.Join(tmp, "sys", "devices", "nvme0", "block", "nvme0n1")
	cgroupRoot := filepath.Join(tmp, "cgroup")

	// Simulate whole disk nvme0n1 (259:0) with partition nvme0n1p1 (259:1), and host disk sdb (8:16).
	g.Expect(os.MkdirAll(filepath.Join(sysDevices, "nvme0n1p1"), 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(sysDevices, "dev"), []byte("259:0\n"), 0644)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(sysDevices, "nvme0n1p1", "dev"), []byte("259:1\n"), 0644)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(sysDevices, "nvme0n1p1", "partition"), []byte("1\n"), 0644)).To(Succeed())
	g.Expect(os.MkdirAll(sysDevBlock, 0755)).To(Succeed())
	g.Expect(os.Symlink(filepath.Join(sysDevices, "nvme0n1p1"), filepath.Join(sysDevBlock, "259:1"))).To(Succeed())
	g.Expect(os.Symlink(sysDevices, filepath.Join(sysDevBlock, "259:0"))).To(Succeed())
	g.Expect(os.MkdirAll(filepath.Join(sysBlock, "nvme0n1"), 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(sysBlock, "nvme0n1", "dev"), []byte("259:0\n"), 0644)).To(Succeed())
	g.Expect(os.MkdirAll(filepath.Join(sysBlock, "sdb"), 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(sysBlock, "sdb", "dev"), []byte("8:16\n"), 0644)).To(Succeed())
	g.Expect(os.MkdirAll(filepath.Join(sysClassBlock, "nvme0n1p1"), 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(sysClassBlock, "nvme0n1p1", "dev"), []byte("259:1\n"), 0644)).To(Succeed())
	g.Expect(os.MkdirAll(devRoot, 0755)).To(Succeed())
	g.Expect(os.WriteFile(filepath.Join(devRoot, "nvme0n1p1"), nil, 0644)).To(Succeed())

	// Simulate container pid 4242 with ext4 partition mount, btrfs anonymous 0:N mount, /dev tmpfs, and /dev/shm tmpfs.
	g.Expect(os.MkdirAll(filepath.Join(procRoot, "4242"), 0755)).To(Succeed())
	mountinfoContent := "" +
		"100 1 0:45 / / rw,relatime - overlay overlay rw\n" +
		"101 100 259:1 / /milvus/data rw,relatime - ext4 /dev/nvme0n1p1 rw\n" +
		"102 100 0:55 / /dev rw,nosuid - tmpfs tmpfs rw\n" +
		"103 102 0:56 / /dev/shm rw,nosuid - tmpfs tmpfs rw\n" +
		"104 100 0:60 / /btrfs-cache rw,relatime - btrfs /dev/nvme0n1p1 rw\n"
	g.Expect(os.WriteFile(filepath.Join(procRoot, "4242", "mountinfo"), []byte(mountinfoContent), 0644)).To(Succeed())

	cgroupRel := "/kubepods.slice/kubepods-burstable.slice/pod-test.slice/cri-containerd-abc.scope"
	cgroupDir := filepath.Join(cgroupRoot, cgroupRel)
	g.Expect(os.MkdirAll(cgroupDir, 0755)).To(Succeed())
	ioMaxPath := filepath.Join(cgroupDir, "io.max")
	g.Expect(os.WriteFile(ioMaxPath, []byte("259:0 rbps=104857600 wbps=max riops=max wiops=max\n"), 0644)).To(Succeed())

	env := blockThrottleEnv{
		procRoot:      procRoot,
		devRoot:       devRoot,
		sysBlock:      sysBlock,
		sysClassBlock: sysClassBlock,
		sysDevBlock:   sysDevBlock,
		cgroupRoot:    cgroupRoot,
		resolveCGroupPath: func(pid int) (string, error) {
			g.Expect(pid).To(Equal(4242))
			return cgroupRel, nil
		},
	}
	cleanup := mock.With("MockBlockThrottleEnv", env)
	t.Cleanup(func() { g.Expect(cleanup()).To(Succeed()) })
	g.Expect(mock.On("MockBlockThrottleEnv")).NotTo(BeNil(), "run the suite with failpoint instrumentation")

	cleanupProc := mock.With("MockProcessBuild", func(ctx context.Context, command string, args ...string) *exec.Cmd {
		g.Expect(filepath.Base(command)).To(Equal("nsexec"))
		g.Expect(args).To(Equal([]string{"-l", "-m", "/proc/1/ns/mnt", "--", "cdh", "normalize-volume-name", "/dev/sdb"}))
		return daemonTestCommand(ctx, "sdb", false)
	})
	t.Cleanup(func() { g.Expect(cleanupProc()).To(Succeed()) })

	runtime := &httpChaosRuntimeClientStub{containerPID: 4242}
	server := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}

	// Reject container mount path on delay action.
	_, err := server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		Action:                pb.ApplyBlockChaosRequest_Delay,
		Delay:                 &pb.BlockDelaySpec{Delay: 1000},
	})
	g.Expect(err).To(MatchError(ContainSubstring("only supported for block throttle")))

	// Reject missing or zero throttle limits.
	_, err = server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
	})
	g.Expect(err).To(MatchError(ContainSubstring("throttle specification is required")))

	_, err = server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		Throttle:              &pb.BlockThrottleSpec{},
	})
	g.Expect(err).To(MatchError(ContainSubstring("greater than 0")))

	// Reject non-block tmpfs mount in container namespace.
	_, err = server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/dev/shm",
		VolumePathInContainer: true,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		Throttle:              &pb.BlockThrottleSpec{ReadBytesPerSecond: 1024},
	})
	g.Expect(err).To(MatchError(ContainSubstring("not backed by a block device")))

	// Host path /dev/sdb resolves via host namespace and is NOT intercepted by container /dev tmpfs.
	hostResp, err := server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/dev/sdb",
		VolumePathInContainer: false,
		ThrottleId:            "exp-host/rec-1",
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		Throttle:              &pb.BlockThrottleSpec{WriteIops: 250},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(hostResp.Device).To(Equal("8:16"))
	g.Expect(hostResp.OriginalRule).To(Equal("rbps=max wbps=max riops=max wiops=max"))
	_, err = server.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{
		InjectionId:     1,
		Action:          pb.ApplyBlockChaosRequest_Throttle,
		ContainerId:     "containerd://abc",
		VolumePath:      "/dev/sdb",
		ThrottleId:      "exp-host/rec-1",
		Device:          hostResp.Device,
		OriginalRule:    hostResp.OriginalRule,
		HasOriginalRule: true,
	})
	g.Expect(err).NotTo(HaveOccurred())

	// Restore baseline file for nvme0n1 (259:0) with pre-existing rbps=104857600.
	g.Expect(os.WriteFile(ioMaxPath, []byte("259:0 rbps=104857600 wbps=max riops=max wiops=max\n"), 0644)).To(Succeed())

	// Experiment A: write-IOPS-only preserves pre-existing rbps=104857600.
	respA, err := server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		ThrottleId:            "exp-a/rec-1",
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		Throttle:              &pb.BlockThrottleSpec{WriteIops: 500},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(respA.Device).To(Equal("259:0"))
	g.Expect(respA.OriginalRule).To(Equal("rbps=104857600 wbps=max riops=max wiops=max"))
	g.Expect(os.ReadFile(ioMaxPath)).To(Equal([]byte("259:0 rbps=104857600 wbps=max riops=max wiops=500\n")))

	// Experiment B on same disk via Btrfs anonymous 0:60 mount composes limits with Experiment A.
	respB, err := server.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
		ContainerId:           "containerd://abc",
		VolumePath:            "/btrfs-cache",
		VolumePathInContainer: true,
		ThrottleId:            "exp-b/rec-1",
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		Throttle: &pb.BlockThrottleSpec{
			ReadBytesPerSecond:  10 * 1024 * 1024,
			WriteBytesPerSecond: 5 * 1024 * 1024,
			WriteIops:           200,
		},
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(respB.Device).To(Equal("259:0"))
	g.Expect(respB.OriginalRule).To(Equal("rbps=104857600 wbps=max riops=max wiops=max"))
	g.Expect(os.ReadFile(ioMaxPath)).To(Equal([]byte("259:0 rbps=10485760 wbps=5242880 riops=max wiops=200\n")))

	// Recovering Experiment B keeps Experiment A active and preserves baseline rbps.
	_, err = server.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{
		InjectionId:           1,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		ContainerId:           "containerd://abc",
		VolumePath:            "/btrfs-cache",
		VolumePathInContainer: true,
		ThrottleId:            "exp-b/rec-1",
		Device:                respB.Device,
		OriginalRule:          respB.OriginalRule,
		HasOriginalRule:       true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(ioMaxPath)).To(Equal([]byte("259:0 rbps=104857600 wbps=max riops=max wiops=500\n")))

	// Recovering Experiment A restores the exact pre-existing baseline.
	_, err = server.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{
		InjectionId:           1,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		ThrottleId:            "exp-a/rec-1",
		Device:                respA.Device,
		OriginalRule:          respA.OriginalRule,
		HasOriginalRule:       true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(ioMaxPath)).To(Equal([]byte("259:0 rbps=104857600 wbps=max riops=max wiops=max\n")))

	// Repeated recovery is an idempotent no-op and does NOT overwrite the baseline with max.
	g.Expect(os.WriteFile(ioMaxPath, []byte("259:0 rbps=209715200 wbps=max riops=max wiops=max\n"), 0644)).To(Succeed())
	_, err = server.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{
		InjectionId:           1,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		ThrottleId:            "exp-a/rec-1",
		Device:                respA.Device,
		OriginalRule:          respA.OriginalRule,
		HasOriginalRule:       true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(ioMaxPath)).To(Equal([]byte("259:0 rbps=209715200 wbps=max riops=max wiops=max\n")))

	// Recovery after daemon restart restores the persisted OriginalRule rather than writing max.
	restartedServer := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}
	g.Expect(os.WriteFile(ioMaxPath, []byte("259:0 rbps=10485760 wbps=max riops=max wiops=500\n"), 0644)).To(Succeed())
	_, err = restartedServer.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{
		InjectionId:           1,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		ContainerId:           "containerd://abc",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		ThrottleId:            "exp-a/rec-1",
		Device:                respA.Device,
		OriginalRule:          respA.OriginalRule,
		HasOriginalRule:       true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(os.ReadFile(ioMaxPath)).To(Equal([]byte("259:0 rbps=104857600 wbps=max riops=max wiops=max\n")))

	// Recovery finishes cleanly when the target container/task has already exited.
	runtime.containerErr = errdefs.ErrNotFound
	_, err = restartedServer.RecoverBlockChaos(ctx, &pb.RecoverBlockChaosRequest{
		InjectionId:           1,
		Action:                pb.ApplyBlockChaosRequest_Throttle,
		ContainerId:           "containerd://exited",
		VolumePath:            "/milvus/data",
		VolumePathInContainer: true,
		ThrottleId:            "exp-exited/rec-1",
		Device:                "259:0",
		OriginalRule:          "rbps=max wbps=max riops=max wiops=max",
		HasOriginalRule:       true,
	})
	g.Expect(err).NotTo(HaveOccurred())
}
