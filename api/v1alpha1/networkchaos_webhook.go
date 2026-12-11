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
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/chaos-mesh/chaos-mesh/api/genericwebhook"
)

const (
	// DefaultJitter defines default value for jitter
	DefaultJitter = "0ms"

	// DefaultCorrelation defines default value for correlation
	DefaultCorrelation = "0"
)

func (in *Direction) Default(_ any, _ *reflect.StructField) {
	if *in == "" {
		*in = To
	}
}

func (in *NetworkChaosSpec) Default(_ any, _ *reflect.StructField) {
	x := in.Device
	if before, _, ok := strings.Cut(x, "@"); ok {
		in.Device = before
	}
	if in.PartitionBehavior == "" {
		in.PartitionBehavior = DropPartitionBehavior
	}
}

type Rate string

// Validate checks that the rate has an unsigned integer value and a supported unit.
func (in *Rate) Validate(_ any, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	// in cannot be nil
	_, err := isValidRateUnit(string(*in))

	if err != nil {
		allErrs = append(allErrs,
			field.Invalid(path, in,
				fmt.Sprintf("parse rate field error:%s", err)))
	}
	return allErrs
}

func isValidRateUnit(nu string) (bool, error) {
	// normalize input
	s := strings.ToLower(strings.TrimSpace(nu))

	for _, u := range []string{"kbit", "mbit", "gbit", "tbit", "tbps", "gbps", "mbps", "kbps", "bps", "bit"} {
		if before, ok := strings.CutSuffix(s, u); ok {
			ts := before
			s := strings.TrimSpace(ts)

			_, err := strconv.ParseUint(s, 10, 64)
			if err != nil {
				return false, err
			}

			return true, nil
		}
	}

	return false, errors.New("invalid unit")
}

func validatePorts(ports []uint16, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	for i, port := range ports {
		if port == 0 {
			allErrs = append(allErrs,
				field.Invalid(path.Index(i), port, "port must be between 1 and 65535"))
		}
	}
	return allErrs
}

// Validate checks the port/protocol restrictions and the target restrictions
// for the from and both directions of non-partition actions.
// Partition actions bypass the direction checks.
func (in *NetworkChaosSpec) Validate(_ any, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	allErrs = append(allErrs, validatePorts(in.SourcePorts, path.Child("sourcePorts"))...)
	allErrs = append(allErrs, validatePorts(in.DestinationPorts, path.Child("destinationPorts"))...)

	if in.Protocol != "" && in.Protocol != "tcp" && in.Protocol != "udp" {
		allErrs = append(allErrs,
			field.Invalid(path.Child("protocol"), in.Protocol, "protocol must be tcp or udp"))
	}

	hasPorts := len(in.SourcePorts) > 0 || len(in.DestinationPorts) > 0
	if in.Action == PartitionAction {
		if hasPorts && in.Protocol == "" {
			allErrs = append(allErrs,
				field.Invalid(path.Child("protocol"), in.Protocol,
					"protocol must be specified when sourcePorts or destinationPorts is set for the partition action"))
		}
		if hasPorts && in.PartitionBehavior == RejectPartitionBehavior {
			allErrs = append(allErrs,
				field.Invalid(path.Child("partitionBehavior"), in.PartitionBehavior,
					"sourcePorts and destinationPorts cannot be used with reject partition behavior"))
		}
		if in.PartitionBehavior == RejectPartitionBehavior && in.Protocol != "" && in.Protocol != "tcp" {
			allErrs = append(allErrs,
				field.Invalid(path.Child("protocol"), in.Protocol,
					"protocol must be tcp when partition behavior is reject"))
		}
		return allErrs
	}

	if len(in.SourcePorts) > 0 {
		allErrs = append(allErrs,
			field.Invalid(path.Child("sourcePorts"), in.SourcePorts,
				"sourcePorts is only supported by the partition action"))
	}

	if (in.Direction == From || in.Direction == Both) &&
		in.ExternalTargets != nil && in.Action != PartitionAction {
		allErrs = append(allErrs,
			field.Invalid(path.Child("direction"), in.Direction,
				"external targets cannot be used with `from` and `both` direction in netem action yet"))
	}

	if (in.Direction == From || in.Direction == Both) && in.Target == nil {
		if in.Action != PartitionAction {
			allErrs = append(allErrs,
				field.Invalid(path.Child("direction"), in.Direction,
					"`from` and `both` direction cannot be used when targets is empty in netem action"))
		} else if in.ExternalTargets == nil {
			allErrs = append(allErrs,
				field.Invalid(path.Child("direction"), in.Direction,
					"`from` and `both` direction cannot be used when targets and external targets are both empty"))
		}
	}

	// TODO: validate externalTargets are in ip or domain form
	return allErrs
}

func init() {
	genericwebhook.Register("Rate", reflect.PointerTo(reflect.TypeFor[Rate]()))
}
