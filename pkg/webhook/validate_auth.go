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

// Package webhook validates admission requests against user permissions in affected namespaces or across the cluster.
package webhook

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	admissionv1 "k8s.io/api/admission/v1"
	authnv1 "k8s.io/api/authentication/v1"
	authzv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	authorizationv1 "k8s.io/client-go/kubernetes/typed/authorization/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

var alwaysAllowedKind = []string{
	v1alpha1.KindAWSChaos,
	v1alpha1.KindPodNetworkChaos,
	v1alpha1.KindPodIOChaos,
	v1alpha1.KindGCPChaos,
	v1alpha1.KindPodHttpChaos,
	v1alpha1.KindStatusCheck,
	v1alpha1.KindRemoteCluster,
}

// +kubebuilder:webhook:path=/validate-auth,mutating=false,failurePolicy=fail,groups=chaos-mesh.org,resources=*;workflownodes/status,verbs=create;update,versions=v1alpha1,name=vauth.kb.io

// AuthValidator validates the authority
type AuthValidator struct {
	enabled bool
	authCli *authorizationv1.AuthorizationV1Client

	decoder admission.Decoder

	clusterScoped         bool
	targetNamespace       string
	enableFilterNamespace bool
	logger                logr.Logger
}

// NewAuthValidator returns a new AuthValidator
func NewAuthValidator(enabled bool, authCli *authorizationv1.AuthorizationV1Client, decoderScheme *runtime.Scheme,
	clusterScoped bool, targetNamespace string, enableFilterNamespace bool, logger logr.Logger) *AuthValidator {
	return &AuthValidator{
		enabled:               enabled,
		authCli:               authCli,
		decoder:               admission.NewDecoder(decoderScheme),
		clusterScoped:         clusterScoped,
		targetNamespace:       targetNamespace,
		enableFilterNamespace: enableFilterNamespace,
		logger:                logger,
	}
}

// Handle checks the request user's permissions for the affected namespaces or cluster.
// It allows requests without checking permissions when validation is disabled or the kind is exempt.
func (v *AuthValidator) Handle(_ context.Context, req admission.Request) admission.Response {
	if !v.enabled {
		return admission.Allowed("")
	}

	username := req.UserInfo.Username
	groups := req.UserInfo.Groups
	requestKind := req.Kind.Kind

	if contains(alwaysAllowedKind, requestKind) {
		return admission.Allowed(fmt.Sprintf("skip the RBAC check for type %s", requestKind))
	}

	var chaos client.Object
	switch requestKind {
	case v1alpha1.KindWorkflowNode:
		chaos = &v1alpha1.WorkflowNode{}
	case v1alpha1.KindPhysicalMachine:
		chaos = &v1alpha1.PhysicalMachine{}
	default:
		kind, ok := v1alpha1.AllKindsIncludeScheduleAndWorkflow()[requestKind]
		if !ok {
			err := errors.Wrapf(errInvalidValue, "kind %s is not support", requestKind)
			return admission.Errored(http.StatusBadRequest, err)
		}
		chaos = kind.SpawnObject()
	}

	err := v.decoder.Decode(req, chaos)
	if err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	scope := authorizationScopeFor(chaos)

	var useResources []string
	if requestKind == v1alpha1.KindWorkflowNode {
		useResources = append(useResources, "workflownodes")
	}
	if scope.physicalMachineChaos || requestKind == v1alpha1.KindPhysicalMachine {
		useResources = append(useResources, "physicalmachinechaos")
	}
	if len(useResources) > 0 && v.isGarbageCollectorCleanup(req) {
		useResources = nil
	}
	for _, resource := range useResources {
		allow, err := v.authResource(req.UserInfo, "", resource, "use")
		if err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}
		if !allow {
			return admission.Denied(fmt.Sprintf("%s is forbidden to use %s on cluster", username, resource))
		}
	}
	// Cluster-wide "use" on workflownodes is reserved for chaos-controller-manager,
	// so skip pod-selector checks here to preserve namespace-scoped controller operation.
	if requestKind == v1alpha1.KindWorkflowNode {
		return admission.Allowed("")
	}

	verb := sarVerb(req.Operation)

	if scope.requireClusterPrivileges {
		allow, err := v.authResource(req.UserInfo, "", req.Resource.Resource, verb)
		if err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}

		if !allow {
			return admission.Denied(fmt.Sprintf("%s is forbidden on cluster", username))
		}
		v.logger.Info("user have the privileges on cluster, auth validate passed", "user", username, "groups", groups, "namespace", scope.namespaces)
	} else if len(scope.namespaces) > 0 {
		v.logger.Info("start validating user", "user", username, "groups", groups, "namespace", scope.namespaces)

		for namespace := range scope.namespaces {
			allow, err := v.authResource(req.UserInfo, namespace, req.Resource.Resource, verb)
			if err != nil {
				return admission.Errored(http.StatusBadRequest, err)
			}

			if !allow {
				return admission.Denied(fmt.Sprintf("%s is forbidden on namespace %s", username, namespace))
			}
		}

		v.logger.Info("user have the privileges on namespace, auth validate passed", "user", username, "groups", groups, "namespace", scope.namespaces)
	} else if len(useResources) > 0 {
		v.logger.Info("user have the cluster use privileges, auth validate passed", "user", username, "groups", groups, "resources", useResources)
	}

	return admission.Allowed("")
}

func (v *AuthValidator) isGarbageCollectorCleanup(req admission.Request) bool {
	if req.Operation != admissionv1.Update || req.SubResource != "" || !isGarbageCollectorUser(req.UserInfo.Username) {
		return false
	}

	var oldObj, newObj unstructured.Unstructured
	if err := v.decoder.DecodeRaw(req.OldObject, &oldObj); err != nil {
		return false
	}
	if err := v.decoder.Decode(req, &newObj); err != nil {
		return false
	}

	// kube-apiserver updates metadata.managedFields before invoking validating webhooks.
	oldObj.SetManagedFields(nil)
	newObj.SetManagedFields(nil)

	if oldObj.GetDeletionTimestamp() != nil && removesOnlyGCFinalizer(oldObj.GetFinalizers(), newObj.GetFinalizers()) {
		oldObj.SetFinalizers(nil)
		newObj.SetFinalizers(nil)
		return reflect.DeepEqual(oldObj.Object, newObj.Object)
	}

	if removesOnlyOwnerReference(oldObj.GetOwnerReferences(), newObj.GetOwnerReferences()) {
		oldObj.SetOwnerReferences(nil)
		newObj.SetOwnerReferences(nil)
		return reflect.DeepEqual(oldObj.Object, newObj.Object)
	}

	return false
}

func removesOnlyGCFinalizer(oldFinalizers, newFinalizers []string) bool {
	for _, target := range []string{metav1.FinalizerDeleteDependents, metav1.FinalizerOrphanDependents} {
		index := slices.Index(oldFinalizers, target)
		if index < 0 {
			continue
		}
		without := append(slices.Clone(oldFinalizers[:index]), oldFinalizers[index+1:]...)
		if slices.Equal(without, newFinalizers) {
			return true
		}
	}
	return false
}

func removesOnlyOwnerReference(oldRefs, newRefs []metav1.OwnerReference) bool {
	if len(newRefs) >= len(oldRefs) {
		return false
	}
	j := 0
	for i := 0; i < len(oldRefs) && j < len(newRefs); i++ {
		if reflect.DeepEqual(oldRefs[i], newRefs[j]) {
			j++
		}
	}
	return j == len(newRefs)
}

func isGarbageCollectorUser(username string) bool {
	return username == "system:serviceaccount:kube-system:generic-garbage-collector" ||
		username == "system:kube-controller-manager"
}

// sarVerb maps the admission operation to the verb checked in the
// SubjectAccessReview, so the permission check matches the action
// the user is actually performing.
func sarVerb(op admissionv1.Operation) string {
	switch op {
	case admissionv1.Create:
		return "create"
	case admissionv1.Update:
		return "update"
	default:
		// The webhook only registers create and update. Fall back to
		// the lowercase operation name for any other value.
		return strings.ToLower(string(op))
	}
}

func (v *AuthValidator) authResource(userInfo authnv1.UserInfo, namespace, resourceName, verb string) (bool, error) {
	sar := authzv1.SubjectAccessReview{
		Spec: authzv1.SubjectAccessReviewSpec{
			ResourceAttributes: &authzv1.ResourceAttributes{
				Namespace: namespace,
				Verb:      verb,
				Group:     "chaos-mesh.org",
				Resource:  resourceName,
			},
			User:   userInfo.Username,
			UID:    userInfo.UID,
			Groups: userInfo.Groups,
			Extra:  convertExtra(userInfo.Extra),
		},
	}

	// FIXME: get context from parameter
	response, err := v.authCli.SubjectAccessReviews().Create(context.TODO(), &sar, metav1.CreateOptions{})
	if err != nil {
		return false, err
	}

	return response.Status.Allowed, nil
}

func contains(arr []string, target string) bool {
	return slices.Contains(arr, target)
}

func convertExtra(in map[string]authnv1.ExtraValue) map[string]authzv1.ExtraValue {
	if in == nil {
		return nil
	}
	// map from authentication and authorization types
	extra := make(map[string]authzv1.ExtraValue)
	for key, value := range in {
		extra[key] = authzv1.ExtraValue(value)
	}
	return extra
}
