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

package v1alpha1

import (
	"k8s.io/apimachinery/pkg/util/validation/field"

	gw "github.com/chaos-mesh/chaos-mesh/api/genericwebhook"
)

type ScheduleItem struct {
	EmbedChaos `json:",inline"`
	// +optional
	Workflow *WorkflowSpec `json:"workflow,omitempty"`
}

func (in EmbedChaos) Validate(path *field.Path, chaosType string) field.ErrorList {
	var allErrors field.ErrorList
	root, err := in.SpawnNewObject(TemplateType(chaosType))
	if err != nil {
		allErrors = append(allErrors, field.Invalid(path, in, err.Error()))
		return allErrors
	}

	// Validate a physical machine template without assigning an experiment UID.
	if pm, ok := root.(*PhysicalMachineChaos); ok {
		gw.Default(&pm.Spec)
		return gw.Validate(pm)
	}
	gw.Default(root)
	err = in.RestoreChaosSpec(root)
	if err != nil {
		allErrors = append(allErrors, field.Invalid(path, in, err.Error()))
		return allErrors
	}
	return gw.Validate(root)
}

// Each scheduled run must receive its own UID when the child experiment is created.
func (in *EmbedChaos) validateScheduledPhysicalMachine(path *field.Path) field.ErrorList {
	specPath := path.Child("physicalmachineChaos")
	if in == nil || in.PhysicalMachineChaos == nil {
		return field.ErrorList{field.Required(specPath, "physicalmachineChaos is required")}
	}
	if in.PhysicalMachineChaos.UID != nil {
		return field.ErrorList{field.Forbidden(specPath.Child("uid"), "omit uid so each scheduled run gets a new UUID")}
	}
	return in.Validate(path, string(TypePhysicalMachineChaos))
}
