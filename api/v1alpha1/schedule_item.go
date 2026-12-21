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
	"reflect"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation/field"

	gw "github.com/chaos-mesh/chaos-mesh/api/genericwebhook"
)

type ScheduleItem struct {
	EmbedChaos `json:",inline"`
	// +optional
	Workflow *WorkflowSpec `json:"workflow,omitempty"`
}

// Use the serialized field name in errors for both Workflow and Schedule templates.
func embeddedChaosPath(path *field.Path, kind string) *field.Path {
	member, ok := reflect.TypeFor[EmbedChaos]().FieldByName(kind)
	if !ok {
		return path.Child("type")
	}
	name, _, _ := strings.Cut(member.Tag.Get("json"), ",")
	return path.Child(name)
}

func (in EmbedChaos) Validate(path *field.Path, chaosType string) field.ErrorList {
	specPath := embeddedChaosPath(path, chaosType)
	// ScheduleItem checks that the selected spec exists before dereferencing it.
	item := ScheduleItem{EmbedChaos: in}
	child, err := item.SpawnNewObject(ScheduleTemplateType(chaosType))
	if err != nil {
		return field.ErrorList{field.Invalid(specPath, field.OmitValueType{}, err.Error())}
	}

	// Default a copy so validation never writes child defaults into a reusable template.
	root := child.DeepCopyObject()
	if pm, ok := root.(*PhysicalMachineChaos); ok {
		if pm.Spec.UID != nil {
			return field.ErrorList{field.Forbidden(specPath.Child("uid"), "omit uid so each experiment gets a new UUID")}
		}
		pm.Spec.Default(&pm.Spec, nil)
		gw.Default(&pm.Spec)
	} else {
		gw.Default(root)
	}

	errs := gw.Validate(root)
	for _, err := range errs {
		err.Field = specPath.String() + strings.TrimPrefix(err.Field, "Spec")
	}
	return errs
}
