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
	"github.com/stretchr/testify/mock"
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
	mock.Mock
}

// MockScheduleStore is a mock type for ScheduleStore
type MockScheduleStore struct {
	mock.Mock
}

func TestEvent(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "types.Archive Suite")
}

func podChaosWithRecords() v1alpha1.PodChaos {
	timestamp := metav1.NewTime(time.Date(2026, time.August, 18, 12, 0, 0, 0, time.UTC))
	return v1alpha1.PodChaos{
		Status: v1alpha1.PodChaosStatus{ChaosStatus: v1alpha1.ChaosStatus{
			Experiment: v1alpha1.ExperimentStatus{
				DesiredPhase: v1alpha1.RunningPhase,
				Records: []*v1alpha1.Record{{
					Id:             "testNamespace/testPod/testContainer",
					SelectorKey:    ".",
					Phase:          v1alpha1.Injected,
					InjectedCount:  1,
					RecoveredCount: 0,
					Events: []v1alpha1.RecordEvent{{
						Type:      v1alpha1.TypeSucceeded,
						Operation: v1alpha1.Apply,
						Message:   "raw backend diagnostic",
						Timestamp: &timestamp,
					}},
				}},
			},
		}},
	}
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

func (m *MockExperimentStore) FindByUID(_ context.Context, UID string) (*core.Experiment, error) {
	var res *core.Experiment
	var err error
	switch UID {
	case "testPodChaos":
		chaos := podChaosWithRecords()
		jsonStr, _ := json.Marshal(chaos)
		res = &core.Experiment{
			UID:        UID,
			Kind:       v1alpha1.KindPodChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: string(jsonStr),
		}
	case "testIOChaos":
		chaos := v1alpha1.IOChaos{}
		jsonStr, _ := json.Marshal(chaos)
		res = &core.Experiment{
			UID:        UID,
			Kind:       v1alpha1.KindIOChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: string(jsonStr),
		}
	case "testNetworkChaos":
		chaos := v1alpha1.NetworkChaos{}
		jsonStr, _ := json.Marshal(chaos)
		res = &core.Experiment{
			UID:        UID,
			Kind:       v1alpha1.KindNetworkChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: string(jsonStr),
		}
	case "testTimeChaos":
		chaos := v1alpha1.TimeChaos{}
		jsonStr, _ := json.Marshal(chaos)
		res = &core.Experiment{
			UID:        UID,
			Kind:       v1alpha1.KindTimeChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: string(jsonStr),
		}
	case "testKernelChaos":
		chaos := v1alpha1.KernelChaos{}
		jsonStr, _ := json.Marshal(chaos)
		res = &core.Experiment{
			UID:        UID,
			Kind:       v1alpha1.KindKernelChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: string(jsonStr),
		}
	case "testStressChaos":
		chaos := v1alpha1.StressChaos{}
		jsonStr, _ := json.Marshal(chaos)
		res = &core.Experiment{
			UID:        UID,
			Kind:       v1alpha1.KindStressChaos,
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: string(jsonStr),
		}
	case "testOtherChaos":
		res = &core.Experiment{
			UID:        UID,
			Kind:       "OtherChaos",
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
			Experiment: "",
		}
	case "testErrRecordNotFound":
		err = gorm.ErrRecordNotFound
	default:
		err = errors.New("test err")
	}
	return res, err
}

func (m *MockExperimentStore) FindMetaByUID(_ context.Context, UID string) (*core.ExperimentMeta, error) {
	var res *core.ExperimentMeta
	var err error
	switch UID {
	case "tsetUID":
		res = &core.ExperimentMeta{
			UID:        "testUID",
			Kind:       "testKind",
			Name:       "testName",
			Namespace:  "testNamespace",
			Action:     "testAction",
			StartTime:  time.Time{},
			FinishTime: &time.Time{},
			Archived:   true,
		}
	case "testErrRecordNotFound":
		err = gorm.ErrRecordNotFound
	default:
		err = errors.New("test err")
	}
	return res, err
}

func (m *MockExperimentStore) ListArchivedManagedByNamespaceName(_ context.Context, _, _ string) ([]*core.Experiment, error) {
	panic("implement me")
}

func (m *MockExperimentStore) Save(context.Context, *core.Experiment) error {
	panic("implement me")
}

func (m *MockExperimentStore) Archive(_ context.Context, _, _ string) error {
	panic("implement me")
}

func (m *MockExperimentStore) Delete(context.Context, *core.Experiment) error {
	panic("implement me")
}

func (m *MockExperimentStore) DeleteByFinishTime(context.Context, time.Duration) error {
	panic("implement me")
}

func (m *MockExperimentStore) DeleteIncompleteExperiments(context.Context) error {
	panic("implement me")
}

func (m *MockExperimentStore) DeleteByUIDs(context.Context, []string) error {
	panic("implement me")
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

func (m *MockScheduleStore) FindMetaByUID(context.Context, string) (*core.ScheduleMeta, error) {
	panic("implement me")
}

func (m *MockScheduleStore) Save(context.Context, *core.Schedule) error {
	panic("implement me")
}

func (m *MockScheduleStore) Archive(_ context.Context, _, _ string) error {
	panic("implement me")
}

func (m *MockScheduleStore) Delete(context.Context, *core.Schedule) error {
	panic("implement me")
}

func (m *MockScheduleStore) DeleteByFinishTime(context.Context, time.Duration) error {
	panic("implement me")
}

func (m *MockScheduleStore) DeleteByUIDs(context.Context, []string) error {
	panic("implement me")
}

func (m *MockScheduleStore) DeleteIncompleteSchedules(context.Context) error {
	panic("implement me")
}

var _ = Describe("event", func() {
	var router *gin.Engine
	BeforeEach(func() {
		mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
			return attrs.Verb == "list" || attrs.Verb == "get"
		})

		mockExpStore := new(MockExperimentStore)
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
		It("testPodChaos", func() {
			chaos := podChaosWithRecords()
			response := types.ArchiveDetail{
				TargetRecords: types.ProjectExperimentTargetRecords(chaos.GetStatus()),
				UID:           "testPodChaos",
				Kind:          v1alpha1.KindPodChaos,
				Namespace:     "testNamespace",
				Name:          "testName",
				Created:       time.Time{}.Format(time.RFC3339),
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
					Spec: chaos.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testPodChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
			Expect(rr.Body.String()).To(ContainSubstring("testNamespace/testPod/testContainer"))
			Expect(rr.Body.String()).NotTo(ContainSubstring("raw backend diagnostic"))
		})

		It("does not expose target records without get permission for the stored resource", func() {
			var review authv1.ResourceAttributes
			mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
				review = attrs
				return attrs.Verb == "get" && attrs.Namespace == "another-namespace"
			})
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/archives/testPodChaos", nil))
			Expect(review.Verb).To(Equal("get"))
			Expect(review.Namespace).To(Equal("testNamespace"))
			Expect(review.Resource).To(Equal("podchaos"))
			Expect(review.Name).To(Equal("testName"))
			Expect(rr.Code).To(Equal(http.StatusNotFound))
			Expect(rr.Body.String()).NotTo(ContainSubstring("target_records"))
			Expect(rr.Body.String()).NotTo(ContainSubstring("testNamespace/testPod/testContainer"))
		})

		It("testIOChaos", func() {
			chaos := &v1alpha1.IOChaos{}
			response := types.ArchiveDetail{
				UID:       "testIOChaos",
				Kind:      v1alpha1.KindIOChaos,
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
					Spec: chaos.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testIOChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("testNetworkChaos", func() {
			chaos := &v1alpha1.NetworkChaos{}
			response := types.ArchiveDetail{
				UID:       "testNetworkChaos",
				Kind:      v1alpha1.KindNetworkChaos,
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
					Spec: chaos.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testNetworkChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("testTimeChaos", func() {
			chaos := &v1alpha1.TimeChaos{}
			response := types.ArchiveDetail{
				UID:       "testTimeChaos",
				Kind:      v1alpha1.KindTimeChaos,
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
					Spec: chaos.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testTimeChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("testKernelChaos", func() {
			chaos := &v1alpha1.KernelChaos{}
			response := types.ArchiveDetail{
				UID:       "testKernelChaos",
				Kind:      v1alpha1.KindKernelChaos,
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
					Spec: chaos.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testKernelChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("testStressChaos", func() {
			chaos := &v1alpha1.StressChaos{}
			response := types.ArchiveDetail{
				UID:       "testStressChaos",
				Kind:      v1alpha1.KindStressChaos,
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
					Spec: chaos.Spec,
				},
			}
			rr := httptest.NewRecorder()
			request, _ := http.NewRequest(http.MethodGet, "/api/archives/testStressChaos", nil)
			router.ServeHTTP(rr, request)
			Expect(rr.Code).Should(Equal(http.StatusOK))
			responseBody, err := json.Marshal(response)
			Expect(err).ShouldNot(HaveOccurred())
			Expect(rr.Body.Bytes()).Should(Equal(responseBody))
		})

		It("testOtherChaos", func() {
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
