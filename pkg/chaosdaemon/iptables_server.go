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
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/go-logr/logr"
	"github.com/golang/protobuf/ptypes/empty"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/util"
)

const iptablesChainAlreadyExistErr = "Chain already exists"

var filterTableUnavailableSubstrings = []string{
	"Table does not exist",
	"Address family not supported by protocol",
	"Protocol not supported",
}

func (s *DaemonServer) SetIptablesChains(ctx context.Context, req *pb.IptablesChainsRequest) (*empty.Empty, error) {
	log := s.getLoggerFromContext(ctx)
	log.Info("Set iptables chains", "request", req)

	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		log.Info("container PID unavailable, falling back to sandbox", "error", err.Error())

		pid, err = s.crClient.GetSandboxPidFromPodUID(ctx, req.PodUid)
		if err != nil {
			log.Error(err, "error while getting PID")
			return nil, err
		}
	}

	iptables := s.buildIptablesClient(ctx, req.EnterNS, pid)
	if err := iptables.reconcileChains(log, req.Chains); err != nil {
		log.Error(err, "error while reconciling iptables chains")
		return nil, err
	}

	return &empty.Empty{}, nil
}

type iptablesClient struct {
	ctx     context.Context
	enterNS bool
	pid     uint32
	mode    IPTablesMode
}

type iptablesChain struct {
	Name  string
	Rules []string
}

func (s *DaemonServer) buildIptablesClient(ctx context.Context, enterNS bool, pid uint32) iptablesClient {
	return iptablesClient{ctx: ctx, enterNS: enterNS, pid: pid, mode: s.iptablesMode}
}

func isFirewallFamilyUnavailable(out []byte, err error) bool {
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	msg := string(out)
	for _, pattern := range filterTableUnavailableSubstrings {
		if strings.Contains(msg, pattern) {
			return true
		}
	}
	return false
}

// probeFamily returns the current filter rules or distinguishes an unavailable
// family from an unexpected error such as a permission failure.
func (iptables *iptablesClient) probeFamily(version pb.IpVersion) (rules []byte, unavailErr, fatalErr error) {
	if version != pb.IpVersion_IPv4 && version != pb.IpVersion_IPv6 {
		return nil, nil, errors.Errorf("unknown ip version %d", version)
	}
	ipv6 := version == pb.IpVersion_IPv6
	out, err := iptables.run(ipv6, "-t", "filter", "-S")
	if err == nil {
		return out, nil, nil
	}
	wrapped := util.EncodeOutputToError(out, err)
	if !isFirewallFamilyUnavailable(out, err) {
		return nil, nil, wrapped
	}
	return nil, wrapped, nil
}

func (iptables *iptablesClient) reconcileChains(log logr.Logger, chains []*pb.Chain) error {
	for _, chain := range chains {
		if chain.IpVersion != pb.IpVersion_IPv4 && chain.IpVersion != pb.IpVersion_IPv6 {
			return errors.Errorf("unknown ip version %d", chain.IpVersion)
		}
	}

	versions := []pb.IpVersion{pb.IpVersion_IPv4, pb.IpVersion_IPv6}
	rules := make(map[pb.IpVersion][]byte)
	unavailable := make(map[pb.IpVersion]error)
	for _, version := range versions {
		out, unavailErr, fatalErr := iptables.probeFamily(version)
		if fatalErr != nil {
			return fatalErr
		}
		if unavailErr != nil {
			unavailable[version] = unavailErr
		}
		rules[version] = out
	}

	for _, chain := range chains {
		if err := unavailable[chain.IpVersion]; err != nil && !chain.Optional {
			return err
		}
	}

	if len(chains) > 0 && len(unavailable) == len(versions) {
		return unavailable[chains[0].IpVersion]
	}

	for _, version := range versions {
		ipv6 := version == pb.IpVersion_IPv6
		iptables.removeChaosChainsFromBackend(log, ipv6, iptables.mode.other())
		if unavailable[version] == nil {
			if err := iptables.initializeEnv(ipv6, rules[version]); err != nil {
				return err
			}
		}
	}

	for _, chain := range chains {
		if unavailable[chain.IpVersion] == nil {
			if err := iptables.setIptablesChain(chain); err != nil {
				return err
			}
		}
	}

	return nil
}

// removeChaosChainsFromBackend removes the chaos chains from the filter table
// of the given backend. It is best effort: the backend may be unavailable on
// the node, so failures are logged and never returned.
func (iptables *iptablesClient) removeChaosChainsFromBackend(log logr.Logger, ipv6 bool, mode IPTablesMode) {
	if mode == IPTablesModeInstalled {
		return
	}

	// Do not pass "-t filter": with the legacy backend it could make the
	// kernel create the table. Dumping all tables only reads existing ones.
	out, err := iptables.command(mode.iptablesSaveBinary(ipv6)).Output()
	if err != nil {
		log.V(1).Info("skip removing chaos chains from the other iptables backend", "backend", mode, "error", err.Error())
		return
	}

	commands := buildChaosChainsRemoval(ipv6, out)
	if len(commands) == 0 {
		return
	}

	log.Info("removing chaos chains left in the other iptables backend", "backend", mode)
	cmd := mode.iptablesBinary(ipv6)
	for _, args := range commands {
		if out, err := iptables.command(cmd, append([]string{"-w"}, args...)...).CombinedOutput(); err != nil {
			log.Error(util.EncodeOutputToError(out, err), "fail to remove chaos chain from the other iptables backend", "backend", mode, "args", args)
		}
	}
}

// buildChaosChainsRemoval parses iptables-save output and returns the
// arguments which remove the chaos chains from the filter table: the jumps
// from the built-in chains first, then the chaos chains and the chains they
// jump to.
func buildChaosChainsRemoval(ipv6 bool, save []byte) [][]string {
	inputChain := chaosChainName(ipv6, "INPUT")
	outputChain := chaosChainName(ipv6, "OUTPUT")
	definedChains := map[string]bool{}
	ruleLines := map[string]bool{}
	var childChains []string
	seenChildren := map[string]bool{}

	inFilter := false
	scanner := bufio.NewScanner(bytes.NewReader(save))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "*"):
			inFilter = line == "*filter"
		case !inFilter:
		case strings.HasPrefix(line, ":"):
			if fields := strings.Fields(line[1:]); len(fields) > 0 {
				definedChains[fields[0]] = true
			}
		case strings.HasPrefix(line, "-A "):
			ruleLines[line] = true
			fields := strings.Fields(line)
			if len(fields) == 4 && fields[2] == "-j" && (fields[1] == inputChain || fields[1] == outputChain) && !seenChildren[fields[3]] {
				seenChildren[fields[3]] = true
				childChains = append(childChains, fields[3])
			}
		}
	}

	var commands [][]string
	var roots []string
	for _, direction := range []string{"INPUT", "OUTPUT"} {
		chain := chaosChainName(ipv6, direction)
		if ruleLines["-A "+direction+" -j "+chain] {
			commands = append(commands, []string{"-D", direction, "-j", chain})
		}
		if definedChains[chain] {
			roots = append(roots, chain)
			commands = append(commands, []string{"-F", chain})
		}
	}
	for _, child := range childChains {
		if definedChains[child] {
			commands = append(commands, []string{"-F", child}, []string{"-X", child})
		}
	}
	for _, root := range roots {
		commands = append(commands, []string{"-X", root})
	}

	return commands
}

func (iptables *iptablesClient) setIptablesChains(chains []*pb.Chain) error {
	for _, chain := range chains {
		err := iptables.setIptablesChain(chain)
		if err != nil {
			return err
		}
	}

	return nil
}

func (iptables *iptablesClient) setIptablesChain(chain *pb.Chain) error {
	if chain.IpVersion != pb.IpVersion_IPv4 && chain.IpVersion != pb.IpVersion_IPv6 {
		return errors.Errorf("unknown ip version %d", chain.IpVersion)
	}

	rules, err := buildIptablesRules(chain)
	if err != nil {
		return err
	}

	ipv6 := chain.IpVersion == pb.IpVersion_IPv6
	if err := iptables.replaceChain(ipv6, &iptablesChain{
		Name:  chain.Name,
		Rules: rules,
	}); err != nil {
		return err
	}

	direction := "OUTPUT"
	if chain.Direction == pb.Chain_INPUT {
		direction = "INPUT"
	}
	chaosChain := chaosChainName(ipv6, direction)
	return iptables.ensureRule(ipv6, &iptablesChain{Name: chaosChain}, "-A "+chaosChain+" -j "+chain.Name)
}

func buildIptablesRules(chain *pb.Chain) ([]string, error) {
	var matchPart string
	var interfaceMatcher string
	if chain.Direction == pb.Chain_INPUT {
		matchPart = "src,dst"
		interfaceMatcher = "-i"
	} else if chain.Direction == pb.Chain_OUTPUT {
		matchPart = "dst,dst"
		interfaceMatcher = "-o"
	} else {
		return nil, errors.Errorf("unknown chain direction %d", chain.Direction)
	}

	if chain.Device == "" {
		chain.Device = defaultDevice
	}

	protocolAndPort := ""
	if len(chain.Protocol) > 0 {
		protocolAndPort += fmt.Sprintf("--protocol %s", chain.Protocol)

		if len(chain.SourcePorts) > 0 {
			if strings.Contains(chain.SourcePorts, ",") {
				protocolAndPort += fmt.Sprintf(" -m multiport --source-ports %s", chain.SourcePorts)
			} else {
				protocolAndPort += fmt.Sprintf(" --source-port %s", chain.SourcePorts)
			}
		}

		if len(chain.DestinationPorts) > 0 {
			if strings.Contains(chain.DestinationPorts, ",") {
				protocolAndPort += fmt.Sprintf(" -m multiport --destination-ports %s", chain.DestinationPorts)
			} else {
				protocolAndPort += fmt.Sprintf(" --destination-port %s", chain.DestinationPorts)
			}
		}

		if len(chain.TcpFlags) > 0 {
			protocolAndPort += fmt.Sprintf(" --tcp-flags %s", chain.TcpFlags)
		}
	}

	rules := make([]string, 0, 2*len(chain.Ipsets)+2)

	if len(chain.Ipsets) == 0 {
		rule := fmt.Sprintf("-A %s %s %s", chain.Name, interfaceMatcher, chain.Device)
		if protocolAndPort != "" {
			rule += " " + protocolAndPort
		}
		rules = append(rules, fmt.Sprintf("%s -j %s -w 5", rule, chain.Target))
		if chain.FallbackTarget != "" {
			rules = append(rules, fmt.Sprintf("-A %s %s %s -j %s -w 5", chain.Name, interfaceMatcher, chain.Device, chain.FallbackTarget))
		}
	}

	for _, ipset := range chain.Ipsets {
		rule := fmt.Sprintf("-A %s %s %s -m set --match-set %s %s", chain.Name, interfaceMatcher, chain.Device, ipset, matchPart)
		if protocolAndPort != "" {
			rule += " " + protocolAndPort
		}
		rules = append(rules, fmt.Sprintf("%s -j %s -w 5", rule, chain.Target))
		if chain.FallbackTarget != "" {
			rules = append(rules, fmt.Sprintf("-A %s %s %s -m set --match-set %s %s -j %s -w 5",
				chain.Name, interfaceMatcher, chain.Device, ipset, matchPart, chain.FallbackTarget))
		}
	}

	return rules, nil
}

// Inspect only exact chain names and unconditional jumps in iptables -S output.
func inspectRootChain(rules []byte, direction, name string) (exists, hasRules, linked bool) {
	declaration := []byte("-N " + name)
	prefix := []byte("-A " + name + " ")
	jump := []byte("-A " + direction + " -j " + name)
	for raw := range bytes.Lines(rules) {
		line := bytes.TrimSpace(raw)
		switch {
		case bytes.Equal(line, declaration):
			exists = true
		case bytes.HasPrefix(line, prefix):
			hasRules = true
		case bytes.Equal(line, jump):
			linked = true
		}
	}
	return
}

// Reuse this reconciliation's filter listing. Even with no partition rules,
// filtered traffic control needs the OUTPUT chain and its jump.
func (iptables *iptablesClient) initializeEnv(ipv6 bool, rules []byte) error {
	for _, direction := range []string{"INPUT", "OUTPUT"} {
		name := chaosChainName(ipv6, direction)
		exists, hasRules, linked := inspectRootChain(rules, direction, name)
		if !exists {
			created, err := iptables.createChain(ipv6, name)
			if err != nil {
				return err
			}
			if !created {
				// Another writer created the chain after the probe.
				rules, err = iptables.run(ipv6, "-t", "filter", "-S")
				if err != nil {
					return util.EncodeOutputToError(rules, err)
				}
				_, hasRules, linked = inspectRootChain(rules, direction, name)
			}
		}
		if hasRules {
			if err := iptables.flushIptablesChain(ipv6, name); err != nil {
				return err
			}
		}
		if !linked {
			if out, err := iptables.run(ipv6, "-A", direction, "-j", name); err != nil {
				return util.EncodeOutputToError(out, err)
			}
		}
	}
	return nil
}

func chaosChainName(ipv6 bool, direction string) string {
	if ipv6 {
		return "CHAOS6-" + direction
	}
	return "CHAOS-" + direction
}

// command builds a command which runs in the target network namespace when
// enterNS is set.
func (iptables *iptablesClient) command(name string, args ...string) *bpm.ManagedCommand {
	processBuilder := bpm.DefaultProcessBuilder(name, args...).SetContext(iptables.ctx)
	if iptables.enterNS {
		processBuilder = processBuilder.SetNS(iptables.pid, bpm.NetNS)
	}
	return processBuilder.Build(iptables.ctx)
}

func (iptables *iptablesClient) run(ipv6 bool, args ...string) ([]byte, error) {
	// Keep warnings from the other backend out of successful rule listings.
	out, err := iptables.command(iptables.mode.iptablesBinary(ipv6), append([]string{"-w"}, args...)...).Output()
	if exit, ok := err.(*exec.ExitError); ok {
		out = append(out, exit.Stderr...)
	}
	return out, err
}

// createChain reports whether this call created the chain.
func (iptables *iptablesClient) createChain(ipv6 bool, name string) (bool, error) {
	out, err := iptables.run(ipv6, "-N", name)
	if err == nil {
		return true, nil
	}
	if strings.Contains(string(out), iptablesChainAlreadyExistErr) {
		return false, nil
	}
	return false, util.EncodeOutputToError(out, err)
}

func (iptables *iptablesClient) replaceChain(ipv6 bool, chain *iptablesChain) error {
	if _, err := iptables.createChain(ipv6, chain.Name); err != nil {
		return err
	}
	if err := iptables.flushIptablesChain(ipv6, chain.Name); err != nil {
		return err
	}

	for _, rule := range chain.Rules {
		if err := iptables.ensureRule(ipv6, chain, rule); err != nil {
			return err
		}
	}

	return nil
}

func (iptables *iptablesClient) ensureRule(ipv6 bool, chain *iptablesChain, rule string) error {
	out, err := iptables.run(ipv6, "-S", chain.Name)
	if err != nil {
		return util.EncodeOutputToError(out, err)
	}

	if strings.Contains(string(out), rule) {
		// The required rule already exist in chain
		return nil
	}

	// TODO: lock on every container but not on chaos-daemon's `/run/xtables.lock`
	out, err = iptables.run(ipv6, strings.Split(rule, " ")...)
	if err != nil {
		return util.EncodeOutputToError(out, err)
	}

	return nil
}

func (iptables *iptablesClient) flushIptablesChain(ipv6 bool, name string) error {
	out, err := iptables.run(ipv6, "-F", name)
	if err != nil {
		return util.EncodeOutputToError(out, err)
	}

	return nil
}
