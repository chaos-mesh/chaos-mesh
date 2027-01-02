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

package remotecluster

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
)

func TestNamespaceScopedSecrets(t *testing.T) {
	g := NewWithT(t)
	ctx := t.Context()
	cfg := startTestAPI(t, "../../../helm/chaos-mesh/files/crds/chaos-mesh.org_remoteclusters.yaml")
	scheme := runtime.NewScheme()
	g.Expect(corev1.AddToScheme(scheme)).To(Succeed())
	g.Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	g.Expect(err).NotTo(HaveOccurred())

	previous := config.ControllerCfg
	scoped := *previous
	scoped.ClusterScoped, scoped.Namespace, scoped.TargetNamespace = false, "control", "business"
	config.ControllerCfg = &scoped
	t.Cleanup(func() { config.ControllerCfg = previous })
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme, Metrics: metricsserver.Options{BindAddress: "0"},
		Cache: cache.Options{DefaultNamespaces: map[string]cache.Config{"business": {}}},
	})
	g.Expect(err).NotTo(HaveOccurred())
	control, err := cache.New(cfg, cache.Options{Scheme: scheme, DefaultNamespaces: map[string]cache.Config{"control": {}}})
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(mgr.Add(control)).To(Succeed())

	var token atomic.Value
	r := Reconciler{
		Client: mgr.GetClient(),
		Log:    logr.Discard(),
		registry: registryStub{
			ensure: func(_ context.Context, _ string, config *clientcmdapi.Config) error {
				token.Store(config.AuthInfos["remote"].Token)
				return nil
			},
			stop: func(context.Context, string) error {
				token.Store("stopped")
				return nil
			},
		},
		ensureHelm: func(context.Context, *v1alpha1.RemoteCluster, clientcmd.ClientConfig) (string, error) {
			return "1.0.0", nil
		},
		uninstallHelm: func(_ context.Context, _ *v1alpha1.RemoteCluster, cfg clientcmd.ClientConfig) error {
			raw, err := cfg.RawConfig()
			if err == nil {
				token.Store("uninstalled-" + raw.AuthInfos["remote"].Token)
			}
			return err
		},
	}
	g.Expect(r.setupWithManager(mgr, control)).To(Succeed())
	run, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- mgr.Start(run) }()
	t.Cleanup(func() {
		cancel()
		g.Expect(<-done).To(Succeed())
	})

	credentials := func(token string) []byte {
		data, err := clientcmd.Write(clientcmdapi.Config{
			Clusters:       map[string]*clientcmdapi.Cluster{"remote": {Server: "https://remote.example"}},
			AuthInfos:      map[string]*clientcmdapi.AuthInfo{"remote": {Token: token}},
			Contexts:       map[string]*clientcmdapi.Context{"remote": {Cluster: "remote", AuthInfo: "remote"}},
			CurrentContext: "remote",
		})
		g.Expect(err).NotTo(HaveOccurred())
		return data
	}
	for _, ns := range []string{"control", "business", "other"} {
		g.Expect(admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}})).To(Succeed())
		g.Expect(admin.Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "config", Namespace: ns},
			Data:       map[string][]byte{"kubeconfig": credentials(ns)},
		})).To(Succeed())
	}
	remote := &v1alpha1.RemoteCluster{ObjectMeta: metav1.ObjectMeta{Name: "remote"}}
	remote.Spec.Namespace, remote.Spec.Version = "chaos-mesh", "1.0.0"
	remote.Spec.KubeConfig.SecretRef = v1alpha1.RemoteClusterSecretRef{Namespace: "other", Name: "config", Key: "kubeconfig"}
	g.Expect(admin.Create(ctx, remote)).To(Succeed())
	key := client.ObjectKeyFromObject(remote)
	g.Eventually(func(g Gomega) {
		g.Expect(admin.Get(ctx, key, remote)).To(Succeed())
		g.Expect(remote.Status.Conditions).To(ContainElement(v1alpha1.RemoteClusterCondition{
			Type: v1alpha1.RemoteClusterConditionReady, Status: corev1.ConditionFalse, Reason: "SecretNamespaceNotAllowed",
		}))
	}, 10*time.Second).Should(Succeed())
	g.Expect(remote.Finalizers).To(BeEmpty())

	setNamespace := func(ns string) {
		g.Expect(admin.Get(ctx, key, remote)).To(Succeed())
		remote.Spec.KubeConfig.SecretRef.Namespace = ns
		g.Expect(admin.Update(ctx, remote)).To(Succeed())
	}

	for _, ns := range []string{"business", "control"} {
		setNamespace(ns)
		g.Eventually(func(g Gomega) {
			g.Expect(admin.Get(ctx, key, remote)).To(Succeed())
			g.Expect(remote.Status.ObservedGeneration).To(Equal(remote.Generation))
			g.Expect(token.Load()).To(Equal(ns))
		}, 10*time.Second).Should(Succeed())
		var secret corev1.Secret
		secretKey := client.ObjectKey{Namespace: ns, Name: "config"}
		g.Expect(admin.Get(ctx, secretKey, &secret)).To(Succeed())
		secret.Data["kubeconfig"] = credentials(ns + "-rotated")
		g.Expect(admin.Update(ctx, &secret)).To(Succeed())
		g.Eventually(token.Load, 10*time.Second).Should(Equal(ns + "-rotated"))
	}
	g.Expect(mgr.GetClient().Get(ctx, client.ObjectKey{Namespace: "control", Name: "config"}, &corev1.Secret{})).To(HaveOccurred())
	setNamespace("other")
	g.Eventually(token.Load, 10*time.Second).Should(Equal("stopped"))
	setNamespace("control")
	g.Eventually(func(g Gomega) {
		g.Expect(admin.Get(ctx, key, remote)).To(Succeed())
		g.Expect(remote.Status.ObservedGeneration).To(Equal(remote.Generation))
		g.Expect(token.Load()).To(Equal("control-rotated"))
	}, 10*time.Second).Should(Succeed())
	g.Expect(admin.Delete(ctx, remote)).To(Succeed())
	g.Eventually(func() error { return admin.Get(ctx, key, remote) }, 10*time.Second).Should(Satisfy(apierrors.IsNotFound))
	g.Expect(token.Load()).To(Equal("uninstalled-control-rotated"))
}
