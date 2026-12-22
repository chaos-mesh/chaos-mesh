// Copyright Chaos Mesh Authors.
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

package networkchaos_test

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/networkchaos/podnetworkchaosmanager"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/networkchaos/trafficcontrol"
	"github.com/chaos-mesh/chaos-mesh/controllers/common/condition"
	"github.com/chaos-mesh/chaos-mesh/controllers/common/desiredphase"
	"github.com/chaos-mesh/chaos-mesh/controllers/common/finalizers"
	"github.com/chaos-mesh/chaos-mesh/controllers/common/pipeline"
	"github.com/chaos-mesh/chaos-mesh/controllers/common/records"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
)

// A failed injection must not have to succeed before deletion can withdraw it.
func TestNetworkChaosDeleteAfterFailedApply(t *testing.T) {
	g := NewWithT(t)
	ctx := t.Context()
	scheme := runtime.NewScheme()
	g.Expect(corev1.AddToScheme(scheme)).To(Succeed())
	g.Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "source"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, PodIP: "192.0.2.10"},
	}
	podKey := client.ObjectKeyFromObject(pod)
	parent := &v1alpha1.NetworkChaos{
		ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "delay", UID: "delay-uid"},
		Spec: v1alpha1.NetworkChaosSpec{
			Action: v1alpha1.DelayAction, Direction: v1alpha1.To, Device: "net1",
			TcParameter: v1alpha1.TcParameter{Delay: &v1alpha1.DelaySpec{Latency: "20ms"}},
		},
	}
	// Start immediately after selection; let the real records controller persist each phase.
	parent.Status.Experiment.Records = []*v1alpha1.Record{{Id: podKey.String(), SelectorKey: ".", Phase: v1alpha1.NotInjected}}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(parent)}
	child := &v1alpha1.PodNetworkChaos{
		ObjectMeta: metav1.ObjectMeta{Namespace: pod.Namespace, Name: pod.Name, Generation: 1},
		Status:     v1alpha1.PodNetworkChaosStatus{ObservedGeneration: 1},
	}
	// The fake client does not advance metadata.generation on spec writes.
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pod, parent, child).
		WithStatusSubresource(child).WithInterceptorFuncs(interceptor.Funcs{
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if next, ok := obj.(*v1alpha1.PodNetworkChaos); ok {
				next.Generation++ // The only child updates are rule installation and withdrawal.
			}
			return c.Update(ctx, obj, opts...)
		},
	}).Build()
	log := logr.Discard()
	events := recorder.NewDebugRecorder()
	builder := podnetworkchaosmanager.NewBuilder(podnetworkchaosmanager.Params{Client: kube, Reader: kube, Scheme: scheme, Logger: log})
	obj := &v1alpha1.NetworkChaos{}
	meta := finalizers.ReconcilerMeta{Object: obj, Client: kube, Recorder: events, Log: log}
	// Same order as common.AllSteps, using in-memory recorders instead of a manager.
	pipe := pipeline.NewPipeline(&pipeline.Context{Logger: log})
	step := func(r reconcile.Reconciler) pipeline.Step {
		return func(*pipeline.Context) reconcile.Reconciler { return r }
	}
	pipe.AddSteps(
		step(&finalizers.InitReconciler{ReconcilerMeta: meta}),
		step(&desiredphase.Reconciler{Object: obj, Client: kube, Recorder: events, Log: log}),
		step(&condition.Reconciler{Object: obj, Client: kube, Recorder: record.NewFakeRecorder(20), Log: log}),
		step(&records.Reconciler{Object: obj, Client: kube, Reader: kube, Recorder: events, Log: log, Impl: trafficcontrol.NewImpl(kube, builder, log)}),
		step(&finalizers.CleanReconciler{ReconcilerMeta: meta}),
	)
	reconcileOnce := func() ctrl.Result {
		t.Helper()
		result, err := pipe.Reconcile(ctx, req)
		g.Expect(err).NotTo(HaveOccurred())
		return result
	}
	reconcileOnce()
	g.Expect(kube.Get(ctx, podKey, child)).To(Succeed())
	g.Expect(child.Spec.TrafficControls).To(HaveLen(1))
	g.Expect(child.Spec.TrafficControls[0].Source).To(Equal(req.NamespacedName.String()))
	applyGeneration := child.Generation
	// Model a daemon that always fails this rule, but can apply a clean spec.
	child.Status.ObservedGeneration = applyGeneration
	child.Status.FailedMessage = "daemon could not install delay"
	g.Expect(kube.Status().Update(ctx, child)).To(Succeed())
	g.Expect(reconcileOnce().Requeue).To(BeTrue())
	g.Expect(kube.Get(ctx, req.NamespacedName, parent)).To(Succeed())
	g.Expect(parent.Status.Experiment.DesiredPhase).To(Equal(v1alpha1.RunningPhase))
	g.Expect(parent.Status.Experiment.Records[0].Phase).To(Equal(v1alpha1.Phase("Not Injected/Wait")))
	g.Expect(parent.Status.Instances[podKey.String()]).To(Equal(applyGeneration))
	g.Expect(parent.Finalizers).To(ContainElement(finalizers.RecordFinalizer))
	g.Expect(kube.Delete(ctx, parent)).To(Succeed())

	// The failed rule must be withdrawn without ever acknowledging injection.
	reconcileOnce()
	g.Expect(kube.Get(ctx, req.NamespacedName, parent)).To(Succeed())
	g.Expect(parent.DeletionTimestamp).NotTo(BeNil())
	g.Expect(parent.Status.Experiment.DesiredPhase).To(Equal(v1alpha1.StoppedPhase))
	rec := parent.Status.Experiment.Records[0]
	g.Expect(rec.Phase).To(Equal(v1alpha1.Phase("Injected/Wait")))
	g.Expect(rec.InjectedCount).To(BeZero())
	g.Expect(rec.RecoveredCount).To(BeZero())
	g.Expect(kube.Get(ctx, podKey, child)).To(Succeed())
	g.Expect(child.Spec.TrafficControls).To(BeEmpty())
	g.Expect(child.Generation).To(BeNumerically(">", applyGeneration))
	g.Expect(parent.Status.Instances[podKey.String()]).To(Equal(child.Generation))

	// A stale acknowledgement must not release the finalizer.
	child.Status.FailedMessage = ""
	g.Expect(kube.Status().Update(ctx, child)).To(Succeed())
	reconcileOnce()
	g.Expect(kube.Get(ctx, req.NamespacedName, parent)).To(Succeed())
	g.Expect(parent.Finalizers).To(ContainElement(finalizers.RecordFinalizer))

	child.Status.ObservedGeneration = child.Generation
	g.Expect(kube.Status().Update(ctx, child)).To(Succeed())
	reconcileOnce()
	g.Expect(apierrors.IsNotFound(kube.Get(ctx, req.NamespacedName, parent))).To(BeTrue())
}
