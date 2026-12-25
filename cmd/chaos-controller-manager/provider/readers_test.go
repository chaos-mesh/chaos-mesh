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

package provider

import (
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	"go.uber.org/fx"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/controllers/config"
)

func TestNamedReaderProviders(t *testing.T) {
	err := fx.ValidateApp(
		fx.NopLogger,
		fx.Supply(logr.Discard(), &rest.Config{}),
		fx.Provide(
			func() ctrl.Manager { return nil },
			NewNoCacheReader,
			NewControlPlaneCacheReader,
		),
		fx.Invoke(func(_ struct {
			fx.In
			NoCache           client.Reader `name:"no-cache"`
			ControlPlane      client.Reader `name:"control-plane-cache"`
			ControlPlaneCache cache.Cache   `name:"control-plane-cache"`
		}) {
		}),
	)
	if err != nil {
		t.Fatalf("named reader dependencies did not resolve: %v", err)
	}
}

func TestWatchNamespaces(t *testing.T) {
	g := NewWithT(t)
	previous := config.ControllerCfg
	cfg := *previous
	config.ControllerCfg = &cfg
	t.Cleanup(func() { config.ControllerCfg = previous })

	cfg.ClusterScoped, cfg.TargetNamespace = true, "legacy"
	g.Expect(NewOption(logr.Discard(), scheme).Cache.DefaultNamespaces).To(BeEmpty())
	cfg.ClusterScoped = false
	g.Expect(NewOption(logr.Discard(), scheme).Cache.DefaultNamespaces).To(Equal(map[string]cache.Config{"legacy": {}}))

	cfg.ManagedNamespaces = []string{"team-a", "team-b"}
	cfg.InjectionNamespaces = []string{"team-b"}
	cfg.EnableFilterNamespace = true
	opts := NewOption(logr.Discard(), scheme)
	g.Expect(opts.Cache.DefaultNamespaces).To(Equal(map[string]cache.Config{"team-a": {}, "team-b": {}}))
	g.Expect(opts.Client.Cache.DisableFor).To(ContainElement(&corev1.Namespace{}))
}
