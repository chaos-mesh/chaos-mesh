// Copyright 2026 Chaos Mesh Authors.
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

package nodevolumepath

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/selector/container"
)

func TestSelectResolvesHostPathCSIPVCAndEmptyDir(t *testing.T) {
	g := NewWithT(t)
	scheme := runtime.NewScheme()
	g.Expect(v1.AddToScheme(scheme)).To(Succeed())

	podObj := &v1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "db-0", Namespace: "default", Labels: map[string]string{"app": "db"}},
		Spec: v1.PodSpec{
			Containers: []v1.Container{
				{
					Name: "milvus",
					VolumeMounts: []v1.VolumeMount{
						{Name: "host-vol", MountPath: "/host-data"},
						{Name: "csi-vol", MountPath: "/milvus/data"},
						{Name: "nvme-cache", MountPath: "/var/cache/nvme"},
						{Name: "tmpfs-vol", MountPath: "/dev/shm"},
					},
				},
			},
			Volumes: []v1.Volume{
				{Name: "host-vol", VolumeSource: v1.VolumeSource{HostPath: &v1.HostPathVolumeSource{Path: "/mnt/node/data"}}},
				{Name: "csi-vol", VolumeSource: v1.VolumeSource{PersistentVolumeClaim: &v1.PersistentVolumeClaimVolumeSource{ClaimName: "pvc-csi"}}},
				{Name: "nvme-cache", VolumeSource: v1.VolumeSource{EmptyDir: &v1.EmptyDirVolumeSource{}}},
				{Name: "tmpfs-vol", VolumeSource: v1.VolumeSource{EmptyDir: &v1.EmptyDirVolumeSource{Medium: v1.StorageMediumMemory}}},
			},
		},
		Status: v1.PodStatus{Phase: v1.PodRunning},
	}
	pvcObj := &v1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "pvc-csi", Namespace: "default"},
		Spec:       v1.PersistentVolumeClaimSpec{VolumeName: "pv-csi"},
		Status:     v1.PersistentVolumeClaimStatus{Phase: v1.ClaimBound},
	}
	pvObj := &v1.PersistentVolume{
		ObjectMeta: metav1.ObjectMeta{Name: "pv-csi"},
		Spec: v1.PersistentVolumeSpec{
			PersistentVolumeSource: v1.PersistentVolumeSource{
				CSI: &v1.CSIPersistentVolumeSource{Driver: "ebs.csi.aws.com", VolumeHandle: "vol-123"},
			},
		},
	}

	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(podObj, pvcObj, pvObj).Build()
	containerSel := container.New(container.Params{Client: kube, Reader: kube})
	sel := New(Params{ContainerSelector: containerSel, Client: kube, Reader: kube})

	selectorFor := func(volumeName string) *v1alpha1.ContainerNodeVolumePathSelector {
		return &v1alpha1.ContainerNodeVolumePathSelector{
			ContainerSelector: v1alpha1.ContainerSelector{
				PodSelector: v1alpha1.PodSelector{
					Mode: v1alpha1.AllMode,
					Selector: v1alpha1.PodSelectorSpec{
						GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
							Namespaces:     []string{"default"},
							LabelSelectors: map[string]string{"app": "db"},
						},
					},
				},
				ContainerNames: []string{"milvus"},
			},
			VolumeName: volumeName,
		}
	}

	ctx := context.Background()

	hostTargets, err := sel.Select(ctx, selectorFor("host-vol"))
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(hostTargets).To(HaveLen(1))
	g.Expect(hostTargets[0].Id()).To(Equal("default/db-0/milvus//mnt/node/data"))

	csiTargets, err := sel.Select(ctx, selectorFor("csi-vol"))
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(csiTargets).To(HaveLen(1))
	g.Expect(csiTargets[0].Id()).To(Equal("default/db-0/milvus/container:/milvus/data"))

	emptyDirTargets, err := sel.Select(ctx, selectorFor("nvme-cache"))
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(emptyDirTargets).To(HaveLen(1))
	g.Expect(emptyDirTargets[0].Id()).To(Equal("default/db-0/milvus/container:/var/cache/nvme"))

	_, err = sel.Select(ctx, selectorFor("tmpfs-vol"))
	g.Expect(err).To(MatchError(ContainSubstring("memory-backed emptyDir")))
}
