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

package provider

import (
	"testing"

	"github.com/go-logr/logr"
	"go.uber.org/fx"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestNamedReaderProviders(t *testing.T) {
	err := fx.ValidateApp(
		fx.NopLogger,
		fx.Supply(logr.Discard(), &rest.Config{}),
		fx.Provide(
			func() ctrl.Manager { return nil },
			NewNoCacheReader,
			NewControlPlaneCacheReader,
		),
		fx.Invoke(func(_ struct {
			fx.In
			NoCache           client.Reader `name:"no-cache"`
			ControlPlane      client.Reader `name:"control-plane-cache"`
			ControlPlaneCache cache.Cache   `name:"control-plane-cache"`
		}) {
		}),
	)
	if err != nil {
		t.Fatalf("named reader dependencies did not resolve: %v", err)
	}
}
