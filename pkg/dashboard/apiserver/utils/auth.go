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

package utils

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/gin-gonic/gin"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	authclient "k8s.io/client-go/kubernetes/typed/authorization/v1"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/clientpool"
	config "github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/mock"
)

func AuthMiddleware(c *gin.Context, conf *config.ChaosDashboardConfig) {
	if AuthorizeNamespaces(c, EffectiveNamespaces([]string{c.Query("namespace")}, conf)) {
		c.Next()
	}
}

func NormalizeQueryValues(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; !exists {
			seen[value] = struct{}{}
			result = append(result, value)
		}
	}
	return result
}

func EffectiveNamespaces(values []string, conf *config.ChaosDashboardConfig) []string {
	namespaces := NormalizeQueryValues(values)
	if len(namespaces) == 0 && !conf.ClusterScoped && conf.TargetNamespace != "" {
		return []string{conf.TargetNamespace}
	}
	return namespaces
}

// AuthorizeNamespaces checks the complete effective scope without advancing Gin's handler chain.
func AuthorizeNamespaces(c *gin.Context, namespaces []string) bool {
	if mock.On("AuthMiddleware") != nil {
		return true
	}
	kubeCli, err := clientpool.ExtractTokenAndGetAuthClient(c.Request.Header)
	if err != nil {
		SetAPIError(c, ErrBadRequest.WrapWithNoMessage(err))
		return false
	}
	if len(namespaces) == 0 {
		namespaces = []string{""}
	}
	verb := "list"
	if c.Request.Method != http.MethodGet {
		// patch is used to indicate create, patch, finalizers and other write operations
		verb = "patch"
	}
	for _, ns := range namespaces {
		allowed, err := ReviewNamespaceAccess(c.Request.Context(), kubeCli, ns, verb)
		if err != nil {
			SetAPImachineryError(c, ErrInternalServer.WrapWithNoMessage(err))
			return false
		}
		if !allowed {
			if ns == "" {
				SetAPIError(c, ErrNoClusterPrivilege.New("can't %s resource in the cluster", verb))
			} else {
				SetAPIError(c, ErrNoNamespacePrivilege.New("can't %s resource in namespace %s", verb, ns))
			}
			return false
		}
	}
	return true
}

// ReviewNamespaceAccess checks a Dashboard permission without writing an HTTP response.
func ReviewNamespaceAccess(ctx context.Context, kubeCli authclient.AuthorizationV1Interface, ns, verb string) (bool, error) {
	return reviewResourceAccess(ctx, kubeCli, ns, verb, "*", "")
}

func reviewResourceAccess(ctx context.Context, kubeCli authclient.AuthorizationV1Interface, ns, verb, resource, name string) (bool, error) {
	sar := &authorizationv1.SelfSubjectAccessReview{
		Spec: authorizationv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authorizationv1.ResourceAttributes{
				Namespace: ns,
				Verb:      verb,
				Group:     "chaos-mesh.org",
				Resource:  resource,
				Name:      name,
			},
		},
	}
	result, err := kubeCli.SelfSubjectAccessReviews().Create(ctx, sar, metav1.CreateOptions{})
	if err != nil {
		return false, err
	}
	return result.Status.Allowed, nil
}

// ExperimentKinds contains only the resource kinds backed by the experiment store.
var ExperimentKinds = slices.Sorted(maps.Keys(v1alpha1.AllKinds()))

// EventKinds also includes the other objects tracked by the event collector.
var EventKinds = append(slices.Clone(ExperimentKinds), v1alpha1.KindSchedule, v1alpha1.KindWorkflow, v1alpha1.KindWorkflowNode)

func resourceForKind(kind string) string {
	switch kind {
	case v1alpha1.KindSchedule, v1alpha1.KindWorkflow, v1alpha1.KindWorkflowNode:
		return strings.ToLower(kind) + "s"
	default:
		return strings.ToLower(kind)
	}
}

var dashboardResources = func() []string {
	resources := []string{"schedules", "workflows"}
	for _, kind := range ExperimentKinds {
		resources = append(resources, resourceForKind(kind))
	}
	return resources
}()

// CanListDashboardResource is only for the namespace picker. Each endpoint
// still authorizes its own requests, independently of the picker.
func CanListDashboardResource(ctx context.Context, auth authclient.AuthorizationV1Interface, ns string) (bool, error) {
	rules, complete, err := listRules(ctx, auth, ns)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(dashboardResources, func(res string) bool { return listsResource(rules, res) }) {
		return true, nil
	}
	if complete {
		return false, nil
	}
	// Rules reviews require a namespace and may be unavailable or incomplete.
	for _, resource := range dashboardResources {
		allowed, err := reviewResourceAccess(ctx, auth, ns, "list", resource, "")
		if err != nil || allowed {
			return allowed, err
		}
	}
	return false, nil
}

func listRules(ctx context.Context, auth authclient.AuthorizationV1Interface, ns string) ([]authorizationv1.ResourceRule, bool, error) {
	if ns == "" {
		return nil, false, nil
	}
	review, err := auth.SelfSubjectRulesReviews().Create(ctx, &authorizationv1.SelfSubjectRulesReview{Spec: authorizationv1.SelfSubjectRulesReviewSpec{Namespace: ns}}, metav1.CreateOptions{})
	if apierrors.IsForbidden(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return review.Status.ResourceRules, !review.Status.Incomplete && review.Status.EvaluationError == "", nil
}

func listsResource(rules []authorizationv1.ResourceRule, resource string) bool {
	matches := func(values []string, value string) bool {
		return slices.Contains(values, "*") || slices.Contains(values, value)
	}
	return slices.ContainsFunc(rules, func(rule authorizationv1.ResourceRule) bool {
		return len(rule.ResourceNames) == 0 && matches(rule.Verbs, "list") &&
			matches(rule.APIGroups, v1alpha1.SchemeGroupVersion.Group) && matches(rule.Resources, resource)
	})
}

// SetAuthError maps Kubernetes Unauthorized errors to a bad-request token error
// and forwards other API errors through SetAPImachineryError.
func SetAuthError(c *gin.Context, err error) {
	if apierrors.IsUnauthorized(err) {
		SetAPIError(c, ErrBadRequest.New("invalid token"))
	} else {
		SetAPImachineryError(c, err)
	}
}

// CanListKind checks list permission for a single Dashboard resource kind.
func CanListKind(ctx context.Context, auth authclient.AuthorizationV1Interface, ns, kind string) (bool, error) {
	if !slices.Contains(EventKinds, kind) {
		return false, nil
	}
	return reviewResourceAccess(ctx, auth, ns, "list", resourceForKind(kind), "")
}

// ListKinds returns nil for unrestricted access and a non-nil subset otherwise.
func ListKinds(ctx context.Context, auth authclient.AuthorizationV1Interface, ns string, kinds []string) ([]string, error) {
	if len(kinds) == 1 {
		ok, err := CanListKind(ctx, auth, ns, kinds[0])
		if err != nil || ok {
			return kinds, err
		}
		return []string{}, nil
	}
	all, err := ReviewNamespaceAccess(ctx, auth, ns, "list")
	if err != nil || all {
		return nil, err
	}
	rules, complete, err := listRules(ctx, auth, ns)
	if err != nil {
		return nil, err
	}
	allowed := make([]string, len(kinds))
	reviews, reviewCtx := errgroup.WithContext(ctx)
	reviews.SetLimit(8)
	for i, kind := range kinds {
		if !slices.Contains(EventKinds, kind) {
			continue
		}
		resource := resourceForKind(kind)
		if complete {
			if listsResource(rules, resource) {
				allowed[i] = kind
			}
			continue
		}
		reviews.Go(func() error {
			ok, err := reviewResourceAccess(reviewCtx, auth, ns, "list", resource, "")
			if ok {
				allowed[i] = kind
			}
			return err
		})
	}
	if err := reviews.Wait(); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(allowed, func(k string) bool { return k == "" }), nil
}

// AuthenticateRecordRead validates credentials before a UID/ID lookup. Only
// the subsequent review of the stored identity can authorize the response.
func AuthenticateRecordRead(conf *config.ChaosDashboardConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !conf.SecurityMode {
			return
		}
		auth, err := clientpool.ExtractTokenAndGetAuthClient(c.Request.Header)
		if err != nil {
			SetAPIError(c, ErrBadRequest.WrapWithNoMessage(err))
			return
		}
		if _, err = ReviewNamespaceAccess(c.Request.Context(), auth, "", "get"); err != nil {
			SetAuthError(c, err)
		}
	}
}

// CanGetRecord checks the stored identity, including resourceNames, even after deletion.
func CanGetRecord(c *gin.Context, conf *config.ChaosDashboardConfig, ns, kind, name string) bool {
	if ns == "" || (!conf.ClusterScoped && conf.TargetNamespace != "" && ns != conf.TargetNamespace) {
		return false
	}
	if requested := c.Query("namespace"); requested != "" && requested != ns {
		return false
	}
	auth, err := clientpool.ExtractTokenAndGetAuthClient(c.Request.Header)
	if err != nil {
		SetAPIError(c, ErrBadRequest.WrapWithNoMessage(err))
		return false
	}
	resource := resourceForKind(kind)
	if !slices.Contains(EventKinds, kind) {
		resource = "*"
	}
	ok, err := reviewResourceAccess(c.Request.Context(), auth, ns, "get", resource, name)
	if err != nil {
		SetAPImachineryError(c, err)
		return false
	}
	return ok
}

// AuthorizeRecordRead authorizes a single stored record read and writes a uniform
// not-found error when access is denied without an upstream error.
func AuthorizeRecordRead(c *gin.Context, conf *config.ChaosDashboardConfig, ns, kind, name, notFoundFormat string, args ...any) bool {
	if CanGetRecord(c, conf, ns, kind, name) {
		return true
	}
	if !c.IsAborted() {
		SetAPIError(c, ErrNotFound.New(notFoundFormat, args...))
	}
	return false
}

// AuthorizeList rejects an entirely inaccessible collection before querying storage.
func AuthorizeList(c *gin.Context, ns string, kinds []string) ([]string, bool) {
	auth, err := clientpool.ExtractTokenAndGetAuthClient(c.Request.Header)
	if err != nil {
		SetAPIError(c, ErrBadRequest.WrapWithNoMessage(err))
		return nil, false
	}
	allowed, err := ListKinds(c.Request.Context(), auth, ns, kinds)
	if err != nil {
		SetAPImachineryError(c, err)
		return nil, false
	}
	if allowed != nil && len(allowed) == 0 {
		if ns == "" {
			SetAPIError(c, ErrNoClusterPrivilege.New("can't list requested resources in the cluster"))
		} else {
			SetAPIError(c, ErrNoNamespacePrivilege.New("can't list requested resources in namespace %s", ns))
		}
		return nil, false
	}
	return allowed, true
}
