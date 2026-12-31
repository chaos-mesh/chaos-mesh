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

	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation/field"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// log is for logging in this package.
var schedulelog = logf.Log.WithName("schedule-resource")

var _ webhook.CustomDefaulter = &Schedule{}

// Default implements webhook.Defaulter so a webhook will be registered for the type
func (*Schedule) Default(_ context.Context, obj runtime.Object) error {
	schedule, ok := obj.(*Schedule)
	if !ok {
		return errors.Errorf("expected type *Schedule, got %T", obj)
	}
	schedulelog.Info("default", "name", schedule.Name)
	schedule.Spec.ConcurrencyPolicy.Default()
	return nil
}

func (in *ConcurrencyPolicy) Default() {
	if *in == "" {
		*in = ForbidConcurrent
	}
}

var _ webhook.CustomValidator = &Schedule{}

// ValidateCreate implements webhook.Validator so a webhook will be registered for the type
func (in *Schedule) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	schedule, ok := obj.(*Schedule)
	if !ok {
		return nil, errors.Errorf("expected type *Schedule, got %T", obj)
	}

	schedulelog.Info("validate create", "name", schedule.Name)

	return in.Validate(schedule)
}

// ValidateUpdate implements webhook.Validator so a webhook will be registered for the type
func (in *Schedule) ValidateUpdate(_ context.Context, oldObj, newObj runtime.Object) (admission.Warnings, error) {
	newSchedule, ok := newObj.(*Schedule)
	if !ok {
		return nil, errors.Errorf("expected type *Schedule, got %T", newObj)
	}

	schedulelog.Info("validate update", "name", newSchedule.Name)

	// Existing schedules must still accept status and metadata updates when
	// a nested template no longer passes admission.
	if oldSchedule, ok := oldObj.(*Schedule); ok && reflect.DeepEqual(oldSchedule.Spec, newSchedule.Spec) {
		return nil, nil
	}
	return in.Validate(newSchedule)
}

// ValidateDelete implements webhook.Validator so a webhook will be registered for the type
func (in *Schedule) ValidateDelete(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	schedule, ok := obj.(*Schedule)
	if !ok {
		return nil, errors.Errorf("expected type *Schedule, got %T", obj)
	}

	schedulelog.Info("validate delete", "name", schedule.Name)

	return nil, nil
}

// Validate validates chaos object
func (in *Schedule) Validate(obj *Schedule) ([]string, error) {
	allErrs := in.Spec.Validate(&obj.Spec)

	if len(allErrs) > 0 {
		return nil, errors.New(allErrs.ToAggregate().Error())
	}

	return nil, nil
}

func (in *ScheduleSpec) Validate(spec *ScheduleSpec) field.ErrorList {
	return validateSchedule(field.NewPath("spec"), spec.Schedule, spec.Type, spec.ScheduleItem, true)
}

func validateSchedule(path *field.Path, cron string, kind ScheduleTemplateType, item ScheduleItem, allowWorkflow bool) field.ErrorList {
	var errs field.ErrorList
	if _, err := StandardCronParser.Parse(cron); err != nil {
		errs = append(errs, field.Invalid(path.Child("schedule"), cron, fmt.Sprintf("parse schedule field error: %s", err)))
	}

	if kind == ScheduleTypeWorkflow {
		if !allowWorkflow {
			return append(errs, field.Invalid(path.Child("type"), kind, "Workflow cannot be scheduled inside a Workflow"))
		}
		return append(errs, item.Workflow.validate(path.Child("workflow"))...)
	}
	return append(errs, item.EmbedChaos.Validate(path, string(kind))...)
}
