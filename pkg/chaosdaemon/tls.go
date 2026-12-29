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
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"sync"

	"github.com/go-logr/logr"

	grpcUtils "github.com/chaos-mesh/chaos-mesh/pkg/grpc"
)

// Re-read the projected Secret at handshake time when files change, publishing
// only a verified configuration and keeping the previous one while still valid.
func (files tlsConfig) serverConfig(rootLogger logr.Logger) (*tls.Config, error) {
	current, stamps, err := files.load()
	if err != nil {
		return nil, err
	}

	var mu sync.Mutex
	var lastErr string
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		ClientAuth: tls.RequireAndVerifyClientCert,
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			mu.Lock()
			defer mu.Unlock()

			if nextStamps, err := files.stat(); err == nil && sameFileStats(stamps, nextStamps) {
				return current, nil
			}
			next, nextStamps, err := files.load()
			if err == nil {
				current = next
				stamps = nextStamps
				lastErr = ""
				return current, nil
			}
			if currentErr := verifyServerCertificate(current); currentErr != nil {
				if msg := err.Error(); msg != lastErr {
					lastErr = msg
					rootLogger.Error(err, "rejecting TLS handshake after reload failed and previous certificate became invalid",
						"previousCertificateError", currentErr)
				}
				return nil, err
			}
			if msg := err.Error(); msg != lastErr {
				lastErr = msg
				rootLogger.Error(err, "failed to reload TLS configuration, using previous certificate")
			}
			return current, nil
		},
	}, nil
}

func (files tlsConfig) stat() ([3]os.FileInfo, error) {
	var infos [3]os.FileInfo
	for i, path := range [3]string{files.CaCert, files.Cert, files.Key} {
		info, err := os.Stat(path)
		if err != nil {
			return infos, err
		}
		infos[i] = info
	}
	return infos, nil
}

func sameFileStats(a, b [3]os.FileInfo) bool {
	for i := range a {
		if !os.SameFile(a[i], b[i]) || !a[i].ModTime().Equal(b[i].ModTime()) || a[i].Size() != b[i].Size() {
			return false
		}
	}
	return true
}

func (files tlsConfig) load() (*tls.Config, [3]os.FileInfo, error) {
	stamps, err := files.stat()
	if err != nil {
		return nil, stamps, err
	}
	ca, err := os.ReadFile(files.CaCert)
	if err != nil {
		return nil, stamps, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, stamps, fmt.Errorf("invalid CA bundle in %s", files.CaCert)
	}
	pair, err := tls.LoadX509KeyPair(files.Cert, files.Key)
	if err != nil {
		return nil, stamps, err
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{pair},
		ClientCAs:    roots,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	}
	if err := verifyServerCertificate(cfg); err != nil {
		return nil, stamps, err
	}
	return cfg, stamps, nil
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
