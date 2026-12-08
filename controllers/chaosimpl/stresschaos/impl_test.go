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

package stresschaos

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	v1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/yaml"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/utils"
	"github.com/chaos-mesh/chaos-mesh/controllers/common/records"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/chaosdaemon"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
)

func TestStressChaos(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "StressChaos Suite")
}

type cancelStressDaemon struct {
	pb.UnimplementedChaosDaemonServer
	attempts atomic.Int32
}

func (d *cancelStressDaemon) CancelStressors(context.Context, *pb.CancelStressRequest) (*emptypb.Empty, error) {
	if d.attempts.Add(1) == 1 {
		return nil, status.Error(codes.Unavailable, "temporary daemon failure")
	}
	return &emptypb.Empty{}, nil
}

const stressTarget = "default/target/app"

func newStressTestImpl(daemon pb.ChaosDaemonServer, objects ...client.Object) (client.Client, *impltypes.ChaosImplPair) {
	GinkgoHelper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	server := grpc.NewServer()
	pb.RegisterChaosDaemonServer(server, daemon)
	go func() { _ = server.Serve(listener) }()
	DeferCleanup(server.Stop)

	oldConfig := config.ControllerCfg
	cfg := *oldConfig
	cfg.ChaosDaemonPort = listener.Addr().(*net.TCPAddr).Port
	cfg.ChaosMeshCACert = ""
	config.ControllerCfg = &cfg
	DeferCleanup(func() { config.ControllerCfg = oldConfig })

	pod := &v1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "target"},
		Spec:       v1.PodSpec{NodeName: "node"},
		Status:     v1.PodStatus{ContainerStatuses: []v1.ContainerStatus{{Name: "app", ContainerID: "containerd://app"}}},
	}
	endpoints := &discoveryv1.EndpointSlice{
		ObjectMeta:  metav1.ObjectMeta{Namespace: cfg.Namespace, Name: "chaos-daemon-test"},
		AddressType: discoveryv1.AddressTypeIPv4,
		Endpoints:   []discoveryv1.Endpoint{{NodeName: &pod.Spec.NodeName, Addresses: []string{"127.0.0.1"}}},
	}

	scheme := runtime.NewScheme()
	Expect(v1.AddToScheme(scheme)).To(Succeed())
	Expect(discoveryv1.AddToScheme(scheme)).To(Succeed())
	Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())
	cli := fake.NewClientBuilder().WithScheme(scheme).WithObjects(append(objects, pod, endpoints)...).Build()
	log := logr.Discard()
	decoder := utils.NewContainerRecordDecoder(cli, &chaosdaemon.ClientBuilder{Reader: cli})
	return cli, NewImpl(cli, log, decoder)
}

type execStressDaemon struct {
	pb.UnimplementedChaosDaemonServer
	requests chan *pb.ExecStressRequest
}

func (d *execStressDaemon) ExecStressors(_ context.Context, req *pb.ExecStressRequest) (*pb.ExecStressResponse, error) {
	d.requests <- req
	return &pb.ExecStressResponse{}, nil
}

var _ = DescribeTable("StressChaos arguments sent to the daemon",
	func(ctx SpecContext, spec string, cpu string, memory string, oomScoreAdj int32, invalidField string) {
		applyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		daemon := &execStressDaemon{requests: make(chan *pb.ExecStressRequest, 1)}
		_, impl := newStressTestImpl(daemon)
		chaos := &v1alpha1.StressChaos{}
		Expect(yaml.UnmarshalStrict([]byte(spec), &chaos.Spec)).To(Succeed())

		phase, err := impl.Impl.Apply(applyCtx, 0, []*v1alpha1.Record{{Id: stressTarget}}, chaos)
		if invalidField != "" {
			Expect(err).To(HaveField("Field", invalidField))
			Expect(phase).To(Equal(v1alpha1.NotInjected))
			Expect(daemon.requests).To(BeEmpty())
			return
		}
		Expect(err).NotTo(HaveOccurred())
		Expect(phase).To(Equal(v1alpha1.Injected))
		var req *pb.ExecStressRequest
		Expect(daemon.requests).To(Receive(&req))
		Expect(req.Scope).To(Equal(pb.ExecStressRequest_CONTAINER))
		Expect(req.Target).To(Equal("containerd://app"))
		Expect(req.EnterNS).To(BeTrue())
		Expect(req.CpuStressors).To(Equal(cpu))
		Expect(req.MemoryStressors).To(Equal(memory))
		Expect(req.OomScoreAdj).To(Equal(oomScoreAdj))
	},
	Entry("CPU load zero, memory ramp-up and ordered overrides",
		`stressors:
  cpu:
    workers: 2
    load: 0
    options: ["--cpu-method fft"]
  memory:
    workers: 1
    size: "25%"
    time: 2s
    oomScoreAdj: -10
    options: ["--size=32MiB", "--size   64MiB"]
`, " --cpu-load-slice 10 --cpu-method sqrt --cpu 2 --cpu-load 0 --cpu-method fft ",
		"--workers 1 --size 25% --time 2s --size=32MiB --size 64MiB", int32(-10), ""),
	Entry("omitted CPU load and a disabled memory stressor",
		`stressors:
  cpu: {workers: 1}
  memory: {workers: 0}
`, " --cpu-load-slice 10 --cpu-method sqrt --cpu 1", "", int32(0), ""),
	Entry("absolute memory size",
		`stressors:
  memory: {workers: 2, size: 64MiB}
`, "", "--workers 2 --size 64MiB", int32(0), ""),
	Entry("an invalid final size override prevents the RPC",
		`stressors:
  memory:
    workers: 1
    size: 32MiB
    options: ["--size=64MiB", "--size=0%"]
`, "", "", int32(0), "stressors.memory.options"),
)

var _ = Describe("StressChaos memoryHigh and pageCache", func() {
	It("forwards memoryHigh and pageCache specs, requires daemon ack, and recovers the original container", func(ctx SpecContext) {
		var applyReq *pb.ExecStressRequest
		var cancelReq *pb.CancelStressRequest
		daemon := &memoryCacheStressDaemon{
			onExec: func(req *pb.ExecStressRequest) (*pb.ExecStressResponse, error) {
				applyReq = req
				return &pb.ExecStressResponse{
					MemoryHighApplied:    true,
					MemoryHighOriginal:   "805306368",
					PageCacheApplied:     true,
					PageCacheInstanceUid: req.InjectionId,
				}, nil
			},
			onCancel: func(req *pb.CancelStressRequest) error {
				cancelReq = req
				return nil
			},
		}
		cli, impl := newStressTestImpl(daemon)
		chaos := &v1alpha1.StressChaos{
			ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "mem-cache", UID: "stress-uid-1"},
			Spec: v1alpha1.StressChaosSpec{
				Stressors: &v1alpha1.Stressors{
					MemoryHigh: &v1alpha1.MemoryHighStressor{Limit: "60%"},
					PageCache: &v1alpha1.PageCacheStressor{
						Paths:    []string{"/milvus/data"},
						Interval: "5s",
					},
				},
			},
		}

		phase, err := impl.Impl.Apply(ctx, 0, []*v1alpha1.Record{{Id: stressTarget}}, chaos)
		Expect(err).NotTo(HaveOccurred())
		Expect(phase).To(Equal(v1alpha1.Injected))
		Expect(applyReq).NotTo(BeNil())
		Expect(applyReq.InjectionId).To(Equal("stress-uid-1/" + stressTarget))
		Expect(applyReq.MemoryHigh).To(Equal(&pb.MemoryHighSpec{LimitPercent: 60}))
		Expect(applyReq.PageCache).To(Equal(&pb.PageCacheSpec{
			Paths:      []string{"/milvus/data"},
			IntervalNs: int64(5 * time.Second),
		}))
		Expect(chaos.Status.Instances[stressTarget].MemoryHighApplied).To(BeTrue())
		Expect(chaos.Status.Instances[stressTarget].MemoryHighTarget).To(Equal("containerd://app"))
		Expect(chaos.Status.Instances[stressTarget].MemoryHighOriginal).To(Equal("805306368"))
		Expect(chaos.Status.Instances[stressTarget].PageCacheApplied).To(BeTrue())
		Expect(chaos.Status.Instances[stressTarget].PageCacheUID).To(Equal("stress-uid-1/" + stressTarget))

		// Simulate container restart: pod now has a replacement container ID,
		// but recovery must still send the originally injected container ID.
		pod := &v1.Pod{}
		Expect(cli.Get(ctx, client.ObjectKey{Namespace: "default", Name: "target"}, pod)).To(Succeed())
		pod.Status.ContainerStatuses[0].ContainerID = "containerd://replacement"
		Expect(cli.Update(ctx, pod)).To(Succeed())

		phase, err = impl.Impl.Recover(ctx, 0, []*v1alpha1.Record{{Id: stressTarget}}, chaos)
		Expect(err).NotTo(HaveOccurred())
		Expect(phase).To(Equal(v1alpha1.NotInjected))
		Expect(cancelReq).NotTo(BeNil())
		Expect(cancelReq.Target).To(Equal("containerd://app"))
		Expect(cancelReq.InjectionId).To(Equal("stress-uid-1/" + stressTarget))
		Expect(cancelReq.RecoverMemoryHigh).To(BeTrue())
		Expect(cancelReq.MemoryHighOriginal).To(Equal("805306368"))
		Expect(cancelReq.HasMemoryHighOriginal).To(BeTrue())
		Expect(cancelReq.PageCacheInstanceUid).To(Equal("stress-uid-1/" + stressTarget))
		Expect(chaos.Status.Instances).To(BeEmpty())
	})

	It("rejects unacknowledged memoryHigh or one-shot pageCache responses from older daemons", func(ctx SpecContext) {
		oldDaemon := &execStressDaemon{requests: make(chan *pb.ExecStressRequest, 2)}
		_, impl := newStressTestImpl(oldDaemon)

		mhChaos := &v1alpha1.StressChaos{
			Spec: v1alpha1.StressChaosSpec{
				Stressors: &v1alpha1.Stressors{
					MemoryHigh: &v1alpha1.MemoryHighStressor{Limit: "50%"},
				},
			},
		}
		phase, err := impl.Impl.Apply(ctx, 0, []*v1alpha1.Record{{Id: stressTarget}}, mhChaos)
		Expect(phase).To(Equal(v1alpha1.NotInjected))
		Expect(err).To(MatchError(ContainSubstring("did not acknowledge memoryHigh")))

		pcChaos := &v1alpha1.StressChaos{
			Spec: v1alpha1.StressChaosSpec{
				Stressors: &v1alpha1.Stressors{
					PageCache: &v1alpha1.PageCacheStressor{Paths: []string{"/data"}},
				},
			},
		}
		phase, err = impl.Impl.Apply(ctx, 0, []*v1alpha1.Record{{Id: stressTarget}}, pcChaos)
		Expect(phase).To(Equal(v1alpha1.NotInjected))
		Expect(err).To(MatchError(ContainSubstring("did not acknowledge pageCache")))
	})
})

type memoryCacheStressDaemon struct {
	pb.UnimplementedChaosDaemonServer
	onExec   func(*pb.ExecStressRequest) (*pb.ExecStressResponse, error)
	onCancel func(*pb.CancelStressRequest) error
}

func (d *memoryCacheStressDaemon) ExecStressors(_ context.Context, req *pb.ExecStressRequest) (*pb.ExecStressResponse, error) {
	return d.onExec(req)
}

func (d *memoryCacheStressDaemon) CancelStressors(_ context.Context, req *pb.CancelStressRequest) (*emptypb.Empty, error) {
	if err := d.onCancel(req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

var _ = Describe("StressChaos recovery", func() {
	It("requeues a failed cancellation and clears the instance when the retry succeeds", func(ctx SpecContext) {
		instance := v1alpha1.StressInstance{UID: "52"}
		chaos := &v1alpha1.StressChaos{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "stress"}}
		chaos.Status.Experiment.DesiredPhase = v1alpha1.StoppedPhase
		chaos.Status.Experiment.Records = []*v1alpha1.Record{{Id: stressTarget, Phase: v1alpha1.Injected}}
		chaos.Status.Instances = map[string]v1alpha1.StressInstance{stressTarget: instance}

		daemon := &cancelStressDaemon{}
		cli, impl := newStressTestImpl(daemon, chaos)
		r := &records.Reconciler{Impl: impl.Impl, Object: impl.Object, Client: cli, Recorder: recorder.NewDebugRecorder(), Log: logr.Discard()}
		req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(chaos)}

		result, err := r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(daemon.attempts.Load()).To(Equal(int32(1)))
		afterFailure := &v1alpha1.StressChaos{}
		Expect(cli.Get(ctx, req.NamespacedName, afterFailure)).To(Succeed())
		Expect(afterFailure.Status.Experiment.Records[0].Phase).To(Equal(v1alpha1.Injected))
		Expect(afterFailure.Status.Instances).To(HaveKeyWithValue(stressTarget, instance))
		Expect(result).To(Equal(ctrl.Result{Requeue: true}))

		result, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(ctrl.Result{}))
		Expect(daemon.attempts.Load()).To(Equal(int32(2)))
		afterRetry := &v1alpha1.StressChaos{}
		Expect(cli.Get(ctx, req.NamespacedName, afterRetry)).To(Succeed())
		Expect(afterRetry.Status.Experiment.Records[0].Phase).To(Equal(v1alpha1.NotInjected))
		Expect(afterRetry.Status.Instances).To(BeEmpty())
	}, SpecTimeout(10*time.Second))
})
