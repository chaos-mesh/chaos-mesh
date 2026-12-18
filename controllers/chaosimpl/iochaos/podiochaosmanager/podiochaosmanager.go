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

package podiochaosmanager

import (
	"context"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	v1 "k8s.io/api/core/v1"
	k8sError "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

var (
	// ErrPodNotFound means operate pod may be deleted(almostly)
	ErrPodNotFound = errors.New("pod not found")

	ErrLegacyTarget = errors.New("rule is active on another legacy target")

	// ErrPodNotRunning means operate pod may be not working
	// and it's non-sense to make changes on it.
	ErrPodNotRunning = errors.New("pod not running")
)

// PodIOManager will save all the related podiochaos
type PodIOManager struct {
	Source string

	Log logr.Logger
	client.Client
	client.Reader
	scheme *runtime.Scheme

	Key           types.NamespacedName
	Target        v1alpha1.PodIOTarget
	Action        *v1alpha1.IOChaosAction
	RecoverLegacy bool
}

// CommitResponse is a tuple (Key, Err)
type CommitResponse struct {
	Key types.NamespacedName
	Err error
}

// Commit will update all modifications to the cluster
func (m *PodIOManager) Commit(ctx context.Context, records []*v1alpha1.Record) (int64, error) {
	m.Log.Info("running modification on pod", "key", m.Key, "modification", m.Target)
	updateError := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		chaos := &v1alpha1.PodIOChaos{}

		err := m.Client.Get(ctx, m.Key, chaos)
		if err != nil {
			if !k8sError.IsNotFound(err) {
				m.Log.Error(err, "error while getting podiochaos")
				return err
			}

			err := m.CreateNewPodIOChaos(ctx, records)
			if err != nil {
				m.Log.Error(err, "error while creating new podiochaos")
				return err
			}

			return nil
		}

		if err := m.setRules(&chaos.Spec, records); err != nil {
			return err
		}
		return m.Client.Update(ctx, chaos)
	})
	if updateError != nil {
		return 0, updateError
	}

	chaos := &v1alpha1.PodIOChaos{}
	err := m.Reader.Get(ctx, m.Key, chaos)
	if err != nil {
		m.Log.Error(err, "error while getting the latest generation number")
		return 0, err
	}
	return chaos.GetGeneration(), nil
}

func (m *PodIOManager) CreateNewPodIOChaos(ctx context.Context, records []*v1alpha1.Record) error {
	var err error
	chaos := &v1alpha1.PodIOChaos{}

	pod := v1.Pod{}
	err = m.Client.Get(ctx, m.Key, &pod)
	if err != nil {
		if !k8sError.IsNotFound(err) {
			m.Log.Error(err, "error while finding pod")
			return err
		}

		m.Log.Info("pod not found", "key", m.Key, "error", err.Error())
		err = ErrPodNotFound
		return err
	}

	if pod.Status.Phase != v1.PodRunning {
		m.Log.Info("pod is not running", "key", m.Key)
		err = ErrPodNotRunning
		return err
	}

	chaos.Name = m.Key.Name
	chaos.Namespace = m.Key.Namespace
	chaos.OwnerReferences = []metav1.OwnerReference{
		{
			APIVersion: v1.SchemeGroupVersion.String(),
			Kind:       "Pod",
			Name:       pod.Name,
			UID:        pod.UID,
		},
	}
	if err := m.setRules(&chaos.Spec, records); err != nil {
		return err
	}
	return m.Client.Create(ctx, chaos)
}
