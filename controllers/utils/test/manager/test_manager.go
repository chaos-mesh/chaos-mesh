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

package manager

import (
	"context"
	"fmt"

	"github.com/pkg/errors"
	"go.uber.org/fx"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"

	ccfg "github.com/chaos-mesh/chaos-mesh/controllers/config"
)

func NewTestManager(lc fx.Lifecycle, options *ctrl.Options, cfg *rest.Config) (ctrl.Manager, error) {
	if ccfg.ControllerCfg.QPS > 0 {
		cfg.QPS = ccfg.ControllerCfg.QPS
	}
	if ccfg.ControllerCfg.Burst > 0 {
		cfg.Burst = ccfg.ControllerCfg.Burst
	}

	mgr, err := ctrl.NewManager(cfg, *options)
	if err != nil {
		return nil, err
	}

	registerManagerLifecycle(lc, mgr)
	return mgr, nil
}

func registerManagerLifecycle(lc fx.Lifecycle, mgr ctrl.Manager) {
	ctx, cancelFunc := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	done := make(chan struct{})

	lc.Append(fx.Hook{
		OnStart: func(startCtx context.Context) error {
			fmt.Println("Starting manager")
			go func() {
				defer close(done)
				if err := mgr.Start(ctx); err != nil {
					errCh <- err
				}
			}()

			select {
			case err := <-errCh:
				return err
			case <-mgr.Elected():
			case <-startCtx.Done():
				cancelFunc()
				return startCtx.Err()
			}

			if !mgr.GetCache().WaitForCacheSync(startCtx) {
				cancelFunc()
				select {
				case err := <-errCh:
					return err
				default:
					if err := startCtx.Err(); err != nil {
						return err
					}
					return errors.New("controller manager cache failed to sync")
				}
			}

			select {
			case err := <-errCh:
				return err
			default:
				return nil
			}
		},
		OnStop: func(stopCtx context.Context) error {
			fmt.Println("Stopping manager")
			cancelFunc()
			select {
			case <-done:
				select {
				case err := <-errCh:
					return err
				default:
					return nil
				}
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		},
	})
}
