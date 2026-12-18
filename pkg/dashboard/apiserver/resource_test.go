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

package apiserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-logr/logr"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/clientpool"
	"github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/common"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/experiment"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/schedule"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/workflow"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/core"
)

type apiClientPool struct {
	clientpool.Clients
	kube client.Client
	err  error
}

func (p apiClientPool) Client(string) (client.Client, error) { return p.kube, p.err }

type apiExperimentStore struct {
	core.ExperimentStore
	err error
}

func (s apiExperimentStore) FindByUID(_ context.Context, uid string) (*core.Experiment, error) {
	if s.err != nil {
		return nil, s.err
	}
	if uid != "uid" {
		return nil, gorm.ErrRecordNotFound
	}
	return &core.Experiment{ExperimentMeta: core.ExperimentMeta{UID: uid, Namespace: "target", Name: "example", Kind: "PodChaos"}}, nil
}

type apiScheduleStore struct {
	core.ScheduleStore
	err error
}

func (s apiScheduleStore) FindByUID(_ context.Context, uid string) (*core.Schedule, error) {
	if s.err != nil {
		return nil, s.err
	}
	if uid != "uid" {
		return nil, gorm.ErrRecordNotFound
	}
	return &core.Schedule{ScheduleMeta: core.ScheduleMeta{UID: uid, Namespace: "target", Name: "example"}}, nil
}

type apiWorkflowStore struct {
	core.WorkflowStore
	err error
}

func (s apiWorkflowStore) FindByUID(_ context.Context, uid string) (*core.WorkflowEntity, error) {
	if s.err != nil {
		return nil, s.err
	}
	if uid != "uid" {
		return nil, gorm.ErrRecordNotFound
	}
	return &core.WorkflowEntity{WorkflowMeta: core.WorkflowMeta{UID: uid, Namespace: "target", Name: "example"}, Workflow: apiResources()[2].body}, nil
}

// Match the store's resource identity in the fake client, which does not assign UIDs.
func setFixtureUID(object client.Object) {
	if object.GetUID() == "" && object.GetNamespace() == "target" && object.GetName() == "example" {
		object.SetUID("uid")
	}
}

func apiRouter(t *testing.T, objects []client.Object, faults interceptor.Funcs, storeErr error) (*gin.Engine, client.Client) {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, v1alpha1.AddToScheme(scheme))
	for _, object := range objects {
		setFixtureUID(object)
	}
	create := faults.Create
	faults.Create = func(ctx context.Context, kube client.WithWatch, object client.Object, opts ...client.CreateOption) error {
		setFixtureUID(object)
		if create != nil {
			return create(ctx, kube, object, opts...)
		}
		return kube.Create(ctx, object, opts...)
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).WithInterceptorFuncs(faults).Build()
	original := clientpool.K8sClients
	clientpool.K8sClients = apiClientPool{kube: kube}
	t.Cleanup(func() { clientpool.K8sClients = original })
	conf := &config.ChaosDashboardConfig{TargetNamespace: "target"}
	router := newEngine(conf)
	api := router.Group("/api")
	common.Register(api, common.NewService(conf, kube, logr.Discard()))
	experiment.Register(api, experiment.NewService(apiExperimentStore{err: storeErr}, nil, conf, scheme, logr.Discard()))
	schedule.Register(api, schedule.NewService(apiScheduleStore{err: storeErr}, nil, conf, scheme, logr.Discard()))
	workflow.Register(api, workflow.NewService(conf, apiWorkflowStore{err: storeErr}, logr.Discard()))
	return router, kube
}

func apiRequest(t *testing.T, router http.Handler, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	require.Equal(t, status, response.Code, response.Body.String())
	return response
}

type apiResource struct {
	endpoint, body string
	object         client.Object
}

func apiResources() []apiResource {
	return []apiResource{
		{"experiments", `{"apiVersion":"chaos-mesh.org/v1alpha1","kind":"PodChaos","metadata":{"name":"example","namespace":"target","annotations":{"keep":"value"}},"spec":{"action":"pod-kill","mode":"one","selector":{"namespaces":["target"]}}}`, &v1alpha1.PodChaos{}},
		{"schedules", `{"apiVersion":"chaos-mesh.org/v1alpha1","kind":"Schedule","metadata":{"name":"example","namespace":"target","annotations":{"keep":"value"}},"spec":{"schedule":"*/5 * * * *","type":"PodChaos","podChaos":{"action":"pod-kill","mode":"one","selector":{"namespaces":["target"]}}}}`, &v1alpha1.Schedule{}},
		{"workflows", `{"apiVersion":"chaos-mesh.org/v1alpha1","kind":"Workflow","metadata":{"name":"example","namespace":"target","annotations":{"keep":"value"}},"spec":{"entry":"wait","templates":[{"name":"wait","templateType":"Suspend","deadline":"1s"}]}}`, &v1alpha1.Workflow{}},
	}
}

func TestExperimentListWithPartialPermissions(t *testing.T) {
	pod := apiResources()[0]
	require.NoError(t, json.Unmarshal([]byte(pod.body), pod.object))
	forbidden := apierrors.NewForbidden(v1alpha1.SchemeGroupVersion.WithResource("networkchaos").GroupResource(), "", errors.New("denied in the namespace target"))
	var podErr error
	router, _ := apiRouter(t, []client.Object{pod.object}, interceptor.Funcs{
		List: func(ctx context.Context, kube client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*v1alpha1.PodChaosList); !ok {
				return forbidden
			}
			if podErr != nil {
				return podErr
			}
			return kube.List(ctx, list, opts...)
		},
	}, nil)

	response := apiRequest(t, router, http.MethodGet, "/experiments?namespace=target", "", http.StatusOK)
	var items []struct{ Name, Namespace string }
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &items))
	require.Equal(t, []struct{ Name, Namespace string }{{"example", "target"}}, items)

	response = apiRequest(t, router, http.MethodGet, "/experiments?name=absent", "", http.StatusOK)
	require.JSONEq(t, "[]", response.Body.String())
	apiRequest(t, router, http.MethodGet, "/experiments?kind=NetworkChaos", "", http.StatusUnauthorized)

	response = apiRequest(t, router, http.MethodGet, "/experiments/state?namespace=target", "", http.StatusOK)
	require.JSONEq(t, `{"injecting":1,"running":0,"finished":0,"paused":0,"deleting":0}`, response.Body.String())
	apiRequest(t, router, http.MethodGet, "/experiments/state?kind=NetworkChaos", "", http.StatusUnauthorized)
	podErr = forbidden
	apiRequest(t, router, http.MethodGet, "/experiments/state", "", http.StatusUnauthorized)
	apiRequest(t, router, http.MethodGet, "/experiments", "", http.StatusUnauthorized)
	podErr = errors.New("list unavailable")
	apiRequest(t, router, http.MethodGet, "/experiments", "", http.StatusInternalServerError)
}

func TestServerReportsOccupiedPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()

	conf := &config.ChaosDashboardConfig{ListenHost: "127.0.0.1", ListenPort: listener.Addr().(*net.TCPAddr).Port}
	err = register(fxtest.NewLifecycle(t), gin.New(), conf, logr.Discard())
	require.ErrorContains(t, err, listener.Addr().String())
}

func TestServerRouteMetrics(t *testing.T) {
	registry := prometheus.NewRegistry()
	var router *gin.Engine
	app := fx.New(
		fx.NopLogger,
		fx.Supply(registry, logr.Discard(), &config.ChaosDashboardConfig{}, runtime.NewScheme()),
		fx.Provide(func() (client.Client, core.ExperimentStore, core.ScheduleStore, core.WorkflowStore, core.EventStore) {
			// The kinds endpoint does not access Kubernetes or storage.
			return nil, nil, nil, nil, nil
		}),
		routerModule,
		fx.Populate(&router),
	)
	require.NoError(t, app.Err())

	apiRequest(t, router, http.MethodGet, "/common/kinds", "", http.StatusOK)
	families, err := registry.Gather()
	require.NoError(t, err)
	require.Len(t, families, 1)
	require.Equal(t, "chaos_dashboard_http_request_duration_seconds", families[0].GetName())
	require.Len(t, families[0].Metric, 1)
	require.Equal(t, uint64(1), families[0].Metric[0].GetHistogram().GetSampleCount())
}

func TestCommonRBACScopeAndPermissions(t *testing.T) {
	for _, namespace := range []string{"", "target", "cluster"} {
		for _, scenario := range []struct {
			name                string
			role                string
			option              string
			wantPhysicalMachine bool
		}{
			{name: "viewer", role: "viewer"},
			{name: "manager-default", role: "manager"},
			{name: "manager-opt-out", role: "manager", option: "&allowPhysicalMachine=false"},
			{name: "manager-opt-in", role: "manager", option: "&allowPhysicalMachine=true", wantPhysicalMachine: true},
			{name: "viewer-opt-in", role: "viewer", option: "&allowPhysicalMachine=true"},
		} {
			t.Run(namespace+"/"+scenario.name, func(t *testing.T) {
				router, _ := apiRouter(t, nil, interceptor.Funcs{}, nil)
				response := apiRequest(t, router, http.MethodGet, "/common/rbac-config?namespace="+namespace+"&role="+scenario.role+scenario.option, "", http.StatusOK)
				var configs map[string]string
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &configs))
				require.Len(t, configs, 1)
				for accountName, manifest := range configs {
					decoder := k8syaml.NewYAMLOrJSONDecoder(strings.NewReader(manifest), 4096)
					var objects []map[string]any
					for {
						var object map[string]any
						err := decoder.Decode(&object)
						if err == io.EOF {
							break
						}
						require.NoError(t, err)
						objects = append(objects, object)
					}
					if scenario.wantPhysicalMachine {
						require.Len(t, objects, 5)
					} else {
						require.Len(t, objects, 3)
					}
					account, permission, binding := objects[0], objects[1], objects[2]
					require.Equal(t, "ServiceAccount", account["kind"])
					require.Equal(t, accountName, account["metadata"].(map[string]any)["name"])
					expectedNamespace := namespace
					expectedKind := "Role"
					if namespace == "" {
						expectedNamespace = "default"
					}
					if namespace == "" || namespace == "cluster" {
						expectedKind = "ClusterRole"
					}
					require.Equal(t, expectedNamespace, account["metadata"].(map[string]any)["namespace"])
					require.Equal(t, expectedKind, permission["kind"])
					require.Equal(t, expectedKind+"Binding", binding["kind"])
					ref := binding["roleRef"].(map[string]any)
					require.Equal(t, expectedKind, ref["kind"])
					require.Equal(t, permission["metadata"].(map[string]any)["name"], ref["name"])
					subjects := binding["subjects"].([]any)
					require.Len(t, subjects, 1)
					require.Equal(t, accountName, subjects[0].(map[string]any)["name"])
					require.Equal(t, expectedNamespace, subjects[0].(map[string]any)["namespace"])
					rules := permission["rules"].([]any)
					require.Len(t, rules, 2)
					verbs := rules[1].(map[string]any)["verbs"]
					expectedVerbs := []any{"get", "list", "watch"}
					if scenario.role == "manager" {
						expectedVerbs = append(expectedVerbs, "create", "delete", "patch", "update")
					}
					require.ElementsMatch(t, expectedVerbs, verbs)

					if scenario.wantPhysicalMachine {
						physicalRole, physicalBinding := objects[3], objects[4]
						require.Equal(t, "ClusterRole", physicalRole["kind"])
						require.Equal(t, []any{map[string]any{
							"apiGroups": []any{"chaos-mesh.org"},
							"resources": []any{"physicalmachinechaos"},
							"verbs":     []any{"use"},
						}}, physicalRole["rules"])
						require.Equal(t, "ClusterRoleBinding", physicalBinding["kind"])
						require.Equal(t, map[string]any{
							"apiGroup": "rbac.authorization.k8s.io",
							"kind":     "ClusterRole",
							"name":     physicalRole["metadata"].(map[string]any)["name"],
						}, physicalBinding["roleRef"])
						require.Equal(t, subjects, physicalBinding["subjects"])
					}
				}
			})
		}
	}
	router, _ := apiRouter(t, nil, interceptor.Funcs{}, nil)
	apiRequest(t, router, http.MethodGet, "/common/rbac-config?role=invalid", "", http.StatusBadRequest)
	apiRequest(t, router, http.MethodGet, "/common/rbac-config?role=manager&allowPhysicalMachine=invalid", "", http.StatusBadRequest)
}
