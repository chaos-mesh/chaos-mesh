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

package finalizers

import (
	"context"
	"errors"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
)

// TestUpdateFinalizerRecordsRealError ensures that when the finalizer update
// fails, the emitted event carries the actual error message rather than a
// literal string. It guards against the regression where Err was set to the
// string "updateError.Error()" instead of the updateError.Error() call.
func TestUpdateFinalizerRecordsRealError(t *testing.T) {
	g := NewWithT(t)

	scheme := runtime.NewScheme()
	g.Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())

	// A non-conflict error so RetryOnConflict returns immediately.
	sentinel := errors.New("boom: cannot reach apiserver")

	base := fake.NewClientBuilder().WithScheme(scheme).Build()
	c := interceptor.NewClient(base, interceptor.Funcs{
		Get: func(_ context.Context, _ client.WithWatch, _ client.ObjectKey, _ client.Object, _ ...client.GetOption) error {
			return sentinel
		},
	})

	rec := recorder.NewDebugRecorder()
	chaos := &v1alpha1.PodChaos{ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"}}

	meta := ReconcilerMeta{
		Object:   &v1alpha1.PodChaos{},
		Client:   c,
		Recorder: rec,
		Log:      logr.Discard(),
	}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "test", Namespace: "default"}}

	// updateFinalizer swallows the update error (returns nil) after recording it.
	_, err := updateFinalizer(meta, chaos, req, []string{RecordFinalizer})
	g.Expect(err).NotTo(HaveOccurred())

	id := types.NamespacedName{Name: "test", Namespace: "default"}
	events := rec.Events[id]
	g.Expect(events).To(HaveLen(1))

	failed, ok := events[0].(recorder.Failed)
	g.Expect(ok).To(BeTrue(), "expected a recorder.Failed event")
	g.Expect(failed.Activity).To(Equal("update finalizer"))

	// The event must carry the real error, not the literal placeholder string.
	g.Expect(failed.Err).To(Equal(sentinel.Error()))
	g.Expect(failed.Err).NotTo(Equal("updateError.Error()"))
}
