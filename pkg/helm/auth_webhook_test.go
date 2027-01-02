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
	"os"
	"path/filepath"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/fx"
	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/yaml"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	controllertypes "github.com/chaos-mesh/chaos-mesh/controllers/types"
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

	DescribeTable("grants remote cluster access on the cluster-level role only in namespace-scoped mode",
		func(clusterScoped bool, expectRemoteClusterRules bool) {
			values := map[string]any{"clusterScoped": clusterScoped, "dashboard": map[string]any{"securityMode": false}}
			var rules []rbacv1.PolicyRule
			for _, rule := range controllerClusterRole(values).Rules {
				if slices.Contains(rule.APIGroups, "chaos-mesh.org") {
					rules = append(rules, rule)
				}
			}
			if !expectRemoteClusterRules {
				Expect(rules).To(BeEmpty())
				return
			}
			Expect(rules).To(ConsistOf(
				rbacv1.PolicyRule{APIGroups: []string{"chaos-mesh.org"}, Resources: []string{"remoteclusters"}, Verbs: []string{"get", "list", "watch", "update"}},
				rbacv1.PolicyRule{APIGroups: []string{"chaos-mesh.org"}, Resources: []string{"remoteclusters/status"}, Verbs: []string{"update"}},
			))
		},
		Entry("namespace-scoped", false, true),
		Entry("cluster-scoped", true, false),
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

	It("renders mutating and validating webhooks matching registered webhook kinds and CRD plurals", func() {
		apiScheme := runtime.NewScheme()
		Expect(v1alpha1.AddToScheme(apiScheme)).To(Succeed())

		var registered struct {
			fx.In
			Objs        []controllertypes.Object        `group:"objs"`
			WebhookObjs []controllertypes.WebhookObject `group:"webhookObjs"`
		}
		app := fx.New(
			controllertypes.ChaosObjects,
			controllertypes.WebhookObjects,
			fx.Populate(&registered),
			fx.NopLogger,
		)
		Expect(app.Err()).NotTo(HaveOccurred())

		expectedKinds := sets.New[string]("schedule", "workflow")
		for _, obj := range registered.Objs {
			gvks, _, err := apiScheme.ObjectKinds(obj.Object)
			Expect(err).NotTo(HaveOccurred())
			Expect(gvks).To(HaveLen(1))
			expectedKinds.Insert(strings.ToLower(gvks[0].Kind))
		}
		for _, obj := range registered.WebhookObjs {
			gvks, _, err := apiScheme.ObjectKinds(obj.Object)
			Expect(err).NotTo(HaveOccurred())
			Expect(gvks).To(HaveLen(1))
			expectedKinds.Insert(strings.ToLower(gvks[0].Kind))
		}

		crdPaths, err := filepath.Glob("../../helm/chaos-mesh/crds/*.yaml")
		Expect(err).NotTo(HaveOccurred())
		Expect(crdPaths).NotTo(BeEmpty())

		crdPlurals := map[string]string{}
		for _, path := range crdPaths {
			raw, err := os.ReadFile(path)
			Expect(err).NotTo(HaveOccurred())
			var crd struct {
				Spec struct {
					Names struct {
						Singular string `json:"singular"`
						Plural   string `json:"plural"`
					} `json:"names"`
				} `json:"spec"`
			}
			Expect(yaml.Unmarshal(raw, &crd)).To(Succeed())
			crdPlurals[crd.Spec.Names.Singular] = crd.Spec.Names.Plural
		}

		rendered := renderTemplates(nil)

		var mutatingCfg admissionregistrationv1.MutatingWebhookConfiguration
		Expect(yaml.Unmarshal([]byte(rendered["chaos-mesh/templates/mutating-admission-webhooks.yaml"]), &mutatingCfg)).To(Succeed())
		mutatingKinds := sets.New[string]()
		for _, hook := range mutatingCfg.Webhooks {
			Expect(hook.ClientConfig.Service).NotTo(BeNil())
			Expect(hook.ClientConfig.Service.Path).NotTo(BeNil())
			kind, ok := strings.CutPrefix(*hook.ClientConfig.Service.Path, "/mutate-chaos-mesh-org-v1alpha1-")
			Expect(ok).To(BeTrue(), "unexpected mutating webhook path %q", *hook.ClientConfig.Service.Path)
			mutatingKinds.Insert(kind)
			Expect(hook.Name).To(Equal("m" + kind + ".kb.io"))
			Expect(hook.Rules).To(HaveLen(1))
			Expect(hook.Rules[0].Resources).To(Equal([]string{crdPlurals[kind]}), "mutating webhook resource plural for %s", kind)
		}
		Expect(mutatingKinds).To(Equal(expectedKinds))

		var validatingCfg admissionregistrationv1.ValidatingWebhookConfiguration
		for document := range strings.SplitSeq(rendered["chaos-mesh/templates/validating-admission-webhooks.yaml"], "---") {
			var cfg admissionregistrationv1.ValidatingWebhookConfiguration
			Expect(yaml.Unmarshal([]byte(document), &cfg)).To(Succeed())
			if cfg.Kind == "ValidatingWebhookConfiguration" && !strings.HasSuffix(cfg.Name, "-auth") {
				validatingCfg = cfg
			}
		}
		validatingKinds := sets.New[string]()
		for _, hook := range validatingCfg.Webhooks {
			Expect(hook.ClientConfig.Service).NotTo(BeNil())
			Expect(hook.ClientConfig.Service.Path).NotTo(BeNil())
			kind, ok := strings.CutPrefix(*hook.ClientConfig.Service.Path, "/validate-chaos-mesh-org-v1alpha1-")
			Expect(ok).To(BeTrue(), "unexpected validating webhook path %q", *hook.ClientConfig.Service.Path)
			validatingKinds.Insert(kind)
			Expect(hook.Name).To(Equal("v" + kind + ".kb.io"))
			Expect(hook.Rules).To(HaveLen(1))
			Expect(hook.Rules[0].Resources).To(Equal([]string{crdPlurals[kind]}), "validating webhook resource plural for %s", kind)
		}
		Expect(validatingKinds).To(Equal(expectedKinds))
	})
})
