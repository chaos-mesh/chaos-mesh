// Copyright Chaos Mesh Authors.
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

package statuscheck

import (
	"testing"

	"k8s.io/apimachinery/pkg/types"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func Test_trailingRun(t *testing.T) {
	failure := v1alpha1.StatusCheckRecord{Outcome: v1alpha1.StatusCheckOutcomeFailure}
	success := v1alpha1.StatusCheckRecord{Outcome: v1alpha1.StatusCheckOutcomeSuccess}
	tests := []struct {
		name        string
		records     []v1alpha1.StatusCheckRecord
		wantOutcome v1alpha1.StatusCheckOutcome
		wantCount   int
	}{
		{name: "empty", records: nil, wantOutcome: "", wantCount: 0},
		{name: "single", records: []v1alpha1.StatusCheckRecord{failure}, wantOutcome: v1alpha1.StatusCheckOutcomeFailure, wantCount: 1},
		{name: "broken run", records: []v1alpha1.StatusCheckRecord{failure, success, failure}, wantOutcome: v1alpha1.StatusCheckOutcomeFailure, wantCount: 1},
		{name: "trailing run", records: []v1alpha1.StatusCheckRecord{success, failure, failure}, wantOutcome: v1alpha1.StatusCheckOutcomeFailure, wantCount: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outcome, count := trailingRun(tt.records)
			if outcome != tt.wantOutcome || count != tt.wantCount {
				t.Errorf("trailingRun() = (%v, %v), want (%v, %v)", outcome, count, tt.wantOutcome, tt.wantCount)
			}
		})
	}
}

// The thresholds are counted apart from the retained records, so a
// recordsHistoryLimit below the threshold still lets it be reached.
func Test_thresholdExceededWithShortHistory(t *testing.T) {
	c := &resultCache{results: map[types.NamespacedName]Result{}}
	c.init(key, nil, 0, 1)

	statusCheck := v1alpha1.StatusCheck{Spec: v1alpha1.StatusCheckSpec{FailureThreshold: 3, SuccessThreshold: 2}}
	failure := v1alpha1.StatusCheckRecord{Outcome: v1alpha1.StatusCheckOutcomeFailure}
	success := v1alpha1.StatusCheckRecord{Outcome: v1alpha1.StatusCheckOutcomeSuccess}

	for i, tc := range []struct {
		record      v1alpha1.StatusCheckRecord
		wantFailure bool
		wantSuccess bool
	}{
		{record: success},
		{record: success, wantSuccess: true},
		{record: failure},
		{record: failure},
		{record: failure, wantFailure: true},
	} {
		result := c.append(key, tc.record)
		if len(result.Records) != 1 {
			t.Fatalf("step %d: got %d records, want 1", i, len(result.Records))
		}
		conditions := conditionMap{}
		setFailureThresholdExceedCondition(statusCheck, result, conditions)
		setSuccessThresholdExceedCondition(statusCheck, result, conditions)
		if got := conditions.isFailureThresholdExceed(); got != tc.wantFailure {
			t.Errorf("step %d: failure threshold exceeded = %v, want %v", i, got, tc.wantFailure)
		}
		if got := conditions.isSuccessThresholdExceed(); got != tc.wantSuccess {
			t.Errorf("step %d: success threshold exceeded = %v, want %v", i, got, tc.wantSuccess)
		}
	}
}

func Test_resultCache_initSeedsRun(t *testing.T) {
	c := &resultCache{results: map[types.NamespacedName]Result{}}
	c.init(key, []v1alpha1.StatusCheckRecord{
		{Outcome: v1alpha1.StatusCheckOutcomeSuccess},
		{Outcome: v1alpha1.StatusCheckOutcomeFailure},
		{Outcome: v1alpha1.StatusCheckOutcomeFailure},
	}, 3, 100)

	result := c.append(key, v1alpha1.StatusCheckRecord{Outcome: v1alpha1.StatusCheckOutcomeFailure})
	if !result.thresholdExceeded(v1alpha1.StatusCheckOutcomeFailure, 3) {
		t.Errorf("want the failure run seeded from the records to reach 3, got %d", result.consecutiveCount)
	}
}
