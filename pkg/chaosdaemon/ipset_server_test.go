// Copyright 2021 Chaos Mesh Authors.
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
	"os/exec"
	"runtime"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/test"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/log"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func daemonTestCommand(ctx context.Context, output string, failed bool) *exec.Cmd {
	if failed {
		return exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1" >&2; exit 1`, "sh", output)
	}
	return exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1"`, "sh", output)
}

var _ = Describe("ipset server", func() {
	const netNSPath = "/proc/1/ns/net"
	var commands []string
	mockIPSetCommands := func(failures ...string) {
		GinkgoHelper()
		commands = nil
		DeferCleanup(func() { Expect(failures).To(BeEmpty(), "missing ipset commands") })
		DeferCleanup(mock.With("MockProcessBuild", func(ctx context.Context, _ string, args ...string) *exec.Cmd {
			command := strings.Join(args[3:], " ")
			Expect(failures).NotTo(BeEmpty(), "unexpected command: %s", command)
			commands = append(commands, command)
			output := failures[0]
			failures = failures[1:]
			return daemonTestCommand(ctx, output, output != "")
		}))
	}

	BeforeEach(func() {
		if runtime.GOOS != "linux" {
			Skip("network namespaces require Linux")
		}
	})

	defer mock.With("MockContainerdClient", &test.MockClient{})()
	logger := log.NewZapLoggerWithWriter(GinkgoWriter)
	s, _ := newDaemonServer(&crclients.CrClientConfig{
		Runtime: crclients.ContainerRuntimeContainerd}, nil, logger)

	Context("createIPSet", func() {
		It("should work", func() {
			defer mock.With("MockProcessBuild", func(_ context.Context, cmd string, args ...string) *exec.Cmd {
				Expect(cmd).To(Equal("/usr/local/bin/nsexec"))
				Expect(args[0]).To(Equal("-n"))
				Expect(args[1]).To(Equal("/proc/1/ns/net"))
				Expect(args[2]).To(Equal("--"))
				Expect(args[3]).To(Equal("ipset"))
				Expect(args[4]).To(Equal("create"))
				Expect(args[5]).To(Equal("name"))
				Expect(args[6]).To(Equal("hash:net"))
				return exec.Command("echo", "mock command")
			})()
			err := createIPSet(context.TODO(), logger, true, netNSPath, "name", v1alpha1.NetIPSet)
			Expect(err).To(BeNil())
		})

		It("should create IPv6 hash:net ipset with family inet6", func() {
			defer mock.With("MockProcessBuild", func(_ context.Context, cmd string, args ...string) *exec.Cmd {
				Expect(cmd).To(Equal("/usr/local/bin/nsexec"))
				Expect(args[3:]).To(Equal([]string{"ipset", "create", "name6", "hash:net", "family", "inet6"}))
				return exec.Command("echo", "mock command")
			})()
			err := createIPSet(context.TODO(), logger, true, netNSPath, "name6", v1alpha1.NetIPSetV6)
			Expect(err).To(BeNil())
		})

		It("should create IPv6 hash:net,port ipset with family inet6", func() {
			defer mock.With("MockProcessBuild", func(_ context.Context, cmd string, args ...string) *exec.Cmd {
				Expect(cmd).To(Equal("/usr/local/bin/nsexec"))
				Expect(args[3:]).To(Equal([]string{"ipset", "create", "namep6", "hash:net,port", "family", "inet6"}))
				return exec.Command("echo", "mock command")
			})()
			err := createIPSet(context.TODO(), logger, true, netNSPath, "namep6", v1alpha1.NetPortIPSetV6)
			Expect(err).To(BeNil())
		})

		It("should fail on unknown ipset type in createIPSet", func() {
			err := createIPSet(context.TODO(), logger, true, netNSPath, "name", v1alpha1.IPSetType("invalid"))
			Expect(err).To(MatchError("unknown ipset type: invalid"))
		})

		It("should flush an existing set", func() {
			mockIPSetCommands(ipsetExistErr, "")
			err := createIPSet(context.TODO(), logger, true, netNSPath, "name", v1alpha1.NetIPSet)
			Expect(err).To(BeNil())
		})

		It("should fail on the first command", func() {
			mockIPSetCommands("create failed")
			err := createIPSet(context.TODO(), logger, true, netNSPath, "name", v1alpha1.NetIPSet)
			Expect(err).To(MatchError(ContainSubstring("create failed")))
		})

		It("should fail on the second command", func() {
			mockIPSetCommands(ipsetExistErr, "flush failed")
			err := createIPSet(context.TODO(), logger, true, netNSPath, "name", v1alpha1.NetIPSet)
			Expect(err).To(MatchError(ContainSubstring("flush failed")))
		})
	})

	Context("addToIPSet", func() {
		It("should work", func() {
			defer mock.With("MockProcessBuild", func(context.Context, string, ...string) *exec.Cmd {
				return exec.Command("echo", "mock command")
			})()
			err := addToIPSet(context.TODO(), logger, true, netNSPath, "name", "1.1.1.1")
			Expect(err).To(BeNil())
		})

		It("should work if ipset exists", func() {
			mockIPSetCommands(ipExistErr)
			err := addToIPSet(context.TODO(), logger, true, netNSPath, "name", "1.1.1.1")
			Expect(err).To(BeNil())
		})

		It("should fail", func() {
			mockIPSetCommands("add failed")
			err := addToIPSet(context.TODO(), logger, true, netNSPath, "name", "1.1.1.1")
			Expect(err).To(MatchError(ContainSubstring("add failed")))
		})
	})

	Context("renameIPSet", func() {
		It("should work", func() {
			defer mock.With("MockProcessBuild", func(context.Context, string, ...string) *exec.Cmd {
				return exec.Command("echo", "mock command")
			})()
			err := renameIPSet(context.TODO(), logger, true, netNSPath, "name", "newname")
			Expect(err).To(BeNil())
		})

		It("should swap when the new name exists", func() {
			mockIPSetCommands(ipsetNewNameExistErr, "")
			err := renameIPSet(context.TODO(), logger, true, netNSPath, "name", "newname")
			Expect(err).To(BeNil())
		})

		It("should fail on the first command", func() {
			mockIPSetCommands("rename failed")
			err := renameIPSet(context.TODO(), logger, true, netNSPath, "name", "newname")
			Expect(err).To(MatchError(ContainSubstring("rename failed")))
		})

		It("should fail on the second command", func() {
			mockIPSetCommands(ipsetNewNameExistErr, "swap failed")
			err := renameIPSet(context.TODO(), logger, true, netNSPath, "name", "newname")
			Expect(err).To(MatchError(ContainSubstring("swap failed")))
			Expect(commands).To(Equal([]string{"ipset rename name newname", "ipset swap name newname"}))
		})
	})

	Context("FlushIPSets", func() {
		It("should work", func() {
			DeferCleanup(mock.With("pid", 1))
			defer mock.With("MockProcessBuild", func(context.Context, string, ...string) *exec.Cmd {
				return exec.Command("echo", "mock command")
			})()
			_, err := s.FlushIPSets(context.TODO(), &pb.IPSetsRequest{
				Ipsets: []*pb.IPSet{
					{
						Name:     "ipset-set-name",
						Type:     "list:set",
						SetNames: []string{"set-1", "set-2"},
					},
					{
						Name:  "ipset-net-name",
						Type:  "hash:net",
						Cidrs: []string{"0.0.0.0/24"},
					},
					{
						Name: "ipset-net-port-name",
						Type: "hash:net,port",
						CidrAndPorts: []*pb.CidrAndPort{{
							Cidr: "1.1.1.1/32",
							Port: 80,
						}},
					},
				},
				ContainerId: "containerd://container-id",
				EnterNS:     true,
			})
			Expect(err).To(BeNil())
		})

		It("should fallback to sandbox when container lookup fails", func() {
			defer mock.With("LoadContainerError", errors.New("container not found"))()
			defer mock.With("pid", int(9527))()
			defer mock.With("labels", map[string]string{
				"io.kubernetes.pod.uid": "test-pod-uid-12345",
			})()
			defer mock.With("MockProcessBuild", func(context.Context, string, ...string) *exec.Cmd {
				return exec.Command("echo", "mock command")
			})()

			_, err := s.FlushIPSets(context.TODO(), &pb.IPSetsRequest{
				Ipsets: []*pb.IPSet{{
					Name:  "ipset-net-name",
					Type:  "hash:net",
					Cidrs: []string{"0.0.0.0/24"},
				}},
				ContainerId: "containerd://container-id",
				PodUid:      "test-pod-uid-12345",
				EnterNS:     true,
			})
			Expect(err).To(BeNil())
		})

		It("should fail when both container and sandbox lookup fail", func() {
			defer mock.With("LoadContainerError", errors.New("container not found"))()
			defer mock.With("emptyContainers", true)()

			_, err := s.FlushIPSets(context.TODO(), &pb.IPSetsRequest{
				Ipsets: []*pb.IPSet{{
					Name:  "ipset-net-name",
					Type:  "hash:net",
					Cidrs: []string{"0.0.0.0/24"},
				}},
				ContainerId: "containerd://container-id",
				PodUid:      "test-pod-uid-12345",
				EnterNS:     true,
			})
			Expect(err).ToNot(BeNil())
			Expect(err.Error()).To(ContainSubstring("sandbox container not found"))
		})

		It("should fail on unknown type", func() {
			DeferCleanup(mock.With("pid", 1))
			_, err := s.FlushIPSets(context.TODO(), &pb.IPSetsRequest{
				Ipsets: []*pb.IPSet{{
					Name: "ipset-name",
					Type: "foo:bar",
				}},
				ContainerId: "containerd://container-id",
				EnterNS:     true,
			})
			Expect(err).ToNot(BeNil())
			Expect(err.Error()).To(Equal("unexpected IP set type: foo:bar"))
		})
	})
})
