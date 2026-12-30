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
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/golang/protobuf/ptypes/empty"
	"github.com/pkg/errors"

	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
)

const (
	// DNSServerConfFile is the default config file for DNS server
	DNSServerConfFile = "/etc/resolv.conf"
)

var ErrInvalidDNSServer = errors.New("invalid DNS server address")

func (s *DaemonServer) SetDNSServer(ctx context.Context,
	req *pb.SetDNSServerRequest) (*empty.Empty, error) {
	log := s.getLoggerFromContext(ctx)

	log.Info("SetDNSServer", "request", req)
	pid, err := s.crClient.GetPidFromContainerID(ctx, req.ContainerId)
	if err != nil {
		if !req.Enable && isContainerGone(err) {
			log.Info("skipping DNS recovery for stopped or missing container", "containerID", req.ContainerId)
			return &empty.Empty{}, nil
		}
		log.Error(err, "GetPidFromContainerID")
		return nil, err
	}

	if req.Enable && net.ParseIP(req.DnsServer) == nil {
		return nil, ErrInvalidDNSServer
	}

	root, err := s.openContainerRoot(pid, req.EnterNS)
	if err != nil {
		log.Error(err, "open container root")
		return nil, errors.Wrap(err, "open container root")
	}
	defer root.Close()

	backupPath := DNSServerConfFile + ".chaos.bak"

	if req.Enable {
		// set dns server to the chaos dns server's address
		content, err := root.ReadFile(DNSServerConfFile)
		if err != nil {
			log.Error(err, "read resolv.conf error")
			return nil, errors.Wrap(err, "read resolv.conf error")
		}

		// backup the /etc/resolv.conf without overwriting an existing backup
		if err := root.WriteFileExclusive(backupPath, content, 0o644); err != nil {
			if !errors.Is(err, os.ErrExist) {
				log.Error(err, "backup resolv.conf error")
				return nil, errors.Wrap(err, "backup resolv.conf error")
			}
		} else {
			log.Info("backup resolv.conf successfully", "path", backupPath)
		}

		// Replace existing nameserver lines with the chaos DNS server, or prepend one if none exist.
		// Write in place rather than renaming over /etc/resolv.conf, which is commonly a bind mount (EBUSY).
		lines := strings.Split(string(content), "\n")
		nameserverLine := fmt.Sprintf("nameserver %s", req.DnsServer)
		newLines := make([]string, 0, len(lines)+1)
		replaced := false

		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			fields := strings.Fields(trimmed)
			if len(fields) > 0 && fields[0] == "nameserver" {
				newLines = append(newLines, nameserverLine)
				replaced = true
			} else {
				newLines = append(newLines, line)
			}
		}
		if !replaced {
			newLines = append([]string{nameserverLine}, newLines...)
		}

		newContent := strings.Join(newLines, "\n")
		if err := root.WriteFile(DNSServerConfFile, []byte(newContent), 0o644); err != nil {
			log.Error(err, "write resolv.conf error")
			return nil, errors.Wrap(err, "write resolv.conf error")
		}
		log.Info("write resolv.conf successfully", "path", DNSServerConfFile)
	} else {
		// recover the dns server's address
		content, err := root.ReadFile(backupPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return &empty.Empty{}, nil
			}
			log.Error(err, "read backup resolv.conf error")
			return nil, errors.Wrap(err, "read backup resolv.conf error")
		}
		if err := root.WriteFile(DNSServerConfFile, content, 0o644); err != nil {
			log.Error(err, "restore resolv.conf error")
			return nil, errors.Wrap(err, "restore resolv.conf error")
		}
		if err := root.Remove(backupPath); err != nil {
			log.Error(err, "remove backup resolv.conf error", "path", backupPath)
		}
		log.Info("restore resolv.conf successfully", "path", DNSServerConfFile)
	}

	return &empty.Empty{}, nil
}
