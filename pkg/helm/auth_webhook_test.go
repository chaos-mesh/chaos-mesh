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
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/yaml"
)

var _ = Describe("Auth webhook and controller-manager RBAC rendering", func() {
	useRule := rbacv1.PolicyRule{
		APIGroups: []string{"chaos-mesh.org"},
		Resources: []string{"physicalmachinechaos", "workflownodes"},
		Verbs:     []string{"use"},
	}

	renderTemplates := func(values map[string]any) map[string]string {
		chart, err := loader.Load("../../helm/chaos-mesh")
		Expect(err).NotTo(HaveOccurred())
		renderValues, err := chartutil.ToRenderValues(chart, values, common.ReleaseOptions{Name: "test", Namespace: "chaos-mesh"}, nil)
		Expect(err).NotTo(HaveOccurred())
		rendered, err := engine.Render(chart, renderValues)
		Expect(err).NotTo(HaveOccurred())
		return rendered
	}

	controllerClusterRole := func(values map[string]any) rbacv1.ClusterRole {
		rendered := renderTemplates(values)

		var clusterRole rbacv1.ClusterRole
		for document := range strings.SplitSeq(rendered["chaos-mesh/templates/controller-manager-rbac.yaml"], "---") {
			var role rbacv1.ClusterRole
			Expect(yaml.Unmarshal([]byte(document), &role)).To(Succeed())
			if role.Kind == "ClusterRole" && role.Name == "test-chaos-controller-manager-cluster-level" {
				clusterRole = role
			}
		}
		Expect(clusterRole.Name).NotTo(BeEmpty())
		return clusterRole
	}

	It("limits namespace annotation reads to the injection list", func() {
		role := controllerClusterRole(map[string]any{
			"clusterScoped":     false,
			"controllerManager": map[string]any{"enableFilterNamespace": true},
			"namespaceScope":    map[string]any{"managedNamespaces": []any{"team-a", "team-b"}, "injectionNamespaces": []any{"team-b"}},
		})
		var rules []rbacv1.PolicyRule
		for _, rule := range role.Rules {
			if slices.Contains(rule.Resources, "namespaces") {
				rules = append(rules, rule)
			}
		}
		Expect(rules).To(ConsistOf(rbacv1.PolicyRule{
			APIGroups: []string{""}, Resources: []string{"namespaces"}, ResourceNames: []string{"team-b"}, Verbs: []string{"get"},
		}))
	})

	DescribeTable("grants remote cluster access to namespace-scoped controllers only when enabled",
		func(controllers []any, enabled bool) {
			values := map[string]any{"clusterScoped": false, "dashboard": map[string]any{"securityMode": false}}
			if controllers != nil {
				values["controllerManager"] = map[string]any{"enabledControllers": controllers}
			}
			var rules []rbacv1.PolicyRule
			for _, rule := range controllerClusterRole(values).Rules {
				if slices.Contains(rule.APIGroups, "chaos-mesh.org") {
					rules = append(rules, rule)
				}
			}
			if !enabled {
				Expect(rules).To(BeEmpty())
				return
			}
			Expect(rules).To(ConsistOf(
				rbacv1.PolicyRule{APIGroups: []string{"chaos-mesh.org"}, Resources: []string{"remoteclusters"}, Verbs: []string{"get", "list", "watch", "update"}},
				rbacv1.PolicyRule{APIGroups: []string{"chaos-mesh.org"}, Resources: []string{"remoteclusters/status"}, Verbs: []string{"update"}},
			))
		},
		Entry("default controllers", []any(nil), true),
		Entry("explicitly enabled", []any{"remotecluster"}, true),
		Entry("disabled", []any{"workflow"}, false),
	)

	DescribeTable("grants cluster-wide use permissions to namespace-scoped controller-manager only when securityMode is enabled",
		func(values map[string]any, expectUseRule bool) {
			clusterRole := controllerClusterRole(values)
			if expectUseRule {
				Expect(clusterRole.Rules).To(ContainElement(useRule))
			} else {
				Expect(clusterRole.Rules).NotTo(ContainElement(useRule))
			}
		},
		Entry("clusterScoped=false and securityMode=true", map[string]any{
			"clusterScoped": false,
			"dashboard":     map[string]any{"securityMode": true},
		}, true),
		Entry("clusterScoped=true and securityMode=true", map[string]any{
			"clusterScoped": true,
			"dashboard":     map[string]any{"securityMode": true},
		}, false),
		Entry("clusterScoped=false and securityMode=false", map[string]any{
			"clusterScoped": false,
			"dashboard":     map[string]any{"securityMode": false},
		}, false),
	)

	It("reserves cluster-wide use for the controller-manager among the default service accounts", func() {
		rendered := renderTemplates(nil)
		roles := map[string][]rbacv1.PolicyRule{}
		var bindings []*rbacv1.ClusterRoleBinding
		for _, template := range []string{"controller-manager-rbac", "chaos-dashboard-rbac", "dns-rbac"} {
			for document := range strings.SplitSeq(rendered["chaos-mesh/templates/"+template+".yaml"], "---") {
				obj, _, err := scheme.Codecs.UniversalDeserializer().Decode([]byte(document), nil, nil)
				Expect(err).NotTo(HaveOccurred())
				switch obj := obj.(type) {
				case *rbacv1.ClusterRole:
					roles[obj.Name] = obj.Rules
				case *rbacv1.ClusterRoleBinding:
					bindings = append(bindings, obj)
				}
			}
		}

		for _, account := range []string{"chaos-controller-manager", "chaos-dashboard", "chaos-dns-server"} {
			subject := rbacv1.Subject{Kind: "ServiceAccount", Name: account, Namespace: "chaos-mesh"}
			for _, resource := range useRule.Resources {
				verbs := sets.New[string]()
				for _, binding := range bindings {
					if !slices.Contains(binding.Subjects, subject) {
						continue
					}
					for _, rule := range roles[binding.RoleRef.Name] {
						if sets.New(rule.APIGroups...).HasAny("chaos-mesh.org", "*") && sets.New(rule.Resources...).HasAny(resource, "*") {
							verbs.Insert(rule.Verbs...)
						}
					}
				}
				Expect(verbs.HasAny("use", "*")).To(Equal(account == "chaos-controller-manager"), "%s use %s", account, resource)
			}
		}
	})

	It("registers workflownodes/status in the auth validating webhook", func() {
		rendered := renderTemplates(nil)

		var authWebhook admissionregistrationv1.ValidatingWebhookConfiguration
		for document := range strings.SplitSeq(rendered["chaos-mesh/templates/validating-admission-webhooks.yaml"], "---") {
			var cfg admissionregistrationv1.ValidatingWebhookConfiguration
			Expect(yaml.Unmarshal([]byte(document), &cfg)).To(Succeed())
			if cfg.Kind == "ValidatingWebhookConfiguration" && strings.HasSuffix(cfg.Name, "-auth") {
				authWebhook = cfg
			}
		}
		Expect(authWebhook.Webhooks).To(HaveLen(1))
		Expect(authWebhook.Webhooks[0].Rules).To(HaveLen(1))
		Expect(authWebhook.Webhooks[0].Rules[0].Resources).To(Equal([]string{"*", "workflownodes/status"}))
	})
})
