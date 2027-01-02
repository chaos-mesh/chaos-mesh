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

package podnetworkchaos

import (
	"testing"

	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/cmd/chaos-controller-manager/provider"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func TestBuildIptablesChain(t *testing.T) {
	tests := []struct {
		name           string
		behavior       v1alpha1.NetworkChaosPartitionBehavior
		ipVersion      v1alpha1.IPVersion
		wantIPVersion  pb.IpVersion
		target         string
		protocol       string
		fallbackTarget string
	}{
		{
			name:   "defaults to drop",
			target: "DROP",
		},
		{
			name:     "explicitly drops",
			behavior: v1alpha1.DropPartitionBehavior,
			target:   "DROP",
		},
		{
			name:           "rejects TCP with a reset",
			behavior:       v1alpha1.RejectPartitionBehavior,
			target:         "REJECT --reject-with tcp-reset",
			protocol:       "tcp",
			fallbackTarget: "REJECT",
		},
		{
			name:           "rejects IPv6 traffic",
			behavior:       v1alpha1.RejectPartitionBehavior,
			ipVersion:      v1alpha1.IPv6,
			wantIPVersion:  pb.IpVersion_IPv6,
			target:         "REJECT --reject-with tcp-reset",
			protocol:       "tcp",
			fallbackTarget: "REJECT",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chain, err := buildIptablesChain(v1alpha1.RawIptables{
				Name:              "OUTPUT/example",
				Direction:         v1alpha1.Output,
				PartitionBehavior: tt.behavior,
				IPVersion:         tt.ipVersion,
			})
			if err != nil {
				t.Fatal(err)
			}
			if chain.IpVersion != tt.wantIPVersion {
				t.Fatalf("IP version = %v, want %v", chain.IpVersion, tt.wantIPVersion)
			}
			if chain.Target != tt.target || chain.Protocol != tt.protocol || chain.FallbackTarget != tt.fallbackTarget {
				t.Fatalf(
					"got target=%q protocol=%q fallback target=%q, want target=%q protocol=%q fallback target=%q",
					chain.Target,
					chain.Protocol,
					chain.FallbackTarget,
					tt.target,
					tt.protocol,
					tt.fallbackTarget,
				)
			}
		})
	}

	t.Run("rejects an unknown direction", func(t *testing.T) {
		_, err := buildIptablesChain(v1alpha1.RawIptables{Direction: "sideways"})
		if err == nil {
			t.Fatal("expected an error for an unknown direction")
		}
	})

	t.Run("rejects an unknown partition behavior", func(t *testing.T) {
		_, err := buildIptablesChain(v1alpha1.RawIptables{
			Direction:         v1alpha1.Output,
			PartitionBehavior: "unknown",
		})
		if err == nil {
			t.Fatal("expected an error for an unknown partition behavior")
		}
	})

	t.Run("rejects an unknown IP version", func(t *testing.T) {
		_, err := buildIptablesChain(v1alpha1.RawIptables{
			Direction: v1alpha1.Output,
			IPVersion: "IPv6",
		})
		if err == nil {
			t.Fatal("expected an error for an unknown IP version")
		}
	})
}

func TestHostNetworkOption(t *testing.T) {
	pod := &v1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceDefault, Name: "p0"},
		Spec:       v1.PodSpec{HostNetwork: true},
		Status:     v1.PodStatus{ContainerStatuses: []v1.ContainerStatus{{ContainerID: "containerd://p0"}}},
	}
	req := ctrl.Request{Namespace: pod.Namespace, Name: pod.Name}
	activeSpec := v1alpha1.PodNetworkChaosSpec{
		Iptables: []v1alpha1.RawIptables{{Name: "OUTPUT/test", Direction: v1alpha1.Output}},
	}

	for _, tt := range []struct {
		name        string
		allow       bool
		spec        v1alpha1.PodNetworkChaosSpec
		status      v1alpha1.PodNetworkChaosStatus
		generation  int64
		reconciles  int
		wantMessage types.GomegaMatcher
		wantCalls   []string
	}{
		{
			name:        "disabled with rules",
			allow:       false,
			spec:        activeSpec,
			generation:  1,
			wantMessage: ContainSubstring("It's dangerous to inject network chaos on a pod"),
		},
		{
			name:        "disabled with empty rules clears prior failure without calling daemon",
			allow:       false,
			status:      v1alpha1.PodNetworkChaosStatus{ObservedGeneration: 1, FailedMessage: "It's dangerous to inject network chaos on a pod(default/p0) with `hostNetwork`"},
			generation:  2,
			wantMessage: BeEmpty(),
		},
		{
			name:        "disabled with empty rules before first reconcile succeeds without calling daemon",
			allow:       false,
			generation:  2,
			wantMessage: BeEmpty(),
		},
		{
			name:        "disabled with empty rules after prior successful apply retains failure across reconciles",
			allow:       false,
			status:      v1alpha1.PodNetworkChaosStatus{ObservedGeneration: 1},
			generation:  2,
			reconciles:  2,
			wantMessage: ContainSubstring("cannot recover network chaos on a pod"),
		},
		{
			name:        "enabled with rules",
			allow:       true,
			spec:        activeSpec,
			generation:  1,
			wantMessage: BeEmpty(),
			wantCalls:   []string{"ipsets", "iptables", "tc"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			daemon := &recordingNetworkClient{}
			defer mock.With("MockChaosDaemonClient", daemon)()
			chaos := &v1alpha1.PodNetworkChaos{
				ObjectMeta: metav1.ObjectMeta{Namespace: pod.Namespace, Name: pod.Name, Generation: tt.generation},
				Spec:       tt.spec,
				Status:     tt.status,
			}
			fakeClient := fake.NewClientBuilder().
				WithScheme(provider.NewScheme()).
				WithObjects(pod, chaos).
				WithStatusSubresource(chaos).
				Build()
			r := &Reconciler{
				Client:                  fakeClient,
				Recorder:                recorder.NewDebugRecorder(),
				Log:                     zap.New(zap.UseDevMode(true)),
				AllowHostNetworkTesting: tt.allow,
			}

			runs := max(tt.reconciles, 1)
			for range runs {
				_, err := r.Reconcile(t.Context(), req)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(fakeClient.Get(t.Context(), req.NamespacedName, chaos)).To(Succeed())
				g.Expect(chaos.Status.ObservedGeneration).To(Equal(tt.generation))
				g.Expect(chaos.Status.FailedMessage).To(tt.wantMessage)
			}
			if len(tt.wantCalls) == 0 {
				g.Expect(daemon.calls).To(BeEmpty())
			} else {
				g.Expect(daemon.calls).To(Equal(tt.wantCalls))
			}
		})
	}
}

func TestMergenetem(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		_, err := mergeNetem(v1alpha1.TcParameter{})
		NewWithT(t).Expect(err).To(HaveOccurred())
	})

	t.Run("delay loss rate", func(t *testing.T) {
		g := NewGomegaWithT(t)

		spec := v1alpha1.TcParameter{
			Delay: &v1alpha1.DelaySpec{
				Latency:     "1s",
				Correlation: "25",
				Jitter:      "100ms",
			},
			Loss: &v1alpha1.LossSpec{
				Loss:        "25",
				Correlation: "25",
			},
			Rate: &v1alpha1.RateSpec{
				Rate: "25mbps",
			},
		}
		m, err := mergeNetem(spec)
		g.Expect(err).ShouldNot(HaveOccurred())
		em := &pb.Netem{
			Time:      "1s",
			Jitter:    "100ms",
			DelayCorr: 25,
			Loss:      25,
			LossCorr:  25,
			Rate:      "25mbps",
		}
		g.Expect(m).Should(Equal(em))

		// Latency should have units in duration
		spec = v1alpha1.TcParameter{
			Delay: &v1alpha1.DelaySpec{
				Latency: "1000",
			},
		}
		_, err = mergeNetem(spec)
		g.Expect(err).Should(HaveOccurred())

		// Jitter should have units in duration
		spec = v1alpha1.TcParameter{
			Delay: &v1alpha1.DelaySpec{
				Latency: "1s",
				Jitter:  "100",
			},
		}
		_, err = mergeNetem(spec)
		g.Expect(err).Should(HaveOccurred())
	})
}
