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

package controller

import (
	"testing"
	"time"

	. "github.com/onsi/gomega"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func makeTestPodKill(creationTime time.Time, duration *string, desiredPhase v1alpha1.DesiredPhase, records []*v1alpha1.Record) v1alpha1.InnerObject {
	return &v1alpha1.PodChaos{
		CreationTimestamp: v1.Time{
			Time: creationTime,
		},
		Spec: v1alpha1.PodChaosSpec{
			Action:   v1alpha1.PodKillAction,
			Duration: duration,
		},
		Status: v1alpha1.PodChaosStatus{
			ChaosStatus: v1alpha1.ChaosStatus{
				Experiment: v1alpha1.ExperimentStatus{
					DesiredPhase: desiredPhase,
					Records:      records,
				},
			},
		},
	}
}

func makeTestNetworkChaos(creationTime time.Time, duration *string, desiredPhase v1alpha1.DesiredPhase, records []*v1alpha1.Record) v1alpha1.InnerObject {
	return &v1alpha1.NetworkChaos{
		CreationTimestamp: v1.Time{
			Time: creationTime,
		},
		Spec: v1alpha1.NetworkChaosSpec{
			Duration: duration,
		},
		Status: v1alpha1.NetworkChaosStatus{
			ChaosStatus: v1alpha1.ChaosStatus{
				Experiment: v1alpha1.ExperimentStatus{
					DesiredPhase: desiredPhase,
					Records:      records,
				},
			},
		},
	}
}

func TestIsChaosFinished(t *testing.T) {
	start := time.Now()
	duration := new("20s")
	before := start.Add(10 * time.Second)
	after := start.Add(30 * time.Second)
	injected := []*v1alpha1.Record{{Phase: v1alpha1.Injected}}
	notInjected := []*v1alpha1.Record{{Phase: v1alpha1.NotInjected}}

	cases := []struct {
		name     string
		chaos    v1alpha1.InnerObject
		now      time.Time
		expected bool
	}{
		{"running", makeTestNetworkChaos(start, duration, v1alpha1.RunningPhase, injected), before, false},
		{"expired but running", makeTestNetworkChaos(start, duration, v1alpha1.RunningPhase, notInjected), after, false},
		{"expired and recovered", makeTestNetworkChaos(start, duration, v1alpha1.StoppedPhase, notInjected), after, true},
		{"running without duration", makeTestNetworkChaos(start, nil, v1alpha1.RunningPhase, injected), after, false},
		{"stopped but not recovered", makeTestNetworkChaos(start, nil, v1alpha1.StoppedPhase, injected), after, false},
		{"pod kill pending", makeTestPodKill(start, duration, v1alpha1.StoppedPhase, notInjected), after, false},
		{"pod kill injected", makeTestPodKill(start, duration, v1alpha1.StoppedPhase, injected), after, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			NewWithT(t).Expect(IsChaosFinished(tc.chaos, tc.now)).To(Equal(tc.expected))
		})
	}
}
