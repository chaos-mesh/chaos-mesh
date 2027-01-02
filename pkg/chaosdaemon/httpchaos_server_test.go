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
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/zapr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/tproxyconfig"
)

type httpChaosRuntimeClientStub struct {
	containerPID    uint32
	containerErr    error
	formatErr       error
	sandboxPID      uint32
	sandboxErr      error
	sandboxNetNS    string
	sandboxNetNSErr error
	containerCalls  int
	sandboxCalls    int
	receivedPodUID  string
	sandboxID       string
	listErr         error
}

func (s *httpChaosRuntimeClientStub) GetPidFromContainerID(context.Context, string) (uint32, error) {
	s.containerCalls++
	return s.containerPID, s.containerErr
}

func (s *httpChaosRuntimeClientStub) GetSandboxPidFromPodUID(_ context.Context, podUID string) (uint32, error) {
	s.sandboxCalls++
	s.receivedPodUID = podUID
	return s.sandboxPID, s.sandboxErr
}

func (s *httpChaosRuntimeClientStub) ContainerKillByContainerID(context.Context, string) error {
	return nil
}

func (s *httpChaosRuntimeClientStub) FormatContainerID(context.Context, string) (string, error) {
	return "", s.formatErr
}

func (s *httpChaosRuntimeClientStub) ListContainerIDs(context.Context) ([]string, error) {
	return nil, nil
}

func (s *httpChaosRuntimeClientStub) GetLabelsFromContainerID(context.Context, string) (map[string]string, error) {
	return nil, nil
}

func (s *httpChaosRuntimeClientStub) GetSandboxID(context.Context, string) (string, error) {
	return s.sandboxID, s.listErr
}

func (s *httpChaosRuntimeClientStub) GetSandboxNetNSFromPodUID(context.Context, string) (string, error) {
	return s.sandboxNetNS, s.sandboxNetNSErr
}

var _ = Describe("HTTPChaos Pod lifetime", func() {
	ctx := context.Background()
	var client *httpChaosRuntimeClientStub
	var server *DaemonServer

	BeforeEach(func() {
		client = &httpChaosRuntimeClientStub{containerPID: 9527, sandboxPID: uint32(os.Getpid())}
		server = &DaemonServer{crClient: client, rootLogger: logr.Discard(), tproxyLocker: &sync.Map{}}
	})

	It("uses the sandbox even when the application is running or between restarts", func() {
		if runtime.GOOS != "linux" {
			Skip("requires procfs namespaces")
		}
		for _, container := range []string{"containerd://running", ""} {
			target, err := server.httpChaosTarget(ctx, container, "pod")
			Expect(err).NotTo(HaveOccurred())
			Expect(target.pid).To(Equal(client.sandboxPID))
			Expect(client.receivedPodUID).To(Equal("pod"))
			Expect(client.containerCalls).To(BeZero())
			// This test process shares the daemon's PID namespace.
			Expect(target.alive(ctx)).To(BeTrue())
		}
	})

	It("selects both sandbox namespaces and isolates netns mounts", func() {
		if runtime.GOOS != "linux" {
			Skip("requires Linux namespace commands")
		}
		target := httpChaosTarget{pid: client.sandboxPID}
		cmd := target.command(true).Build(ctx)
		Expect(cmd.Args).To(ContainElements(bpm.GetNsPath(target.pid, bpm.NetNS), bpm.GetNsPath(target.pid, bpm.PidNS), "unshare", "--mount"))
		target.alive = func(context.Context) (bool, error) { return true, nil }
		cmd = target.command(true).Build(ctx)
		Expect(cmd.Args).To(ContainElement(bpm.GetNsPath(target.pid, bpm.NetNS)))
		Expect(cmd.Args).NotTo(ContainElement(bpm.GetNsPath(target.pid, bpm.PidNS)))
	})

	It("rejects invalid container IDs before looking up the sandbox", func() {
		client.formatErr = errors.New("invalid container ID")
		Expect(server.httpChaosTarget(ctx, "invalid", "pod")).Error().To(MatchError(client.formatErr))
		Expect(client.sandboxCalls).To(BeZero())
	})

	It("never falls back to a workload PID on a sandbox lookup failure", func() {
		client.sandboxErr = errors.New("runtime unavailable")
		Expect(server.httpChaosTarget(ctx, "containerd://app", "pod")).Error().To(MatchError(client.sandboxErr))
		Expect(client.containerCalls).To(BeZero())
	})

	It("keeps the container path for callers without a Pod UID", func() {
		target, err := server.httpChaosTarget(ctx, "containerd://app", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(target.pid).To(Equal(client.containerPID))
		Expect(client.sandboxCalls).To(BeZero())
		Expect(server.httpChaosTarget(ctx, "", "")).Error().To(HaveOccurred())
	})

	It("uses the pinned sandbox netns and tracks sandbox ID when there is no sandbox PID", func() {
		client.sandboxErr = crerrors.ErrNotSupported
		client.sandboxID = "sandbox"
		client.containerErr = crerrors.ErrContainerNotRunning
		client.sandboxNetNSErr = crerrors.ErrSandboxNotFound
		Expect(server.httpChaosTarget(ctx, "cri-o://app", "pod")).Error().To(MatchError(crerrors.ErrSandboxNotFound))

		client.sandboxNetNSErr = nil
		client.sandboxNetNS = "/proc/1/root/run/netns/pod"
		for _, container := range []string{"cri-o://app", ""} {
			target, err := server.httpChaosTarget(ctx, container, "pod")
			Expect(err).NotTo(HaveOccurred())
			Expect(client.containerCalls).To(BeZero())
			Expect(target.netNSPath).To(Equal(client.sandboxNetNS))
			if runtime.GOOS == "linux" {
				cmd := target.command(true).Build(ctx)
				Expect(cmd.Args).To(ContainElement(client.sandboxNetNS))
				Expect(cmd.Args).NotTo(ContainElement("-p"))
			}
			Expect(target.alive(ctx)).To(BeTrue())
		}

		target, err := server.httpChaosTarget(ctx, "cri-o://app", "pod")
		Expect(err).NotTo(HaveOccurred())
		client.listErr = errors.New("runtime unavailable")
		Expect(target.alive(ctx)).Error().To(MatchError(client.listErr))
		client.listErr = nil
		client.sandboxID = "replacement"
		Expect(target.alive(ctx)).To(BeFalse())
		client.listErr = crerrors.ErrSandboxNotFound
		Expect(target.alive(ctx)).To(BeFalse())
	})

	It("recovers only the matching proxy despite missing or stale instance metadata", func() {
		if runtime.GOOS != "linux" {
			Skip("requires Linux process management")
		}
		manager := bpm.StartBackgroundProcessManager(nil, logr.Discard())
		server.backgroundProcessManager = manager
		DeferCleanup(manager.Shutdown, ctx)
		executable, err := os.Executable()
		Expect(err).NotTo(HaveOccurred())
		cmd := bpm.DefaultProcessBuilder(executable, "-test.run=^TestHTTPChaosStdioHelper$").
			SetEnv("CHAOS_HTTP_STDIO_HELPER", "1").SetIdentifier("tproxy-pod-original").Build(ctx)
		proc, err := manager.StartProcess(ctx, cmd)
		Expect(err).NotTo(HaveOccurred())

		server.tproxyLocker.Store("tproxy-pod-original", true)
		resp, err := server.ApplyHttpChaos(ctx, &pb.ApplyHttpChaosRequest{
			EnterNS: true, PodUid: "original", Rules: "[]",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.StatusCode).To(Equal(int32(http.StatusLocked)))
		server.tproxyLocker.Delete("tproxy-pod-original")
		resp, err = server.ApplyHttpChaos(ctx, &pb.ApplyHttpChaosRequest{
			EnterNS: true, PodUid: "replacement", InstanceUid: proc.UID, Rules: "[]",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.InstanceUid).To(BeEmpty())
		Expect(proc.Stopped()).NotTo(BeClosed())
		resp, err = server.ApplyHttpChaos(ctx, &pb.ApplyHttpChaosRequest{
			EnterNS: true, PodUid: "original", ContainerId: "containerd://restarted", Rules: "[]",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.StatusCode).To(Equal(int32(http.StatusOK)))
		Expect(proc.Stopped()).To(BeClosed())
		Expect(manager.GetIdentifiers()).To(BeEmpty())
		Expect(client.sandboxCalls).To(BeZero())
	})

	It("stops a monitored proxy after sandbox deletion even without a recovery RPC", func() {
		if runtime.GOOS != "linux" {
			Skip("requires Linux process management")
		}
		manager := bpm.StartBackgroundProcessManager(nil, logr.Discard())
		server.backgroundProcessManager = manager
		DeferCleanup(manager.Shutdown, ctx)
		proc, err := manager.StartProcess(ctx, bpm.DefaultProcessBuilder("sh", "-c", `trap "" TERM; read line; exit 0`).Build(ctx))
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = proc.Pipes.Stdin.Close() })
		go server.watchHTTPChaos(proc, func(context.Context) (bool, error) { return false, nil })
		Eventually(proc.Stopped(), 5*time.Second).Should(BeClosed())
	})
})

func TestApplyHTTPChaosDoesNotLogTLSContents(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("background process management requires Linux")
	}
	ctx := context.Background()
	core, logs := observer.New(zap.DebugLevel)
	logger := zapr.NewLogger(zap.New(core))
	manager := bpm.StartBackgroundProcessManager(nil, logger)
	t.Cleanup(func() { manager.Shutdown(ctx) })
	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := bpm.DefaultProcessBuilder(executable, "-test.run=^TestHTTPChaosStdioHelper$").
		SetEnv("CHAOS_HTTP_STDIO_HELPER", "1").
		Build(ctx)
	cmd.Stderr = os.Stderr
	process, err := manager.StartProcess(ctx, cmd)
	require.NoError(t, err)

	tls, err := json.Marshal(tproxyconfig.TLSConfig{
		CertFile: tproxyconfig.TLSConfigItem{Type: "Contents", Value: []byte("CERT")},
		KeyFile:  tproxyconfig.TLSConfigItem{Type: "Contents", Value: []byte("KEY")},
		CAFile:   &tproxyconfig.TLSConfigItem{Type: "Contents", Value: []byte("CA")},
	})
	require.NoError(t, err)
	server := &DaemonServer{
		backgroundProcessManager: manager,
		tproxyLocker:             &sync.Map{},
		rootLogger:               logger,
	}
	response, err := server.applyHTTPChaos(ctx, &pb.ApplyHttpChaosRequest{
		Instance:    int64(process.Pair.Pid),
		InstanceUid: process.UID,
		StartTime:   process.Pair.CreateTime,
		ProxyPorts:  []uint32{443},
		Rules:       `[]`,
		Tls:         string(tls),
	})
	require.NoError(t, err)
	require.Equal(t, int32(http.StatusOK), response.StatusCode)
	require.Equal(t, int64(process.Pair.Pid), response.Instance)
	require.Equal(t, process.UID, response.InstanceUid)
	require.Equal(t, process.Pair.CreateTime, response.StartTime)
	require.JSONEq(t, `{"proxy_ports":[443],"rules":[],"tls":{"cert_file":{"type":"Contents","value":[67,69,82,84]},"key_file":{"type":"Contents","value":[75,69,89]},"ca_file":{"type":"Contents","value":[67,65]}}}`, response.Error)
	require.Equal(t, 1, logs.FilterMessage("http chaos applied").Len())
	for _, entry := range logs.All() {
		fields, err := json.Marshal(entry.ContextMap())
		require.NoError(t, err)
		logged := entry.Message + string(fields)
		for _, forbidden := range []string{
			"CERT", "KEY", "CA",
			"[67,69,82,84]", "[75,69,89]", "[67,65]",
			`"config"`, `"tls"`, "cert_file", "key_file", "ca_file",
		} {
			require.NotContains(t, logged, forbidden)
		}
	}
}

func TestHTTPChaosStdioHelper(t *testing.T) {
	if os.Getenv("CHAOS_HTTP_STDIO_HELPER") != "1" {
		return
	}
	request, err := http.ReadRequest(bufio.NewReader(os.Stdin))
	require.NoError(t, err)
	require.Equal(t, http.MethodPut, request.Method)
	require.Equal(t, "/", request.URL.Path)
	body, err := io.ReadAll(request.Body)
	require.NoError(t, err)
	require.NoError(t, request.Body.Close())
	response := &http.Response{
		StatusCode:    http.StatusOK,
		ProtoMajor:    1,
		ProtoMinor:    1,
		ContentLength: int64(len(body)),
		Body:          io.NopCloser(bytes.NewReader(body)),
	}
	require.NoError(t, response.Write(os.Stdout))
	_, err = io.Copy(io.Discard, os.Stdin)
	require.NoError(t, err)
	os.Exit(0)
}

type testInputPipe struct {
	bytes.Buffer
}

func (*testInputPipe) Close() error { return nil }

type responseBodyReader struct {
	io.Reader
	onFirstRead func()
}

func (r *responseBodyReader) Read(b []byte) (int, error) {
	if r.onFirstRead != nil {
		onRead := r.onFirstRead
		r.onFirstRead = nil
		onRead()
	}
	return r.Reader.Read(b)
}

func TestHTTPChaosSerializesThroughResponseBody(t *testing.T) {
	input := &testInputPipe{}
	locker := &sync.Map{}
	transport := &stdioTransport{uid: "instance", locker: locker}
	request, err := http.NewRequest(http.MethodPut, "/", strings.NewReader("first"))
	require.NoError(t, err)

	const responseBody = "proxy rejected the configuration"
	header := "HTTP/1.1 422 Unprocessable Entity\r\nContent-Length: " + strconv.Itoa(len(responseBody)) + "\r\n\r\n"
	var competingCalls int
	reader := &responseBodyReader{
		Reader: strings.NewReader(responseBody),
		onFirstRead: func() {
			competingCalls++
			before := input.String()
			competing, err := http.NewRequest(http.MethodPut, "/", strings.NewReader("second"))
			require.NoError(t, err)
			other := &stdioTransport{uid: transport.uid, locker: locker, pipes: transport.pipes}
			code, body, err := other.exchange(competing)
			require.NoError(t, err)
			require.Equal(t, http.StatusLocked, code)
			require.Empty(t, body)
			require.Equal(t, before, input.String())
		},
	}
	transport.pipes = bpm.Pipes{Stdin: input, Stdout: io.NopCloser(io.MultiReader(strings.NewReader(header), reader))}
	code, body, err := transport.exchange(request)
	require.NoError(t, err)
	require.Equal(t, 1, competingCalls)
	require.Equal(t, http.StatusUnprocessableEntity, code)
	require.Equal(t, responseBody, string(body))
	require.Contains(t, input.String(), "first")
	_, locked := locker.Load(transport.uid)
	require.False(t, locked)
}

func TestHTTPChaosReleasesStdioLockAfterTruncatedResponse(t *testing.T) {
	input := &testInputPipe{}
	locker := &sync.Map{}
	transport := &stdioTransport{
		uid: "instance", locker: locker,
		pipes: bpm.Pipes{
			Stdin:  input,
			Stdout: io.NopCloser(strings.NewReader("HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\ncut")),
		},
	}
	request, err := http.NewRequest(http.MethodPut, "/", nil)
	require.NoError(t, err)
	_, _, err = transport.exchange(request)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, locked := locker.Load(transport.uid)
	require.False(t, locked)
}
