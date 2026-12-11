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
	"flag"
	"fmt"
	"io"
	"path"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dustin/go-humanize"
	"k8s.io/apimachinery/pkg/util/validation/field"

	"github.com/chaos-mesh/chaos-mesh/api/genericwebhook"
)

// Validate checks the stressors that this experiment will run.
func (in *StressChaosSpec) Validate(_ any, rootPath *field.Path) field.ErrorList {
	if len(in.StressngStressors) == 0 && in.Stressors == nil {
		return field.ErrorList{
			field.Invalid(rootPath, in, "missing stressors"),
		}
	}
	var allErrs field.ErrorList
	if in.Stressors != nil {
		if in.Stressors.MemoryStressor != nil {
			if err := in.Stressors.MemoryStressor.ValidateSize(rootPath.Child("stressors", "memory"), in.StressngStressors == ""); err != nil {
				allErrs = append(allErrs, err)
			}
		}
		if in.Stressors.MemoryHigh != nil {
			allErrs = append(allErrs, in.Stressors.MemoryHigh.Validate(rootPath.Child("stressors", "memoryHigh"))...)
		}
		if in.Stressors.PageCache != nil {
			allErrs = append(allErrs, in.Stressors.PageCache.Validate(rootPath.Child("stressors", "pageCache"))...)
		}
	}
	return allErrs
}

// Validate validates whether the Stressors are all well defined
func (in *Stressors) Validate(_ any, rootPath *field.Path) field.ErrorList {
	if in == nil {
		return nil
	}

	if in.MemoryStressor == nil && in.CPUStressor == nil && in.MemoryHigh == nil && in.PageCache == nil {
		return field.ErrorList{
			field.Invalid(rootPath, in, "missing stressors"),
		}
	}
	return nil
}

// ParseMemoryHighLimit parses a positive cgroup v2 memory.high limit as either bytes or a 1..100 integer percentage.
func ParseMemoryHighLimit(raw string) (bytes uint64, percent uint32, err error) {
	if raw == "" {
		return 0, 0, fmt.Errorf("memoryHigh limit must be set")
	}
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return 0, 0, fmt.Errorf("write memoryHigh limit without spaces, for example 512MiB or 50%%")
	}
	if number, ok := strings.CutSuffix(raw, "%"); ok {
		pct, err := strconv.Atoi(number)
		if err != nil || pct <= 0 || pct > 100 {
			return 0, 0, fmt.Errorf("memoryHigh percentage must be an integer between 1 and 100")
		}
		return 0, uint32(pct), nil
	}
	n, err := humanize.ParseBytes(raw)
	if err != nil {
		return 0, 0, err
	}
	if n == 0 {
		return 0, 0, fmt.Errorf("memoryHigh limit must be greater than 0")
	}
	return n, 0, nil
}

// Validate validates MemoryHighStressor fields.
func (in *MemoryHighStressor) Validate(rootPath *field.Path) field.ErrorList {
	if _, _, err := ParseMemoryHighLimit(in.Limit); err != nil {
		return field.ErrorList{field.Invalid(rootPath.Child("limit"), in.Limit, err.Error())}
	}
	return nil
}

// Validate validates PageCacheStressor fields.
func (in *PageCacheStressor) Validate(rootPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList
	if len(in.Paths) == 0 {
		allErrs = append(allErrs, field.Invalid(rootPath.Child("paths"), in.Paths, "at least one path must be specified"))
	}
	for i, p := range in.Paths {
		if err := ValidatePageCachePath(p); err != nil {
			allErrs = append(allErrs, field.Invalid(rootPath.Child("paths").Index(i), p, err.Error()))
		}
	}
	if in.Interval != "" {
		d, err := time.ParseDuration(in.Interval)
		if err != nil {
			allErrs = append(allErrs, field.Invalid(rootPath.Child("interval"), in.Interval, err.Error()))
		} else if d <= 0 {
			allErrs = append(allErrs, field.Invalid(rootPath.Child("interval"), in.Interval, "interval must be greater than 0"))
		}
	}
	return allErrs
}

// ValidatePageCachePath checks that a container path for page cache eviction is absolute and free of traversal segments.
func ValidatePageCachePath(raw string) error {
	if raw == "" {
		return fmt.Errorf("path must not be empty")
	}
	if strings.ContainsRune(raw, '\x00') {
		return fmt.Errorf("path must not contain NUL bytes")
	}
	if !strings.HasPrefix(raw, "/") {
		return fmt.Errorf("path must be an absolute path inside the container")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return fmt.Errorf("path must not contain '..' segments")
		}
	}
	if path.Clean(raw) == "" {
		return fmt.Errorf("invalid path")
	}
	return nil
}

type Bytes string

func (in *Bytes) Validate(_ any, path *field.Path) field.ErrorList {
	if _, err := positiveMemorySize(string(*in)); err != nil {
		return field.ErrorList{field.Invalid(path, *in, err.Error())}
	}
	return nil
}

func positiveMemorySize(size string) (bool, error) {
	if size == "" {
		return false, nil
	}
	if strings.IndexFunc(size, unicode.IsSpace) >= 0 {
		return false, fmt.Errorf("write memory size without spaces, for example 100MB")
	}
	if number, ok := strings.CutSuffix(size, "%"); ok {
		percent, err := strconv.Atoi(number)
		if err != nil || percent < 0 || percent > 100 {
			return false, fmt.Errorf("memory size percentage must be an integer between 0 and 100")
		}
		return percent > 0, nil
	}
	n, err := humanize.ParseBytes(size)
	return n > 0, err
}

// The daemon splits normalized options into words and memStress takes the last size flag.
func memorySizeOverride(options []string) (*string, error) {
	flags := flag.NewFlagSet("memStress", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var size *string
	flags.Func("size", "", func(value string) error {
		size = &value
		return nil
	})
	flags.String("time", "", "")
	flags.Int("workers", 1, "")
	flags.Bool("client", false, "")
	if err := flags.Parse(strings.Fields(strings.Join(options, " "))); err != nil {
		return nil, err
	}
	if flags.NArg() != 0 {
		return nil, fmt.Errorf("unexpected memStress argument %q, write memory sizes without spaces", flags.Arg(0))
	}
	return size, nil
}

// ValidateSize checks the size field and requires a positive effective size when
// the memory stressor is active and has workers.
func (in *MemoryStressor) ValidateSize(path *field.Path, active bool) *field.Error {
	sizePath := path.Child("size")
	size := in.Size
	positive, err := positiveMemorySize(size)
	if err != nil {
		return field.Invalid(sizePath, size, err.Error())
	}
	if !active || in.Workers == 0 {
		return nil
	}
	if len(in.Options) > 0 {
		override, err := memorySizeOverride(in.Options)
		if err != nil {
			return field.Invalid(path.Child("options"), in.Options, err.Error())
		}
		if override != nil {
			sizePath, size = path.Child("options"), *override
			positive, err = positiveMemorySize(size)
			if err != nil {
				return field.Invalid(sizePath, size, err.Error())
			}
		}
	}
	if size == "" {
		return field.Required(sizePath, "specify a memory size in size or with --size in options")
	}
	if !positive {
		return field.Invalid(sizePath, size, "memory size must be greater than zero")
	}
	return nil
}

// Validate validates whether the Stressor is well defined
func (in *Stressor) Validate(parent *field.Path) field.ErrorList {
	errs := field.ErrorList{}
	if in.Workers <= 0 {
		errs = append(errs, field.Invalid(parent, in, "workers should always be positive"))
	}
	return errs
}

func init() {
	genericwebhook.Register("Bytes", reflect.PointerTo(reflect.TypeFor[Bytes]()))
}
