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
	"net/http"
	"slices"
	"strings"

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
	return reviewResourceAccess(ctx, kubeCli, ns, verb, "*")
}

func reviewResourceAccess(ctx context.Context, kubeCli authclient.AuthorizationV1Interface, ns, verb, resource string) (bool, error) {
	sar := &authorizationv1.SelfSubjectAccessReview{
		Spec: authorizationv1.SelfSubjectAccessReviewSpec{
			ResourceAttributes: &authorizationv1.ResourceAttributes{
				Namespace: ns,
				Verb:      verb,
				Group:     "chaos-mesh.org",
				Resource:  resource,
			},
		},
	}
	result, err := kubeCli.SelfSubjectAccessReviews().Create(ctx, sar, metav1.CreateOptions{})
	if err != nil {
		return false, err
	}
	return result.Status.Allowed, nil
}

var dashboardResources = func() []string {
	resources := []string{"schedules", "workflows"}
	// Experiment CRDs use the lowercase kind as their plural resource name.
	for kind := range v1alpha1.AllKinds() {
		resources = append(resources, strings.ToLower(kind))
	}
	return resources
}()

// CanListDashboardResource is only for the namespace picker. Each endpoint
// still authorizes its own requests, including the wildcard checks for archives and events.
func CanListDashboardResource(ctx context.Context, auth authclient.AuthorizationV1Interface, ns string) (bool, error) {
	// Ask for all rules at once instead of checking every resource in every namespace.
	if ns != "" {
		review, err := auth.SelfSubjectRulesReviews().Create(ctx, &authorizationv1.SelfSubjectRulesReview{
			Spec: authorizationv1.SelfSubjectRulesReviewSpec{Namespace: ns},
		}, metav1.CreateOptions{})
		if err != nil && !apierrors.IsForbidden(err) {
			return false, err
		}
		if err == nil {
			if slices.ContainsFunc(review.Status.ResourceRules, listsDashboardResource) {
				return true, nil
			}
			if !review.Status.Incomplete {
				return false, nil
			}
		}
	}

	// Rules reviews require a namespace and may be unavailable or incomplete.
	for _, resource := range dashboardResources {
		allowed, err := reviewResourceAccess(ctx, auth, ns, "list", resource)
		if err != nil || allowed {
			return allowed, err
		}
	}
	return false, nil
}

func listsDashboardResource(rule authorizationv1.ResourceRule) bool {
	matches := func(values []string, value string) bool {
		return slices.Contains(values, "*") || slices.Contains(values, value)
	}
	// The Dashboard lists resources without a metadata.name field selector.
	return len(rule.ResourceNames) == 0 &&
		matches(rule.Verbs, "list") &&
		matches(rule.APIGroups, v1alpha1.SchemeGroupVersion.Group) &&
		slices.ContainsFunc(dashboardResources, func(resource string) bool {
			return matches(rule.Resources, resource)
		})
}
