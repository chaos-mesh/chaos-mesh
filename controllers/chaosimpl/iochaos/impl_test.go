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

package iochaos

import (
	"context"
	"errors"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/iochaos/podiochaosmanager"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
)

func TestIOChaos(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "IO Chaos")
}

var _ = Describe("IO chaos synchronization", func() {
	const source = "test/experiment"
	const target = "test/app/main"
	key := client.ObjectKey{Namespace: "test", Name: "app"}
	ctx := context.Background()
	var (
		kube        client.Client
		impl        impltypes.ChaosImpl
		chaos       *v1alpha1.IOChaos
		pod         *corev1.Pod
		record      *v1alpha1.Record
		conflict    bool
		updateError error
	)

	DescribeTable("sets the Pod owner reference even when the client omits type metadata and propagates percent", func(ctx SpecContext, percent *int, expected int) {
		scheme := runtime.NewScheme()
		Expect(corev1.AddToScheme(scheme)).To(Succeed())
		Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "app", UID: "pod-uid"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}
		kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pod).
			WithInterceptorFuncs(interceptor.Funcs{
				Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil {
						return err
					}
					if pod, ok := obj.(*corev1.Pod); ok {
						pod.TypeMeta = metav1.TypeMeta{}
					}
					return nil
				},
			}).Build()
		log := logr.Discard()
		builder := podiochaosmanager.NewBuilder(podiochaosmanager.Params{
			Logger: log, Client: kube, Reader: kube, Scheme: scheme,
		})
		impl := NewImpl(kube, builder, log).Impl
		chaos := &v1alpha1.IOChaos{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "experiment"},
			Spec: v1alpha1.IOChaosSpec{
				Action: v1alpha1.IoFaults, VolumePath: "/data", Path: "**/records", Percent: percent, Errno: 5,
				Methods: []v1alpha1.IoMethod{v1alpha1.Read},
			},
		}
		records := []*v1alpha1.Record{{Id: "test/app/main", Phase: v1alpha1.NotInjected}}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))

		child := &v1alpha1.PodIOChaos{}
		Expect(kube.Get(ctx, client.ObjectKeyFromObject(pod), child)).To(Succeed())
		Expect(child.OwnerReferences).To(ConsistOf(metav1.OwnerReference{
			APIVersion: "v1", Kind: "Pod", Name: pod.Name, UID: pod.UID,
		}))
		Expect(child.Spec.Actions).To(HaveLen(1))
		Expect(child.Spec.Actions[0].Percent).To(Equal(expected))
	},
		Entry("explicit zero", new(0), 0),
		Entry("omitted percent", (*int)(nil), 100),
	)

	BeforeEach(func() {
		conflict, updateError = false, nil
		scheme := runtime.NewScheme()
		Expect(corev1.AddToScheme(scheme)).To(Succeed())
		Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())
		pod = &corev1.Pod{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
			ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name, UID: "pod-uid"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}
		kube = fake.NewClientBuilder().WithScheme(scheme).WithObjects(pod).
			WithStatusSubresource(&v1alpha1.PodIOChaos{}).
			WithInterceptorFuncs(interceptor.Funcs{
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					obj.SetGeneration(1)
					return c.Create(ctx, obj, opts...)
				},
				Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
					if updateError != nil {
						return updateError
					}
					if conflict {
						conflict = false
						latest := &v1alpha1.PodIOChaos{}
						Expect(c.Get(ctx, key, latest)).To(Succeed())
						latest.Spec.Actions = append(latest.Spec.Actions, v1alpha1.IOChaosAction{Source: "test/other"})
						latest.Generation++
						Expect(c.Update(ctx, latest)).To(Succeed())
						return apierrors.NewConflict(v1alpha1.SchemeGroupVersion.WithResource("podiochaos").GroupResource(), key.Name, errors.New("concurrent update"))
					}
					obj.SetGeneration(obj.GetGeneration() + 1)
					return c.Update(ctx, obj, opts...)
				},
			}).Build()
		logger := logr.Discard()
		builder := podiochaosmanager.NewBuilder(podiochaosmanager.Params{Logger: logger, Client: kube, Reader: kube, Scheme: scheme})
		impl = NewImpl(kube, builder, logger).Impl
		chaos = &v1alpha1.IOChaos{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "experiment"},
			Spec: v1alpha1.IOChaosSpec{
				Action: v1alpha1.IoFaults, VolumePath: "/data", Path: "**/records", Percent: new(0), Errno: 5,
				Methods: []v1alpha1.IoMethod{v1alpha1.Read},
			},
		}
		record = &v1alpha1.Record{Id: target, Phase: v1alpha1.NotInjected}
	})

	It("replaces only its own action on retry and waits for both applied and recovered generations", func() {
		records := []*v1alpha1.Record{record}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		child := &v1alpha1.PodIOChaos{}
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.OwnerReferences).To(ConsistOf(metav1.OwnerReference{
			APIVersion: "v1", Kind: "Pod", Name: key.Name, UID: pod.UID,
		}))
		Expect(child.Spec.Container).To(HaveValue(Equal("main")))
		Expect(child.Spec.VolumeMountPath).To(Equal("/data"))
		wantAction := v1alpha1.IOChaosAction{
			Type: v1alpha1.IoFaults, Filter: v1alpha1.Filter{Path: "**/records", Percent: 0, Methods: []v1alpha1.IoMethod{v1alpha1.Read}},
			Faults: []v1alpha1.IoFault{{Errno: 5, Weight: 1}}, Source: source,
			Target: &v1alpha1.PodIOTarget{Container: "main", VolumeMountPath: "/data"},
		}
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{wantAction}))
		Expect(chaos.Status.Instances).To(HaveKeyWithValue(target, int64(1)))

		conflict = true
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		other := v1alpha1.IOChaosAction{Source: "test/other"}
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{wantAction, other}))
		Expect(chaos.Status.Instances).To(HaveKeyWithValue(target, int64(3)))

		record.Phase = waitForApplySync
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		child.Status.Targets = []v1alpha1.PodIOTargetStatus{{PodIOTarget: child.Spec.DefaultTarget(), Pid: 31}}
		child.Status.ObservedGeneration = child.Generation
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.Injected))
		chaos.Status.Experiment.DesiredPhase = v1alpha1.StoppedPhase
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.Injected))

		record.Phase = v1alpha1.Injected
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForRecoverSync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{other}))
		Expect(chaos.Status.Instances).To(HaveKeyWithValue(target, int64(4)))
		record.Phase = waitForRecoverSync
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForRecoverSync))
		child.Status.ObservedGeneration = child.Generation
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
	})

	DescribeTable("withdraws an unconfirmed rule on stop", func(failedMessage string, observed bool) {
		records := []*v1alpha1.Record{record}
		otherAction := v1alpha1.IOChaosAction{Source: "test/other"}
		child := &v1alpha1.PodIOChaos{
			ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name, Generation: 1},
			Spec:       v1alpha1.PodIOChaosSpec{Actions: []v1alpha1.IOChaosAction{otherAction}},
		}
		Expect(kube.Create(ctx, child)).To(Succeed())
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		record.Phase = waitForApplySync
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		if observed {
			child.Status = v1alpha1.PodIOChaosStatus{ObservedGeneration: child.Generation, FailedMessage: failedMessage}
			Expect(kube.Status().Update(ctx, child)).To(Succeed())
		}

		chaos.Status.Experiment.DesiredPhase = v1alpha1.StoppedPhase
		updateError = errors.New("cannot withdraw rule")
		phase, err := impl.Apply(ctx, 0, records, chaos)
		Expect(err).To(MatchError(updateError))
		Expect(phase).To(Equal(waitForApplySync))

		updateError = nil
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForRecoverSync))
		record.Phase = waitForRecoverSync
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{otherAction}))
		Expect(chaos.Status.Instances[target]).To(Equal(child.Generation))

		child.Status = v1alpha1.PodIOChaosStatus{ObservedGeneration: child.Generation, FailedMessage: "recovery failed"}
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		phase, err = impl.Recover(ctx, 0, records, chaos)
		Expect(err).To(MatchError("recovery failed"))
		Expect(phase).To(Equal(waitForRecoverSync))
		child.Status.FailedMessage = ""
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
	},
		Entry("after injection failed", "injection failed", true),
		Entry("while injection is pending", "", false),
		Entry("while waiting for a process ID", "", true),
	)

	It("uses 100 percent when percent is omitted", func() {
		chaos.Spec.Percent = nil
		Expect(impl.Apply(ctx, 0, []*v1alpha1.Record{record}, chaos)).To(Equal(waitForApplySync))
		child := &v1alpha1.PodIOChaos{}
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(HaveLen(1))
		Expect(child.Spec.Actions[0].Percent).To(Equal(100))
	})

	It("surfaces daemon failures and distinguishes disappearance during synchronization", func() {
		records := []*v1alpha1.Record{record}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		child := &v1alpha1.PodIOChaos{}
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		child.Status.ObservedGeneration = child.Generation
		child.Status.FailedMessage = "daemon did not apply the requested actions"
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		record.Phase = waitForApplySync
		phase, err := impl.Apply(ctx, 0, records, chaos)
		Expect(phase).To(Equal(waitForApplySync))
		Expect(err).To(MatchError(child.Status.FailedMessage))
		record.Phase = waitForRecoverSync
		phase, err = impl.Recover(ctx, 0, records, chaos)
		Expect(phase).To(Equal(waitForRecoverSync))
		Expect(err).To(MatchError(child.Status.FailedMessage))
		Expect(kube.Delete(ctx, child)).To(Succeed())
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
		record.Phase = waitForApplySync
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
		chaos.Status.Experiment.DesiredPhase = v1alpha1.StoppedPhase
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
		Expect(apierrors.IsNotFound(kube.Get(ctx, key, child))).To(BeTrue())
	})

	It("keeps the recorded generation when recovery cannot be persisted", func() {
		records := []*v1alpha1.Record{record}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		record.Phase = v1alpha1.Injected
		updateError = errors.New("update unavailable")
		phase, err := impl.Recover(ctx, 0, records, chaos)
		Expect(phase).To(Equal(v1alpha1.Injected))
		Expect(err).To(MatchError(updateError))
		Expect(chaos.Status.Instances).To(HaveKeyWithValue(target, int64(1)))
		Expect(kube.Delete(ctx, pod)).To(Succeed())
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
	})
	It("reports an invalid target when requesting or waiting for recovery", func() {
		record.Id = "invalid"
		for _, expected := range []v1alpha1.Phase{v1alpha1.Injected, waitForRecoverSync} {
			record.Phase = expected
			phase, err := impl.Recover(ctx, 0, []*v1alpha1.Record{record}, chaos)
			Expect(err).To(HaveOccurred())
			Expect(phase).To(Equal(expected))
		}
	})

	It("keeps both selected containers when they mount the same path", func() {
		records := []*v1alpha1.Record{record, {Id: "test/app/sidecar", Phase: v1alpha1.NotInjected}}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		Expect(impl.Apply(ctx, 1, records, chaos)).To(Equal(waitForApplySync))
		child := &v1alpha1.PodIOChaos{}
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Container).To(HaveValue(Equal("main")))
		Expect(child.Spec.Actions).To(HaveLen(2))
		Expect(child.Spec.Actions[0].Target).To(HaveValue(Equal(child.Spec.DefaultTarget())))
		sidecar := v1alpha1.PodIOTarget{Container: "sidecar", VolumeMountPath: "/data"}
		Expect(child.Spec.Actions[1].Target).To(HaveValue(Equal(sidecar)))
		Expect(impl.Apply(ctx, 1, records, chaos)).To(Equal(waitForApplySync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(HaveLen(2))

		child.Status.ObservedGeneration = child.Generation
		child.Status.FailedMessage = "sidecar failed"
		child.Status.Targets = []v1alpha1.PodIOTargetStatus{
			{PodIOTarget: child.Spec.DefaultTarget(), Pid: 10},
			{PodIOTarget: sidecar, FailedMessage: "sidecar failed"},
		}
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		records[0].Phase, records[1].Phase = waitForApplySync, waitForApplySync
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.Injected))
		phase, err := impl.Apply(ctx, 1, records, chaos)
		Expect(phase).To(Equal(waitForApplySync))
		Expect(err).To(MatchError("sidecar failed"))

		record.Phase = v1alpha1.Injected
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForRecoverSync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(HaveLen(1))
		Expect(child.Spec.Actions[0].Target).To(HaveValue(Equal(sidecar)))
		child.Status.ObservedGeneration = child.Generation
		child.Status.Targets = child.Status.Targets[1:]
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		record.Phase = waitForRecoverSync
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
	})

	DescribeTable("recovers misplaced actions left on another target by an older controller", func(container, volume string) {
		child := &v1alpha1.PodIOChaos{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
			Spec: v1alpha1.PodIOChaosSpec{Container: &container, VolumeMountPath: volume,
				Actions: []v1alpha1.IOChaosAction{{Source: source}, {Source: "test/other"}}}}
		Expect(kube.Create(ctx, child)).To(Succeed())
		record.Phase = v1alpha1.Injected
		records := []*v1alpha1.Record{record}
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(prepareLegacyRecovery))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(HaveLen(2))

		record.Phase = prepareLegacyRecovery
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForLegacyRecoverSync))
		// Restart after the child write, before the parent persists the new phase.
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForLegacyRecoverSync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{{Source: "test/other"}}))
		child.Status.ObservedGeneration = child.Generation
		child.Status.FailedMessage = "legacy update failed"
		child.Status.Targets = []v1alpha1.PodIOTargetStatus{{PodIOTarget: child.Spec.DefaultTarget(), Pid: 19, FailedMessage: child.Status.FailedMessage}}
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		record.Phase = waitForLegacyRecoverSync
		phase, err := impl.Recover(ctx, 0, records, chaos)
		Expect(phase).To(Equal(waitForLegacyRecoverSync))
		Expect(err).To(MatchError("legacy update failed"))
		child.Status.FailedMessage, child.Status.Targets[0].FailedMessage = "", ""
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
	},
		Entry("on another volume", "main", "/more"),
		Entry("on another container at the same mount path", "sidecar", "/data"),
	)

	DescribeTable("cleans up the old mount before completing a displaced apply", func(phase v1alpha1.Phase, desired v1alpha1.DesiredPhase) {
		container := "sidecar"
		child := &v1alpha1.PodIOChaos{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
			Spec: v1alpha1.PodIOChaosSpec{Container: &container, VolumeMountPath: "/data",
				Actions: []v1alpha1.IOChaosAction{{Source: source}, {Source: "test/other"}}}}
		Expect(kube.Create(ctx, child)).To(Succeed())
		record.Phase, chaos.Status.Experiment.DesiredPhase = phase, desired
		records := []*v1alpha1.Record{record}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(prepareLegacyRecovery))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(HaveLen(2))
		record.Phase = prepareLegacyRecovery
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForLegacyRecoverSync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{{Source: "test/other"}}))
	},
		Entry("on stop while waiting for a legacy apply", waitForApplySync, v1alpha1.StoppedPhase),
		Entry("on applying the rule to its intended target again", v1alpha1.NotInjected, v1alpha1.RunningPhase),
	)

	It("preserves the active default container's legacy rule when recovering another selected container", func() {
		container := "sidecar"
		child := &v1alpha1.PodIOChaos{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
			Spec: v1alpha1.PodIOChaosSpec{Container: &container, VolumeMountPath: "/data",
				Actions: []v1alpha1.IOChaosAction{{Source: source}, {Source: "test/other"}}}}
		Expect(kube.Create(ctx, child)).To(Succeed())
		record.Phase = v1alpha1.Injected
		records := []*v1alpha1.Record{record, {Id: "test/app/sidecar", Phase: v1alpha1.Injected}}
		Expect(impl.Recover(ctx, 0, records, chaos)).To(Equal(waitForRecoverSync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		primary := child.Spec.DefaultTarget()
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{{Source: source, Target: &primary}, {Source: "test/other"}}))
		Expect(impl.Recover(ctx, 1, records, chaos)).To(Equal(waitForRecoverSync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		Expect(child.Spec.Actions).To(Equal([]v1alpha1.IOChaosAction{{Source: "test/other"}}))
	})

	It("waits until the target process has observed the generation containing this source", func() {
		container := "main"
		child := &v1alpha1.PodIOChaos{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
			Spec: v1alpha1.PodIOChaosSpec{Container: &container, VolumeMountPath: "/data",
				Actions: []v1alpha1.IOChaosAction{{Source: "test/other"}}}}
		Expect(kube.Create(ctx, child)).To(Succeed())
		child.Status.ObservedGeneration = child.Generation
		primary := child.Spec.DefaultTarget()
		child.Status.Targets = []v1alpha1.PodIOTargetStatus{{PodIOTarget: primary, Pid: 31}}
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		chaos.Status.Instances = map[string]int64{target: child.Generation}
		child.Spec.Actions = append(child.Spec.Actions, v1alpha1.IOChaosAction{Target: &primary, Source: source})
		Expect(kube.Update(ctx, child)).To(Succeed())
		record.Phase = waitForApplySync
		records := []*v1alpha1.Record{record}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		Expect(kube.Get(ctx, key, child)).To(Succeed())
		child.Status.ObservedGeneration = child.Generation
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.Injected))
	})

	It("requires a running process to acknowledge an unscoped legacy rule", func() {
		container := "main"
		child := &v1alpha1.PodIOChaos{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
			Spec: v1alpha1.PodIOChaosSpec{Container: &container, VolumeMountPath: "/data", Actions: []v1alpha1.IOChaosAction{{Source: source}}}}
		Expect(kube.Create(ctx, child)).To(Succeed())
		child.Status.ObservedGeneration = child.Generation
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		chaos.Status.Instances = map[string]int64{target: child.Generation}
		record.Phase = waitForApplySync
		records := []*v1alpha1.Record{record}
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(waitForApplySync))
		child.Status.Pid = 31
		Expect(kube.Status().Update(ctx, child)).To(Succeed())
		Expect(impl.Apply(ctx, 0, records, chaos)).To(Equal(v1alpha1.Injected))
	})

	It("surfaces a pod-wide error over a stale per-target error", func() {
		container := "main"
		primary := v1alpha1.PodIOTarget{Container: container, VolumeMountPath: "/data"}
		child := &v1alpha1.PodIOChaos{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name},
			Spec: v1alpha1.PodIOChaosSpec{Container: &container, VolumeMountPath: "/data",
				Actions: []v1alpha1.IOChaosAction{{Target: &primary, Source: source}}}}
		Expect(kube.Create(ctx, child)).To(Succeed())
		child.Status.FailedMessage = "daemon client unavailable"
		child.Status.Targets = []v1alpha1.PodIOTargetStatus{{PodIOTarget: primary, FailedMessage: "stale target error"}}
		Expect(kube.Status().Update(ctx, child)).To(Succeed())

		records := []*v1alpha1.Record{record}
		record.Phase = waitForApplySync
		phase, err := impl.Apply(ctx, 0, records, chaos)
		Expect(phase).To(Equal(waitForApplySync))
		Expect(err).To(MatchError("daemon client unavailable"))

		record.Phase = waitForRecoverSync
		phase, err = impl.Recover(ctx, 0, records, chaos)
		Expect(phase).To(Equal(waitForRecoverSync))
		Expect(err).To(MatchError("daemon client unavailable"))
	})

})
