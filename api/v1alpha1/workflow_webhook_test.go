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
	"fmt"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func Test_entryMustExists(t *testing.T) {
	entryPath := field.NewPath("spec", "entry")

	type args struct {
		path      *field.Path
		entry     string
		templates []Template
	}
	tests := []struct {
		name string
		args args
		want field.ErrorList
	}{
		{
			name: "entry is empty",
			args: args{
				path:      entryPath,
				entry:     "",
				templates: nil,
			},
			want: field.ErrorList{
				field.Required(entryPath, "the entry of workflow is required"),
				field.Invalid(entryPath, "", fmt.Sprintf("can not find a template with name %s", "")),
			},
		}, {
			name: "entry does not exist in templates",
			args: args{
				path:  entryPath,
				entry: "entry",
				templates: []Template{
					{
						Name: "whatever is not entry",
						Type: TypeSuspend,
					},
				},
			},
			want: field.ErrorList{
				field.Invalid(entryPath, "entry", fmt.Sprintf("can not find a template with name %s", "entry")),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := entryMustExists(tt.args.path, tt.args.entry, tt.args.templates); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("entryMustExists() = %v, want %v", got, tt.want)
			}
		})
	}
}

func expectInvalidTemplate(t *testing.T, errs field.ErrorList, path *field.Path) {
	t.Helper()
	if len(errs) != 1 || errs[0].Type != field.ErrorTypeInvalid || errs[0].Field != path.String() {
		t.Errorf("expected one invalid field error at %s, got %v", path, errs)
	}
}

func Test_validateTemplates(t *testing.T) {
	path := field.NewPath("spec", "templates")
	for _, tc := range []struct {
		name      string
		templates []Template
	}{
		{"nil", nil},
		{"empty", []Template{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expectInvalidTemplate(t, validateTemplates(path, tc.templates), path)
		})
	}
}

func Test_shouldBeNoTemplateFields(t *testing.T) {
	path := field.NewPath("spec", "templates").Index(0)
	for _, tc := range []struct {
		name     string
		validate func(*field.Path, Template) field.ErrorList
		invalid  Template
	}{
		{"task", shouldBeNoTask, Template{Task: &Task{Container: &corev1.Container{Name: "fake-container"}}}},
		{"children", shouldBeNoChildren, Template{Children: []string{"child"}}},
		{"conditional branches", shouldBeNoConditionalBranches, Template{ConditionalBranches: []ConditionalBranch{{}}}},
		{"embedded chaos", shouldBeNoEmbedChaos, Template{EmbedChaos: &EmbedChaos{PodChaos: &PodChaosSpec{Action: PodKillAction}}}},
		{"schedule", shouldBeNoSchedule, Template{Schedule: &ChaosOnlyScheduleSpec{Type: ScheduleTypePodChaos}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expectInvalidTemplate(t, tc.validate(path, tc.invalid), path)
			if errs := tc.validate(path, Template{}); len(errs) != 0 {
				t.Errorf("absent field should be valid, got %v", errs)
			}
		})
	}

	t.Run("empty children and branches are allowed", func(t *testing.T) {
		empty := Template{Children: []string{}, ConditionalBranches: []ConditionalBranch{}}
		if errs := shouldBeNoChildren(path, empty); len(errs) != 0 {
			t.Errorf("empty children should be valid, got %v", errs)
		}
		if errs := shouldBeNoConditionalBranches(path, empty); len(errs) != 0 {
			t.Errorf("empty conditional branches should be valid, got %v", errs)
		}
	})
	t.Run("even an empty embedded chaos must be nil", func(t *testing.T) {
		expectInvalidTemplate(t, shouldBeNoEmbedChaos(path, Template{EmbedChaos: &EmbedChaos{}}), path)
	})
}

func Test_namesCouldNotBeDuplicated(t *testing.T) {
	templatesPath := field.NewPath("spec", "templates")
	type args struct {
		templatesPath *field.Path
		names         []string
	}
	tests := []struct {
		name string
		args args
		want field.ErrorList
	}{
		{
			name: "names could not be duplicated",
			args: args{
				templatesPath: templatesPath,
				names:         []string{"template-a", "template-b", "template-c", "template-a", "template-b", "template-d"},
			},
			want: field.ErrorList{
				field.Invalid(templatesPath, "", fmt.Sprintf("template name must be unique, duplicated names: %s", []string{"template-a", "template-b"})),
			},
		}, {
			name: "names could not be duplicated",
			args: args{
				templatesPath: templatesPath,
				names:         []string{"template-a", "template-b", "template-c", "template-d"},
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := namesCouldNotBeDuplicated(tt.args.templatesPath, tt.args.names); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("namesCouldNotBeDuplicated() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_validateEmbeddedChaos(t *testing.T) {
	templatesPath := field.NewPath("spec", "templates")
	duration20sString := "20s"
	duration20s := 20 * time.Second

	type args struct {
		path     *field.Path
		template Template
	}
	tests := []struct {
		name string
		args args
		want field.ErrorList
	}{
		{
			name: "should return error when embed chaos is not set",
			args: args{
				path: templatesPath,
				template: Template{
					Name:       "invalid-pod-chaos",
					Type:       TypePodChaos,
					EmbedChaos: nil,
				},
			},
			want: field.ErrorList{
				field.Invalid(templatesPath.Child("podChaos"), nil, fmt.Sprintf("the value of chaos %s is required", string(TypePodChaos))),
			},
		},
		{
			name: "should not set duration in the chaos",
			args: args{
				path: templatesPath,
				template: Template{
					Name: "invalid-pod-chaos",
					Type: TypePodChaos,
					EmbedChaos: &EmbedChaos{
						PodChaos: &PodChaosSpec{
							Action:   PodFailureAction,
							Duration: &duration20sString,
						},
					},
				},
			},
			want: field.ErrorList{
				field.Invalid(templatesPath, &duration20s, "should not define duration in chaos when using Workflow, use Template#Deadline instead."),
			},
		}, {
			name: "should set duration in the template",
			args: args{
				path: templatesPath,
				template: Template{
					Name:     "invalid-pod-chaos",
					Type:     TypePodChaos,
					Deadline: &duration20sString,
					EmbedChaos: &EmbedChaos{
						PodChaos: &PodChaosSpec{Action: PodFailureAction},
					},
				},
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validateEmbeddedChaos(tt.args.path, tt.args.template); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("validateEmbeddedChaos() = %v, want %v", got, tt.want)
			}
		})
	}
}
