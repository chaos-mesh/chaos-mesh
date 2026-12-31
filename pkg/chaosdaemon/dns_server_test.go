// Copyright 2023 Chaos Mesh Authors.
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
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/containerfs"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients"
	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
)

type fakeCRClient struct {
	crclients.ContainerRuntimeInfoClient
	pid uint32
}

func (f *fakeCRClient) GetPidFromContainerID(context.Context, string) (uint32, error) {
	return f.pid, nil
}

func newTestDNSServer(t *testing.T, rootDir string, onOpen func(pid uint32, enterNS bool)) *DaemonServer {
	t.Helper()

	server := NewDaemonServerWithCRClient(&fakeCRClient{pid: 9527}, nil, logr.Discard())
	server.containerRootOpener = func(pid uint32, enterNS bool) (*containerfs.Root, error) {
		if onOpen != nil {
			onOpen(pid, enterNS)
		}
		return containerfs.OpenDir(rootDir)
	}
	return server
}

func setupTestResolvConf(t *testing.T, content string) (rootDir, resolvPath, backupPath string) {
	t.Helper()
	g := NewWithT(t)

	rootDir = t.TempDir()
	etcDir := filepath.Join(rootDir, "etc")
	g.Expect(os.MkdirAll(etcDir, 0o755)).To(Succeed())

	resolvPath = filepath.Join(etcDir, "resolv.conf")
	backupPath = resolvPath + ".chaos.bak"
	g.Expect(os.WriteFile(resolvPath, []byte(content), 0o644)).To(Succeed())
	return rootDir, resolvPath, backupPath
}

func TestSetDNSServerContainerLookup(t *testing.T) {
	g := NewWithT(t)
	runtime := &httpChaosRuntimeClientStub{}
	server := &DaemonServer{crClient: runtime, rootLogger: logr.Discard()}
	for _, cause := range []error{crerrors.ErrContainerNotFound, crerrors.ErrContainerNotRunning} {
		runtime.containerErr = fmt.Errorf("inspect: %w", cause)
		g.Expect(server.SetDNSServer(t.Context(), &pb.SetDNSServerRequest{})).NotTo(BeNil())
		g.Expect(server.SetDNSServer(t.Context(), &pb.SetDNSServerRequest{Enable: true})).Error().To(MatchError(cause))
	}
	runtime.containerErr = errors.New("runtime unavailable")
	g.Expect(server.SetDNSServer(t.Context(), &pb.SetDNSServerRequest{})).Error().To(MatchError(runtime.containerErr))
}

func Test_SetDNSServer_Enable(t *testing.T) {
	g := NewWithT(t)

	initialContent := "# nameserver 9.9.9.9\nnameserver 1.1.1.1\n  nameserver\t8.8.8.8\nnameserver_custom 2.2.2.2\noptions ndots:5\n"
	rootDir, resolvPath, backupPath := setupTestResolvConf(t, initialContent)
	server := newTestDNSServer(t, rootDir, nil)

	res, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		DnsServer:   "8.6.4.2",
		Enable:      true,
		EnterNS:     false,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res).NotTo(BeNil())

	modifiedContent, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	expectedContent := "# nameserver 9.9.9.9\nnameserver 8.6.4.2\nnameserver 8.6.4.2\nnameserver_custom 2.2.2.2\noptions ndots:5\n"
	g.Expect(string(modifiedContent)).To(Equal(expectedContent))

	backupContent, err := os.ReadFile(backupPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(backupContent)).To(Equal(initialContent))
}

func Test_SetDNSServer_Enable_PrependWhenNoNameserver(t *testing.T) {
	g := NewWithT(t)

	initialContent := "# nameserver 1.1.1.1\nsearch default.svc.cluster.local\noptions ndots:5\n"
	rootDir, resolvPath, backupPath := setupTestResolvConf(t, initialContent)
	server := newTestDNSServer(t, rootDir, nil)

	res, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		DnsServer:   "8.6.4.2",
		Enable:      true,
		EnterNS:     false,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res).NotTo(BeNil())

	modifiedContent, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	expectedContent := "nameserver 8.6.4.2\n# nameserver 1.1.1.1\nsearch default.svc.cluster.local\noptions ndots:5\n"
	g.Expect(string(modifiedContent)).To(Equal(expectedContent))

	backupContent, err := os.ReadFile(backupPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(backupContent)).To(Equal(initialContent))
}

func Test_SetDNSServer_Enable_TwicePreservesBackup(t *testing.T) {
	g := NewWithT(t)

	initialContent := "nameserver 1.1.1.1\noptions ndots:5\n"
	rootDir, resolvPath, backupPath := setupTestResolvConf(t, initialContent)
	server := newTestDNSServer(t, rootDir, nil)

	_, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		DnsServer:   "8.6.4.2",
		Enable:      true,
		EnterNS:     false,
	})
	g.Expect(err).NotTo(HaveOccurred())

	_, err = server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		DnsServer:   "9.9.9.9",
		Enable:      true,
		EnterNS:     false,
	})
	g.Expect(err).NotTo(HaveOccurred())

	modifiedContent, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(modifiedContent)).To(Equal("nameserver 9.9.9.9\noptions ndots:5\n"))

	backupContent, err := os.ReadFile(backupPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(backupContent)).To(Equal(initialContent))
}

func Test_SetDNSServer_Enable_InvalidIP(t *testing.T) {
	g := NewWithT(t)

	cases := []string{"", "127.0.0.b", " 127.0.0.1", "127.0.0.1 ", ":g:1", "127.0.0.1;"}

	server := newTestDNSServer(t, t.TempDir(), func(uint32, bool) {
		g.Fail("container root should not be opened for invalid DNS server IP")
	})

	for _, tc := range cases {
		res, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
			ContainerId: "containerd://foo",
			DnsServer:   tc,
			Enable:      true,
			EnterNS:     false,
		})
		g.Expect(err).To(Equal(ErrInvalidDNSServer))
		g.Expect(res).To(BeNil())
	}
}

func Test_SetDNSServer_Disable(t *testing.T) {
	g := NewWithT(t)

	initialContent := "nameserver 1.1.1.1\nnameserver 8.8.8.8\noptions ndots:5\n"
	rootDir, resolvPath, backupPath := setupTestResolvConf(t, "nameserver 8.6.4.2\noptions ndots:5\n")
	g.Expect(os.WriteFile(backupPath, []byte(initialContent), 0o644)).To(Succeed())

	server := newTestDNSServer(t, rootDir, nil)

	res, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		DnsServer:   "",
		Enable:      false,
		EnterNS:     false,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res).NotTo(BeNil())

	restoredContent, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(restoredContent)).To(Equal(initialContent))

	_, err = os.Stat(backupPath)
	g.Expect(os.IsNotExist(err)).To(BeTrue())
}

func Test_SetDNSServer_Disable_IdempotentWithoutBackup(t *testing.T) {
	g := NewWithT(t)

	initialContent := "nameserver 1.1.1.1\noptions ndots:5\n"
	rootDir, resolvPath, _ := setupTestResolvConf(t, initialContent)
	server := newTestDNSServer(t, rootDir, nil)

	res, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		Enable:      false,
		EnterNS:     false,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res).NotTo(BeNil())

	content, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(content)).To(Equal(initialContent))
}

func Test_SetDNSServer_EnterNS(t *testing.T) {
	g := NewWithT(t)

	initialContent := "nameserver 1.1.1.1\nnameserver 8.8.8.8\noptions ndots:5\n"
	rootDir, resolvPath, backupPath := setupTestResolvConf(t, initialContent)

	var seenCalls []struct {
		pid     uint32
		enterNS bool
	}
	server := newTestDNSServer(t, rootDir, func(pid uint32, enterNS bool) {
		seenCalls = append(seenCalls, struct {
			pid     uint32
			enterNS bool
		}{pid: pid, enterNS: enterNS})
	})

	res, err := server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		DnsServer:   "8.6.4.2",
		Enable:      true,
		EnterNS:     true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res).NotTo(BeNil())

	modifiedContent, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(modifiedContent)).To(Equal("nameserver 8.6.4.2\nnameserver 8.6.4.2\noptions ndots:5\n"))

	backupContent, err := os.ReadFile(backupPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(backupContent)).To(Equal(initialContent))

	res, err = server.SetDNSServer(context.Background(), &pb.SetDNSServerRequest{
		ContainerId: "containerd://foo",
		Enable:      false,
		EnterNS:     true,
	})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(res).NotTo(BeNil())

	restoredContent, err := os.ReadFile(resolvPath)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(string(restoredContent)).To(Equal(initialContent))

	_, err = os.Stat(backupPath)
	g.Expect(os.IsNotExist(err)).To(BeTrue())

	g.Expect(seenCalls).To(HaveLen(2))
	for _, call := range seenCalls {
		g.Expect(call.pid).To(Equal(uint32(9527)))
		g.Expect(call.enterNS).To(BeTrue())
	}
}
