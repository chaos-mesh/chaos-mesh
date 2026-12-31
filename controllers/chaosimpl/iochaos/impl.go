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

package iochaos

import (
	"context"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	"go.uber.org/fx"
	v1 "k8s.io/api/core/v1"
	k8sError "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/iochaos/podiochaosmanager"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

const (
	waitForApplySync         v1alpha1.Phase = "Not Injected/Wait"
	waitForRecoverSync       v1alpha1.Phase = "Injected/Wait"
	prepareLegacyRecovery    v1alpha1.Phase = "Injected/RecoverLegacyMount"
	waitForLegacyRecoverSync v1alpha1.Phase = "Injected/WaitForLegacyMount"
)

type Impl struct {
	client.Client
	Log logr.Logger

	builder *podiochaosmanager.Builder
}

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	// The only possible phase to get in here is "Not Injected" or "Not Injected/Wait"

	impl.Log.Info("iochaos Apply", "namespace", obj.GetNamespace(), "name", obj.GetName())
	iochaos := obj.(*v1alpha1.IOChaos)
	if iochaos.Status.Instances == nil {
		iochaos.Status.Instances = make(map[string]int64)
	}

	record := records[index]
	phase := record.Phase

	if phase == waitForApplySync {
		podiochaos := &v1alpha1.PodIOChaos{}
		namespacedName, container, err := controller.ParseNamespacedNameContainer(record.Id)
		if err != nil {
			return waitForApplySync, err
		}
		err = impl.Client.Get(ctx, namespacedName, podiochaos)
		if err != nil {
			if k8sError.IsNotFound(err) {
				return v1alpha1.NotInjected, nil
			}

			if k8sError.IsForbidden(err) {
				if strings.Contains(err.Error(), "because it is being terminated") {
					return v1alpha1.NotInjected, nil
				}
			}

			return waitForApplySync, err
		}

		target := v1alpha1.PodIOTarget{Container: container, VolumeMountPath: iochaos.Spec.VolumePath}.Canonical()
		if iochaos.Status.Experiment.DesiredPhase == v1alpha1.StoppedPhase && podiochaos.Spec.DefaultTarget() != target &&
			slices.ContainsFunc(podiochaos.Spec.Actions, func(action v1alpha1.IOChaosAction) bool {
				return action.Target == nil && action.Source == iochaos.Namespace+"/"+iochaos.Name
			}) {
			return prepareLegacyRecovery, nil
		}
		phase, err := applyStatus(podiochaos, target, iochaos.Namespace+"/"+iochaos.Name, iochaos.Status.Instances[record.Id])
		// Records calls Apply on stop while injection is unconfirmed. Withdraw
		// the pending rule even if the daemon failed to install it.
		if phase == waitForApplySync && iochaos.Status.Experiment.DesiredPhase == v1alpha1.StoppedPhase {
			return impl.Recover(ctx, index, records, obj)
		}
		return phase, err
	}

	podID, containerName, err := controller.ParseNamespacedNameContainer(records[index].Id)
	if err != nil {
		return v1alpha1.NotInjected, err
	}
	var pod v1.Pod
	err = impl.Client.Get(ctx, podID, &pod)
	if err != nil {
		return v1alpha1.NotInjected, err
	}

	source := iochaos.Namespace + "/" + iochaos.Name
	m := impl.builder.WithInit(source, types.NamespacedName{
		Namespace: pod.Namespace,
		Name:      pod.Name,
	}, v1alpha1.PodIOTarget{Container: containerName, VolumeMountPath: iochaos.Spec.VolumePath})

	m.Action = &v1alpha1.IOChaosAction{
		Type: iochaos.Spec.Action,
		Filter: v1alpha1.Filter{
			Path:    iochaos.Spec.Path,
			Percent: ptr.Deref(iochaos.Spec.Percent, 100),
			Methods: iochaos.Spec.Methods,
		},
		Faults: []v1alpha1.IoFault{
			{
				Errno:  iochaos.Spec.Errno,
				Weight: 1,
			},
		},
		Latency:          iochaos.Spec.Delay,
		AttrOverrideSpec: iochaos.Spec.Attr,
		MistakeSpec:      iochaos.Spec.Mistake,
		Source:           m.Source,
	}
	generationNumber, err := m.Commit(ctx, records)
	if err == podiochaosmanager.ErrLegacyTarget {
		return prepareLegacyRecovery, nil
	}
	if err != nil {
		return v1alpha1.NotInjected, err
	}

	// modify the custom status
	iochaos.Status.Instances[record.Id] = generationNumber
	return waitForApplySync, nil
}

func applyStatus(podiochaos *v1alpha1.PodIOChaos, target v1alpha1.PodIOTarget, source string, generation int64) (v1alpha1.Phase, error) {
	if err := targetError(podiochaos, target); err != nil {
		return waitForApplySync, err
	}
	if podiochaos.Status.ObservedGeneration >= podiochaos.Generation && podiochaos.Status.ObservedGeneration >= generation {
		// The previous controller could overwrite the container of an outstanding record.
		// Recreate a missing rule before reporting this record as injected.
		for _, action := range podiochaos.Spec.Actions {
			scope := podiochaos.Spec.DefaultTarget()
			if action.Target != nil {
				scope = action.Target.Canonical()
			}
			if action.Source == source && scope == target {
				if action.Target == nil && len(podiochaos.Status.Targets) == 0 {
					if podiochaos.Status.Pid != 0 {
						return v1alpha1.Injected, nil
					}
					return waitForApplySync, nil
				}
				for _, state := range podiochaos.Status.Targets {
					if state.PodIOTarget == target && state.Pid != 0 {
						return v1alpha1.Injected, nil
					}
				}
				return waitForApplySync, nil
			}
		}
		return v1alpha1.NotInjected, nil
	}

	return waitForApplySync, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	iochaos := obj.(*v1alpha1.IOChaos)
	if iochaos.Status.Instances == nil {
		iochaos.Status.Instances = make(map[string]int64)
	}

	record := records[index]
	phase := record.Phase
	if phase == waitForRecoverSync || phase == waitForLegacyRecoverSync {
		podiochaos := &v1alpha1.PodIOChaos{}
		namespacedName, container, err := controller.ParseNamespacedNameContainer(record.Id)
		if err != nil {
			return phase, err
		}
		err = impl.Client.Get(ctx, namespacedName, podiochaos)
		if err != nil {
			// TODO: handle this error
			if k8sError.IsNotFound(err) {
				return v1alpha1.NotInjected, nil
			}
			return phase, err
		}

		target := v1alpha1.PodIOTarget{Container: container, VolumeMountPath: iochaos.Spec.VolumePath}.Canonical()
		if err := targetError(podiochaos, target); err != nil {
			return phase, err
		}
		if phase == waitForLegacyRecoverSync {
			if err := targetError(podiochaos, podiochaos.Spec.DefaultTarget()); err != nil {
				return phase, err
			}
		}
		if podiochaos.Status.ObservedGeneration >= iochaos.Status.Instances[record.Id] {
			return v1alpha1.NotInjected, nil
		}
		return phase, nil
	}

	podID, containerName, err := controller.ParseNamespacedNameContainer(records[index].Id)
	if err != nil {
		return phase, err
	}
	var pod v1.Pod
	err = impl.Client.Get(ctx, podID, &pod)
	if err != nil {
		// TODO: handle this error
		if k8sError.IsNotFound(err) {
			return v1alpha1.NotInjected, nil
		}
		return phase, err
	}

	source := iochaos.Namespace + "/" + iochaos.Name
	m := impl.builder.WithInit(source, types.NamespacedName{
		Namespace: pod.Namespace,
		Name:      pod.Name,
	}, v1alpha1.PodIOTarget{Container: containerName, VolumeMountPath: iochaos.Spec.VolumePath})

	m.RecoverLegacy = phase == prepareLegacyRecovery
	generationNumber, err := m.Commit(ctx, records)
	if err != nil {
		if err == podiochaosmanager.ErrLegacyTarget {
			return prepareLegacyRecovery, nil
		}
		if err == podiochaosmanager.ErrPodNotFound || err == podiochaosmanager.ErrPodNotRunning {
			return v1alpha1.NotInjected, nil
		}

		if k8sError.IsForbidden(err) {
			if strings.Contains(err.Error(), "because it is being terminated") {
				return v1alpha1.NotInjected, nil
			}
		}
		return phase, err
	}

	// Now modify the custom status and phase
	iochaos.Status.Instances[record.Id] = generationNumber
	if m.RecoverLegacy {
		return waitForLegacyRecoverSync, nil
	}
	return waitForRecoverSync, nil
}

// The top-level error may describe another target. Legacy children and errors
// building the daemon client have only a pod-wide result.
func targetError(child *v1alpha1.PodIOChaos, target v1alpha1.PodIOTarget) error {
	if child.Status.FailedMessage == "" {
		return nil
	}
	var targetErr error
	scoped := false
	for _, state := range child.Status.Targets {
		if state.FailedMessage == child.Status.FailedMessage {
			scoped = true
		}
		if state.PodIOTarget == target && state.FailedMessage != "" {
			targetErr = errors.New(state.FailedMessage)
		}
	}
	if scoped {
		return targetErr
	}
	return errors.New(child.Status.FailedMessage)
}

func NewImpl(c client.Client, b *podiochaosmanager.Builder, log logr.Logger) *impltypes.ChaosImplPair {
	return &impltypes.ChaosImplPair{
		Name:   "iochaos",
		Object: &v1alpha1.IOChaos{},
		Impl: &Impl{
			Client:  c,
			Log:     log.WithName("iochaos"),
			builder: b,
		},
		ObjectList: &v1alpha1.IOChaosList{},
		Controlls:  []client.Object{&v1alpha1.PodIOChaos{}},
	}
}

var Module = fx.Provide(
	fx.Annotated{
		Group:  "impl",
		Target: NewImpl,
	},
	podiochaosmanager.NewBuilder,
)
