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

package manager

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/errors"
	"go.uber.org/fx"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
)

type fakeCache struct {
	cache.Cache
	wait func(context.Context) bool
}

func (f *fakeCache) WaitForCacheSync(ctx context.Context) bool {
	return f.wait(ctx)
}

type fakeManager struct {
	ctrl.Manager
	elected chan struct{}
	cache   cache.Cache
	start   func(context.Context) error
}

func (f *fakeManager) Start(ctx context.Context) error { return f.start(ctx) }
func (f *fakeManager) Elected() <-chan struct{}        { return f.elected }
func (f *fakeManager) GetCache() cache.Cache           { return f.cache }

func TestRegisterManagerLifecycleWaitsForReadinessAndShutdown(t *testing.T) {
	elected := make(chan struct{})
	cacheSynced := make(chan struct{})
	releaseStop := make(chan struct{})
	var exited atomic.Bool

	mgr := &fakeManager{
		elected: elected,
		cache: &fakeCache{wait: func(ctx context.Context) bool {
			select {
			case <-cacheSynced:
				return true
			case <-ctx.Done():
				return false
			}
		}},
		start: func(ctx context.Context) error {
			<-ctx.Done()
			<-releaseStop
			exited.Store(true)
			return nil
		},
	}

	app := fx.New(fx.NopLogger, fx.Invoke(func(lc fx.Lifecycle) {
		registerManagerLifecycle(lc, mgr)
	}))

	startDone := make(chan error, 1)
	go func() { startDone <- app.Start(t.Context()) }()

	select {
	case err := <-startDone:
		t.Fatalf("app.Start returned before election and cache sync (err=%v)", err)
	case <-time.After(30 * time.Millisecond):
	}

	close(elected)
	select {
	case err := <-startDone:
		t.Fatalf("app.Start returned before cache sync (err=%v)", err)
	case <-time.After(30 * time.Millisecond):
	}

	close(cacheSynced)
	if err := <-startDone; err != nil {
		t.Fatalf("app.Start unexpected error: %v", err)
	}

	stopDone := make(chan error, 1)
	go func() { stopDone <- app.Stop(t.Context()) }()

	select {
	case err := <-stopDone:
		t.Fatalf("app.Stop returned before mgr.Start exited (err=%v)", err)
	case <-time.After(30 * time.Millisecond):
	}

	close(releaseStop)
	if err := <-stopDone; err != nil {
		t.Fatalf("app.Stop unexpected error: %v", err)
	}
	if !exited.Load() {
		t.Fatal("expected mgr.Start to finish before app.Stop returned")
	}
}

func TestRegisterManagerLifecycleReturnsStartError(t *testing.T) {
	wantErr := errors.New("start boom")
	mgr := &fakeManager{
		elected: make(chan struct{}),
		cache:   &fakeCache{wait: func(context.Context) bool { return true }},
		start:   func(context.Context) error { return wantErr },
	}

	app := fx.New(fx.NopLogger, fx.Invoke(func(lc fx.Lifecycle) {
		registerManagerLifecycle(lc, mgr)
	}))
	if err := app.Start(t.Context()); !errors.Is(err, wantErr) {
		t.Fatalf("app.Start() = %v, want %v", err, wantErr)
	}
}
