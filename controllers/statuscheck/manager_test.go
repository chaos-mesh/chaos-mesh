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
	"context"
	"testing"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
)

var (
	key = types.NamespacedName{
		Namespace: "default",
		Name:      "result-cache-test",
	}
	record1 = v1alpha1.StatusCheckRecord{
		StartTime: &metav1.Time{Time: time.Now()},
		Outcome:   v1alpha1.StatusCheckOutcomeFailure,
	}
	record2 = v1alpha1.StatusCheckRecord{
		StartTime: &metav1.Time{Time: time.Now().Add(5 * time.Second)},
		Outcome:   v1alpha1.StatusCheckOutcomeSuccess,
	}
)

func Test_limitRecords(t *testing.T) {
	tests := []struct {
		name    string
		records []v1alpha1.StatusCheckRecord
		limit   uint
		want    []v1alpha1.StatusCheckRecord
	}{
		{"not exceeded", []v1alpha1.StatusCheckRecord{record1}, 2, []v1alpha1.StatusCheckRecord{record1}},
		{"exceeded", []v1alpha1.StatusCheckRecord{record1, record2}, 1, []v1alpha1.StatusCheckRecord{record2}},
		{"empty", []v1alpha1.StatusCheckRecord{}, 1, []v1alpha1.StatusCheckRecord{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			NewWithT(t).Expect(limitRecords(tt.records, tt.limit)).To(Equal(tt.want))
		})
	}
}

func TestResultCacheLifecycle(t *testing.T) {
	g := NewWithT(t)
	cache := &resultCache{results: make(map[types.NamespacedName]Result)}
	cache.init(key, []v1alpha1.StatusCheckRecord{record1}, 1, 2)

	missing, ok := cache.get(types.NamespacedName{Namespace: key.Namespace, Name: "missing"})
	g.Expect(ok).To(BeFalse())
	g.Expect(missing).To(Equal(Result{}))

	cache.append(key, record2)
	got, ok := cache.get(key)
	g.Expect(ok).To(BeTrue())
	g.Expect(got).To(Equal(Result{
		Records:             []v1alpha1.StatusCheckRecord{record1, record2},
		Count:               2,
		recordsHistoryLimit: 2,
		lastOutcome:         v1alpha1.StatusCheckOutcomeSuccess,
		consecutiveCount:    1,
	}))

	cache.delete(key)
	got, ok = cache.get(key)
	g.Expect(ok).To(BeFalse())
	g.Expect(got).To(Equal(Result{}))
}

type noopExecutor struct{}

func (noopExecutor) Do() (bool, string, error) { return true, "", nil }
func (noopExecutor) Type() string              { return "noop" }

func TestManagerShutdownOnContextCancel(t *testing.T) {
	mgr := NewManager(logr.Discard(), recorder.NewDebugRecorder(), func(logr.Logger, v1alpha1.StatusCheck) (Executor, error) {
		return noopExecutor{}, nil
	}).(*manager)
	if !mgr.NeedLeaderElection() {
		t.Fatalf("expected statuscheck manager to require leader election")
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()

	sc := v1alpha1.StatusCheck{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "check-1"},
		Spec:       v1alpha1.StatusCheckSpec{IntervalSeconds: 60, FailureThreshold: 1, SuccessThreshold: 1, RecordsHistoryLimit: 1},
	}
	if err := mgr.Add(sc); err != nil {
		t.Fatalf("Add() unexpected error: %v", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start() unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for statuscheck manager shutdown")
	}

	sc.Name = "check-2"
	if err := mgr.Add(sc); !errors.Is(err, errManagerShutDown) {
		t.Fatalf("Add() after shutdown = %v, want %v", err, errManagerShutDown)
	}
	if _, ok := mgr.Get(sc); ok {
		t.Fatal("expected rejected status check not to be cached after shutdown")
	}
}
