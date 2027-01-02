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

package utils

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/joomcode/errorx"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func TestKubernetesErrorResponses(t *testing.T) {
	resource := schema.GroupResource{Group: "chaos-mesh.org", Resource: "networkchaos"}
	denied := &apierrors.StatusError{ErrStatus: metav1.Status{
		Status: metav1.StatusFailure, Reason: metav1.StatusReasonForbidden, Code: 403,
		Message: `admission webhook "vnetworkchaos.kb.io" denied the request: invalid selector`,
	}}
	deniedInNamespace := *denied
	deniedInNamespace.ErrStatus.Message += " in the namespace"
	invalid := apierrors.NewInvalid(schema.GroupKind{Group: "chaos-mesh.org", Kind: "Schedule"}, "sample", field.ErrorList{
		field.NotSupported(field.NewPath("spec", "concurrencyPolicy"), "", []string{"Allow", "Forbid"}),
	})

	for _, tc := range []struct {
		name   string
		err    error
		status int
		kind   *errorx.Type
	}{
		{"webhook validation", denied, 400, ErrBadRequest},
		{"wrapped validation", fmt.Errorf("create experiment: %w", denied), 400, ErrBadRequest},
		{"validation mentioning namespace", &deniedInNamespace, 400, ErrBadRequest},
		{"cluster forbidden", apierrors.NewForbidden(resource, "sample", errors.New("at the cluster scope")), 401, ErrNoClusterPrivilege},
		{"namespace forbidden", apierrors.NewForbidden(resource, "sample", errors.New("in the namespace target")), 401, ErrNoNamespacePrivilege},
		{"invalid", invalid, 400, ErrBadRequest},
		{"bad request", apierrors.NewBadRequest("malformed request"), 400, ErrBadRequest},
		{"not found", apierrors.NewNotFound(resource, "missing"), 404, ErrNotFound},
		{"webhook unavailable", apierrors.NewInternalError(errors.New(`failed calling webhook "vnetworkchaos.kb.io": connection refused`)), 500, ErrInternalServer},
		{"other forbidden", apierrors.NewForbidden(resource, "sample", errors.New("operation forbidden")), 500, ErrInternalServer},
		{"unknown", errors.New("unavailable"), 500, ErrInternalServer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(response)
			SetAPImachineryError(ctx, tc.err)
			var body APIError
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != tc.status || body.Code != tc.status || body.Type != tc.kind.FullName() || !ctx.IsAborted() {
				t.Fatalf("status %d, body %+v, aborted %v", response.Code, body, ctx.IsAborted())
			}
		})
	}
}
