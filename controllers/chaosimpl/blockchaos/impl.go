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

package blockchaos

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	"go.uber.org/fx"
	grpccodes "google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/utils"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/nodevolumepath"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

const phaseThrottlePending v1alpha1.Phase = v1alpha1.Injected + "/Pending"

type Impl struct {
	client.Client
	Log logr.Logger

	decoder *utils.ContainerRecordDecoder
}

func splitVolumePathNamespace(volumePath string) (string, bool) {
	if strings.HasPrefix(volumePath, nodevolumepath.ContainerVolumePathPrefix) {
		return strings.TrimPrefix(volumePath, nodevolumepath.ContainerVolumePathPrefix), true
	}
	return volumePath, false
}

func blockThrottleID(blockchaos *v1alpha1.BlockChaos, recordID string) string {
	if blockchaos.UID != "" {
		return fmt.Sprintf("%s/%s", blockchaos.UID, recordID)
	}
	return fmt.Sprintf("%s/%s/%s", blockchaos.Namespace, blockchaos.Name, recordID)
}

func isAmbiguousApplyError(err error) bool {
	st, ok := grpcstatus.FromError(err)
	if !ok {
		return true
	}
	switch st.Code() {
	case grpccodes.InvalidArgument,
		grpccodes.FailedPrecondition,
		grpccodes.NotFound,
		grpccodes.Unimplemented,
		grpccodes.PermissionDenied:
		return false
	default:
		return true
	}
}

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	impl.Log.Info("blockchaos apply", "record", records[index])

	blockchaos := obj.(*v1alpha1.BlockChaos)

	_, _, rawVolumePath, err := controller.ParseNamespacedNameContainerVolumePath(records[index].Id)
	if err != nil {
		return v1alpha1.NotInjected, errors.Wrapf(err, "parse container and volumePath %s", records[index].Id)
	}
	volumePath, volumePathInContainer := splitVolumePathNamespace(rawVolumePath)

	decodedContainer, err := impl.decoder.DecodeContainerRecord(ctx, records[index], obj)
	pbClient := decodedContainer.PbClient
	containerID := decodedContainer.ContainerID
	if pbClient != nil {
		defer pbClient.Close()
	}
	if err != nil {
		return v1alpha1.NotInjected, err
	}

	if blockchaos.Status.InjectionIds == nil {
		blockchaos.Status.InjectionIds = make(map[string]int)
	}
	_, ok := blockchaos.Status.InjectionIds[records[index].Id]
	if ok {
		impl.Log.Info("the blockchaos has already been injected")
		return v1alpha1.Injected, nil
	}

	var res *pb.ApplyBlockChaosResponse
	switch blockchaos.Spec.Action {
	case v1alpha1.BlockDelay:
		if volumePathInContainer {
			return v1alpha1.NotInjected, errors.New("container mount volume paths (CSI/emptyDir) are only supported for throttle action")
		}
		if blockchaos.Spec.Delay == nil {
			return v1alpha1.NotInjected, errors.New("block delay spec is required")
		}
		delay, err := time.ParseDuration(blockchaos.Spec.Delay.Latency)
		if err != nil {
			return v1alpha1.NotInjected, errors.Wrapf(err, "parse latency: %s", blockchaos.Spec.Delay.Latency)
		}

		corr, err := strconv.ParseFloat(blockchaos.Spec.Delay.Correlation, 64)
		if err != nil {
			return v1alpha1.NotInjected, errors.Wrapf(err, "parse corr: %s", blockchaos.Spec.Delay.Correlation)
		}

		jitter, err := time.ParseDuration(blockchaos.Spec.Delay.Jitter)
		if err != nil {
			return v1alpha1.NotInjected, errors.Wrapf(err, "parse jitter: %s", blockchaos.Spec.Delay.Jitter)
		}

		res, err = pbClient.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
			ContainerId: containerID,
			VolumePath:  volumePath,
			Action:      pb.ApplyBlockChaosRequest_Delay,
			Delay: &pb.BlockDelaySpec{
				Delay:       delay.Nanoseconds(),
				Correlation: corr,
				Jitter:      jitter.Nanoseconds(),
			},
			EnterNS: true,
		})
		if err != nil {
			return v1alpha1.NotInjected, err
		}
	case v1alpha1.BlockThrottle:
		if blockchaos.Spec.Throttle == nil {
			return v1alpha1.NotInjected, errors.New("block throttle spec is required")
		}
		rbps, err := v1alpha1.ParseBlockThrottleBytes(blockchaos.Spec.Throttle.ReadBytesPerSecond)
		if err != nil {
			return v1alpha1.NotInjected, errors.Wrapf(err, "parse readBytesPerSecond: %s", blockchaos.Spec.Throttle.ReadBytesPerSecond)
		}
		wbps, err := v1alpha1.ParseBlockThrottleBytes(blockchaos.Spec.Throttle.WriteBytesPerSecond)
		if err != nil {
			return v1alpha1.NotInjected, errors.Wrapf(err, "parse writeBytesPerSecond: %s", blockchaos.Spec.Throttle.WriteBytesPerSecond)
		}
		var riops, wiops uint64
		if blockchaos.Spec.Throttle.ReadIOPS != nil {
			if *blockchaos.Spec.Throttle.ReadIOPS == 0 {
				return v1alpha1.NotInjected, errors.New("readIOPS must be greater than 0")
			}
			riops = *blockchaos.Spec.Throttle.ReadIOPS
		}
		if blockchaos.Spec.Throttle.WriteIOPS != nil {
			if *blockchaos.Spec.Throttle.WriteIOPS == 0 {
				return v1alpha1.NotInjected, errors.New("writeIOPS must be greater than 0")
			}
			wiops = *blockchaos.Spec.Throttle.WriteIOPS
		}
		if rbps == 0 && wbps == 0 && riops == 0 && wiops == 0 {
			return v1alpha1.NotInjected, errors.New("at least one throttle limit must be set")
		}

		res, err = pbClient.ApplyBlockChaos(ctx, &pb.ApplyBlockChaosRequest{
			ContainerId:           containerID,
			VolumePath:            volumePath,
			VolumePathInContainer: volumePathInContainer,
			ThrottleId:            blockThrottleID(blockchaos, records[index].Id),
			Action:                pb.ApplyBlockChaosRequest_Throttle,
			Throttle: &pb.BlockThrottleSpec{
				ReadBytesPerSecond:  rbps,
				WriteBytesPerSecond: wbps,
				ReadIops:            riops,
				WriteIops:           wiops,
			},
			EnterNS: true,
		})
		if err != nil {
			if !isAmbiguousApplyError(err) {
				return v1alpha1.NotInjected, err
			}
			// An ambiguous RPC error can occur after chaos-daemon has already updated io.max.
			// Transition to Injected/Pending so records.Reconciler routes cleanup
			// through Recover before any retry or finalizer removal.
			if blockchaos.Status.ThrottleStates == nil {
				blockchaos.Status.ThrottleStates = make(map[string]v1alpha1.BlockThrottleState)
			}
			blockchaos.Status.ThrottleStates[records[index].Id] = v1alpha1.BlockThrottleState{
				ContainerID: containerID,
			}
			return phaseThrottlePending, err
		}
		if res.Device == "" {
			return v1alpha1.NotInjected, errors.New("chaos-daemon did not acknowledge block throttle device; ensure chaos-daemon is upgraded")
		}
		if blockchaos.Status.ThrottleStates == nil {
			blockchaos.Status.ThrottleStates = make(map[string]v1alpha1.BlockThrottleState)
		}
		blockchaos.Status.ThrottleStates[records[index].Id] = v1alpha1.BlockThrottleState{
			ContainerID:  containerID,
			Device:       res.Device,
			OriginalRule: res.OriginalRule,
		}
	default:
		return v1alpha1.NotInjected, utils.ErrUnknownAction
	}

	blockchaos.Status.InjectionIds[records[index].Id] = int(res.InjectionId)

	return v1alpha1.Injected, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	impl.Log.Info("blockchaos recover", "record", records[index])

	blockchaos := obj.(*v1alpha1.BlockChaos)
	isPendingThrottle := blockchaos.Spec.Action == v1alpha1.BlockThrottle && records[index].Phase == phaseThrottlePending
	retryPhase := v1alpha1.Injected
	if isPendingThrottle {
		retryPhase = phaseThrottlePending
	}

	if blockchaos.Status.InjectionIds == nil {
		blockchaos.Status.InjectionIds = make(map[string]int)
	}
	injectionID, ok := blockchaos.Status.InjectionIds[records[index].Id]
	if !ok && !isPendingThrottle {
		impl.Log.Info("the blockchaos has already been recovered")
		return v1alpha1.NotInjected, nil
	}

	decodedContainer, err := impl.decoder.DecodeContainerRecord(ctx, records[index], obj)
	pbClient := decodedContainer.PbClient
	if pbClient != nil {
		defer pbClient.Close()
	}
	if err != nil {
		if errors.Is(err, utils.ErrContainerNotFound) {
			delete(blockchaos.Status.InjectionIds, records[index].Id)
			delete(blockchaos.Status.ThrottleStates, records[index].Id)
			// pretend the disappeared container has been recovered
			return v1alpha1.NotInjected, nil
		}
		return retryPhase, err
	}

	recoverReq := &pb.RecoverBlockChaosRequest{
		InjectionId: int32(injectionID),
	}
	if blockchaos.Spec.Action == v1alpha1.BlockThrottle {
		_, _, rawVolumePath, err := controller.ParseNamespacedNameContainerVolumePath(records[index].Id)
		if err != nil {
			return retryPhase, errors.Wrapf(err, "parse container and volumePath %s", records[index].Id)
		}
		volumePath, volumePathInContainer := splitVolumePathNamespace(rawVolumePath)
		state, hasState := blockchaos.Status.ThrottleStates[records[index].Id]
		targetContainerID := decodedContainer.ContainerID
		if hasState && state.ContainerID != "" {
			targetContainerID = state.ContainerID
		}
		recoverReq.Action = pb.ApplyBlockChaosRequest_Throttle
		recoverReq.ContainerId = targetContainerID
		recoverReq.VolumePath = volumePath
		recoverReq.VolumePathInContainer = volumePathInContainer
		recoverReq.ThrottleId = blockThrottleID(blockchaos, records[index].Id)
		recoverReq.Device = state.Device
		recoverReq.OriginalRule = state.OriginalRule
		recoverReq.HasOriginalRule = hasState && state.Device != ""
	}

	if _, err = pbClient.RecoverBlockChaos(ctx, recoverReq); err != nil {
		// TODO: check whether the error still exists
		return retryPhase, err
	}
	delete(blockchaos.Status.InjectionIds, records[index].Id)
	delete(blockchaos.Status.ThrottleStates, records[index].Id)
	return v1alpha1.NotInjected, nil
}

func NewImpl(c client.Client, log logr.Logger, decoder *utils.ContainerRecordDecoder) *impltypes.ChaosImplPair {
	return &impltypes.ChaosImplPair{
		Name:   "blockchaos",
		Object: &v1alpha1.BlockChaos{},
		Impl: &Impl{
			Client:  c,
			Log:     log.WithName("blockchaos"),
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
