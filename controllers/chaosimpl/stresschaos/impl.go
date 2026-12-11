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

package stresschaos

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	"go.uber.org/fx"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/utils"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

type Impl struct {
	client.Client

	Log logr.Logger

	decoder *utils.ContainerRecordDecoder
}

func stressInjectionID(stresschaos *v1alpha1.StressChaos, recordID string) string {
	if stresschaos.UID != "" {
		return fmt.Sprintf("%s/%s", stresschaos.UID, recordID)
	}
	return fmt.Sprintf("%s/%s/%s", stresschaos.Namespace, stresschaos.Name, recordID)
}

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	decodedContainer, err := impl.decoder.DecodeContainerRecord(ctx, records[index], obj)
	pbClient := decodedContainer.PbClient
	containerID := decodedContainer.ContainerID
	if pbClient != nil {
		defer pbClient.Close()
	}
	if err != nil {
		return v1alpha1.NotInjected, err
	}

	stresschaos := obj.(*v1alpha1.StressChaos)
	if stresschaos.Status.Instances == nil {
		stresschaos.Status.Instances = make(map[string]v1alpha1.StressInstance)
	}
	_, ok := stresschaos.Status.Instances[records[index].Id]
	if ok {
		impl.Log.Info("an stress-ng instance is running for this pod")
		return v1alpha1.Injected, nil
	}

	stressors := stresschaos.Spec.StressngStressors
	cpuStressors := ""
	memoryStressors := ""
	var memoryHigh *pb.MemoryHighSpec
	var pageCache *pb.PageCacheSpec
	if len(stressors) == 0 {
		cpuStressors, memoryStressors, memoryHigh, pageCache, err = buildStressArgs(stresschaos.Spec.Stressors)
		if err != nil {
			impl.Log.Info("fail to build stress args", "error", err)
			// TODO: add an event here
			return v1alpha1.NotInjected, err
		}
	}

	req := pb.ExecStressRequest{
		Scope:           pb.ExecStressRequest_CONTAINER,
		Target:          containerID,
		CpuStressors:    cpuStressors,
		MemoryStressors: memoryStressors,
		EnterNS:         true,
		MemoryHigh:      memoryHigh,
		PageCache:       pageCache,
	}
	if memoryHigh != nil || pageCache != nil {
		req.InjectionId = stressInjectionID(stresschaos, records[index].Id)
	}
	if stresschaos.Spec.Stressors != nil && stresschaos.Spec.Stressors.MemoryStressor != nil {
		req.OomScoreAdj = int32(stresschaos.Spec.Stressors.MemoryStressor.OOMScoreAdj)
	}
	res, err := pbClient.ExecStressors(ctx, &req)
	if err != nil {
		return v1alpha1.NotInjected, err
	}

	if memoryHigh != nil && !res.MemoryHighApplied {
		return v1alpha1.NotInjected, errors.New("chaos-daemon did not acknowledge memoryHigh stressor; ensure chaos-daemon is upgraded")
	}
	if pageCache != nil {
		if !res.PageCacheApplied {
			return v1alpha1.NotInjected, errors.New("chaos-daemon did not acknowledge pageCache stressor; ensure chaos-daemon is upgraded")
		}
		if pageCache.IntervalNs > 0 && res.PageCacheInstanceUid == "" {
			return v1alpha1.NotInjected, errors.New("chaos-daemon did not return a periodic pageCache worker UID; ensure chaos-daemon is upgraded")
		}
	}

	instance := v1alpha1.StressInstance{
		UID: res.CpuInstance,
		StartTime: &metav1.Time{
			Time: time.Unix(res.CpuStartTime/1000, (res.CpuStartTime%1000)*int64(time.Millisecond)),
		},
		MemoryUID: res.MemoryInstance,
		MemoryStartTime: &metav1.Time{
			Time: time.Unix(res.MemoryStartTime/1000, (res.MemoryStartTime%1000)*int64(time.Millisecond)),
		},
		MemoryHighApplied: res.MemoryHighApplied,
		PageCacheApplied:  res.PageCacheApplied,
		PageCacheUID:      res.PageCacheInstanceUid,
	}
	if res.MemoryHighApplied {
		instance.MemoryHighTarget = containerID
		instance.MemoryHighOriginal = res.MemoryHighOriginal
	}

	// TODO: support custom status
	stresschaos.Status.Instances[records[index].Id] = instance

	return v1alpha1.Injected, nil
}

func buildStressArgs(stressors *v1alpha1.Stressors) (cpuArgs, memoryArgs string, memoryHigh *pb.MemoryHighSpec, pageCache *pb.PageCacheSpec, err error) {
	if stressors == nil {
		return "", "", nil, nil, nil
	}
	if memory := stressors.MemoryStressor; memory != nil && memory.Workers != 0 {
		if err := memory.ValidateSize(field.NewPath("stressors", "memory"), true); err != nil {
			return "", "", nil, nil, err
		}
		args := []string{"--workers", strconv.Itoa(memory.Workers)}
		if memory.Size != "" {
			args = append(args, "--size", memory.Size)
		}
		if memory.Time != "" {
			args = append(args, "--time", memory.Time)
		}
		for _, option := range memory.Options {
			args = append(args, strings.Fields(option)...)
		}
		memoryArgs = strings.Join(args, " ")
	}

	if cpu := stressors.CPUStressor; cpu != nil && cpu.Workers != 0 {
		// These defaults help multiple workers reach the pod's CPU limit.
		// See https://github.com/chaos-mesh/chaos-mesh/issues/3100.
		cpuArgs = fmt.Sprintf(" --cpu-load-slice 10 --cpu-method sqrt --cpu %d", cpu.Workers)
		if cpu.Load != nil {
			cpuArgs += fmt.Sprintf(" --cpu-load %d", *cpu.Load)
		}
		for _, option := range cpu.Options {
			cpuArgs += " " + option + " "
		}
	}

	if mh := stressors.MemoryHigh; mh != nil {
		limitBytes, limitPercent, parseErr := v1alpha1.ParseMemoryHighLimit(mh.Limit)
		if parseErr != nil {
			return "", "", nil, nil, field.Invalid(field.NewPath("stressors", "memoryHigh", "limit"), mh.Limit, parseErr.Error())
		}
		memoryHigh = &pb.MemoryHighSpec{
			LimitBytes:   limitBytes,
			LimitPercent: limitPercent,
		}
	}

	if pc := stressors.PageCache; pc != nil {
		if errs := pc.Validate(field.NewPath("stressors", "pageCache")); len(errs) > 0 {
			return "", "", nil, nil, errs[0]
		}
		var intervalNs int64
		if pc.Interval != "" {
			d, parseErr := time.ParseDuration(pc.Interval)
			if parseErr != nil {
				return "", "", nil, nil, field.Invalid(field.NewPath("stressors", "pageCache", "interval"), pc.Interval, parseErr.Error())
			}
			intervalNs = d.Nanoseconds()
		}
		pageCache = &pb.PageCacheSpec{
			Paths:      append([]string(nil), pc.Paths...),
			IntervalNs: intervalNs,
		}
	}

	return cpuArgs, memoryArgs, memoryHigh, pageCache, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	stresschaos := obj.(*v1alpha1.StressChaos)
	if stresschaos.Status.Instances == nil {
		return v1alpha1.NotInjected, nil
	}
	instance, ok := stresschaos.Status.Instances[records[index].Id]
	if !ok {
		impl.Log.Info("Pod seems already recovered", "record", records[index].Id)
		return v1alpha1.NotInjected, nil
	}

	decodedContainer, err := impl.decoder.DecodeContainerRecord(ctx, records[index], obj)
	pbClient := decodedContainer.PbClient
	if pbClient != nil {
		defer pbClient.Close()
	}
	if err != nil {
		if errors.Is(err, utils.ErrContainerNotFound) {
			delete(stresschaos.Status.Instances, records[index].Id)
			// pretend the disappeared container has been recovered
			return v1alpha1.NotInjected, nil
		}
		return v1alpha1.Injected, err
	}

	req := &pb.CancelStressRequest{
		CpuInstance:          instance.UID,
		MemoryInstance:       instance.MemoryUID,
		RecoverMemoryHigh:    instance.MemoryHighApplied,
		PageCacheInstanceUid: instance.PageCacheUID,
	}
	if instance.MemoryHighApplied {
		target := instance.MemoryHighTarget
		if target == "" {
			target = decodedContainer.ContainerID
		}
		req.Target = target
		req.InjectionId = stressInjectionID(stresschaos, records[index].Id)
		req.MemoryHighOriginal = instance.MemoryHighOriginal
		req.HasMemoryHighOriginal = instance.MemoryHighOriginal != ""
	}
	if instance.StartTime != nil {
		req.CpuStartTime = instance.StartTime.UnixNano() / int64(time.Millisecond)
	}
	if instance.MemoryStartTime != nil {
		req.MemoryStartTime = instance.MemoryStartTime.UnixNano() / int64(time.Millisecond)
	}
	if _, err = pbClient.CancelStressors(ctx, req); err != nil {
		impl.Log.Error(err, "cancel stressors")
		return v1alpha1.Injected, err
	}
	delete(stresschaos.Status.Instances, records[index].Id)
	return v1alpha1.NotInjected, nil
}

func NewImpl(c client.Client, log logr.Logger, decoder *utils.ContainerRecordDecoder) *impltypes.ChaosImplPair {
	return &impltypes.ChaosImplPair{
		Name:   "stresschaos",
		Object: &v1alpha1.StressChaos{},
		Impl: &Impl{
			Client:  c,
			Log:     log.WithName("stresschaos"),
			decoder: decoder,
		},
	}
}

var Module = fx.Provide(
	fx.Annotated{
		Group:  "impl",
		Target: NewImpl,
	},
)
