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
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	appsv1 "k8s.io/api/apps/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

var _ = Describe("Helm namespace scope", func() {
	type object = map[string]any
	const prefix = "chaos-mesh/templates/"

	render := func(values object) (map[string]string, error) {
		chart, err := loader.Load("../../helm/chaos-mesh")
		Expect(err).NotTo(HaveOccurred())
		data, err := chartutil.ToRenderValues(chart, values, common.ReleaseOptions{Name: "mesh", Namespace: "cm"}, nil)
		Expect(err).NotTo(HaveOccurred())
		return engine.Render(chart, data)
	}

	controllerEnv := func(files map[string]string) map[string]string {
		var deployment appsv1.Deployment
		Expect(yaml.Unmarshal([]byte(files[prefix+"controller-manager-deployment.yaml"]), &deployment)).To(Succeed())
		env := map[string]string{}
		for _, v := range deployment.Spec.Template.Spec.Containers[0].Env {
			env[v.Name] = v.Value
		}
		return env
	}

	checkBindings := func(files map[string]string, kind string, namespaces ...string) {
		for _, component := range []string{"controller-manager", "chaos-dashboard", "dns"} {
			var targets []string
			for doc := range strings.SplitSeq(files[prefix+component+"-rbac.yaml"], "---") {
				var binding rbacv1.RoleBinding
				Expect(yaml.Unmarshal([]byte(doc), &binding)).To(Succeed())
				if strings.HasSuffix(binding.RoleRef.Name, "-target-namespace") {
					Expect(binding.Kind).To(Equal(kind), component)
					targets = append(targets, binding.Namespace)
				}
			}
			if kind == "ClusterRoleBinding" {
				Expect(targets).To(HaveLen(1), component)
			} else {
				Expect(targets).To(ConsistOf(namespaces), component)
			}
		}
	}

	It("keeps cluster-wide bindings by default", func() {
		files, err := render(nil)
		Expect(err).NotTo(HaveOccurred())
		env := controllerEnv(files)
		Expect(env).To(HaveKeyWithValue("CLUSTER_SCOPED", "true"))
		Expect(env).NotTo(HaveKey("MANAGED_NAMESPACES"))
		Expect(env).NotTo(HaveKey("INJECTION_NAMESPACES"))
		checkBindings(files, "ClusterRoleBinding")
	})

	It("keeps the legacy single namespace configuration", func() {
		files, err := render(object{
			"clusterScoped":     false,
			"controllerManager": object{"targetNamespace": "legacy"},
		})
		Expect(err).NotTo(HaveOccurred())
		env := controllerEnv(files)
		Expect(env).To(HaveKeyWithValue("TARGET_NAMESPACE", "legacy"))
		Expect(env).NotTo(HaveKey("MANAGED_NAMESPACES"))
		Expect(env).NotTo(HaveKey("INJECTION_NAMESPACES"))
		checkBindings(files, "RoleBinding", "legacy")
	})

	It("preserves an explicit legacy DNS namespace", func() {
		files, err := render(object{
			"clusterScoped":     false,
			"controllerManager": object{"targetNamespace": "legacy"},
			"dnsServer":         object{"targetNamespace": "dns-legacy"},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(files[prefix+"dns-rbac.yaml"]).To(ContainSubstring(`namespace: "dns-legacy"`))
	})

	DescribeTable("binds every managed namespace independently of injection",
		func(injection []any, expected string) {
			scope := object{"managedNamespaces": []any{"team-a", "team-b"}}
			if injection != nil {
				scope["injectionNamespaces"] = injection
			}
			files, err := render(object{
				"clusterScoped":     false,
				"namespaceScope":    scope,
				"controllerManager": object{"targetNamespace": "legacy", "enableFilterNamespace": true},
				"dnsServer":         object{"targetNamespace": "legacy"},
			})
			Expect(err).NotTo(HaveOccurred())
			env := controllerEnv(files)
			Expect(env).To(HaveKeyWithValue("MANAGED_NAMESPACES", "team-a,team-b"))
			Expect(env).To(HaveKeyWithValue("INJECTION_NAMESPACES", expected))
			Expect(env).To(HaveKeyWithValue("ENABLE_FILTER_NAMESPACE", "true"))
			checkBindings(files, "RoleBinding", "team-a", "team-b")
		},
		Entry("defaults to all managed namespaces", []any(nil), "team-a,team-b"),
		Entry("allows an explicit equal list", []any{"team-a", "team-b"}, "team-a,team-b"),
		Entry("allows a subset", []any{"team-b"}, "team-b"),
		Entry("allows no injection", []any{}, ""),
	)

	DescribeTable("rejects invalid namespace scope",
		func(clusterScoped bool, scope object, message string) {
			_, err := render(object{"clusterScoped": clusterScoped, "namespaceScope": scope})
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("cluster-wide mode", true, object{"managedNamespaces": []any{"team-a"}}, "clusterScoped"),
		Entry("invalid namespace", false, object{"managedNamespaces": []any{"team-a,team-b"}}, "namespaceScope.managedNamespaces"),
		Entry("injection outside the managed namespaces", false, object{
			"managedNamespaces": []any{"team-a"}, "injectionNamespaces": []any{"team-a", "team-b"},
		}, "namespaceScope.injectionNamespaces"),
	)
})
