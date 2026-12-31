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
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/chaos-mesh/chaos-mesh/api/genericwebhook"
)

type Delay string

func (in *Delay) Validate(root interface{}, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if in != nil {
		_, err := time.ParseDuration(string(*in))
		if err != nil {
			allErrs = append(allErrs, field.Invalid(path, in, fmt.Sprintf("invalid duration %s", *in)))
		}
	}
	return allErrs
}

type Port int32

func (in *Port) Validate(root interface{}, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	// in cannot be zero or negative
	if *in <= 0 {
		allErrs = append(allErrs, field.Invalid(path, in, fmt.Sprintf("port %d is not supported", *in)))
	}
	return allErrs
}

type HTTPMethod string

func (in *HTTPMethod) Validate(root interface{}, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if in != nil && root.(*HTTPChaos).Spec.Target == PodHttpRequest {
		switch *in {
		case http.MethodGet:
		case http.MethodPost:
		case http.MethodPut:
		case http.MethodDelete:
		case http.MethodPatch:
		case http.MethodHead:
		case http.MethodOptions:
		case http.MethodTrace:
		case http.MethodConnect:
		default:
			allErrs = append(allErrs, field.Invalid(path, in, fmt.Sprintf("method %s is not supported", *in)))
		}
	}
	return allErrs
}

func (in *PodHttpChaosTarget) Validate(root interface{}, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	switch *in {
	case PodHttpRequest:
	case PodHttpResponse:
	default:
		allErrs = append(allErrs, field.Invalid(path, in, fmt.Sprintf("target %s is not supported", *in)))
	}
	return allErrs
}

func (in *PodHttpChaosPatchBodyAction) Validate(_ any, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if in == nil {
		return allErrs
	}
	if in.Type != "JSON" {
		allErrs = append(allErrs, field.Invalid(path.Child("type"), in.Type, fmt.Sprintf("patch body type %q is not supported, only JSON is supported", in.Type)))
	}
	if !json.Valid([]byte(in.Value)) {
		allErrs = append(allErrs, field.Invalid(path.Child("value"), in.Value, "patch body value must be valid JSON"))
	}
	return allErrs
}

func (in *PodHttpChaosPatchActions) Validate(_ any, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	if in == nil {
		return allErrs
	}
	for i, pair := range in.Headers {
		if len(pair) != 2 {
			allErrs = append(allErrs, field.Invalid(path.Child("headers").Index(i), pair, "patch header must be a [key, value] pair"))
		} else if pair[0] == "" {
			allErrs = append(allErrs, field.Invalid(path.Child("headers").Index(i).Index(0), pair[0], "patch header key cannot be empty"))
		}
	}
	for i, pair := range in.Queries {
		if len(pair) != 2 {
			allErrs = append(allErrs, field.Invalid(path.Child("queries").Index(i), pair, "patch query must be a [key, value] pair"))
		} else if pair[0] == "" {
			allErrs = append(allErrs, field.Invalid(path.Child("queries").Index(i).Index(0), pair[0], "patch query key cannot be empty"))
		}
	}
	return allErrs
}

func init() {
	genericwebhook.Register("Delay", reflect.PtrTo(reflect.TypeOf(Delay(""))))
	genericwebhook.Register("Port", reflect.PtrTo(reflect.TypeOf(Port(0))))
	genericwebhook.Register("HTTPMethod", reflect.PtrTo(reflect.TypeOf(HTTPMethod(""))))
	genericwebhook.Register("PodHttpChaosTarget", reflect.PtrTo(reflect.TypeOf(PodHttpChaosTarget(""))))
}
