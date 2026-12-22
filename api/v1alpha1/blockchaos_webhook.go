// Copyright 2022 Chaos Mesh Authors.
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
	"strings"
	"unicode"

	"github.com/dustin/go-humanize"
	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

// ParseBlockThrottleBytes parses a positive byte-per-second limit string for cgroup v2 io.max.
// An empty string returns 0, nil to indicate unlimited ("max").
func ParseBlockThrottleBytes(raw string) (uint64, error) {
	if raw == "" {
		return 0, nil
	}
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return 0, fmt.Errorf("write byte rate without spaces, for example 10MB")
	}
	if strings.HasSuffix(raw, "%") {
		return 0, fmt.Errorf("percentage values are not supported for block throttle byte rates")
	}
	n, err := humanize.ParseBytes(raw)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, fmt.Errorf("byte rate must be greater than 0")
	}
	return n, nil
}

func (in *BlockChaosSpec) Validate(_ any, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	switch in.Action {
	case BlockDelay:
		if in.Delay == nil {
			err := errors.Errorf("delay should be set on %s action", in.Action)
			allErrs = append(allErrs, field.Invalid(path.Child("delay"), in.Delay, err.Error()))
		}
	case BlockThrottle:
		throttlePath := path.Child("throttle")
		if in.Throttle == nil {
			err := errors.Errorf("throttle should be set on %s action", in.Action)
			allErrs = append(allErrs, field.Invalid(throttlePath, in.Throttle, err.Error()))
			return allErrs
		}
		rbps, err := ParseBlockThrottleBytes(in.Throttle.ReadBytesPerSecond)
		if err != nil {
			allErrs = append(allErrs, field.Invalid(throttlePath.Child("readBytesPerSecond"), in.Throttle.ReadBytesPerSecond, err.Error()))
		}
		wbps, err := ParseBlockThrottleBytes(in.Throttle.WriteBytesPerSecond)
		if err != nil {
			allErrs = append(allErrs, field.Invalid(throttlePath.Child("writeBytesPerSecond"), in.Throttle.WriteBytesPerSecond, err.Error()))
		}
		var riops, wiops uint64
		if in.Throttle.ReadIOPS != nil {
			if *in.Throttle.ReadIOPS == 0 {
				allErrs = append(allErrs, field.Invalid(throttlePath.Child("readIOPS"), *in.Throttle.ReadIOPS, "readIOPS must be greater than 0"))
			}
			riops = *in.Throttle.ReadIOPS
		}
		if in.Throttle.WriteIOPS != nil {
			if *in.Throttle.WriteIOPS == 0 {
				allErrs = append(allErrs, field.Invalid(throttlePath.Child("writeIOPS"), *in.Throttle.WriteIOPS, "writeIOPS must be greater than 0"))
			}
			wiops = *in.Throttle.WriteIOPS
		}
		if len(allErrs) == 0 && rbps == 0 && wbps == 0 && riops == 0 && wiops == 0 {
			allErrs = append(allErrs, field.Invalid(throttlePath, in.Throttle, "at least one throttle limit must be set"))
		}
	}
	return allErrs
}
