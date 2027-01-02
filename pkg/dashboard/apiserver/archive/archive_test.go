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

package archive

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/pkg/errors"
	"gorm.io/gorm"
	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	config "github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/types"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/core"
)

// MockExperimentStore is a mock type for ExperimentStore
type MockExperimentStore struct {
	core.ExperimentStore
	experiment *core.Experiment
}

// MockScheduleStore is a mock type for ScheduleStore
type MockScheduleStore struct {
	core.ScheduleStore
}

func TestEvent(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "types.Archive Suite")
}

func (m *MockExperimentStore) ListMeta(_ context.Context, kind, _, _ string, _ bool, _ ...string) ([]*core.ExperimentMeta, error) {
	var res []*core.ExperimentMeta
	var err error
	if kind == "testKind" {
		expMeta := &core.ExperimentMeta{
			UID:        "testUID",
			Kind:       "testKind",
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
		}
		res = append(res, expMeta)
	} else {
		err = errors.New("test err")
	}
	return res, err
}

func (m *MockExperimentStore) FindByUID(_ context.Context, uid string) (*core.Experiment, error) {
	if m.experiment != nil && uid == m.experiment.UID {
		return m.experiment, nil
	}
	if uid == "testErrRecordNotFound" {
		return nil, gorm.ErrRecordNotFound
	}
	return nil, errors.New("test err")
}

func (m *MockScheduleStore) ListMeta(_ context.Context, _, name string, _ bool) ([]*core.ScheduleMeta, error) {
	var res []*core.ScheduleMeta
	var err error
	if name == "testScheduleName" {
		schMeta := &core.ScheduleMeta{
			UID:        "testUID",
			Kind:       "testKind",
			Name:       "testScheduleName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
		}
		res = append(res, schMeta)
	} else {
		err = errors.New("test err")
	}
	return res, err
}

func (m *MockScheduleStore) FindByUID(_ context.Context, UID string) (*core.Schedule, error) {
	var res *core.Schedule
	var err error
	switch UID {
	case "testPodChaos":
		sch := v1alpha1.Schedule{}
		jsonStr, _ := json.Marshal(sch)
		res = &core.Schedule{
			UID:        UID,
			Kind:       v1alpha1.KindPodChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Schedule:   string(jsonStr),
		}
	case "testErrRecordNotFound":
		err = gorm.ErrRecordNotFound
	default:
		err = errors.New("test err")
	}
	return res, err
}

var _ = Describe("event", func() {
	var router *gin.Engine
	var mockExpStore *MockExperimentStore

	BeforeEach(func() {
		mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
			return attrs.Verb == "list" || attrs.Verb == "get"
		})

		mockExpStore = new(MockExperimentStore)
		mockSchStore := new(MockScheduleStore)

		s := Service{
			experimentStore: mockExpStore,
			scheduleStore:   mockSchStore,
			eventStore:      nil,
			conf: &config.ChaosDashboardConfig{
				ClusterScoped: true,
			},
		}
		router = gin.Default()
		Register(router.Group("/api"), &s)
	})

	Context("List", func() {
		It("success", func() {
			response := []types.Archive{
				{
					UID:       "testUID",
					Kind:      "testKind",
					Namespace: "testNamespace",
					Name:      "testName",
					Created:   time.Time{}.Format(time.RFC3339),
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives?kind=testKind", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("test err", func() {
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusInternalServerError))
		})
	})

	Context("Detail", func() {
		DescribeTable("returns the archived experiment and its spec", func(kind string, chaos, spec any) {
			uid := "test" + kind
			snapshot, err := json.Marshal(chaos)
			Expect(err).NotTo(HaveOccurred())
			mockExpStore.experiment = &core.Experiment{
				UID:        uid,
				Kind:       kind,
				Name:       "testName",
				Namespace:  "testNamespace",
				Action:     "testAction",
				FinishTime: &time.Time{},
				Archived:   true,
				Experiment: string(snapshot),
			}

			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/archives/"+uid, nil))
			Expect(rr.Code).To(Equal(http.StatusOK))
			expected, err := json.Marshal(types.ArchiveDetail{
				UID:        uid,
				Kind:       kind,
				Namespace:  "testNamespace",
				Name:       "testName",
				Created:    time.Time{}.Format(time.RFC3339),
				KubeObject: core.KubeObjectDesc{Spec: spec},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(rr.Body.Bytes()).To(MatchJSON(expected))
		},
			Entry("testPodChaos", v1alpha1.KindPodChaos, v1alpha1.PodChaos{}, v1alpha1.PodChaosSpec{}),
			Entry("testIOChaos", v1alpha1.KindIOChaos, v1alpha1.IOChaos{}, v1alpha1.IOChaosSpec{}),
			Entry("testNetworkChaos", v1alpha1.KindNetworkChaos, v1alpha1.NetworkChaos{}, v1alpha1.NetworkChaosSpec{}),
			Entry("testTimeChaos", v1alpha1.KindTimeChaos, v1alpha1.TimeChaos{}, v1alpha1.TimeChaosSpec{}),
			Entry("testKernelChaos", v1alpha1.KindKernelChaos, v1alpha1.KernelChaos{}, v1alpha1.KernelChaosSpec{}),
			Entry("testStressChaos", v1alpha1.KindStressChaos, v1alpha1.StressChaos{}, v1alpha1.StressChaosSpec{}),
		)

		It("testOtherChaos", func() {
			mockExpStore.experiment = &core.Experiment{
				UID: "testOtherChaos", Kind: "OtherChaos", Name: "testName", Namespace: "testNamespace", Archived: true,
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testOtherChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusInternalServerError))
		})

		It("testErrRecordNotFound", func() {
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testErrRecordNotFound", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusNotFound))
		})

		It("test err", func() {
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testErr", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusInternalServerError))
		})
	})

	Context("ListSchedule", func() {
		It("success", func() {
			response := []types.Archive{
				{
					UID:       "testUID",
					Kind:      "testKind",
					Namespace: "testNamespace",
					Name:      "testScheduleName",
					Created:   time.Time{}.Format(time.RFC3339),
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/schedules?name=testScheduleName", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("test err", func() {
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/schedules", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusInternalServerError))
		})
	})

	Context("DetailSchedule", func() {
		It("testPodChaos", func() {
			sch := &v1alpha1.Schedule{}
			response := types.ArchiveDetail{
				UID:       "testPodChaos",
				Kind:      v1alpha1.KindPodChaos,
				Namespace: "testNamespace",
				Name:      "testName",
				Created:   time.Time{}.Format(time.RFC3339),
				KubeObject: core.KubeObjectDesc{
					TypeMeta: metav1.TypeMeta{
						APIVersion: "",
						Kind:       "",
					},
					Meta: core.KubeObjectMeta{
						Name:        "",
						Namespace:   "",
						Labels:      nil,
						Annotations: nil,
					},
					Spec: sch.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/schedules/testPodChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("testErrRecordNotFound", func() {
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/schedules/testErrRecordNotFound", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusNotFound))
		})

		It("test err", func() {
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/schedules/testErr", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusInternalServerError))
		})
	})
})
