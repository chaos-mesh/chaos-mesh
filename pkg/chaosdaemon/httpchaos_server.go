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
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients"
	crerrors "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/crclients/errors"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/tproxyconfig"
)

const (
	tproxyBin = "/usr/local/bin/tproxy"
	pathEnv   = "PATH"
)

type stdioTransport struct {
	uid    string
	locker *sync.Map
	pipes  bpm.Pipes
}

// exchange keeps the process's stdin and stdout exclusive until the entire
// response has been read, including its body.
func (t *stdioTransport) exchange(req *http.Request) (int, []byte, error) {
	if _, loaded := t.locker.LoadOrStore(t.uid, true); loaded {
		return http.StatusLocked, nil, nil
	}
	defer t.locker.Delete(t.uid)
	if t.pipes.Stdin == nil {
		return 0, nil, errors.New("fail to get stdin of process")
	}
	if t.pipes.Stdout == nil {
		return 0, nil, errors.New("fail to get stdout of process")
	}

	if err := req.Write(t.pipes.Stdin); err != nil {
		return 0, nil, errors.Wrap(err, "write request")
	}
	resp, err := http.ReadResponse(bufio.NewReader(t.pipes.Stdout), req)
	if err != nil {
		return 0, nil, errors.Wrap(err, "read response")
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, errors.Wrap(err, "read response body")
	}
	return resp.StatusCode, body, nil
}

//revive:disable-next-line:var-naming Preserve the generated protobuf RPC contract.
func (s *DaemonServer) ApplyHttpChaos(ctx context.Context, in *pb.ApplyHttpChaosRequest) (*pb.ApplyHttpChaosResponse, error) {
	log := s.getLoggerFromContext(ctx)
	log.Info("applying http chaos")

	manager := s.backgroundProcessManager
	identifier := "tproxy-" + in.ContainerId
	podScoped := in.EnterNS && in.PodUid != ""
	recovering := podScoped && len(in.ProxyPorts) == 0
	if podScoped {
		// PodHttpChaos status can contain stale PIDs or miss the result of a previous
		// RPC. Only reuse the proxy registered for this exact Pod.
		identifier = "tproxy-pod-" + in.PodUid
		if _, busy := s.tproxyLocker.LoadOrStore(identifier, true); busy {
			return &pb.ApplyHttpChaosResponse{StatusCode: http.StatusLocked}, nil
		}
		defer s.tproxyLocker.Delete(identifier)

		proc, ok := manager.GetProcessByIdentifier(identifier)
		if ok {
			in.Instance, in.StartTime, in.InstanceUid = int64(proc.Pair.Pid), proc.Pair.CreateTime, proc.UID
		} else {
			in.InstanceUid = ""
		}
	} else if in.InstanceUid == "" {
		in.InstanceUid, _ = manager.GetUID(bpm.ProcessPair{Pid: int(in.Instance), CreateTime: in.StartTime})
	}

	if _, ok := manager.GetPipes(in.InstanceUid); !ok {
		// Repeated recovery (including after Pod replacement) must never
		// create a proxy in a new network namespace.
		if recovering {
			return &pb.ApplyHttpChaosResponse{StatusCode: http.StatusOK}, nil
		}
		if err := s.createHTTPChaos(ctx, in, identifier); err != nil {
			return nil, errors.Wrap(err, "create http chaos")
		}
	}

	resp, err := s.applyHTTPChaos(ctx, in)
	if err != nil {
		if killError := manager.KillBackgroundProcess(ctx, in.InstanceUid); killError != nil {
			log.Error(killError, "kill tproxy", "uid", in.InstanceUid)
		}
		return nil, errors.Wrap(err, "apply config")
	}
	if recovering && resp.StatusCode == http.StatusOK {
		// The original tproxy has restored the network. Reap its idle
		// controller before allowing another apply for this Pod.
		if err := manager.KillBackgroundProcess(ctx, in.InstanceUid); err != nil {
			return nil, errors.Wrap(err, "stop tproxy")
		}
		return &pb.ApplyHttpChaosResponse{StatusCode: http.StatusOK}, nil
	}
	return resp, nil
}

func (s *DaemonServer) applyHTTPChaos(ctx context.Context, in *pb.ApplyHttpChaosRequest) (*pb.ApplyHttpChaosResponse, error) {
	log := s.getLoggerFromContext(ctx)

	pipes, ok := s.backgroundProcessManager.GetPipes(in.InstanceUid)
	if !ok {
		return nil, errors.Errorf("fail to get process(%s)", in.InstanceUid)
	}

	transport := &stdioTransport{
		uid:    in.InstanceUid,
		locker: s.tproxyLocker,
		pipes:  pipes,
	}

	var rules []tproxyconfig.PodHTTPChaosBaseRule
	err := json.Unmarshal([]byte(in.Rules), &rules)
	if err != nil {
		return nil, errors.Wrap(err, "unmarshal rules")
	}

	log.Info("the length of actions", "length", len(rules))

	httpChaosSpec := tproxyconfig.Config{
		ProxyPorts: in.ProxyPorts,
		Rules:      rules,
	}

	if len(in.Tls) != 0 {
		httpChaosSpec.TLS = new(tproxyconfig.TLSConfig)
		err = json.Unmarshal([]byte(in.Tls), httpChaosSpec.TLS)
		if err != nil {
			return nil, errors.Wrap(err, "unmarshal tls config")
		}
	}

	config, err := json.Marshal(&httpChaosSpec)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPut, "/", bytes.NewReader(config))
	if err != nil {
		return nil, errors.Wrap(err, "create http request")
	}

	statusCode, body, err := transport.exchange(req)
	if err != nil {
		return nil, errors.Wrap(err, "send http request")
	}
	log.Info("http chaos applied")

	return &pb.ApplyHttpChaosResponse{
		Instance:    int64(in.Instance),
		InstanceUid: in.InstanceUid,
		StartTime:   in.StartTime,
		StatusCode:  int32(statusCode),
		Error:       string(body),
	}, nil
}

func (s *DaemonServer) createHTTPChaos(ctx context.Context, in *pb.ApplyHttpChaosRequest, identifier string) error {
	var target httpChaosTarget
	if in.EnterNS {
		var err error
		target, err = s.httpChaosTarget(ctx, in.ContainerId, in.PodUid)
		if err != nil {
			return err
		}
	}
	cmd := target.command(in.EnterNS).SetIdentifier(identifier).SetEnv(pathEnv, os.Getenv(pathEnv)).Build(ctx)
	cmd.Stderr = os.Stderr
	proc, err := s.backgroundProcessManager.StartProcess(ctx, cmd)
	if err != nil {
		return errors.Wrapf(err, "execute command(%s)", cmd)
	}
	if target.alive != nil {
		go s.watchHTTPChaos(proc, target.alive)
	}

	in.Instance = int64(proc.Pair.Pid)
	in.StartTime = proc.Pair.CreateTime
	in.InstanceUid = proc.UID
	return nil
}

type httpChaosTarget struct {
	pid       uint32
	netNSPath string
	// When the sandbox has no private PID namespace, monitor its lifetime explicitly.
	alive func(context.Context) (bool, error)
}

func (t httpChaosTarget) command(enterNS bool) *bpm.CommandBuilder {
	if !enterNS {
		return bpm.DefaultProcessBuilder(tproxyBin, "-i", "-vv")
	}
	// PID namespace teardown sends SIGKILL, bypassing tproxy's cleanup.
	// Keep the mounts and files created by ip netns add private to this
	// proxy. They disappear when the proxy and its children exit.
	const setup = `mkdir -p /run/netns; mount -t tmpfs tmpfs /run/netns; exec "$@"`
	builder := bpm.DefaultProcessBuilder("unshare", "--mount", "--propagation", "private", "--",
		"sh", "-ec", setup, "sh", tproxyBin, "-i", "-vv")
	if t.alive == nil {
		builder.SetNS(t.pid, bpm.PidNS)
	}
	netNSPath := t.netNSPath
	if netNSPath == "" {
		netNSPath = bpm.GetNsPath(t.pid, bpm.NetNS)
	}
	return builder.SetNSPath(netNSPath, bpm.NetNS)
}

func (s *DaemonServer) httpChaosTarget(ctx context.Context, containerID, podUID string) (httpChaosTarget, error) {
	if podUID == "" {
		// Older callers only supplied the application container ID.
		if containerID == "" {
			return httpChaosTarget{}, errors.New("container ID is empty")
		}
		pid, err := s.crClient.GetPidFromContainerID(ctx, containerID)
		return httpChaosTarget{pid: pid}, err
	}

	if containerID != "" {
		if _, err := s.crClient.FormatContainerID(ctx, containerID); err != nil {
			return httpChaosTarget{}, err
		}
	}
	pid, err := s.crClient.GetSandboxPidFromPodUID(ctx, podUID)
	if errors.Is(err, crerrors.ErrNotSupported) {
		return s.httpChaosPinnedTarget(ctx, podUID)
	}
	if err != nil {
		return httpChaosTarget{}, errors.Wrapf(err, "get sandbox PID for pod(%s)", podUID)
	}
	pidNS, err := os.Stat(bpm.GetNsPath(pid, bpm.PidNS))
	if err != nil {
		return httpChaosTarget{}, err
	}
	host, err := os.Stat("/proc/self/ns/pid")
	if err != nil {
		return httpChaosTarget{}, err
	}
	target := httpChaosTarget{pid: pid}
	if os.SameFile(host, pidNS) {
		// hostPID Pods do not tear down a PID namespace. Check the original
		// network namespace as well as the PID in case the PID is recycled.
		path := bpm.GetNsPath(pid, bpm.NetNS)
		netNS, err := os.Stat(path)
		if err != nil {
			return httpChaosTarget{}, err
		}
		target.netNSPath = path
		target.alive = func(context.Context) (bool, error) {
			current, err := os.Stat(path)
			if os.IsNotExist(err) {
				return false, nil
			}
			return os.SameFile(netNS, current), err
		}
	}
	return target, nil
}

// Runtimes such as CRI-O with drop_infra_ctr pin the Pod's network namespace
// without an infra PID. Enter that pinned netns directly and monitor the sandbox ID.
func (s *DaemonServer) httpChaosPinnedTarget(ctx context.Context, podUID string) (httpChaosTarget, error) {
	netNSClient, ok := s.crClient.(crclients.SandboxNetNSClient)
	if !ok {
		return httpChaosTarget{}, crerrors.ErrNotSupported
	}
	idClient, ok := s.crClient.(crclients.SandboxIDClient)
	if !ok {
		return httpChaosTarget{}, crerrors.ErrNotSupported
	}
	id, err := idClient.GetSandboxID(ctx, podUID)
	if err != nil {
		return httpChaosTarget{}, err
	}
	netNSPath, err := netNSClient.GetSandboxNetNSFromPodUID(ctx, podUID)
	if err != nil {
		return httpChaosTarget{}, err
	}
	return httpChaosTarget{
		netNSPath: netNSPath,
		alive: func(ctx context.Context) (bool, error) {
			current, err := idClient.GetSandboxID(ctx, podUID)
			if errors.Is(err, crerrors.ErrSandboxNotFound) {
				return false, nil
			}
			return err == nil && current == id, err
		},
	}, nil
}

func (s *DaemonServer) watchHTTPChaos(proc *bpm.Process, alive func(context.Context) (bool, error)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-proc.Stopped():
			return
		case <-ticker.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		running, err := alive(ctx)
		cancel()
		if err != nil {
			s.rootLogger.Error(err, "check tproxy sandbox", "uid", proc.UID)
			continue
		}
		if running {
			continue
		}
		// CNI may already have removed eth0. On a restore error tproxy can
		// block on stdin during shutdown even after SIGTERM. EOF also tells
		// the interactive server to stop, and is scoped to this process.
		_ = proc.Pipes.Stdin.Close()
		stopCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		err = s.backgroundProcessManager.KillBackgroundProcess(stopCtx, proc.UID)
		stop()
		if err == nil {
			return
		}
		// EOF may have stopped the process before the signal.
		if _, ok := s.backgroundProcessManager.GetPipes(proc.UID); ok {
			s.rootLogger.Error(err, "stop tproxy for deleted sandbox", "uid", proc.UID)
		}
	}
}
