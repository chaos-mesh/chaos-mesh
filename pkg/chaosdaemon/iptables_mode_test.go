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
	"errors"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

var _ = Describe("iptables mode detection", func() {
	DescribeTable("kubeletChainsRegex", func(output string, want bool) {
		Expect(kubeletChainsRegex.MatchString(output)).To(Equal(want))
	},
		Entry("matches HINT", "*mangle\n:KUBE-IPTABLES-HINT - [0:0]\nCOMMIT\n", true),
		Entry("matches CANARY", "*mangle\n:KUBE-KUBELET-CANARY - [0:0]\nCOMMIT\n", true),
		Entry("ignores unrelated chains", "*mangle\n:PREROUTING ACCEPT [0:0]\nCOMMIT\n", false),
		Entry("ignores empty output", "", false),
		Entry("ignores jumps to HINT", "*mangle\n-A PREROUTING -j KUBE-IPTABLES-HINT\nCOMMIT\n", false),
	)

	Context("ParseIPTablesMode", func() {
		It("accepts auto, legacy, and nft", func() {
			Expect(ParseIPTablesMode("auto")).To(Equal(IPTablesModeAuto))
			Expect(ParseIPTablesMode("legacy")).To(Equal(IPTablesModeLegacy))
			Expect(ParseIPTablesMode("nft")).To(Equal(IPTablesModeNFT))
		})

		It("rejects unsupported values", func() {
			_, err := ParseIPTablesMode("")
			Expect(err).To(HaveOccurred())
			_, err = ParseIPTablesMode("invalid")
			Expect(err).To(HaveOccurred())
		})
	})

	Context("binary selection helpers", func() {
		It("returns the matching iptables and iptables-save binaries", func() {
			Expect(IPTablesModeInstalled.iptablesBinary(false)).To(Equal("iptables"))
			Expect(IPTablesModeInstalled.iptablesSaveBinary(false)).To(Equal("iptables-save"))
			Expect(IPTablesModeInstalled.iptablesBinary(true)).To(Equal("ip6tables"))
			Expect(IPTablesModeInstalled.iptablesSaveBinary(true)).To(Equal("ip6tables-save"))
			Expect(IPTablesModeInstalled.other()).To(Equal(IPTablesModeInstalled))

			Expect(IPTablesModeLegacy.iptablesBinary(false)).To(Equal("iptables-legacy"))
			Expect(IPTablesModeLegacy.iptablesSaveBinary(false)).To(Equal("iptables-legacy-save"))
			Expect(IPTablesModeLegacy.iptablesBinary(true)).To(Equal("ip6tables-legacy"))
			Expect(IPTablesModeLegacy.iptablesSaveBinary(true)).To(Equal("ip6tables-legacy-save"))
			Expect(IPTablesModeLegacy.other()).To(Equal(IPTablesModeNFT))

			Expect(IPTablesModeNFT.iptablesBinary(false)).To(Equal("iptables-nft"))
			Expect(IPTablesModeNFT.iptablesSaveBinary(false)).To(Equal("iptables-nft-save"))
			Expect(IPTablesModeNFT.iptablesBinary(true)).To(Equal("ip6tables-nft"))
			Expect(IPTablesModeNFT.iptablesSaveBinary(true)).To(Equal("ip6tables-nft-save"))
			Expect(IPTablesModeNFT.other()).To(Equal(IPTablesModeLegacy))
		})
	})

	Context("detectIPTablesMode", func() {
		It("selects nft when kubelet chains exist in nft mangle table", func() {
			var calls []string
			run := func(_ context.Context, name string, args ...string) ([]byte, error) {
				calls = append(calls, strings.Join(append([]string{name}, args...), " "))
				if name == "xtables-nft-multi" && len(args) > 0 && args[0] == "iptables-save" {
					return []byte("*mangle\n:KUBE-IPTABLES-HINT - [0:0]\nCOMMIT\n"), nil
				}
				return nil, errors.New("not found")
			}

			Expect(detectIPTablesMode(context.Background(), run)).To(Equal(IPTablesModeNFT))
			Expect(calls).To(Equal([]string{
				"xtables-nft-multi iptables-save -t mangle",
			}))
		})

		It("selects nft when kubelet chains exist only in ipv6 nft mangle table", func() {
			var calls []string
			run := func(_ context.Context, name string, args ...string) ([]byte, error) {
				calls = append(calls, strings.Join(append([]string{name}, args...), " "))
				if name == "xtables-nft-multi" && len(args) > 0 && args[0] == "ip6tables-save" {
					return []byte("*mangle\n:KUBE-KUBELET-CANARY - [0:0]\nCOMMIT\n"), nil
				}
				return []byte("*mangle\n:PREROUTING ACCEPT [0:0]\nCOMMIT\n"), nil
			}

			Expect(detectIPTablesMode(context.Background(), run)).To(Equal(IPTablesModeNFT))
			Expect(calls).To(Equal([]string{
				"xtables-nft-multi iptables-save -t mangle",
				"xtables-nft-multi ip6tables-save -t mangle",
			}))
		})

		It("selects legacy when kubelet chains exist only in legacy backend", func() {
			var calls []string
			run := func(_ context.Context, name string, args ...string) ([]byte, error) {
				calls = append(calls, strings.Join(append([]string{name}, args...), " "))
				if name == "xtables-legacy-multi" && len(args) > 0 && args[0] == "iptables-save" {
					return []byte("*mangle\n:KUBE-IPTABLES-HINT - [0:0]\nCOMMIT\n"), nil
				}
				return []byte("*mangle\n:PREROUTING ACCEPT [0:0]\nCOMMIT\n"), nil
			}

			Expect(detectIPTablesMode(context.Background(), run)).To(Equal(IPTablesModeLegacy))
			Expect(calls).To(Equal([]string{
				"xtables-nft-multi iptables-save -t mangle",
				"xtables-nft-multi ip6tables-save -t mangle",
				"xtables-legacy-multi iptables-save",
			}))
		})

		It("defaults to nft when neither backend has kubelet chains or commands fail", func() {
			var calls []string
			run := func(_ context.Context, name string, args ...string) ([]byte, error) {
				calls = append(calls, strings.Join(append([]string{name}, args...), " "))
				return nil, errors.New("exec failed")
			}

			Expect(detectIPTablesMode(context.Background(), run)).To(Equal(IPTablesModeNFT))
			Expect(calls).To(Equal([]string{
				"xtables-nft-multi iptables-save -t mangle",
				"xtables-nft-multi ip6tables-save -t mangle",
				"xtables-legacy-multi iptables-save",
				"xtables-legacy-multi ip6tables-save",
			}))
		})
	})

	Context("resolveIPTablesMode", func() {
		It("returns explicit modes without running detection", func() {
			called := false
			run := func(_ context.Context, _ string, _ ...string) ([]byte, error) {
				called = true
				return nil, nil
			}

			Expect(resolveIPTablesMode(context.Background(), IPTablesModeInstalled, run, logr.Discard())).To(Equal(IPTablesModeInstalled))
			Expect(resolveIPTablesMode(context.Background(), IPTablesModeLegacy, run, logr.Discard())).To(Equal(IPTablesModeLegacy))
			Expect(resolveIPTablesMode(context.Background(), IPTablesModeNFT, run, logr.Discard())).To(Equal(IPTablesModeNFT))
			Expect(called).To(BeFalse())
		})

		It("runs detection with a deadline when mode is auto", func() {
			var hasDeadline bool
			run := func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
				_, hasDeadline = ctx.Deadline()
				return []byte("*mangle\n:KUBE-IPTABLES-HINT - [0:0]\nCOMMIT\n"), nil
			}

			Expect(resolveIPTablesMode(context.Background(), IPTablesModeAuto, run, logr.Discard())).To(Equal(IPTablesModeNFT))
			Expect(hasDeadline).To(BeTrue())
		})

		It("rejects unknown modes", func() {
			_, err := resolveIPTablesMode(context.Background(), IPTablesMode("bad"), nil, logr.Discard())
			Expect(err).To(HaveOccurred())
		})
	})

	Context("buildChaosChainsRemoval", func() {
		It("returns nil when no chaos chains are present in filter table", func() {
			save := []byte(`*mangle
:CHAOS-INPUT - [0:0]
-A INPUT -j CHAOS-INPUT
COMMIT
*filter
:INPUT ACCEPT [0:0]
:OUTPUT ACCEPT [0:0]
COMMIT
`)
			Expect(buildChaosChainsRemoval(false, save)).To(BeEmpty())
		})

		It("removes built-in jumps, child chains, and chaos root chains in order", func() {
			save := []byte(`*filter
:INPUT ACCEPT [0:0]
:OUTPUT ACCEPT [0:0]
:CHAOS-INPUT - [0:0]
:CHAOS-OUTPUT - [0:0]
:INPUT-0 - [0:0]
:TC-TABLES-0 - [0:0]
-A INPUT -j CHAOS-INPUT
-A OUTPUT -j CHAOS-OUTPUT
-A CHAOS-INPUT -j INPUT-0
-A CHAOS-OUTPUT -j TC-TABLES-0
-A INPUT-0 -i eth0 -j DROP
COMMIT
`)
			Expect(buildChaosChainsRemoval(false, save)).To(Equal([][]string{
				{"-D", "INPUT", "-j", "CHAOS-INPUT"},
				{"-F", "CHAOS-INPUT"},
				{"-D", "OUTPUT", "-j", "CHAOS-OUTPUT"},
				{"-F", "CHAOS-OUTPUT"},
				{"-F", "INPUT-0"},
				{"-X", "INPUT-0"},
				{"-F", "TC-TABLES-0"},
				{"-X", "TC-TABLES-0"},
				{"-X", "CHAOS-INPUT"},
				{"-X", "CHAOS-OUTPUT"},
			}))
		})
	})

	Context("SetIptablesChains with resolved mode", func() {
		BeforeEach(func() {
			if runtime.GOOS != "linux" {
				Skip("network namespaces require Linux")
			}
		})

		const readyV4 = `-N CHAOS-INPUT
-N CHAOS-OUTPUT
-A INPUT -j CHAOS-INPUT
-A OUTPUT -j CHAOS-OUTPUT
`
		readyV6 := strings.ReplaceAll(readyV4, "CHAOS-", "CHAOS6-")

		DescribeTable("reconciling root chains without partition rules", func(ctx SpecContext, v4, v6 string, want []string) {
			var changes []string
			DeferCleanup(mock.With("MockProcessBuild", func(ctx context.Context, _ string, args ...string) *exec.Cmd {
				command := strings.Join(args[3:], " ")
				switch command {
				case "iptables-nft -w -t filter -S":
					return daemonTestCommand(ctx, v4, false)
				case "ip6tables-nft -w -t filter -S":
					return daemonTestCommand(ctx, v6, false)
				case "iptables-legacy-save", "ip6tables-legacy-save":
				default:
					changes = append(changes, command)
				}
				return daemonTestCommand(ctx, "", false)
			}))
			Expect(mock.On("MockProcessBuild")).NotTo(BeNil(), "run with the repository's failpoint instrumentation")

			client := iptablesClient{ctx: ctx, enterNS: true, netNSPath: "/proc/42/ns/net", mode: IPTablesModeNFT}
			Expect(client.reconcileChains(logr.Discard(), nil)).To(Succeed())
			Expect(changes).To(ConsistOf(want))
		},
			Entry("leaves initialized empty chains alone", readyV4, readyV6, []string{}),
			Entry("flushes stale partition and TC rules only from the affected roots",
				readyV4+"-A CHAOS-INPUT -j INPUT-0\n", readyV6+"-A CHAOS6-OUTPUT -j TC-TABLES-0/6\n",
				[]string{"iptables-nft -w -F CHAOS-INPUT", "ip6tables-nft -w -F CHAOS6-OUTPUT"}),
			Entry("repairs a missing jump despite a similarly named chain",
				strings.Replace(readyV4, "-j CHAOS-INPUT", "-j CHAOS-INPUT-OTHER", 1), readyV6,
				[]string{"iptables-nft -w -A INPUT -j CHAOS-INPUT"}),
			Entry("prepares a missing output chain for subsequent TC filters",
				readyV4, "-N CHAOS6-INPUT\n-A INPUT -j CHAOS6-INPUT\n",
				[]string{"ip6tables-nft -w -N CHAOS6-OUTPUT", "ip6tables-nft -w -A OUTPUT -j CHAOS6-OUTPUT"}),
		)

		It("uses the nft backend for both families and cleans stale legacy chains", func(ctx SpecContext) {
			runtimeClient := &httpChaosRuntimeClientStub{containerPID: 42}
			server := &DaemonServer{
				crClient:     runtimeClient,
				rootLogger:   logr.Discard(),
				iptablesMode: IPTablesModeNFT,
			}

			var commands []string
			legacySave := `*filter
:INPUT ACCEPT [0:0]
:CHAOS-INPUT - [0:0]
:INPUT-0 - [0:0]
-A INPUT -j CHAOS-INPUT
-A CHAOS-INPUT -j INPUT-0
COMMIT
`
			DeferCleanup(mock.With("MockProcessBuild", func(ctx context.Context, cmd string, args ...string) *exec.Cmd {
				Expect(cmd).To(Equal("/usr/local/bin/nsexec"))
				Expect(args[:3]).To(Equal([]string{"-n", "/proc/42/ns/net", "--"}))
				command := strings.Join(args[3:], " ")
				commands = append(commands, command)
				switch command {
				case "iptables-legacy-save":
					return daemonTestCommand(ctx, legacySave, false)
				case "ip6tables-legacy-save":
					return daemonTestCommand(ctx, strings.ReplaceAll(legacySave, "CHAOS-", "CHAOS6-"), false)
				}
				return daemonTestCommand(ctx, "", false)
			}))
			Expect(mock.On("MockProcessBuild")).NotTo(BeNil(), "run with the repository's failpoint instrumentation")

			_, err := server.SetIptablesChains(ctx, &pb.IptablesChainsRequest{
				Chains: []*pb.Chain{
					{Name: "INPUT-0", Direction: pb.Chain_INPUT, Device: "eth0", Target: "DROP", IpVersion: pb.IpVersion_IPv4},
					{Name: "INPUT-6", Direction: pb.Chain_INPUT, Device: "eth0", Target: "DROP", IpVersion: pb.IpVersion_IPv6},
				},
				ContainerId: "runtime-id",
				PodUid:      "pod-uid",
				EnterNS:     true,
			})
			Expect(err).NotTo(HaveOccurred())
			for _, family := range []struct{ binary, root, chain string }{
				{"iptables", "CHAOS-", "INPUT-0"},
				{"ip6tables", "CHAOS6-", "INPUT-6"},
			} {
				legacy := family.binary + "-legacy -w "
				nft := family.binary + "-nft -w "
				input := family.root + "INPUT"
				install := slices.Index(commands, nft+"-N "+input)
				Expect(install).To(BeNumerically(">", 0), "missing nft install for %s", input)
				Expect(commands[:install]).To(ContainElements(
					nft+"-t filter -S",
					family.binary+"-legacy-save",
					legacy+"-D INPUT -j "+input,
					legacy+"-X INPUT-0",
					legacy+"-X "+input,
				))
				Expect(commands[install:]).To(ContainElements(
					nft+"-A INPUT -j "+input,
					nft+"-A OUTPUT -j "+family.root+"OUTPUT",
					nft+"-A "+input+" -j "+family.chain,
					nft+"-A "+family.chain+" -i eth0 -j DROP -w 5",
				))
			}
		})

		It("refreshes the listing after a concurrent chain creation even if legacy is unavailable", func(ctx SpecContext) {
			runtimeClient := &httpChaosRuntimeClientStub{containerPID: 42}
			server := &DaemonServer{
				crClient:     runtimeClient,
				rootLogger:   logr.Discard(),
				iptablesMode: IPTablesModeNFT,
			}

			var commands []string
			var created bool
			DeferCleanup(mock.With("MockProcessBuild", func(ctx context.Context, _ string, args ...string) *exec.Cmd {
				command := strings.Join(args[3:], " ")
				commands = append(commands, command)
				switch command {
				case "iptables-legacy-save":
					return daemonTestCommand(ctx, "iptables-legacy-save: Table does not exist", true)
				case "iptables-nft -w -t filter -S":
					if created {
						return daemonTestCommand(ctx, readyV4+"-A CHAOS-INPUT -j INPUT-0\n", false)
					}
				case "iptables-nft -w -N CHAOS-INPUT":
					created = true
					return daemonTestCommand(ctx, "iptables v1.8.9 (nf_tables): Chain already exists.", true)
				}
				return daemonTestCommand(ctx, "", false)
			}))
			Expect(mock.On("MockProcessBuild")).NotTo(BeNil(), "run with the repository's failpoint instrumentation")

			_, err := server.SetIptablesChains(ctx, &pb.IptablesChainsRequest{
				Chains:      nil,
				ContainerId: "runtime-id",
				PodUid:      "pod-uid",
				EnterNS:     true,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(commands).To(ContainElement("iptables-nft -w -F CHAOS-INPUT"))
			Expect(commands).NotTo(ContainElement("iptables-nft -w -A INPUT -j CHAOS-INPUT"))
		})
	})
})
