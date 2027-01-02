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

package remotechaosmonitor

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
	"github.com/chaos-mesh/chaos-mesh/controllers/types"
)

func TestBootstrapPartialAllowlist(t *testing.T) {
	objects := []types.Object{
		{Name: "podchaos", Object: &v1alpha1.PodChaos{}},
		{Name: "networkchaos", Object: &v1alpha1.NetworkChaos{}},
		{Name: "stresschaos", Object: &v1alpha1.StressChaos{}},
	}

	enabledControllers := config.ControllerCfg.EnabledControllers
	t.Cleanup(func() {
		config.ControllerCfg.EnabledControllers = enabledControllers
	})

	for _, tc := range []struct {
		name    string
		enabled []string
	}{
		{name: "disabled first kind", enabled: []string{"networkchaos-remotechaos-monitor"}},
		{name: "disabled middle kind", enabled: []string{"podchaos-remotechaos-monitor", "stresschaos-remotechaos-monitor"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config.ControllerCfg.EnabledControllers = tc.enabled
			registrations := bootstrapRegistrations(t, objects, "allowlist-test-"+uuid.NewString())
			require.Equal(t, len(tc.enabled), registrations,
				"all enabled kinds must register even after a disabled kind")
		})
	}
}
