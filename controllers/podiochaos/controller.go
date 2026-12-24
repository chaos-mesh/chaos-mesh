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

package podiochaos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/utils"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/chaosdaemon"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
	daemonclient "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/client"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
)

// Reconciler applys podioworkchaos
type Reconciler struct {
	client.Client
	Recorder record.EventRecorder

	Log                      logr.Logger
	ChaosDaemonClientBuilder *chaosdaemon.ClientBuilder
}

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	obj := &v1alpha1.PodIOChaos{}

	if err := r.Client.Get(ctx, req.NamespacedName, obj); err != nil {
		if apierrors.IsNotFound(err) {
			r.Log.Info("chaos not found")
		} else {
			// TODO: handle this error
			r.Log.Error(err, "unable to get chaos")
		}
		return ctrl.Result{}, nil
	}

	hasUnobservedTargets := len(obj.Status.Targets) == 0 && slices.ContainsFunc(obj.Spec.Actions, func(action v1alpha1.IOChaosAction) bool {
		return action.Target != nil || obj.Status.Pid == 0
	})
	if obj.Generation <= obj.Status.ObservedGeneration && obj.Status.FailedMessage == "" && !hasUnobservedTargets {
		r.Log.Info("the target pod has been up to date", "pod", obj.Namespace+"/"+obj.Name)
		return ctrl.Result{}, nil
	}

	if len(obj.Spec.Actions) > 0 {
		if err := controller.CheckInjectionNamespace(ctx, r.Client, obj.Namespace); err != nil {
			r.Log.Error(err, "cannot apply rules", "namespace", obj.Namespace)
			return ctrl.Result{Requeue: true}, nil
		}
	}

	r.Log.Info("updating io chaos", "pod", obj.Namespace+"/"+obj.Name, "spec", obj.Spec)

	pod := &v1.Pod{}

	err := r.Client.Get(ctx, types.NamespacedName{
		Name:      obj.Name,
		Namespace: obj.Namespace,
	}, pod)
	if err != nil {
		r.Log.Error(err, "fail to find pod")
		return ctrl.Result{}, nil
	}

	status := obj.Status.DeepCopy()
	pbClient, err := r.ChaosDaemonClientBuilder.Build(ctx, pod, &req.NamespacedName)
	if err != nil {
		status.FailedMessage = err.Error()
	} else {
		defer pbClient.Close()
		syncTargets(ctx, obj, pod, pbClient, status)
	}
	if status.FailedMessage != "" {
		r.Recorder.Event(obj, "Warning", "Failed", status.FailedMessage)
	}
	if !reflect.DeepEqual(obj.Status, *status) {
		persisted := false
		err = retry.RetryOnConflict(retry.DefaultBackoff, func() error {
			current := &v1alpha1.PodIOChaos{}
			if err := r.Client.Get(ctx, req.NamespacedName, current); err != nil {
				return client.IgnoreNotFound(err)
			}
			if current.UID != obj.UID {
				return nil
			}
			current.Status = *status
			if err := r.Client.Status().Update(ctx, current); err != nil {
				return client.IgnoreNotFound(err)
			}
			persisted = true
			return nil
		})
		if err != nil {
			return ctrl.Result{}, err
		}
		if !persisted {
			return ctrl.Result{}, nil
		}
	}
	return ctrl.Result{Requeue: status.FailedMessage != ""}, nil
}

func syncTargets(ctx context.Context, obj *v1alpha1.PodIOChaos, pod *v1.Pod, daemon daemonclient.ChaosDaemonClientInterface, status *v1alpha1.PodIOChaosStatus) {
	primary := obj.Spec.DefaultTarget()
	// Older PodIOChaos objects without a container name select the first container.
	if primary.Container == "" && len(pod.Status.ContainerStatuses) > 0 {
		primary.Container = pod.Status.ContainerStatuses[0].Name
	}
	states := status.Targets
	if len(states) == 0 && status.Pid != 0 {
		states = append(states, v1alpha1.PodIOTargetStatus{PodIOTarget: primary, Pid: status.Pid, StartTime: status.StartTime})
	}
	actions := make(map[v1alpha1.PodIOTarget][]v1alpha1.IOChaosAction, len(states))
	for _, state := range states {
		actions[state.PodIOTarget] = nil
	}
	for _, action := range obj.Spec.Actions {
		target := primary
		if action.Target != nil {
			target = action.Target.Canonical()
			action.Target = nil
		}
		if _, found := actions[target]; !found {
			states = append(states, v1alpha1.PodIOTargetStatus{PodIOTarget: target})
		}
		actions[target] = append(actions[target], action)
	}

	*status = v1alpha1.PodIOChaosStatus{ObservedGeneration: obj.Generation}
	for _, state := range states {
		rules := actions[state.PodIOTarget]
		err := syncTarget(ctx, daemon, pod, rules, &state)
		state.FailedMessage = ""
		if err != nil {
			state.FailedMessage = err.Error()
			if status.FailedMessage == "" {
				status.FailedMessage = state.FailedMessage
			}
		}
		if state.PodIOTarget == primary {
			status.Pid, status.StartTime = state.Pid, state.StartTime
		}
		if len(rules) != 0 || err != nil {
			status.Targets = append(status.Targets, state)
		}
	}
}

func syncTarget(ctx context.Context, daemon daemonclient.ChaosDaemonClientInterface, pod *v1.Pod, rules []v1alpha1.IOChaosAction, state *v1alpha1.PodIOTargetStatus) error {
	if len(rules) == 0 && state.Pid == 0 {
		return nil
	}
	containerID := ""
	if len(rules) > 0 {
		if len(pod.Status.ContainerStatuses) == 0 {
			return errors.Wrapf(utils.ErrContainerNotFound, "pod %s/%s has empty container status", pod.Namespace, pod.Name)
		}
		for _, container := range pod.Status.ContainerStatuses {
			if container.Name == state.Container {
				containerID = container.ContainerID
				break
			}
		}
		if containerID == "" {
			return errors.Errorf("cannot find container with name %s", state.Container)
		}
	}
	if rules == nil {
		rules = []v1alpha1.IOChaosAction{}
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	sum := sha256.New()
	sum.Write(data)
	sum.Write([]byte(containerID))
	hash := fmt.Sprintf("%x", sum.Sum(nil))
	if state.RulesHash == hash && state.FailedMessage == "" {
		return nil
	}
	res, err := daemon.ApplyIOChaos(ctx, &pb.ApplyIOChaosRequest{
		Actions: string(data), Volume: state.VolumeMountPath, ContainerId: containerID,
		Instance: state.Pid, StartTime: state.StartTime, EnterNS: true,
	})
	if err != nil {
		return errors.Wrapf(err, "failed to apply for pod %s/%s, container %s, mount %s", pod.Namespace, pod.Name, state.Container, state.VolumeMountPath)
	}
	state.Pid, state.StartTime, state.RulesHash = res.Instance, res.StartTime, hash
	return nil
}
