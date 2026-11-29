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
	"strings"

	"github.com/go-logr/logr"
	"github.com/golang/protobuf/ptypes/empty"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/util"
)

const (
	// iptablesChainAlreadyExistErr is matched without the program prefix,
	// which differs between the legacy and nft backends and versions.
	iptablesChainAlreadyExistErr = "Chain already exists"
)

// chaosRootChains are the chains in the filter table under which every chaos
// rule is installed, keyed by the built-in chain that jumps to them.
var chaosRootChains = []struct {
	builtin string
	chain   string
}{
	{builtin: "INPUT", chain: "CHAOS-INPUT"},
	{builtin: "OUTPUT", chain: "CHAOS-OUTPUT"},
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

	// Rules created by a chaos-daemon that used the other backend (for
	// example before an upgrade or after the detected backend changed) would
	// never be recovered, so remove them before applying the desired state.
	iptables.removeChaosChainsFromBackend(log, s.iptablesMode.other())

	err = iptables.initializeEnv()
	if err != nil {
		log.Error(err, "error while initializing iptables")
		return nil, err
	}

	err = iptables.setIptablesChains(req.Chains)
	if err != nil {
		log.Error(err, "error while setting iptables chains")
		return nil, err
	}

	return &empty.Empty{}, nil
}

type iptablesClient struct {
	ctx     context.Context
	enterNS bool
	pid     uint32
	// cmd is the iptables binary used to manage the rules.
	cmd string
}

type iptablesChain struct {
	Name  string
	Rules []string
}

func (s *DaemonServer) buildIptablesClient(ctx context.Context, enterNS bool, pid uint32) iptablesClient {
	return iptablesClient{
		ctx:     ctx,
		enterNS: enterNS,
		pid:     pid,
		cmd:     s.iptablesMode.iptablesBinary(),
	}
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

// removeChaosChainsFromBackend removes the chaos chains from the filter table
// of the given backend. It is best effort: the backend may be unavailable on
// the node, so failures are logged and never returned.
func (iptables *iptablesClient) removeChaosChainsFromBackend(log logr.Logger, mode IPTablesMode) {
	if mode == IPTablesModeInstalled {
		return
	}

	// Do not pass "-t filter": with the legacy backend it could make the
	// kernel create the table. Dumping all tables only reads existing ones.
	out, err := iptables.command(mode.iptablesSaveBinary()).Output()
	if err != nil {
		log.V(1).Info("skip removing chaos chains from the other iptables backend", "backend", mode, "error", err.Error())
		return
	}

	commands := buildChaosChainsRemoval(out)
	if len(commands) == 0 {
		return
	}

	log.Info("removing chaos chains left in the other iptables backend", "backend", mode)
	cmd := mode.iptablesBinary()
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
func buildChaosChainsRemoval(save []byte) [][]string {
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
			if len(fields) == 4 && fields[2] == "-j" && isChaosRootChain(fields[1]) && !seenChildren[fields[3]] {
				seenChildren[fields[3]] = true
				childChains = append(childChains, fields[3])
			}
		}
	}

	var commands [][]string
	var roots []string
	for _, root := range chaosRootChains {
		if ruleLines["-A "+root.builtin+" -j "+root.chain] {
			commands = append(commands, []string{"-D", root.builtin, "-j", root.chain})
		}
		if definedChains[root.chain] {
			roots = append(roots, root.chain)
			commands = append(commands, []string{"-F", root.chain})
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

func isChaosRootChain(name string) bool {
	for _, root := range chaosRootChains {
		if root.chain == name {
			return true
		}
	}
	return false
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
	rules, err := buildIptablesRules(chain)
	if err != nil {
		return err
	}

	err = iptables.createNewChain(&iptablesChain{
		Name:  chain.Name,
		Rules: rules,
	})
	if err != nil {
		return err
	}

	switch chain.Direction {
	case pb.Chain_INPUT:
		return iptables.ensureRule(&iptablesChain{
			Name: "CHAOS-INPUT",
		}, "-A CHAOS-INPUT -j "+chain.Name)
	case pb.Chain_OUTPUT:
		return iptables.ensureRule(&iptablesChain{
			Name: "CHAOS-OUTPUT",
		}, "-A CHAOS-OUTPUT -j "+chain.Name)
	default:
		return errors.Errorf("unknown direction %d", chain.Direction)
	}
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

func (iptables *iptablesClient) initializeEnv() error {
	for _, direction := range []string{"INPUT", "OUTPUT"} {
		chainName := "CHAOS-" + direction

		err := iptables.createNewChain(&iptablesChain{
			Name:  chainName,
			Rules: []string{},
		})
		if err != nil {
			return err
		}

		iptables.ensureRule(&iptablesChain{
			Name:  direction,
			Rules: []string{},
		}, "-A "+direction+" -j "+chainName)
	}

	return nil
}

// createNewChain will cover existing chain
func (iptables *iptablesClient) createNewChain(chain *iptablesChain) error {
	out, err := iptables.command(iptables.cmd, "-w", "-N", chain.Name).CombinedOutput()

	if (err == nil && len(out) == 0) ||
		(err != nil && strings.Contains(string(out), iptablesChainAlreadyExistErr)) {
		// Successfully create a new chain
		return iptables.deleteAndWriteRules(chain)
	}

	return util.EncodeOutputToError(out, err)
}

// deleteAndWriteRules will remove all existing function in the chain
// and replace with the new settings
func (iptables *iptablesClient) deleteAndWriteRules(chain *iptablesChain) error {

	// This chain should already exist
	err := iptables.flushIptablesChain(chain)
	if err != nil {
		return err
	}

	for _, rule := range chain.Rules {
		err := iptables.ensureRule(chain, rule)
		if err != nil {
			return err
		}
	}

	return nil
}

func (iptables *iptablesClient) ensureRule(chain *iptablesChain, rule string) error {
	out, err := iptables.command(iptables.cmd, "-w", "-S", chain.Name).CombinedOutput()
	if err != nil {
		return util.EncodeOutputToError(out, err)
	}

	if strings.Contains(string(out), rule) {
		// The required rule already exist in chain
		return nil
	}

	// TODO: lock on every container but not on chaos-daemon's `/run/xtables.lock`
	out, err = iptables.command(iptables.cmd, strings.Split("-w "+rule, " ")...).CombinedOutput()
	if err != nil {
		return util.EncodeOutputToError(out, err)
	}

	return nil
}

func (iptables *iptablesClient) flushIptablesChain(chain *iptablesChain) error {
	out, err := iptables.command(iptables.cmd, "-w", "-F", chain.Name).CombinedOutput()
	if err != nil {
		return util.EncodeOutputToError(out, err)
	}

	return nil
}
