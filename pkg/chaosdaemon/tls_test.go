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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	grpcUtils "github.com/chaos-mesh/chaos-mesh/pkg/grpc"
)

type tlsTestClient struct {
	*httpChaosRuntimeClientStub
	serial chan int64
}

func (c tlsTestClient) GetPidFromContainerID(ctx context.Context, _ string) (uint32, error) {
	p, _ := peer.FromContext(ctx)
	c.serial <- p.AuthInfo.(credentials.TLSInfo).State.PeerCertificates[0].SerialNumber.Int64()
	return 42, nil
}

var _ = Describe("Daemon mTLS", func() {
	It("reloads projected Secrets on new connections and rejects invalid credentials", func(ctx SpecContext) {
		type identity struct {
			cert *x509.Certificate
			key  *ecdsa.PrivateKey
		}
		issue := func(serial int64, ca *identity, until time.Time) identity {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			Expect(err).NotTo(HaveOccurred())
			tpl := &x509.Certificate{
				SerialNumber:          big.NewInt(serial),
				Subject:               pkix.Name{CommonName: "test"},
				DNSNames:              []string{grpcUtils.ChaosDaemonServerName},
				NotBefore:             time.Now().Add(-time.Hour),
				NotAfter:              until,
				IsCA:                  ca == nil,
				BasicConstraintsValid: true,
			}
			if ca == nil {
				ca = &identity{tpl, key}
			}
			der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
			Expect(err).NotTo(HaveOccurred())
			cert, err := x509.ParseCertificate(der)
			Expect(err).NotTo(HaveOccurred())
			return identity{cert, key}
		}
		dir := GinkgoT().TempDir()
		mount := func(name string, ca, leaf identity) tlsConfig {
			data := GinkgoT().TempDir()
			write := func(file, kind string, der []byte) {
				Expect(os.WriteFile(filepath.Join(data, file), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0600)).To(Succeed())
			}
			write("ca.crt", "CERTIFICATE", ca.cert.Raw)
			write("tls.crt", "CERTIFICATE", leaf.cert.Raw)
			key, err := x509.MarshalECPrivateKey(leaf.key)
			Expect(err).NotTo(HaveOccurred())
			write("tls.key", "EC PRIVATE KEY", key)
			path := filepath.Join(dir, name)
			Expect(os.Symlink(data, path+".next")).To(Succeed())
			Expect(os.Rename(path+".next", path)).To(Succeed())
			return tlsConfig{path + "/ca.crt", path + "/tls.crt", path + "/tls.key"}
		}
		until := time.Now().Add(time.Hour)
		expired := time.Now().Add(-time.Minute)
		ca := issue(1, nil, until)
		other := issue(2, nil, until)
		server := mount("server", ca, issue(10, &ca, until))
		client := mount("client", ca, issue(20, &ca, until))
		runtime := tlsTestClient{&httpChaosRuntimeClientStub{}, make(chan int64, 1)}
		s, err := newGRPCServer(&DaemonServer{crClient: runtime}, prometheus.NewRegistry(), server)
		Expect(err).NotTo(HaveOccurred())
		defer s.Stop()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		go func() { _ = s.Serve(listener) }()
		rpc := func(wantServer, wantClient int64) {
			GinkgoHelper()
			conn, err := grpcUtils.Builder("127.0.0.1", listener.Addr().(*net.TCPAddr).Port).
				TLSFromFile(client.CaCert, client.Cert, client.Key).Build()
			Expect(err).NotTo(HaveOccurred())
			defer conn.Close()
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			var p peer.Peer
			req := &pb.ContainerRequest{Action: &pb.ContainerAction{Action: pb.ContainerAction_GETPID}}
			resp, err := pb.NewChaosDaemonClient(conn).ContainerGetPid(ctx, req, grpc.Peer(&p))
			if wantServer == 0 {
				Expect(err).To(HaveOccurred())
				return
			}
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Pid).To(Equal(uint32(42)))
			Expect(p.AuthInfo.(credentials.TLSInfo).State.PeerCertificates[0].SerialNumber.Int64()).To(Equal(wantServer))
			Expect(runtime.serial).To(Receive(Equal(wantClient)))
		}

		By("checking both peer serials on fresh RPCs after each renewal")
		rpc(10, 20)
		renewed := issue(11, &ca, until)
		mount("server", ca, renewed)
		rpc(11, 20)
		mount("client", ca, issue(21, &ca, until))
		rpc(11, 21)

		By("retaining the last valid server chain across partial or invalid updates")
		mount("server", ca, identity{renewed.cert, ca.key})
		rpc(11, 21)
		mount("server", other, renewed)
		rpc(11, 21)
		mount("server", ca, issue(12, &ca, expired))
		rpc(11, 21)
		Expect(os.Remove(server.Cert)).To(Succeed())
		rpc(11, 21)

		By("rejecting wrong issuers and expired clients")
		mount("client", ca, issue(22, &other, until))
		rpc(0, 0)
		mount("client", ca, issue(23, &ca, expired))
		rpc(0, 0)

		By("replacing the trust bundle together with the server identity")
		mount("server", other, issue(13, &other, until))
		mount("client", other, issue(24, &ca, until))
		rpc(0, 0)
		mount("client", other, issue(25, &other, until))
		rpc(13, 25)
	})
})
