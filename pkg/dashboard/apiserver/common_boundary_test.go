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
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-logr/logr"
	"github.com/stretchr/testify/require"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubefake "k8s.io/client-go/kubernetes/fake"
	typedauth "k8s.io/client-go/kubernetes/typed/authorization/v1"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/chaos-mesh/chaos-mesh/pkg/clientpool"
	"github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/common"
)

type apiArchivePool struct {
	clientpool.Clients
	auth typedauth.AuthorizationV1Interface
}

func (p apiArchivePool) AuthClient(string) (typedauth.AuthorizationV1Interface, error) {
	return p.auth, nil
}

func commonBoundaryRouter(t *testing.T, conf *config.ChaosDashboardConfig, faults interceptor.Funcs) *gin.Engine {
	t.Helper()
	objects := []client.Object{
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "target", Annotations: map[string]string{"chaos-mesh.org/inject": "enabled"}}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "other"}},
	}
	_, kube := apiRouter(t, objects, faults, nil)
	router := newEngine(conf)
	common.Register(router.Group("/api"), common.NewService(conf, kube, logr.Discard()))
	return router
}

func TestValidateToken(t *testing.T) {
	router := commonBoundaryRouter(t, &config.ChaosDashboardConfig{ClusterScoped: true}, interceptor.Funcs{
		List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
			return errors.New("token validation must not list namespaces")
		},
	})
	for _, tc := range []struct {
		err    error
		status int
	}{
		{nil, http.StatusNoContent},
		{apierrors.NewUnauthorized("expired"), http.StatusBadRequest},
		{errors.New("review unavailable"), http.StatusInternalServerError},
	} {
		auth := kubefake.NewClientset()
		auth.PrependReactor("create", "selfsubjectaccessreviews", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, &authorizationv1.SelfSubjectAccessReview{}, tc.err
		})
		clientpool.K8sClients = apiArchivePool{auth: auth.AuthorizationV1()}
		apiRequest(t, router, http.MethodPost, "/common/validate-token", "", tc.status)
		require.Len(t, auth.Actions(), 1)
	}
}

func TestQueryNamespaces(t *testing.T) {
	list := func(resource string) authorizationv1.ResourceRule {
		return authorizationv1.ResourceRule{APIGroups: []string{"chaos-mesh.org"}, Resources: []string{resource}, Verbs: []string{"list"}}
	}
	all := list("*")
	named := list("schedules")
	named.ResourceNames = []string{"example"}
	write := list("workflows")
	write.Verbs = []string{"patch"}
	otherGroup := list("*")
	otherGroup.APIGroups = []string{"other.example.org"}
	type rules = map[string]authorizationv1.ResourceRule
	for _, tc := range []struct {
		name            string
		cluster, filter bool
		grants          rules
		want            string
	}{
		{"cluster access", true, false, rules{"": all}, `{"all":true,"namespaces":["other","target"]}`},
		{"cluster workflows", true, false, rules{"": list("workflows")}, `{"all":true,"namespaces":["other","target"]}`},
		{"multiple roles", true, false, rules{"target": list("podchaos"), "other": list("workflows")}, `{"all":false,"namespaces":["other","target"]}`},
		{"one role", true, false, rules{"target": all}, `{"all":false,"namespaces":["target"]}`},
		{"schedules only", true, false, rules{"target": list("schedules")}, `{"all":false,"namespaces":["target"]}`},
		{"filtered role", true, true, rules{"other": list("schedules")}, `{"all":false,"namespaces":[]}`},
		{"no access", true, false, nil, `{"all":false,"namespaces":[]}`},
		{"unrelated grants", true, false, rules{"target": otherGroup, "other": list("workflownodes")}, `{"all":false,"namespaces":[]}`},
		{"no list permission", true, false, rules{"target": named, "other": write}, `{"all":false,"namespaces":[]}`},
		{"single namespace", false, false, rules{"target": list("schedules"), "other": all}, `{"all":false,"namespaces":["target"]}`},
		{"filtered cluster", true, true, rules{"": all}, `{"all":false,"namespaces":["target"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conf := &config.ChaosDashboardConfig{TargetNamespace: "target", ClusterScoped: tc.cluster, EnableFilterNamespace: tc.filter}
			router := commonBoundaryRouter(t, conf, interceptor.Funcs{})
			auth := kubefake.NewClientset()
			auth.PrependReactor("create", "selfsubjectaccessreviews", func(action k8stesting.Action) (bool, runtime.Object, error) {
				attrs := action.(k8stesting.CreateAction).GetObject().(*authorizationv1.SelfSubjectAccessReview).Spec.ResourceAttributes
				require.Equal(t, "list", attrs.Verb)
				require.Equal(t, "chaos-mesh.org", attrs.Group)
				require.Empty(t, attrs.Namespace)
				require.NotEqual(t, "*", attrs.Resource)
				grant := tc.grants[""]
				allowed := slices.Contains(grant.Resources, "*") || slices.Contains(grant.Resources, attrs.Resource)
				return true, &authorizationv1.SelfSubjectAccessReview{Status: authorizationv1.SubjectAccessReviewStatus{Allowed: allowed}}, nil
			})
			auth.PrependReactor("create", "selfsubjectrulesreviews", func(action k8stesting.Action) (bool, runtime.Object, error) {
				ns := action.(k8stesting.CreateAction).GetObject().(*authorizationv1.SelfSubjectRulesReview).Spec.Namespace
				result := &authorizationv1.SelfSubjectRulesReview{}
				if grant, ok := tc.grants[ns]; ok {
					result.Status.ResourceRules = []authorizationv1.ResourceRule{grant}
				}
				return true, result, nil
			})
			clientpool.K8sClients = apiArchivePool{auth: auth.AuthorizationV1()}
			response := apiRequest(t, router, http.MethodGet, "/common/query-namespaces", "", http.StatusOK)
			require.JSONEq(t, tc.want, response.Body.String())
		})
	}
}
