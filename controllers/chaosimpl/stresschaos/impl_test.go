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
	requests      chan *pb.ExecStressRequest
	emptyResponse bool
}

func (d *execStressDaemon) ExecStressors(_ context.Context, req *pb.ExecStressRequest) (*pb.ExecStressResponse, error) {
	d.requests <- req
	resp := &pb.ExecStressResponse{}
	if !d.emptyResponse {
		if req.CpuStressors != "" {
			resp.CpuInstance = "42"
		}
		if req.MemoryStressors != "" {
			resp.MemoryInstance = "43"
		}
	}
	return resp, nil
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
	Entry("raw stress-ng arguments without structured stressors",
		`stressngStressors: "--cpu 1"`, "--cpu 1", "", int32(0), ""),
	Entry("raw arguments override both structured stressors and their OOM adjustment",
		`stressngStressors: "  --vm 1 --vm-bytes 16M  "
stressors:
  cpu: {workers: 2}
  memory: {workers: 1, size: 32MiB, oomScoreAdj: -10}
`, "--vm 1 --vm-bytes 16M", "", int32(0), ""),
	Entry("blank arguments fall back to structured stressors",
		`stressngStressors: "   "
stressors:
  memory: {workers: 1, size: 16MiB}
`, "", "--workers 1 --size 16MiB", int32(0), ""),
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

var _ = DescribeTable("StressChaos without a running stressor",
	func(ctx SpecContext, spec string, expectRPC bool) {
		daemon := &execStressDaemon{requests: make(chan *pb.ExecStressRequest, 1), emptyResponse: true}
		_, impl := newStressTestImpl(daemon)
		chaos := &v1alpha1.StressChaos{}
		Expect(yaml.UnmarshalStrict([]byte(spec), &chaos.Spec)).To(Succeed())

		phase, err := impl.Impl.Apply(ctx, 0, []*v1alpha1.Record{{Id: stressTarget}}, chaos)
		Expect(err).To(HaveOccurred())
		Expect(phase).To(Equal(v1alpha1.NotInjected))
		Expect(chaos.Status.Instances).To(BeEmpty())
		if expectRPC {
			Expect(daemon.requests).To(Receive())
		} else {
			Expect(daemon.requests).To(BeEmpty())
		}
	},
	Entry("missing arguments", `stressngStressors: "  "`, false),
	Entry("no active workers", `stressors: {cpu: {workers: 0}}`, false),
	Entry("empty daemon response", `stressngStressors: "--cpu 1"`, true),
)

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
