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
	"math"
	"net"
	"strconv"

	"github.com/go-logr/logr"
	lru "github.com/hashicorp/golang-lru/v2"
	"go.uber.org/fx"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	authorizationv1 "k8s.io/client-go/kubernetes/typed/authorization/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
)

var (
	scheme = runtime.NewScheme()
)

func init() {
	_ = clientgoscheme.AddToScheme(scheme)

	_ = v1alpha1.AddToScheme(scheme)
	// +kubebuilder:scaffold:scheme
}

// NewScheme returns the runtime.Scheme used by controller-runtime
func NewScheme() *runtime.Scheme {
	return scheme
}

// NewOption returns the manager.Options for build the controller-runtime Manager
func NewOption(logger logr.Logger, scheme *runtime.Scheme) *ctrl.Options {
	setupLog := logger.WithName("setup")

	leaderElectionNamespace := config.ControllerCfg.Namespace
	if len(leaderElectionNamespace) == 0 {
		leaderElectionNamespace = "default"
	}

	options := ctrl.Options{
		// TODO: accept the schema from parameter instead of using scheme directly
		Scheme: scheme,
		Metrics: metricsserver.Options{
			BindAddress: net.JoinHostPort(config.ControllerCfg.MetricsHost, strconv.Itoa(config.ControllerCfg.MetricsPort)),
		},
		LeaderElection:             config.ControllerCfg.EnableLeaderElection,
		LeaderElectionNamespace:    leaderElectionNamespace,
		LeaderElectionResourceLock: "leases",
		LeaderElectionID:           "chaos-mesh",
		LeaseDuration:              &config.ControllerCfg.LeaderElectLeaseDuration,
		RetryPeriod:                &config.ControllerCfg.LeaderElectRetryPeriod,
		RenewDeadline:              &config.ControllerCfg.LeaderElectRenewDeadline,
		// Don't aggregate events
		EventBroadcaster: record.NewBroadcasterWithCorrelatorOptions(record.CorrelatorOptions{
			MaxEvents:            math.MaxInt32,
			MaxIntervalInSeconds: 1,
		}),
		WebhookServer: webhook.NewServer(webhook.Options{
			Host:    config.ControllerCfg.WebhookHost,
			Port:    config.ControllerCfg.WebhookPort,
			CertDir: config.ControllerCfg.CertsDir,
		}),
	}

	if config.ControllerCfg.ClusterScoped {
		setupLog.Info("Chaos controller manager is running in cluster scoped mode.")
		// will not specific a certain namespace
	} else {
		namespaces := config.ControllerCfg.WatchNamespaces()
		setupLog.Info("Chaos controller manager is running in namespace scoped mode.", "namespaces", namespaces)
		options.Cache.DefaultNamespaces = make(map[string]cache.Config, len(namespaces))
		for _, ns := range namespaces {
			options.Cache.DefaultNamespaces[ns] = cache.Config{}
		}
		if config.ControllerCfg.ManagedNamespaces != nil && config.ControllerCfg.EnableFilterNamespace {
			// Scoped RBAC permits individual namespace reads, not a cluster-wide informer.
			options.Client.Cache = &client.CacheOptions{DisableFor: []client.Object{&corev1.Namespace{}}}
		}
	}

	return &options
}

// NewConfig would fetch the rest.Config from environment. When it failed to fetch config, it would exit the whole application.
func NewConfig() *rest.Config {
	return ctrl.GetConfigOrDie()
}

// NewManager would build the controller-runtime manager with the given parameters.
func NewManager(options *ctrl.Options, cfg *rest.Config) (ctrl.Manager, error) {
	if config.ControllerCfg.QPS > 0 {
		cfg.QPS = config.ControllerCfg.QPS
	}
	if config.ControllerCfg.Burst > 0 {
		cfg.Burst = config.ControllerCfg.Burst
	}

	return ctrl.NewManager(cfg, *options)
}

// NewAuthCli would build the authorizationv1.AuthorizationV1Client with given parameters.
func NewAuthCli(cfg *rest.Config) (*authorizationv1.AuthorizationV1Client, error) {

	if config.ControllerCfg.QPS > 0 {
		cfg.QPS = config.ControllerCfg.QPS
	}
	if config.ControllerCfg.Burst > 0 {
		cfg.Burst = config.ControllerCfg.Burst
	}

	return authorizationv1.NewForConfig(cfg)
}

// NewClient would build the controller-runtime client.Client with given parameters.
func NewClient(mgr ctrl.Manager, scheme *runtime.Scheme) (client.Client, error) {
	// TODO: make this size configurable
	cache, err := lru.New[string, runtime.Object](100)
	if err != nil {
		return nil, err
	}
	return &UpdatedClient{
		client: mgr.GetClient(),
		scheme: scheme,
		cache:  cache,
	}, nil
}

// NoCacheReader provides the uncached reader named no-cache.
type NoCacheReader struct {
	fx.Out

	client.Reader `name:"no-cache"`
}

// NewNoCacheReader builds a client.Reader with no cache.
// TODO: we could return with fx.Annotate instead of struct NoCacheReader and magic name "no-cache"
func NewNoCacheReader(mgr ctrl.Manager) NoCacheReader {
	return NoCacheReader{
		Reader: mgr.GetAPIReader(),
	}
}

// ControlPlaneCacheReader provides the reader named control-plane-cache.
type ControlPlaneCacheReader struct {
	fx.Out

	client.Reader `name:"control-plane-cache"`
	Cache         cache.Cache `name:"control-plane-cache"`
}

type controlPlaneCache struct{ cache.Cache }

// GetCache lets the manager start and sync this cache before leader election.
func (c controlPlaneCache) GetCache() cache.Cache { return c.Cache }

// NewControlPlaneCacheReader builds a cached reader for the control plane namespace.
func NewControlPlaneCacheReader(mgr ctrl.Manager, cfg *rest.Config) (ControlPlaneCacheReader, error) {
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		return ControlPlaneCacheReader{}, err
	}
	mapper, err := apiutil.NewDynamicRESTMapper(cfg, httpClient)
	if err != nil {
		return ControlPlaneCacheReader{}, err
	}

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)

	// Create the cache for the cached read client and registering informers
	cacheReader, err := cache.New(cfg, cache.Options{
		Scheme: scheme,
		Mapper: mapper,
		DefaultNamespaces: map[string]cache.Config{
			config.ControllerCfg.Namespace: {},
		},
	})
	if err != nil {
		return ControlPlaneCacheReader{}, err
	}

	c, err := client.New(cfg, client.Options{Scheme: scheme, Mapper: mapper, Cache: &client.CacheOptions{
		Reader:       cacheReader,
		DisableFor:   nil,
		Unstructured: false,
	}})
	if err != nil {
		return ControlPlaneCacheReader{}, err
	}

	if err := mgr.Add(controlPlaneCache{cacheReader}); err != nil {
		return ControlPlaneCacheReader{}, err
	}

	return ControlPlaneCacheReader{
		Reader: c,
		Cache:  cacheReader,
	}, nil
}

func NewClientSet(config *rest.Config) (*kubernetes.Clientset, error) {
	return kubernetes.NewForConfig(config)
}

// Module would provide objects to fx for dependency injection.
var Module = fx.Provide(
	NewOption,
	NewClient,
	NewClientSet,
	NewManager,
	NewAuthCli,
	NewScheme,
	NewConfig,
	NewNoCacheReader,
	NewControlPlaneCacheReader,
)
