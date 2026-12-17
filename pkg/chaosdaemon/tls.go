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
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/go-logr/logr"

	grpcUtils "github.com/chaos-mesh/chaos-mesh/pkg/grpc"
)

// Re-read the projected Secret at handshake time. A volume update can span
// multiple file reads, so publish only a verified configuration and keep
// the previous one only while its chain is still valid.
func (files tlsConfig) serverConfig(rootLogger logr.Logger) (*tls.Config, error) {
	current, err := files.load()
	if err != nil {
		return nil, err
	}
	logger := slog.New(logr.ToSlogHandler(rootLogger))
	var mu sync.Mutex
	var lastWarning, lastRejection time.Time
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequireAndVerifyClientCert,
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			mu.Lock()
			defer mu.Unlock()
			next, err := files.load()
			if err == nil {
				current = next
			} else if currentErr := verifyServerCertificate(current); currentErr != nil {
				if time.Since(lastRejection) >= time.Minute {
					lastRejection = time.Now()
					logger.Error("Rejecting TLS handshake after reload failed and the previous certificate became invalid",
						"error", err, "previousCertificateError", currentErr)
				}
				return nil, err
			} else if time.Since(lastWarning) >= time.Minute {
				lastWarning = time.Now()
				logger.Warn("Failed to reload TLS configuration, using the previous certificate", "error", err)
			}
			return current, nil
		},
	}, nil
}

func (files tlsConfig) load() (*tls.Config, error) {
	ca, err := os.ReadFile(files.CaCert)
	if err != nil {
		return nil, err
	}
	pair, err := tls.LoadX509KeyPair(files.Cert, files.Key)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	for len(bytes.TrimSpace(ca)) > 0 {
		block, rest := pem.Decode(ca)
		if block == nil || block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("invalid CA bundle in %s", files.CaCert)
		}
		root, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		if !root.IsCA {
			return nil, fmt.Errorf("expected a CA certificate in %s", files.CaCert)
		}
		roots.AddCert(root)
		ca = rest
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{pair},
		ClientCAs:    roots,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	}
	if err := verifyServerCertificate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func verifyServerCertificate(cfg *tls.Config) error {
	pair := cfg.Certificates[0]
	intermediates := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return err
		}
		intermediates.AddCert(cert)
	}
	_, err := pair.Leaf.Verify(x509.VerifyOptions{
		DNSName:       grpcUtils.ChaosDaemonServerName,
		Roots:         cfg.ClientCAs,
		Intermediates: intermediates,
	})
	return err
}
