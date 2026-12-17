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

package ttlcontroller

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-logr/logr"

	"github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/core"
)

type eventCleanup struct {
	core.EventStore
	cleanup func(context.Context, time.Duration) error
}

func (s eventCleanup) DeleteByDuration(ctx context.Context, ttl time.Duration) error {
	return s.cleanup(ctx, ttl)
}

type experimentCleanup struct {
	core.ExperimentStore
	cleanup func(context.Context, time.Duration) error
}

func (s experimentCleanup) DeleteByFinishTime(ctx context.Context, ttl time.Duration) error {
	return s.cleanup(ctx, ttl)
}

type scheduleCleanup struct {
	core.ScheduleStore
	cleanup func(context.Context, time.Duration) error
}

func (s scheduleCleanup) DeleteByFinishTime(ctx context.Context, ttl time.Duration) error {
	return s.cleanup(ctx, ttl)
}

type workflowCleanup struct {
	core.WorkflowStore
	cleanup func(context.Context, time.Duration) error
}

func (s workflowCleanup) DeleteByFinishTime(ctx context.Context, ttl time.Duration) error {
	return s.cleanup(ctx, ttl)
}

func TestRegisterPropagatesCancellationAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type contextKey struct{}
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), contextKey{}, "worker"))
		defer cancel()
		entered := make(chan context.Context, 1)
		release := make(chan struct{})
		calls := 0
		cleanup := func(ctx context.Context, _ time.Duration) error {
			if ctx.Value(contextKey{}) != "worker" {
				t.Error("cleanup lost context value")
			}
			return ctx.Err()
		}
		c := NewController(eventCleanup{cleanup: func(ctx context.Context, _ time.Duration) error {
			calls++
			entered <- ctx
			<-release
			return ctx.Err()
		}}, experimentCleanup{cleanup: cleanup}, scheduleCleanup{cleanup: cleanup}, workflowCleanup{cleanup: cleanup}, &config.TTLConfig{ResyncPeriod: time.Nanosecond}, logr.Discard())
		done := Register(ctx, c)
		received := <-entered
		cancel()
		if !errors.Is(received.Err(), context.Canceled) {
			t.Errorf("running cleanup context error = %v, want cancellation", received.Err())
		}
		select {
		case <-done:
			t.Fatal("controller stopped before cleanup finished")
		default:
		}
		close(release)
		<-done
		if calls != 1 {
			t.Fatalf("cleanup ran %d times after cancellation", calls)
		}
		Register(ctx, c)
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("already canceled controller started cleanup, calls %d", calls)
		}
	})
}
