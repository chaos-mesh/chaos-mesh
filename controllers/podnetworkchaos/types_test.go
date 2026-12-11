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
	"context"
	"testing"

	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/cmd/chaos-controller-manager/provider"
	"github.com/chaos-mesh/chaos-mesh/controllers/test"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
	"github.com/chaos-mesh/chaos-mesh/pkg/testutils"
)

func setHostNetwork(objs []runtime.Object) {
	for _, obj := range objs {
		if pod, ok := obj.(*v1.Pod); ok {
			pod.Spec.HostNetwork = true
		}
	}
}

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

	t.Run("passes protocol and ports to the chain", func(t *testing.T) {
		chain, err := buildIptablesChain(v1alpha1.RawIptables{
			Name:             "OUTPUT/example",
			Direction:        v1alpha1.Output,
			Protocol:         "tcp",
			SourcePorts:      []uint16{12345},
			DestinationPorts: []uint16{8080, 9090},
		})
		if err != nil {
			t.Fatal(err)
		}
		if chain.Protocol != "tcp" || chain.SourcePorts != "12345" || chain.DestinationPorts != "8080,9090" {
			t.Fatalf("got protocol=%q sourcePorts=%q destinationPorts=%q", chain.Protocol, chain.SourcePorts, chain.DestinationPorts)
		}
	})

	t.Run("rejects ports without a protocol", func(t *testing.T) {
		_, err := buildIptablesChain(v1alpha1.RawIptables{
			Direction:        v1alpha1.Output,
			DestinationPorts: []uint16{8080},
		})
		if err == nil {
			t.Fatal("expected an error for ports without a protocol")
		}
	})

	t.Run("rejects a zero port", func(t *testing.T) {
		_, err := buildIptablesChain(v1alpha1.RawIptables{
			Direction:        v1alpha1.Output,
			Protocol:         "tcp",
			DestinationPorts: []uint16{0},
		})
		if err == nil {
			t.Fatal("expected an error for a zero port")
		}
	})

	t.Run("rejects ports with reject behavior", func(t *testing.T) {
		_, err := buildIptablesChain(v1alpha1.RawIptables{
			Direction:         v1alpha1.Output,
			PartitionBehavior: v1alpha1.RejectPartitionBehavior,
			Protocol:          "tcp",
			DestinationPorts:  []uint16{8080},
		})
		if err == nil {
			t.Fatal("expected an error for ports with reject behavior")
		}
	})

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
	defer mock.With("MockChaosDaemonClient", &test.MockChaosDaemonClient{})()
	RegisterTestingT(t)

	testCases := []struct {
		name                     string
		enableHostNetworkTesting bool
		errorEvaluation          func(err string)
	}{
		{
			name:                     "host networking testing disabled (default)",
			enableHostNetworkTesting: false,
			errorEvaluation: func(err string) {
				Expect(err).To(ContainSubstring("It's dangerous to inject network chaos on a pod"))
			},
		},
		{
			name:                     "host networking testing enabled",
			enableHostNetworkTesting: true,
			errorEvaluation: func(err string) {
				Expect(err).To(Equal(""))
			},
		},
	}

	for _, testCase := range testCases {

		objs, _ := testutils.GenerateNPods("p", 1, testutils.PodArg{})

		setHostNetwork(objs)

		chaos := &v1alpha1.PodNetworkChaos{
			Kind:       "PodNetworkChaos",
			APIVersion: "v1",
			Namespace:  metav1.NamespaceDefault,
			Name:       "p0",
			Generation: 1,
			Spec:       v1alpha1.PodNetworkChaosSpec{},
		}
		objs = append(objs, chaos)

		fakeClient := fake.NewClientBuilder().
			WithScheme(provider.NewScheme()).
			WithRuntimeObjects(objs...).
			WithStatusSubresource(&v1alpha1.PodNetworkChaos{}).
			Build()

		recorder := recorder.NewDebugRecorder()
		h := &Reconciler{
			Client:                  fakeClient,
			Recorder:                recorder,
			Log:                     zap.New(zap.UseDevMode(true)),
			AllowHostNetworkTesting: testCase.enableHostNetworkTesting,
		}

		_, err := h.Reconcile(
			context.TODO(),
			ctrl.Request{
				Namespace: metav1.NamespaceDefault,
				Name:      "p0",
			})
		Expect(err).To(BeNil())

		fakeClient.Get(context.Background(), types.NamespacedName{
			Namespace: metav1.NamespaceDefault,
			Name:      "p0",
		}, chaos)

		testCase.errorEvaluation(chaos.Status.FailedMessage)
	}
}

func TestMergenetem(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		spec := v1alpha1.TcParameter{}
		_, err := mergeNetem(spec)
		if err == nil {
			t.Errorf("expect invalid spec failed with message %s but got nil", invalidNetemSpecMsg)
		}
		if err != nil && err.Error() != invalidNetemSpecMsg {
			t.Errorf("expect merge failed with message %s but got %v", invalidNetemSpecMsg, err)
		}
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
