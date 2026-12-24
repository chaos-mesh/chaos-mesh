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

package config

import (
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/config"
)

func TestValidations(t *testing.T) {
	RegisterFailHandler(Fail)

	RunSpecs(t, "Namespace scoped")
}

var _ = Describe("Namespace-scoped Chaos", func() {
	Context("Namespace-scoped Chaos Configuration Validation", func() {
		It("Validation", func() {
			type TestCase struct {
				name        string
				config      config.ChaosControllerConfig
				expectValid bool
			}

			testCases := []TestCase{
				{
					name: "target namespace should not be empty with namespaced scope",
					config: config.ChaosControllerConfig{
						ClusterScoped:   false,
						TargetNamespace: "",
					},
					expectValid: false,
				},
			}

			for _, testCase := range testCases {
				By(testCase.name)
				err := validate(&testCase.config)
				if testCase.expectValid {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(HaveOccurred())
				}
			}
		})
	})
})

func TestNamespaceScope(t *testing.T) {
	g := NewWithT(t)
	t.Setenv("CLUSTER_SCOPED", "false")
	t.Setenv("TARGET_NAMESPACE", "legacy")
	t.Setenv("MANAGED_NAMESPACES", "team-a,team-b")
	cfg, err := config.EnvironChaosController()
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(validate(&cfg)).To(Succeed())
	g.Expect(cfg.WatchNamespaces()).To(Equal([]string{"team-a", "team-b"}))
	g.Expect(cfg.InjectionNamespaces).To(Equal(cfg.ManagedNamespaces))

	for _, injection := range []string{"team-b", ""} {
		t.Setenv("INJECTION_NAMESPACES", injection)
		cfg, err = config.EnvironChaosController()
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(validate(&cfg)).To(Succeed())
		g.Expect(cfg.InjectionNamespaces).NotTo(BeNil())
		g.Expect(strings.Join(cfg.InjectionNamespaces, ",")).To(Equal(injection))
	}

	cfg.InjectionNamespaces = []string{"outside"}
	g.Expect(validate(&cfg)).To(HaveOccurred())
	cfg.InjectionNamespaces = nil
	cfg.ClusterScoped = true
	g.Expect(validate(&cfg)).To(HaveOccurred())
	cfg.ClusterScoped = false
	for _, managed := range [][]string{{}, {"team-a", ""}, {"team-a", "team-a"}, {"Team-A"}} {
		cfg.ManagedNamespaces = managed
		g.Expect(validate(&cfg)).To(HaveOccurred())
	}
}
