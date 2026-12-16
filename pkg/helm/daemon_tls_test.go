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

package helm

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"reflect"
	"strings"
	"text/template"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	"sigs.k8s.io/yaml"
)

var _ = Describe("Daemon certificate management", func() {
	type object = map[string]any
	const server = "chaos-mesh-daemon-certs"
	const client = "chaos-mesh-daemon-client-certs"
	type result struct {
		template   string
		controller string
		secrets    map[string]object
	}
	render := func(existing map[string]object, values object) result {
		chart, err := loader.Load("../../helm/chaos-mesh")
		Expect(err).NotTo(HaveOccurred())
		release := common.ReleaseOptions{Name: "mesh", Namespace: "cm", IsInstall: existing == nil, IsUpgrade: existing != nil, Revision: 1}
		if existing != nil {
			release.Revision = 2
		}
		data, err := chartutil.ToRenderValues(chart, values, release, nil)
		Expect(err).NotTo(HaveOccurred())
		e := engine.Engine{CustomTemplateFuncs: template.FuncMap{"lookup": func(version, kind, ns, name string) (object, error) {
			if kind == "Secret" {
				Expect(ns).To(Equal("cm"))
				return existing[name], nil
			}
			return object{"apiVersion": version, "kind": kind + "List", "items": []object{}}, nil
		}}}
		files, err := e.Render(chart, data)
		Expect(err).NotTo(HaveOccurred())
		const prefix = "chaos-mesh/templates/"
		var ds object
		Expect(yaml.Unmarshal([]byte(files[prefix+"chaos-daemon-daemonset.yaml"]), &ds)).To(Succeed())
		template, err := yaml.Marshal(ds["spec"].(object)["template"])
		Expect(err).NotTo(HaveOccurred())
		r := result{string(template), files[prefix+"controller-manager-deployment.yaml"], map[string]object{}}
		for _, doc := range strings.Split(files[prefix+"secrets-configuration.yaml"], "\n---") {
			var secret object
			Expect(yaml.Unmarshal([]byte(doc), &secret)).To(Succeed())
			if secret != nil {
				r.secrets[secret["metadata"].(object)["name"].(string)] = secret
			}
		}
		return r
	}
	verify := func(r result) {
		decode := func(name, key string) []byte {
			b, err := base64.StdEncoding.DecodeString(r.secrets[name]["data"].(object)[key].(string))
			Expect(err).NotTo(HaveOccurred())
			return b
		}
		for _, name := range []string{server, client} {
			peer, usage, dns := client, x509.ExtKeyUsageServerAuth, "chaos-daemon.chaos-mesh.org"
			if name == client {
				peer, usage, dns = server, x509.ExtKeyUsageClientAuth, ""
			}
			pool := x509.NewCertPool()
			Expect(pool.AppendCertsFromPEM(decode(peer, "ca.crt"))).To(BeTrue())
			pair, err := tls.X509KeyPair(decode(name, "tls.crt"), decode(name, "tls.key"))
			Expect(err).NotTo(HaveOccurred())
			_, err = pair.Leaf.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{usage}, DNSName: dns})
			Expect(err).NotTo(HaveOccurred())
		}
	}
	It("preserves both credentials on upgrades and rolls only for daemon changes", func() {
		first := render(nil, object{})
		verify(first)
		for _, v := range []object{{}, {"dashboard": object{"replicaCount": 2}}} {
			next := render(first.secrets, v)
			Expect(next.template).To(Equal(first.template))
			for _, name := range []string{server, client} {
				Expect(reflect.DeepEqual(first.secrets[name]["data"], next.secrets[name]["data"])).To(BeTrue(), name)
			}
		}
		changed := render(first.secrets, object{"chaosDaemon": object{"image": object{"tag": "next"}}})
		Expect(changed.template).To(And(Not(Equal(first.template)), ContainSubstring("chaos-daemon:next")))
	})
	It("mounts external Secrets without issuing daemon credentials offline", func() {
		values := object{"chaosDaemon": object{"mtls": object{
			"existingServerSecret": "external-server",
			"existingClientSecret": "external-client",
		}}}
		first := render(nil, values)
		Expect(first.template).To(ContainSubstring("secretName: external-server"))
		Expect(first.controller).To(ContainSubstring("secretName: external-client"))
		Expect(first.secrets[server]).To(BeNil())
		Expect(first.secrets[client]).To(BeNil())
		Expect(render(nil, values).template).To(Equal(first.template))
	})

	It("reissues the pair together for legacy, missing or inconsistent Secrets", func() {
		first := render(nil, object{})
		for _, damage := range []func(map[string]object){
			func(s map[string]object) { delete(s[server]["metadata"].(object), "annotations") },
			func(s map[string]object) { delete(s, server) },
			func(s map[string]object) {
				s[client]["data"].(object)["tls.key"] = s[server]["data"].(object)["tls.key"]
			},
		} {
			old := first.secrets[client]["data"].(object)["ca.crt"]
			damage(first.secrets)
			next := render(first.secrets, object{})
			verify(next)
			Expect(next.secrets[client]["data"].(object)["ca.crt"]).NotTo(Equal(old))
			first = next
		}
	})
})
