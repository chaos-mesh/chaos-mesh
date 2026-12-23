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

package diskloss

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/gomega"
	compute "google.golang.org/api/compute/v1"
	"google.golang.org/api/option"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func TestDiskLossMultipleDisks(t *testing.T) {
	g := NewWithT(t)

	original := []*compute.AttachedDisk{
		{DeviceName: "disk-a", Source: "disks/disk-a", Mode: "READ_WRITE", AutoDelete: true, Boot: true},
		{DeviceName: "disk-b", Source: "disks/disk-b", Mode: "READ_WRITE"},
	}
	attached := append([]*compute.AttachedDisk{}, original...)
	denyDetach := false

	// Like Compute Engine, the server refuses to attach a disk that is already attached.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fail := func(message string) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"error":{"message":%q}}`, message)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/detachDisk"):
			if denyDetach {
				fail("detach denied")
				return
			}
			name := r.URL.Query().Get("deviceName")
			for i, disk := range attached {
				if disk.DeviceName == name {
					attached = append(attached[:i:i], attached[i+1:]...)
					break
				}
			}
			fmt.Fprint(w, "{}")
		case strings.HasSuffix(r.URL.Path, "/attachDisk"):
			disk := &compute.AttachedDisk{}
			if err := json.NewDecoder(r.Body).Decode(disk); err != nil {
				t.Errorf("decode attached disk: %v", err)
			}
			for _, existing := range attached {
				if existing.DeviceName == disk.DeviceName {
					fail(disk.DeviceName + " is already attached")
					return
				}
			}
			attached = append(attached, disk)
			fmt.Fprint(w, "{}")
		default:
			if err := json.NewEncoder(w).Encode(&compute.Instance{Disks: attached}); err != nil {
				t.Errorf("encode instance: %v", err)
			}
		}
	}))
	t.Cleanup(server.Close)
	cleanup := mock.With("MockGCPComputeOptions", []option.ClientOption{option.WithEndpoint(server.URL + "/"), option.WithoutAuthentication()})
	t.Cleanup(func() { NewWithT(t).Expect(cleanup()).To(Succeed()) })

	selector, err := json.Marshal(v1alpha1.GCPSelector{Project: "p", Zone: "z", Instance: "i", DeviceNames: []string{"disk-a", "disk-b"}})
	g.Expect(err).NotTo(HaveOccurred())
	records := []*v1alpha1.Record{{Id: string(selector)}}
	chaos := &v1alpha1.GCPChaos{Spec: v1alpha1.GCPChaosSpec{Action: v1alpha1.DiskLoss}}
	impl := NewImpl(fake.NewClientBuilder().Build(), logr.Discard())

	denyDetach = true
	_, err = impl.Apply(t.Context(), 0, records, chaos)
	g.Expect(err).To(MatchError(ContainSubstring("detach denied")))
	denyDetach = false

	// The second round is what pausing and resuming the experiment does.
	for range 2 {
		g.Expect(impl.Apply(t.Context(), 0, records, chaos)).To(Equal(v1alpha1.Injected))
		g.Expect(chaos.Status.AttachedDisksStrings).To(HaveLen(2))
		g.Expect(attached).To(BeEmpty())

		g.Expect(impl.Recover(t.Context(), 0, records, chaos)).To(Equal(v1alpha1.NotInjected))
		g.Expect(attached).To(Equal(original))
	}
}
