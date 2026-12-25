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

package controller

import (
	"context"

	"github.com/pkg/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/controllers/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/generic/namespace"
)

// CheckInjectionNamespace enforces namespaceScope on targets that bypass selection.
func CheckInjectionNamespace(ctx context.Context, c client.Client, ns string) error {
	cfg := config.ControllerCfg
	if cfg.InjectionNamespaces == nil {
		return nil
	}
	if err := namespace.ValidateInjection(ns, cfg.InjectionNamespaces); err != nil {
		return err
	}
	if cfg.EnableFilterNamespace {
		allowed, err := namespace.IsAllowedNamespaces(ctx, c, ns)
		if err != nil {
			return err
		}
		if !allowed {
			return errors.Errorf("namespace %q is not enabled for injection", ns)
		}
	}
	return nil
}
