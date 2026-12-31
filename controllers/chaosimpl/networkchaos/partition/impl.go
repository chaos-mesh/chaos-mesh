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

package partition

import (
	"context"
	"strings"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	v1 "k8s.io/api/core/v1"
	k8sError "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/networkchaos/podnetworkchaosmanager"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
	"github.com/chaos-mesh/chaos-mesh/controllers/podnetworkchaos/ipset"
	"github.com/chaos-mesh/chaos-mesh/controllers/podnetworkchaos/iptable"
	"github.com/chaos-mesh/chaos-mesh/controllers/podnetworkchaos/netutils"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
	pb "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

const (
	sourceIPSetPostFix = "src"
	targetIPSetPostFix = "tgt"
)

type Impl struct {
	client.Client

	builder *podnetworkchaosmanager.Builder

	Log logr.Logger
}

const (
	waitForApplySync   v1alpha1.Phase = "Not Injected/Wait"
	waitForRecoverSync v1alpha1.Phase = "Injected/Wait"
)

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	impl.Log.Info("partition Apply", "chaos", obj)
	networkchaos, ok := obj.(*v1alpha1.NetworkChaos)
	if !ok {
		err := errors.New("chaos is not NetworkChaos")
		impl.Log.Error(err, "chaos is not NetworkChaos", "chaos", obj)
		return v1alpha1.NotInjected, err
	}
	if networkchaos.Status.Instances == nil {
		networkchaos.Status.Instances = make(map[string]int64)
	}

	record := records[index]
	phase := record.Phase

	if phase == waitForApplySync {
		podnetworkchaos := &v1alpha1.PodNetworkChaos{}
		namespacedName, err := controller.ParseNamespacedName(record.Id)
		if err != nil {
			return waitForApplySync, err
		}
		err = impl.Client.Get(ctx, namespacedName, podnetworkchaos)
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

		status := podnetworkchaos.Status
		if status.FailedMessage == "" && status.ObservedGeneration >= networkchaos.Status.Instances[record.Id] {
			return v1alpha1.Injected, nil
		}

		// Records still calls Apply when stopping an unconfirmed injection.
		if networkchaos.Status.Experiment.DesiredPhase == v1alpha1.StoppedPhase {
			return impl.Recover(ctx, index, records, obj)
		}

		if status.FailedMessage != "" {
			return waitForApplySync, errors.New(status.FailedMessage)
		}

		return waitForApplySync, nil
	}

	var pod v1.Pod
	namespacedName, err := controller.ParseNamespacedName(record.Id)
	if err != nil {
		return v1alpha1.NotInjected, err
	}
	err = impl.Client.Get(ctx, namespacedName, &pod)
	if err != nil {
		// TODO: handle this error
		return v1alpha1.NotInjected, err
	}

	source := networkchaos.Namespace + "/" + networkchaos.Name
	m := func() *podnetworkchaosmanager.PodNetworkManager {
		shouldInit := true

		if record.SelectorKey == ".Target" {
			for _, r := range records {
				if r.Id == record.Id && r.SelectorKey == "." {
					// Only init in the "." selector key so it won't be cleared
					// by another one with the same key in the ".Target"
					shouldInit = false
				}
			}
		}

		if shouldInit {
			return impl.builder.WithInit(source, types.NamespacedName{
				Namespace: pod.Namespace,
				Name:      pod.Name,
			})
		}

		return impl.builder.Build(source, types.NamespacedName{
			Namespace: pod.Namespace,
			Name:      pod.Name,
		})
	}()

	if record.SelectorKey == "." {
		// External targets are peers of the source pods only.
		externalTargets, err := netutils.ResolveCidrs(networkchaos.Spec.ExternalTargets)
		if err != nil {
			return v1alpha1.NotInjected, err
		}

		shouldCommit := false

		if networkchaos.Spec.Direction == v1alpha1.To || networkchaos.Spec.Direction == v1alpha1.Both {
			var targets []*v1alpha1.Record
			for _, record := range records {
				if record.SelectorKey == ".Target" {
					targets = append(targets, record)
				}
			}

			err := impl.SetPartition(ctx, m, targets, externalTargets, networkchaos, targetIPSetPostFix, v1alpha1.Output, networkchaos.Spec.Device)
			if err != nil {
				return v1alpha1.NotInjected, err
			}

			shouldCommit = true
		}

		if networkchaos.Spec.Direction == v1alpha1.From || networkchaos.Spec.Direction == v1alpha1.Both {
			var targets []*v1alpha1.Record
			for _, record := range records {
				if record.SelectorKey == ".Target" {
					targets = append(targets, record)
				}
			}

			err := impl.SetPartition(ctx, m, targets, externalTargets, networkchaos, targetIPSetPostFix, v1alpha1.Input, networkchaos.Spec.Device)
			if err != nil {
				return v1alpha1.NotInjected, err
			}

			shouldCommit = true
		}

		if shouldCommit {
			generationNumber, err := m.Commit(ctx, networkchaos)
			if err != nil {
				return v1alpha1.NotInjected, err
			}

			// modify the custom status
			networkchaos.Status.Instances[record.Id] = generationNumber
			return waitForApplySync, nil
		}

		return v1alpha1.Injected, nil
	} else if record.SelectorKey == ".Target" {
		shouldCommit := false

		if networkchaos.Spec.Direction == v1alpha1.From || networkchaos.Spec.Direction == v1alpha1.Both {
			var targets []*v1alpha1.Record
			for _, record := range records {
				if record.SelectorKey == "." {
					targets = append(targets, record)
				}
			}

			err := impl.SetPartition(ctx, m, targets, nil, networkchaos, sourceIPSetPostFix, v1alpha1.Output, networkchaos.Spec.TargetDevice)
			if err != nil {
				return v1alpha1.NotInjected, err
			}

			shouldCommit = true
		}

		if networkchaos.Spec.Direction == v1alpha1.To || networkchaos.Spec.Direction == v1alpha1.Both {
			var targets []*v1alpha1.Record
			for _, record := range records {
				if record.SelectorKey == "." {
					targets = append(targets, record)
				}
			}

			err := impl.SetPartition(ctx, m, targets, nil, networkchaos, sourceIPSetPostFix, v1alpha1.Input, networkchaos.Spec.TargetDevice)
			if err != nil {
				return v1alpha1.NotInjected, err
			}

			shouldCommit = true
		}

		if shouldCommit {
			generationNumber, err := m.Commit(ctx, networkchaos)
			if err != nil {
				return v1alpha1.NotInjected, err
			}

			// modify the custom status
			networkchaos.Status.Instances[record.Id] = generationNumber
			return waitForApplySync, nil
		}

		return v1alpha1.Injected, nil
	}
	impl.Log.Info("unknown selector key", "record", record)
	return v1alpha1.NotInjected, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	networkchaos, ok := obj.(*v1alpha1.NetworkChaos)
	if !ok {
		err := errors.New("chaos is not NetworkChaos")
		impl.Log.Error(err, "chaos is not NetworkChaos", "chaos", obj)
		return v1alpha1.Injected, err
	}
	if networkchaos.Status.Instances == nil {
		networkchaos.Status.Instances = make(map[string]int64)
	}

	record := records[index]
	phase := record.Phase

	if phase == waitForRecoverSync {
		podnetworkchaos := &v1alpha1.PodNetworkChaos{}
		namespacedName, err := controller.ParseNamespacedName(record.Id)
		if err != nil {
			return waitForRecoverSync, err
		}
		err = impl.Client.Get(ctx, namespacedName, podnetworkchaos)
		if err != nil {
			// TODO: handle this error
			if k8sError.IsNotFound(err) {
				return v1alpha1.NotInjected, nil
			}
			return waitForRecoverSync, err
		}

		if podnetworkchaos.Status.FailedMessage != "" {
			var pod v1.Pod
			if err := impl.Client.Get(ctx, namespacedName, &pod); err != nil {
				if k8sError.IsNotFound(err) {
					return v1alpha1.NotInjected, nil
				}
				return waitForRecoverSync, err
			}
			if pod.Status.Phase == v1.PodSucceeded || pod.Status.Phase == v1.PodFailed {
				return v1alpha1.NotInjected, nil
			}
			return waitForRecoverSync, errors.New(podnetworkchaos.Status.FailedMessage)
		}

		if podnetworkchaos.Status.ObservedGeneration >= networkchaos.Status.Instances[record.Id] {
			return v1alpha1.NotInjected, nil
		}

		return waitForRecoverSync, nil
	}

	var pod v1.Pod
	namespacedName, err := controller.ParseNamespacedName(record.Id)
	if err != nil {
		return phase, err
	}
	err = impl.Client.Get(ctx, namespacedName, &pod)
	if err != nil {
		// TODO: handle this error
		if k8sError.IsNotFound(err) {
			return v1alpha1.NotInjected, nil
		}
		return phase, err
	}

	source := networkchaos.Namespace + "/" + networkchaos.Name
	m := impl.builder.WithInit(source, types.NamespacedName{
		Namespace: pod.Namespace,
		Name:      pod.Name,
	})
	generationNumber, err := m.Commit(ctx, networkchaos)
	if err != nil {
		if err == podnetworkchaosmanager.ErrPodNotFound || err == podnetworkchaosmanager.ErrPodNotRunning {
			return v1alpha1.NotInjected, nil
		}

		if k8sError.IsForbidden(err) {
			if strings.Contains(err.Error(), "because it is being terminated") {
				return v1alpha1.NotInjected, nil
			}
		}
		return phase, err
	}

	// Other experiments may still have rules, but the Pod's network namespace is gone.
	if pod.Status.Phase == v1.PodSucceeded || pod.Status.Phase == v1.PodFailed {
		return v1alpha1.NotInjected, nil
	}

	// Now modify the custom status and phase
	networkchaos.Status.Instances[record.Id] = generationNumber
	return waitForRecoverSync, nil
}

func (impl *Impl) SetPartition(
	ctx context.Context,
	m *podnetworkchaosmanager.PodNetworkManager,
	targets []*v1alpha1.Record,
	externalTargets []netutils.Target,
	networkchaos *v1alpha1.NetworkChaos,
	ipSetPostFix string,
	chainDirection v1alpha1.ChainDirection,
	device string,
) error {
	pbChainDirection := pb.Chain_OUTPUT
	if chainDirection == v1alpha1.Input {
		pbChainDirection = pb.Chain_INPUT
	}
	if len(targets)+len(externalTargets) == 0 {
		impl.Log.Info("apply traffic control catch-all", "sources", m.Source)
		m.T.Append(v1alpha1.RawIptables{
			Name:              iptable.GenerateName(pbChainDirection, networkchaos),
			Direction:         chainDirection,
			Optional:          true,
			PartitionBehavior: networkchaos.Spec.PartitionBehavior,
			RawRuleSource:     v1alpha1.RawRuleSource{Source: m.Source},
			Device:            device,
			IPVersion:         v1alpha1.IPv4,
		})
		m.T.Append(v1alpha1.RawIptables{
			Name:              iptable.GenerateNameV6(pbChainDirection, networkchaos),
			Direction:         chainDirection,
			Optional:          true,
			PartitionBehavior: networkchaos.Spec.PartitionBehavior,
			RawRuleSource:     v1alpha1.RawRuleSource{Source: m.Source},
			Device:            device,
			IPVersion:         v1alpha1.IPv6,
		})
		return nil
	}

	targetPods := []v1.Pod{}
	for _, record := range targets {
		var pod v1.Pod
		namespacedName, err := controller.ParseNamespacedName(record.Id)
		if err != nil {
			// TODO: handle this error
			return err
		}
		err = impl.Client.Get(ctx, namespacedName, &pod)
		if err != nil {
			// TODO: handle this error
			return err
		}
		targetPods = append(targetPods, pod)
	}

	v4IPSets, v6IPSets := ipset.BuildIPSets(targetPods, externalTargets, networkchaos, ipSetPostFix, m.Source)
	v4DNSOnly, v6DNSOnly := ipset.FamilyFromDNSOnly(targetPods, externalTargets)

	if len(v4IPSets) > 0 {
		v4SetIPSet := ipset.BuildSetIPSet(v4IPSets, networkchaos, ipSetPostFix, m.Source)
		for _, s := range v4IPSets {
			m.T.Append(s)
		}
		m.T.Append(v4SetIPSet)
		m.T.Append(v1alpha1.RawIptables{
			Name:              iptable.GenerateName(pbChainDirection, networkchaos),
			Direction:         chainDirection,
			IPSets:            []string{v4SetIPSet.Name},
			Optional:          v4DNSOnly,
			PartitionBehavior: networkchaos.Spec.PartitionBehavior,
			RawRuleSource:     v1alpha1.RawRuleSource{Source: m.Source},
			Device:            device,
			IPVersion:         v1alpha1.IPv4,
		})
	}

	if len(v6IPSets) > 0 {
		v6SetIPSet := ipset.BuildSetIPSet(v6IPSets, networkchaos, "6_"+ipSetPostFix, m.Source)
		for _, s := range v6IPSets {
			m.T.Append(s)
		}
		m.T.Append(v6SetIPSet)
		m.T.Append(v1alpha1.RawIptables{
			Name:              iptable.GenerateNameV6(pbChainDirection, networkchaos),
			Direction:         chainDirection,
			IPSets:            []string{v6SetIPSet.Name},
			Optional:          v6DNSOnly,
			PartitionBehavior: networkchaos.Spec.PartitionBehavior,
			RawRuleSource:     v1alpha1.RawRuleSource{Source: m.Source},
			Device:            device,
			IPVersion:         v1alpha1.IPv6,
		})
	}

	return nil
}

func NewImpl(c client.Client, b *podnetworkchaosmanager.Builder, log logr.Logger) *Impl {
	return &Impl{
		Client:  c,
		builder: b,
		Log:     log.WithName("partition"),
	}
}
