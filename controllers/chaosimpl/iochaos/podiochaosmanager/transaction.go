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

package podiochaosmanager

import (
	"slices"
	"strings"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func (m *PodIOManager) setRules(spec *v1alpha1.PodIOChaosSpec, records []*v1alpha1.Record) error {
	if spec.VolumeMountPath == "" && m.Action != nil {
		spec.Container = &m.Target.Container
		spec.VolumeMountPath = m.Target.VolumeMountPath
	}
	primary := spec.DefaultTarget()
	primaryRecord := m.Key.String() + "/" + primary.Container
	keepLegacySibling := primary.VolumeMountPath == m.Target.VolumeMountPath && slices.ContainsFunc(records, func(record *v1alpha1.Record) bool {
		return record.Id == primaryRecord && (record.Phase == v1alpha1.Injected || strings.HasPrefix(string(record.Phase), string(v1alpha1.NotInjected)+"/"))
	})
	pending := m.Action
	if pending != nil {
		pending.Target = &m.Target
	}
	rules := spec.Actions[:0]
	for _, rule := range spec.Actions {
		if rule.Source != m.Source || (rule.Target != nil && rule.Target.Canonical() != m.Target) {
			rules = append(rules, rule)
			continue
		}
		if rule.Target == nil && primary != m.Target {
			if keepLegacySibling {
				rule.Target = &primary
				rules = append(rules, rule)
			} else if !m.RecoverLegacy {
				// Persist the recovery phase before removing the only record of the old mount.
				return ErrLegacyTarget
			}
			continue
		}
		if pending != nil {
			rules = append(rules, *pending)
			pending = nil
		}
	}
	if pending != nil {
		rules = append(rules, *pending)
	}
	spec.Actions = rules
	return nil
}
