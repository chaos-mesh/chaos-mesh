// Copyright Chaos Mesh Authors.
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

package crio

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	runtimev1 "k8s.io/cri-api/pkg/apis/runtime/v1"

	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
)

func TestCRIOClient(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "CRI-O client")
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type runtimeStub struct {
	runtimev1.RuntimeServiceClient
	sandboxStatus func(*runtimev1.PodSandboxStatusRequest) (*runtimev1.PodSandboxStatusResponse, error)
	sandboxes     func(context.Context, *runtimev1.ListPodSandboxRequest) (*runtimev1.ListPodSandboxResponse, error)
	list          func(context.Context, *runtimev1.ListContainersRequest) (*runtimev1.ListContainersResponse, error)
	status        func(context.Context, *runtimev1.ContainerStatusRequest) (*runtimev1.ContainerStatusResponse, error)
}

func (r runtimeStub) ListPodSandbox(ctx context.Context, req *runtimev1.ListPodSandboxRequest, _ ...grpc.CallOption) (*runtimev1.ListPodSandboxResponse, error) {
	return r.sandboxes(ctx, req)
}

func (r runtimeStub) PodSandboxStatus(_ context.Context, req *runtimev1.PodSandboxStatusRequest, _ ...grpc.CallOption) (*runtimev1.PodSandboxStatusResponse, error) {
	return r.sandboxStatus(req)
}

func (r runtimeStub) ListContainers(ctx context.Context, req *runtimev1.ListContainersRequest, _ ...grpc.CallOption) (*runtimev1.ListContainersResponse, error) {
	return r.list(ctx, req)
}

func (r runtimeStub) ContainerStatus(ctx context.Context, req *runtimev1.ContainerStatusRequest, _ ...grpc.CallOption) (*runtimev1.ContainerStatusResponse, error) {
	return r.status(ctx, req)
}

var _ = Describe("CRI-O container identity and inspection", func() {
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "experiment")
	const target = "cri-o://abc123"
	unavailable := errors.New("runtime unavailable")

	It("only tracks ready sandboxes for the original Pod UID", func() {
		items := []*runtimev1.PodSandbox{
			{Id: "old", Metadata: &runtimev1.PodSandboxMetadata{Uid: "pod"}, State: runtimev1.PodSandboxState_SANDBOX_NOTREADY},
			{Id: "other", Metadata: &runtimev1.PodSandboxMetadata{Uid: "other"}},
		}
		client := CrioClient{runtimeClient: runtimeStub{sandboxes: func(_ context.Context, req *runtimev1.ListPodSandboxRequest) (*runtimev1.ListPodSandboxResponse, error) {
			Expect(req.Filter.LabelSelector).To(HaveKeyWithValue("io.kubernetes.pod.uid", "pod"))
			Expect(req.Filter.State.State).To(Equal(runtimev1.PodSandboxState_SANDBOX_READY))
			return &runtimev1.ListPodSandboxResponse{Items: items}, nil
		}}}
		Expect(client.GetSandboxID(ctx, "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
		Expect(client.GetSandboxPidFromPodUID(ctx, "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
		items = append(items, &runtimev1.PodSandbox{Id: "ready", Metadata: &runtimev1.PodSandboxMetadata{Uid: "pod"}})
		Expect(client.GetSandboxID(ctx, "pod")).To(Equal("ready"))
	})

	Context("sandbox inspection", func() {
		var client CrioClient
		var firstInfo, info string
		var inspectErr error

		BeforeEach(func() {
			firstInfo, info, inspectErr = "", "", nil
			client = CrioClient{runtimeClient: runtimeStub{
				sandboxes: func(context.Context, *runtimev1.ListPodSandboxRequest) (*runtimev1.ListPodSandboxResponse, error) {
					meta := &runtimev1.PodSandboxMetadata{Uid: "pod"}
					return &runtimev1.ListPodSandboxResponse{Items: []*runtimev1.PodSandbox{
						{Id: "first", Metadata: meta}, {Id: "ready", Metadata: meta},
					}}, nil
				},
				sandboxStatus: func(req *runtimev1.PodSandboxStatusRequest) (*runtimev1.PodSandboxStatusResponse, error) {
					Expect(req.Verbose).To(BeTrue())
					if req.PodSandboxId == "first" {
						if firstInfo != "" {
							return &runtimev1.PodSandboxStatusResponse{Info: map[string]string{"info": firstInfo}}, nil
						}
						return nil, status.Error(codes.NotFound, "removed")
					}
					Expect(req.PodSandboxId).To(Equal("ready"))
					return &runtimev1.PodSandboxStatusResponse{Info: map[string]string{"info": info}}, inspectErr
				},
			}}
		})

		It("skips a removed sandbox and uses the running infra process", func() {
			info = `{"pid":42}`
			Expect(client.GetSandboxPidFromPodUID(ctx, "pod")).To(Equal(uint32(42)))
			Expect(client.GetSandboxNetNSFromPodUID(ctx, "pod")).To(Equal("/proc/42/ns/net"))
		})

		It("uses the pinned network namespace with drop_infra_ctr", func() {
			info = `{"pid":0,"runtimeSpec":{"linux":{"namespaces":[{"type":"network","path":"/run/netns/./pod"}]}}}`
			Expect(client.GetSandboxPidFromPodUID(ctx, "pod")).Error().To(MatchError(crerrors.ErrNotSupported))
			Expect(client.GetSandboxNetNSFromPodUID(ctx, "pod")).To(Equal("/proc/1/root/run/netns/pod"))
		})

		It("accepts a pinned proc path but keeps looking for a PID when requested", func() {
			info = `{"pid":99}`
			firstInfo = `{"runtimeSpec":{"linux":{"namespaces":[{"type":"network","path":"/proc/42/ns/net"}]}}}`
			Expect(client.GetSandboxNetNSFromPodUID(ctx, "pod")).To(Equal("/proc/42/ns/net"))
			Expect(client.GetSandboxPidFromPodUID(ctx, "pod")).To(Equal(uint32(99)))
		})

		It("rejects missing or relative network namespace paths", func() {
			info = `{"runtimeSpec":{"linux":{"namespaces":[{"type":"ipc","path":"/run/ipc"}]}}}`
			Expect(client.GetSandboxNetNSFromPodUID(ctx, "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
			info = `{"runtimeSpec":{"linux":{"namespaces":[{"type":"network","path":"relative"}]}}}`
			Expect(client.GetSandboxNetNSFromPodUID(ctx, "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
		})

		It("distinguishes removed sandboxes from runtime errors", func() {
			inspectErr = status.Error(codes.NotFound, "removed")
			Expect(client.GetSandboxPidFromPodUID(ctx, "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))
			inspectErr = unavailable
			Expect(client.GetSandboxPidFromPodUID(ctx, "pod")).Error().To(MatchError(unavailable))
		})
	})

	It("looks up the container without the runtime prefix and retains the request context", func() {
		client := CrioClient{socketPath: "runtime.fixture", client: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
			Expect(req.Method).To(Equal(http.MethodGet))
			Expect(req.Host).To(Equal("crio"))
			Expect(req.URL.Path).To(Equal("/containers/abc123"))
			Expect(req.Context().Value(contextKey{})).To(Equal("experiment"))
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"pid":302}`))}, nil
		})}}
		Expect(client.GetPidFromContainerID(ctx, target)).To(Equal(uint32(302)))
	})

	DescribeTable("classifies container inspection failures",
		func(code int, want any) {
			client := CrioClient{socketPath: "runtime.fixture", client: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"pid":0}`))}, nil
			})}}
			Expect(client.GetPidFromContainerID(ctx, target)).Error().To(MatchError(want))
		},
		Entry("missing container", http.StatusNotFound, crerrors.ErrContainerNotFound),
		Entry("runtime failure", http.StatusInternalServerError, ContainSubstring("500")),
		Entry("stopped container", http.StatusOK, crerrors.ErrContainerNotRunning),
	)

	DescribeTable("rejects unparseable inspections",
		func(body, message string, transportErr error) {
			client := CrioClient{socketPath: "runtime.fixture", client: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				if transportErr != nil {
					return nil, transportErr
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}}
			pid, err := client.GetPidFromContainerID(ctx, target)
			Expect(pid).To(BeZero())
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("transport error", "", unavailable.Error(), unavailable),
		Entry("malformed response", "x", "invalid character", nil),
		Entry("missing PID", "{}", "fail to get pid", nil),
		Entry("string PID", `{"pid":"302"}`, "fail to get pid", nil),
	)

	It("keeps runtime errors and does not inspect containers with a different runtime", func() {
		client := CrioClient{runtimeClient: runtimeStub{
			list: func(context.Context, *runtimev1.ListContainersRequest) (*runtimev1.ListContainersResponse, error) {
				return nil, unavailable
			},
			status: func(ctx context.Context, req *runtimev1.ContainerStatusRequest) (*runtimev1.ContainerStatusResponse, error) {
				Expect(ctx.Value(contextKey{})).To(Equal("experiment"))
				Expect(req.ContainerId).To(Equal("abc123"))
				return nil, unavailable
			},
		}}
		Expect(client.ListContainerIDs(ctx)).Error().To(MatchError(unavailable))
		Expect(client.GetLabelsFromContainerID(ctx, target)).Error().To(MatchError(unavailable))
		Expect(client.GetLabelsFromContainerID(ctx, "containerd://abc123")).Error().To(MatchError(ContainSubstring("expected cri-o://")))
		Expect(client.GetPidFromContainerID(ctx, "short")).Error().To(MatchError(ContainSubstring("not a crio container id")))
		Expect(client.ContainerKillByContainerID(ctx, "short")).To(MatchError(ContainSubstring("not a crio container id")))
	})

	It("qualifies listed IDs and returns labels for the requested container", func() {
		labels := map[string]string{"io.kubernetes.pod.name": "fixture", "io.kubernetes.pod.namespace": "workload"}
		client := CrioClient{runtimeClient: runtimeStub{
			list: func(ctx context.Context, req *runtimev1.ListContainersRequest) (*runtimev1.ListContainersResponse, error) {
				Expect(ctx.Value(contextKey{})).To(Equal("experiment"))
				Expect(req.Filter).To(BeNil())
				return &runtimev1.ListContainersResponse{Containers: []*runtimev1.Container{{Id: "abc123"}, {Id: "def456"}}}, nil
			},
			status: func(ctx context.Context, req *runtimev1.ContainerStatusRequest) (*runtimev1.ContainerStatusResponse, error) {
				Expect(ctx.Value(contextKey{})).To(Equal("experiment"))
				Expect(req.ContainerId).To(Equal("abc123"))
				return &runtimev1.ContainerStatusResponse{Status: &runtimev1.ContainerStatus{Labels: labels}}, nil
			},
		}}
		Expect(client.ListContainerIDs(ctx)).To(Equal([]string{target, "cri-o://def456"}))
		Expect(client.GetLabelsFromContainerID(ctx, target)).To(Equal(labels))
	})

	It("rejects an unrepresentable socket path before connecting to the runtime", func() {
		path := "/" + strings.Repeat("long", maxUnixSocketPathSize)
		Expect(New(path)).Error().To(MatchError(ContainSubstring("is too long")))
	})
})
