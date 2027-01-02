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
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/pkg/errors"
	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	gw "github.com/chaos-mesh/chaos-mesh/api/genericwebhook"
)

// log is for logging in this package.
var workflowlog = logf.Log.WithName("workflow-resource")

var _ webhook.CustomValidator = &Workflow{}

func (in *Workflow) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	typedObj, ok := obj.(*Workflow)
	if !ok {
		return nil, errors.Errorf("expected type *Workflow, got %T", obj)
	}
	workflowlog.Info("validate create", "name", typedObj.GetName())

	return nil, gw.Aggregate(typedObj.Spec.validate(field.NewPath("spec")))
}

func (spec *WorkflowSpec) validate(path *field.Path) field.ErrorList {
	if spec == nil {
		return field.ErrorList{field.Required(path, "workflow is required")}
	}
	errs := entryMustExists(path.Child("entry"), spec.Entry, spec.Templates)
	return append(errs, validateTemplates(path.Child("templates"), spec.Templates)...)
}

func (in *Workflow) ValidateUpdate(_ context.Context, oldObj runtime.Object, newObj runtime.Object) (admission.Warnings, error) {
	typedOldObj, ok := oldObj.(*Workflow)
	if !ok {
		return nil, errors.Errorf("expected type *Workflow, got %T", oldObj)
	}

	typedNewObj, ok := newObj.(*Workflow)
	if !ok {
		return nil, errors.Errorf("expected type *Workflow, got %T", newObj)
	}

	workflowlog.Info("validate update", "name", typedOldObj.GetName())
	if !reflect.DeepEqual(typedOldObj.Spec, typedNewObj.Spec) {
		return nil, field.Forbidden(field.NewPath("spec"), "Workflow spec is immutable. Create a new Workflow to change it.")
	}
	return nil, nil
}

func (in *Workflow) ValidateDelete(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	typedObj, ok := obj.(*Workflow)
	if !ok {
		return nil, errors.Errorf("expected type *Workflow, got %T", obj)
	}

	workflowlog.Info("validate delete", "name", typedObj.GetName())
	return nil, nil
}

func entryMustExists(path *field.Path, entry string, templates []Template) field.ErrorList {
	var result field.ErrorList
	// name is required
	if len(entry) == 0 {
		result = append(result, field.Required(path, "the entry of workflow is required"))
	}
	founded := false
	for _, item := range templates {
		if item.Name == entry {
			founded = true
			break
		}
	}
	if !founded {
		result = append(result, field.Invalid(path, entry, fmt.Sprintf("can not find a template with name %s", entry)))
	}
	return result
}

func validateTemplates(path *field.Path, templates []Template) field.ErrorList {
	var result field.ErrorList
	if len(templates) == 0 {
		result = append(result, field.Invalid(path, templates, "templates in workflow could not be empty"))
		return result
	}
	var allNames []string
	for _, template := range templates {
		allNames = append(allNames, template.Name)
	}
	result = append(result, namesCouldNotBeDuplicated(path, allNames)...)

	for i, item := range templates {
		itemPath := path.Index(i)
		result = append(result, validateTemplate(itemPath, item, templates)...)
	}
	return result
}

func validateTemplate(path *field.Path, template Template, allTemplates []Template) field.ErrorList {
	var result field.ErrorList
	// name is required
	if len(template.Name) == 0 {
		result = append(result, field.Required(path.Child("name"), "name of template is required"))
	}

	// name must be restricted with DNS-1123
	errs := validation.IsDNS1123Subdomain(template.Name)
	if len(errs) > 0 {
		result = append(result, field.Invalid(path.Child("name"), template.Name, fmt.Sprintf("field name must be DNS-1123 subdomain, %s", errs)))
	}

	if template.Deadline != nil {
		if d, err := time.ParseDuration(*template.Deadline); err != nil {
			result = append(result, field.Invalid(path.Child("deadline"), *template.Deadline, err.Error()))
		} else if d <= 0 {
			result = append(result, field.Invalid(path.Child("deadline"), *template.Deadline, "deadline must be positive"))
		}
	}

	switch templateType := template.Type; {
	case templateType == TypeSuspend:
		if template.Deadline == nil {
			result = append(result, field.Invalid(path.Child("deadline"), template.Deadline, "deadline in template with type Suspend could not be empty"))
		}
		result = append(result, shouldBeNoTask(path, template)...)
		result = append(result, shouldBeNoChildren(path, template)...)
		result = append(result, shouldBeNoConditionalBranches(path, template)...)
		result = append(result, shouldBeNoEmbedChaos(path, template)...)
		result = append(result, shouldBeNoSchedule(path, template)...)
	case templateType == TypeSerial, templateType == TypeParallel:
		for i, item := range template.Children {
			result = append(result, templateMustExists(item, path.Child("children").Index(i), allTemplates)...)
		}
		result = append(result, shouldBeNoTask(path, template)...)
		result = append(result, shouldBeNoConditionalBranches(path, template)...)
		result = append(result, shouldBeNoEmbedChaos(path, template)...)
		result = append(result, shouldBeNoSchedule(path, template)...)
	case templateType == TypeSchedule:
		if template.Schedule == nil {
			result = append(result, field.Required(path.Child("schedule"), "schedule is required"))
		} else {
			s := template.Schedule
			result = append(result, validateSchedule(path.Child("schedule"), s.Schedule, s.Type, ScheduleItem{EmbedChaos: s.EmbedChaos}, false)...)
		}
		result = append(result, shouldBeNoTask(path, template)...)
		result = append(result, shouldBeNoChildren(path, template)...)
		result = append(result, shouldBeNoConditionalBranches(path, template)...)
		result = append(result, shouldBeNoEmbedChaos(path, template)...)
	case templateType == TypeTask:
		if template.Task == nil {
			result = append(result, field.Required(path.Child("task"), "task is required"))
		} else if template.Task.Container == nil {
			result = append(result, field.Required(path.Child("task").Child("container"), "container is required"))
		}
		result = append(result, shouldBeNoChildren(path, template)...)
		result = append(result, shouldBeNoEmbedChaos(path, template)...)
		result = append(result, shouldBeNoSchedule(path, template)...)
	case IsChaosTemplateType(templateType):
		result = append(result, shouldBeNoTask(path, template)...)
		result = append(result, shouldBeNoChildren(path, template)...)
		result = append(result, shouldBeNoConditionalBranches(path, template)...)
		result = append(result, shouldBeNoSchedule(path, template)...)
		result = append(result, validateEmbeddedChaos(path, template)...)
	case templateType == TypeStatusCheck:
		result = append(result, shouldBeNoTask(path, template)...)
		result = append(result, shouldBeNoChildren(path, template)...)
		result = append(result, shouldBeNoConditionalBranches(path, template)...)
		result = append(result, shouldBeNoEmbedChaos(path, template)...)
		result = append(result, shouldBeNoSchedule(path, template)...)
		result = append(result, validateEmbeddedStatusCheck(path, template)...)
	default:
		result = append(result, field.Invalid(path.Child("templateType"), template.Type, fmt.Sprintf("unrecognized template type: %s", template.Type)))
	}

	return result
}

func namesCouldNotBeDuplicated(templatesPath *field.Path, names []string) field.ErrorList {
	nameCounter := make(map[string]int)
	for _, name := range names {
		if count, ok := nameCounter[name]; ok {
			nameCounter[name] = count + 1
		} else {
			nameCounter[name] = 1
		}
	}
	var duplicatedNames []string
	for name, count := range nameCounter {
		if count > 1 {
			duplicatedNames = append(duplicatedNames, name)
		}
	}
	sort.Strings(duplicatedNames)
	if len(duplicatedNames) > 0 {
		return field.ErrorList{
			field.Invalid(templatesPath, "", fmt.Sprintf("template name must be unique, duplicated names: %s", duplicatedNames)),
		}
	}
	return nil
}

func templateMustExists(templateName string, path *field.Path, template []Template) field.ErrorList {
	var result field.ErrorList

	founded := false
	for _, item := range template {
		if item.Name == templateName {
			founded = true
			break
		}
	}

	if !founded {
		err := field.Invalid(path, templateName, fmt.Sprintf("can not find a template with name %s", templateName))
		result = append(result, err)
	}
	return result
}

func validateEmbeddedChaos(path *field.Path, template Template) field.ErrorList {
	if template.EmbedChaos == nil {
		return field.ErrorList{field.Invalid(embeddedChaosPath(path, string(template.Type)), nil, fmt.Sprintf("the value of chaos %s is required", template.Type))}
	}

	spec := reflect.ValueOf(template.EmbedChaos).Elem().FieldByName(string(template.Type))
	if !spec.IsValid() || spec.IsNil() {
		return field.ErrorList{field.Invalid(embeddedChaosPath(path, string(template.Type)), nil, fmt.Sprintf("parse workflow field error: missing chaos spec %s", template.Type))}
	}

	var result field.ErrorList
	if commonSpec, ok := spec.Interface().(ContainsDuration); !ok {
		result = append(result, field.Invalid(path, "", fmt.Sprintf("Chaos: %s does not implement CommonSpec", template.Type)))
	} else {
		duration, err := commonSpec.GetDuration()
		if err != nil {
			result = append(result, field.Invalid(path, "", err.Error()))
		} else if duration != nil {
			result = append(result, field.Invalid(path, duration, "should not define duration in chaos when using Workflow, use Template#Deadline instead."))
		}
	}
	return append(result, template.EmbedChaos.Validate(path, string(template.Type))...)
}

// validateEmbeddedStatusCheck runs the same defaulting and validation the
// StatusCheck webhook applies, so a bad spec is rejected when the Workflow is
// applied instead of when the controller tries to create the StatusCheck.
func validateEmbeddedStatusCheck(path *field.Path, template Template) field.ErrorList {
	specPath := path.Child("statusCheck")
	if template.StatusCheck == nil {
		return field.ErrorList{field.Required(specPath, "the value of statusCheck is required")}
	}

	statusCheck := &StatusCheck{Spec: *template.StatusCheck.DeepCopy()}
	gw.Default(statusCheck)
	errs := gw.Validate(statusCheck)
	for _, err := range errs {
		err.Field = specPath.String() + strings.TrimPrefix(err.Field, "Spec")
	}
	return errs
}

func shouldBeNoTask(path *field.Path, template Template) field.ErrorList {
	if template.Task != nil {
		return field.ErrorList{
			field.Invalid(path, template.Task, "this template should not contain Task"),
		}
	}
	return nil
}

func shouldBeNoChildren(path *field.Path, template Template) field.ErrorList {
	if len(template.Children) > 0 {
		return field.ErrorList{
			field.Invalid(path, template.Children, "this template should not contain Children"),
		}
	}
	return nil
}

func shouldBeNoConditionalBranches(path *field.Path, template Template) field.ErrorList {
	if len(template.ConditionalBranches) > 0 {
		return field.ErrorList{
			field.Invalid(path, template.ConditionalBranches, "this template should not contain ConditionalBranches"),
		}
	}
	return nil
}

func shouldBeNoEmbedChaos(path *field.Path, template Template) field.ErrorList {
	// TODO: we could improve that with code generation in the future
	if template.EmbedChaos != nil {
		return field.ErrorList{
			field.Invalid(path, template.EmbedChaos, "this template should not contain any Chaos"),
		}
	}
	return nil
}

func shouldBeNoSchedule(path *field.Path, template Template) field.ErrorList {
	if template.Schedule != nil {
		return field.ErrorList{
			field.Invalid(path, template.Schedule, "this template should not contain Schedule"),
		}
	}
	return nil
}

var _ webhook.CustomDefaulter = &Workflow{}

func (in *Workflow) Default(ctx context.Context, obj runtime.Object) error {
	// New defaults must not turn metadata-only updates of older Workflows into spec changes.
	if req, err := admission.RequestFromContext(ctx); err == nil && req.Operation == admissionv1.Update {
		return nil
	}
	gw.Default(obj)
	return nil
}
