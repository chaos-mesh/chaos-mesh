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

package remotecluster

import (
	"github.com/go-logr/logr"
	"go.uber.org/fx"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
	"github.com/chaos-mesh/chaos-mesh/controllers/multicluster/clusterregistry"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/builder"
)

// Params supplies the two existing caches used for local kubeconfig Secrets.
type Params struct {
	fx.In

	Mgr               ctrl.Manager
	Client            client.Client
	Logger            logr.Logger
	Registry          *clusterregistry.RemoteClusterRegistry
	ControlPlaneCache cache.Cache `name:"control-plane-cache"`
}

func Bootstrap(p Params) error {
	if !config.ShouldSpawnController("remotecluster") {
		return nil
	}

	r := &Reconciler{Client: p.Client, Log: p.Logger.WithName("remotecluster"), registry: p.Registry}
	return r.setupWithManager(p.Mgr, p.ControlPlaneCache)
}

func (r *Reconciler) setupWithManager(mgr ctrl.Manager, controlPlane cache.Cache) error {
	b := builder.Default(mgr).
		For(&v1alpha1.RemoteCluster{}).
		Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(r.requestsForSecret)).
		Named("remotecluster")

	cfg := config.ControllerCfg
	if !cfg.ClusterScoped {
		r.secretReaders = make(map[string]client.Reader)
		for _, ns := range cfg.WatchNamespaces() {
			r.secretReaders[ns] = r.Client
		}
		// Only add a separate Secret watch when the installation is outside the manager cache.
		if cfg.Namespace != "" && r.secretReaders[cfg.Namespace] == nil {
			r.secretReaders[cfg.Namespace] = controlPlane
			b.WatchesRawSource(source.Kind[client.Object](controlPlane, &corev1.Secret{},
				handler.EnqueueRequestsFromMapFunc(r.requestsForSecret)))
		}
	}
	return b.Complete(r)
}
