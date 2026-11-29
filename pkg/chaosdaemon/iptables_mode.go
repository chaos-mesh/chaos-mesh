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

// Detection algorithm adapted from kubernetes-sigs/iptables-wrappers
// https://github.com/kubernetes-sigs/iptables-wrappers
// Copyright 2023 The Kubernetes Authors — Apache-2.0 License

package chaosdaemon

import (
	"context"
	"regexp"
	"time"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
)

// IPTablesMode is the iptables backend used by chaos-daemon.
type IPTablesMode string

const (
	// IPTablesModeInstalled uses the iptables binaries selected by the image's
	// alternatives system. It is the zero value and is mainly used by tests and
	// callers that do not configure a mode.
	IPTablesModeInstalled IPTablesMode = ""
	// IPTablesModeAuto detects the backend used by the host at startup.
	IPTablesModeAuto IPTablesMode = "auto"
	// IPTablesModeLegacy uses iptables-legacy.
	IPTablesModeLegacy IPTablesMode = "legacy"
	// IPTablesModeNFT uses iptables-nft.
	IPTablesModeNFT IPTablesMode = "nft"
)

// iptablesDetectTimeout bounds the time spent on detecting the host backend.
const iptablesDetectTimeout = 10 * time.Second

// kubeletChainsRegex matches the chains which kubelet creates in the mangle
// table of the iptables backend it uses.
var kubeletChainsRegex = regexp.MustCompile(`(?m)^:(KUBE-IPTABLES-HINT|KUBE-KUBELET-CANARY)`)

// ParseIPTablesMode parses the value of the --iptables-mode flag.
func ParseIPTablesMode(mode string) (IPTablesMode, error) {
	switch m := IPTablesMode(mode); m {
	case IPTablesModeAuto, IPTablesModeLegacy, IPTablesModeNFT:
		return m, nil
	default:
		return "", errors.Errorf("invalid iptables mode %q, must be one of auto, legacy or nft", mode)
	}
}

// iptablesBinary returns the iptables binary for the mode.
func (m IPTablesMode) iptablesBinary() string {
	if m == IPTablesModeLegacy || m == IPTablesModeNFT {
		return "iptables-" + string(m)
	}
	return "iptables"
}

// iptablesSaveBinary returns the iptables-save binary for the mode.
func (m IPTablesMode) iptablesSaveBinary() string {
	if m == IPTablesModeLegacy || m == IPTablesModeNFT {
		return "iptables-" + string(m) + "-save"
	}
	return "iptables-save"
}

// other returns the opposite concrete backend, or IPTablesModeInstalled when
// the mode is not a concrete backend.
func (m IPTablesMode) other() IPTablesMode {
	switch m {
	case IPTablesModeLegacy:
		return IPTablesModeNFT
	case IPTablesModeNFT:
		return IPTablesModeLegacy
	default:
		return IPTablesModeInstalled
	}
}

// commandOutputFunc runs a command and returns its standard output.
type commandOutputFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// hostNetNSCommandOutput runs a command in the network namespace of the host
// PID 1. chaos-daemon runs with hostPID but not necessarily with hostNetwork,
// so its own network namespace may not contain the kubelet chains.
func hostNetNSCommandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	return bpm.DefaultProcessBuilder(name, args...).
		SetNS(1, bpm.NetNS).
		SetContext(ctx).
		Build(ctx).
		Output()
}

// resolveIPTablesMode turns the configured mode into the backend used by
// chaos-daemon. Concrete modes are returned unchanged and auto is detected.
func resolveIPTablesMode(ctx context.Context, configured IPTablesMode, run commandOutputFunc, log logr.Logger) (IPTablesMode, error) {
	switch configured {
	case IPTablesModeInstalled, IPTablesModeLegacy, IPTablesModeNFT:
		return configured, nil
	case IPTablesModeAuto:
		ctx, cancel := context.WithTimeout(ctx, iptablesDetectTimeout)
		defer cancel()

		mode := detectIPTablesMode(ctx, run)
		log.Info("detected iptables backend", "mode", mode)
		return mode, nil
	default:
		return "", errors.Errorf("invalid iptables mode %q", configured)
	}
}

// detectIPTablesMode detects whether the host uses iptables-nft or
// iptables-legacy by looking for the chains created by kubelet. It checks nft
// first, then legacy, and defaults to nft when neither backend has them.
func detectIPTablesMode(ctx context.Context, run commandOutputFunc) IPTablesMode {
	// Passing "-t mangle" is cheap for nft and does not create the table.
	for _, saveCmd := range []string{"iptables-save", "ip6tables-save"} {
		out, err := run(ctx, "xtables-nft-multi", saveCmd, "-t", "mangle")
		if err == nil && kubeletChainsRegex.Match(out) {
			return IPTablesModeNFT
		}
	}

	// Passing "-t mangle" to the legacy backend could make the kernel create
	// the table, so dump all existing tables instead.
	for _, saveCmd := range []string{"iptables-save", "ip6tables-save"} {
		out, err := run(ctx, "xtables-legacy-multi", saveCmd)
		if err == nil && kubeletChainsRegex.Match(out) {
			return IPTablesModeLegacy
		}
	}

	return IPTablesModeNFT
}
