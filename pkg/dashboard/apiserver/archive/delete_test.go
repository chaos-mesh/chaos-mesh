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

package archive

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"gorm.io/gorm"
	authv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	authclient "k8s.io/client-go/kubernetes/typed/authorization/v1"
	clienttesting "k8s.io/client-go/testing"

	"github.com/chaos-mesh/chaos-mesh/pkg/clientpool"
	"github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/core"
)

type archiveAuthPool struct {
	clientpool.Clients
	auth authclient.AuthorizationV1Interface
}

func (p archiveAuthPool) AuthClient(string) (authclient.AuthorizationV1Interface, error) {
	return p.auth, nil
}

type archiveRemovalStore struct {
	core.ExperimentStore
	calls *[]string
	err   error
}

func (s archiveRemovalStore) FindByUID(_ context.Context, uid string) (*core.Experiment, error) {
	if uid == "missing" {
		return nil, gorm.ErrRecordNotFound
	}
	namespace := "default"
	if uid == "other" {
		namespace = "private-ns"
	}
	return &core.Experiment{
		ExperimentMeta: core.ExperimentMeta{UID: uid, Name: uid, Kind: "PodChaos", Namespace: namespace, Archived: uid != "active"},
		Experiment:     "{}",
	}, nil
}

func (s archiveRemovalStore) Delete(_ context.Context, experiment *core.Experiment) error {
	*s.calls = append(*s.calls, "archive:"+experiment.UID)
	return s.err
}

func (s archiveRemovalStore) DeleteByUIDs(_ context.Context, uids []string) error {
	for _, uid := range uids {
		*s.calls = append(*s.calls, "archive:"+uid)
	}
	return s.err
}

type archiveEventRemovalStore struct {
	core.EventStore
	calls *[]string
	err   error
}

func (s archiveEventRemovalStore) DeleteByUID(_ context.Context, uid string) error {
	*s.calls = append(*s.calls, "events:"+uid)
	return s.err
}

func (s archiveEventRemovalStore) DeleteByUIDList(_ context.Context, uids []string) error {
	for _, uid := range uids {
		*s.calls = append(*s.calls, "events:"+uid)
	}
	return s.err
}

func mockArchiveAuthorization(allow func(authv1.ResourceAttributes) bool) {
	kube := fake.NewClientset()
	kube.PrependReactor("create", "selfsubjectaccessreviews", func(action clienttesting.Action) (bool, runtime.Object, error) {
		review := action.(clienttesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		review.Status.Allowed = allow(*review.Spec.ResourceAttributes)
		return true, review, nil
	})
	previous := clientpool.K8sClients
	DeferCleanup(func() { clientpool.K8sClients = previous })
	clientpool.K8sClients = archiveAuthPool{auth: kube.AuthorizationV1()}
}

var _ = Describe("Archived experiments", func() {
	secureRouter := func(calls *[]string) *gin.Engine {
		router := gin.New()
		conf := &config.ChaosDashboardConfig{SecurityMode: true, ClusterScoped: true}
		experiments := archiveRemovalStore{calls: calls}
		events := archiveEventRemovalStore{calls: calls}
		Register(router.Group("/api"), NewService(experiments, nil, events, nil, conf))
		return router
	}

	DescribeTable("rejects missing or invalid credentials before looking up the UID", func(method string) {
		previous := clientpool.K8sClients
		DeferCleanup(func() { clientpool.K8sClients = previous })
		router := gin.New()
		// A lookup would fail the test because no store is installed.
		Register(router.Group("/api"), NewService(nil, nil, nil, nil, &config.ChaosDashboardConfig{SecurityMode: true, ClusterScoped: true}))
		req := httptest.NewRequest(method, "/api/archives/first", nil)
		clientpool.K8sClients = &clientpool.ClientsPool{}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		Expect(response.Code).To(Equal(http.StatusBadRequest))

		kube := fake.NewClientset()
		kube.PrependReactor("create", "selfsubjectaccessreviews", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewUnauthorized("invalid token")
		})
		clientpool.K8sClients = archiveAuthPool{auth: kube.AuthorizationV1()}
		req.Header.Set("Authorization", "Bearer invalid")
		response = httptest.NewRecorder()
		router.ServeHTTP(response, req)
		Expect(response.Code).To(Equal(http.StatusBadRequest))
	}, Entry("read", http.MethodGet), Entry("delete", http.MethodDelete))

	DescribeTable("hides unreadable archives", func(method string) {
		mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
			return attrs.Namespace == "default"
		})
		calls := []string{}
		router := secureRouter(&calls)
		var bodies []string
		for _, uid := range []string{"missing", "other"} {
			req := httptest.NewRequest(method, "/api/archives/"+uid, nil)
			req.Header.Set("Authorization", "Bearer scoped")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			Expect(response.Code).To(Equal(http.StatusNotFound))
			Expect(response.Body.String()).NotTo(ContainSubstring("private-ns"))
			bodies = append(bodies, response.Body.String())
		}
		Expect(bodies[0]).To(Equal(bodies[1]))
		Expect(calls).To(BeEmpty())
	}, Entry("read", http.MethodGet), Entry("delete", http.MethodDelete))

	It("limits get to the named archive without granting delete access", func() {
		calls := []string{}
		router := secureRouter(&calls)
		mockArchiveAuthorization(func(a authv1.ResourceAttributes) bool {
			return a.Verb == "get" && a.Resource == "podchaos" && a.Namespace == "default" && a.Name == "first"
		})
		for _, tc := range []struct {
			method, path string
			code         int
		}{
			{"GET", "/first", 200}, {"GET", "/second", 404}, {"DELETE", "/first", 404},
		} {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(tc.method, "/api/archives"+tc.path, nil))
			Expect(response.Code).To(Equal(tc.code))
		}
		Expect(calls).To(BeEmpty())
	})

	It("keeps the permission error for a viewer who can read but cannot delete", func() {
		mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
			return attrs.Namespace == "private-ns" && attrs.Verb == "list"
		})
		calls := []string{}
		router := secureRouter(&calls)
		req := httptest.NewRequest(http.MethodDelete, "/api/archives/other", nil)
		req.Header.Set("Authorization", "Bearer viewer")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		Expect(response.Code).To(Equal(http.StatusUnauthorized))
		Expect(response.Body.String()).To(ContainSubstring("error.api.no_namespace_privilege"))
		Expect(response.Body.String()).NotTo(ContainSubstring("private-ns"))
		Expect(calls).To(BeEmpty())
	})

	DescribeTable("checks the namespace of the archived experiment",
		func(method, path, target string, status int, verb, namespace string, wantCalls []string) {
			calls := []string{}
			var reviews []authv1.ResourceAttributes
			mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
				reviews = append(reviews, attrs)
				return attrs.Namespace == "default"
			})
			conf := &config.ChaosDashboardConfig{ClusterScoped: target == "", TargetNamespace: target}
			router := gin.New()
			experiments := archiveRemovalStore{calls: &calls}
			events := archiveEventRemovalStore{calls: &calls}
			Register(router.Group("/api"), NewService(experiments, nil, events, nil, conf))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(method, "/api/archives"+path, nil))
			Expect(response.Code).To(Equal(status), response.Body.String())
			if method == http.MethodDelete && status == http.StatusOK {
				Expect(response.Body.String()).To(MatchJSON(`{"status":"success"}`))
			}
			Expect(calls).To(Equal(wantCalls))
			if verb != "" {
				resource, name := "*", ""
				if method == http.MethodGet {
					resource, name = "podchaos", "first"
				}
				Expect(reviews).To(ConsistOf(authv1.ResourceAttributes{
					Verb: verb, Namespace: namespace, Group: "chaos-mesh.org", Resource: resource, Name: name,
				}))
			}
		},
		Entry("detail without a namespace", "GET", "/first", "", 200, "get", "default", []string{}),
		Entry("deletion without a namespace", "DELETE", "/first", "", 200, "patch", "default", []string{"events:first", "archive:first"}),
		Entry("deletion with a matching namespace", "DELETE", "/first?namespace=default", "", 200, "patch", "default", []string{"events:first", "archive:first"}),
		Entry("mismatched namespace", "GET", "/other?namespace=default", "", 404, "", "", []string{}),
		Entry("deletion with a mismatched namespace", "DELETE", "/other?namespace=default", "", 404, "", "", []string{}),
		Entry("outside the target namespace", "DELETE", "/other", "default", 404, "", "", []string{}),
		Entry("active experiment", "DELETE", "/active", "", 404, "", "", []string{}),
		Entry("active experiment in a batch", "DELETE", "?uids=first,active,second&namespace=default", "", 200, "patch", "default",
			[]string{"events:first", "events:second", "archive:first", "archive:second"}),
		Entry("missing archive in a batch", "DELETE", "?uids=missing&namespace=default", "", 200, "patch", "default", []string{}),
		Entry("out-of-scope archive in a batch", "DELETE", "?uids=other&namespace=default", "", 200, "patch", "default", []string{}),
		Entry("mixed batch in one namespace", "DELETE", "?uids=first,other,missing,second&namespace=default", "", 200, "patch", "default",
			[]string{"events:first", "events:second", "archive:first", "archive:second"}),
		Entry("mixed batch in the target namespace", "DELETE", "?uids=first,other", "default", 200, "patch", "default",
			[]string{"events:first", "archive:first"}),
	)

	DescribeTable("removes events before archive rows",
		func(path string, status int, eventFailure, archiveFailure error, wantCalls []string) {
			calls := []string{}
			mockArchiveAuthorization(func(attrs authv1.ResourceAttributes) bool {
				Expect(attrs.Verb).To(Equal("patch"))
				return true
			})
			experiments := archiveRemovalStore{calls: &calls, err: archiveFailure}
			events := archiveEventRemovalStore{calls: &calls, err: eventFailure}
			router := gin.New()
			Register(router.Group("/api"), NewService(experiments, nil, events, nil, &config.ChaosDashboardConfig{}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/api/archives"+path, nil))
			Expect(response.Code).To(Equal(status))
			Expect(calls).To(Equal(wantCalls))
		},
		Entry("single archive", "/first", http.StatusOK, nil, nil, []string{"events:first", "archive:first"}),
		Entry("batch skipping missing rows", "?uids=first,missing,second", http.StatusOK, nil, nil,
			[]string{"events:first", "events:second", "archive:first", "archive:second"}),
		Entry("event removal fails", "/first", http.StatusInternalServerError, errors.New("event removal unavailable"), nil,
			[]string{"events:first"}),
		Entry("archive removal fails", "?uids=first", http.StatusInternalServerError, nil, errors.New("archive removal unavailable"),
			[]string{"events:first", "archive:first"}),
	)
})
