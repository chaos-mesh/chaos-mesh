// Copyright 2022 Chaos Mesh Authors.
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

package common

import (
	"testing"

	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/event"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func TestStatusRecordEventsChangePredicateEventsChange(t *testing.T) {
	g := NewWithT(t)
	oldObj := &v1alpha1.HTTPChaos{ResourceVersion: "0"}
	oldObj.Status.Experiment.Records = []*v1alpha1.Record{{}}
	newObj := oldObj.DeepCopy()
	newObj.ResourceVersion = "1"
	newObj.Generation++
	newObj.Status.Experiment.Records[0].Events = []v1alpha1.RecordEvent{{
		Type:      v1alpha1.TypeFailed,
		Operation: v1alpha1.Apply,
		Message:   "apply failed",
	}}

	predicate := StatusRecordEventsChangePredicate{}
	g.Expect(predicate.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: newObj})).To(BeFalse())
}

func TestStatusRecordEventsChangePredicatePhaseChange(t *testing.T) {
	g := NewWithT(t)
	oldObj := &v1alpha1.HTTPChaos{ResourceVersion: "0"}
	oldObj.Status.Experiment.DesiredPhase = v1alpha1.RunningPhase
	newObj := oldObj.DeepCopy()
	newObj.ResourceVersion = "1"
	newObj.Generation++
	newObj.Status.Experiment.DesiredPhase = v1alpha1.StoppedPhase

	predicate := StatusRecordEventsChangePredicate{}
	g.Expect(predicate.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: newObj})).To(BeTrue())
}

func TestStatusRecordEventsChangePredicateChildCRDs(t *testing.T) {
	g := NewWithT(t)
	oldObj := &v1alpha1.PodIOChaos{}
	predicate := StatusRecordEventsChangePredicate{}
	g.Expect(predicate.Update(event.UpdateEvent{ObjectOld: oldObj, ObjectNew: oldObj.DeepCopy()})).To(BeFalse())
}
