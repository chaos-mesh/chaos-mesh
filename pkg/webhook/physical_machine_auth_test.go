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

package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionv1 "k8s.io/api/admission/v1"
	authnv1 "k8s.io/api/authentication/v1"
	authzv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	authorizationv1 "k8s.io/client-go/kubernetes/typed/authorization/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/rest/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func TestPhysicalMachineAuthorization(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Physical machine authorization")
}

var _ = Describe("Physical machine authorization", func() {
	const registered = `{"action":"stress-cpu","mode":"all","selector":{"physicalMachines":{"victim":["host"]}},"stress-cpu":{"load":1,"workers":1}}`
	const direct = `{"action":"stress-cpu","mode":"all","address":["https://host.example:31767"],"stress-cpu":{"load":1,"workers":1}}`
	const schedule = `{"schedule":"@every 1m","type":"PhysicalMachineChaos","physicalmachineChaos":` + direct + `}`
	const workflow = `{"entry":"host","templates":[{"name":"host","templateType":"PhysicalMachineChaos","physicalmachineChaos":` + direct + `}]}`
	const workflowWithSchedule = `{"entry":"sched","templates":[{"name":"sched","templateType":"Schedule","schedule":` + schedule + `}]}`
	const scheduleWithWorkflow = `{"schedule":"@every 1m","type":"Workflow","workflow":` + workflow + `}`
	const mixedWorkflow = `{"entry":"root","templates":[{"name":"root","templateType":"Parallel","children":["host","pod"]},{"name":"host","templateType":"PhysicalMachineChaos","physicalmachineChaos":` + direct + `},{"name":"pod","templateType":"PodChaos","podChaos":{"action":"pod-kill","mode":"one","selector":{"namespaces":["victim"]}}}]}`
	const physicalNode = `{"workflowName":"parent","templateName":"host","type":"PhysicalMachineChaos","physicalmachineChaos":` + direct + `}`
	const parallelNode = `{"workflowName":"parent","templateName":"root","type":"Parallel","children":["host"]}`
	const registration = `{"address":"https://host.example:31767"}`
	physicalUse := []string{"physicalmachinechaos"}
	nodeUse := []string{"workflownodes"}
	managerUse := []string{"physicalmachinechaos", "workflownodes"}

	DescribeTable("requires cluster-wide use permission",
		func(kind string, operation admissionv1.Operation, spec string, permissions []string, allowed bool) {
			scheme := runtime.NewScheme()
			Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())
			config := &rest.Config{
				Host:          "https://apiserver.example",
				ContentConfig: rest.ContentConfig{ContentType: runtime.ContentTypeJSON},
			}
			auth, err := authorizationv1.NewForConfigAndClient(config, fake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
				var review authzv1.SubjectAccessReview
				Expect(json.NewDecoder(req.Body).Decode(&review)).To(Succeed())
				attrs := review.Spec.ResourceAttributes
				var verdict string
				if attrs != nil && attrs.Group == "chaos-mesh.org" && attrs.Verb == "use" && attrs.Namespace == "" && slices.Contains(permissions, attrs.Resource) {
					verdict = `{"status":{"allowed":true}}`
				} else {
					verdict = `{"status":{"allowed":false,"denied":true}}`
				}
				return &http.Response{
					StatusCode: http.StatusCreated,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(verdict)),
				}, nil
			}))
			Expect(err).NotTo(HaveOccurred())

			validator := NewAuthValidator(true, auth, scheme, false, "tenant", false, logr.Discard())
			response := validator.Handle(context.Background(), admissionRequest(kind, operation, spec))
			Expect(response.Allowed).To(Equal(allowed), "%s %s admission must allow=%t", operation, kind, allowed)
			if !allowed {
				Expect(response.Result.Code).To(Equal(int32(http.StatusForbidden)))
			}
		},
		Entry("rejects direct experiment", "PhysicalMachineChaos", admissionv1.Create, direct, nil, false),
		Entry("rejects registered experiment", "PhysicalMachineChaos", admissionv1.Create, registered, nil, false),
		Entry("rejects direct address update", "PhysicalMachineChaos", admissionv1.Update, direct, nil, false),
		Entry("rejects schedule", "Schedule", admissionv1.Create, schedule, nil, false),
		Entry("rejects schedule containing a physical workflow", "Schedule", admissionv1.Create, scheduleWithWorkflow, nil, false),
		Entry("rejects workflow", "Workflow", admissionv1.Create, workflow, nil, false),
		Entry("rejects workflow containing a physical schedule", "Workflow", admissionv1.Create, workflowWithSchedule, nil, false),
		Entry("rejects physical node with node permission alone", "WorkflowNode", admissionv1.Create, physicalNode, nodeUse, false),
		Entry("rejects indirect node", "WorkflowNode", admissionv1.Create, parallelNode, nil, false),
		Entry("rejects workflow node status update", "WorkflowNode/status", admissionv1.Update, parallelNode, nil, false),
		Entry("rejects registration", "PhysicalMachine", admissionv1.Create, registration, nil, false),
		Entry("rejects relabeling a registration", "PhysicalMachine", admissionv1.Update, registration, nil, false),
		Entry("allows authorized direct experiment", "PhysicalMachineChaos", admissionv1.Create, direct, physicalUse, true),
		Entry("allows authorized registered experiment", "PhysicalMachineChaos", admissionv1.Create, registered, physicalUse, true),
		Entry("allows authorized registration", "PhysicalMachine", admissionv1.Create, registration, physicalUse, true),
		Entry("allows authorized workflow", "Workflow", admissionv1.Create, workflow, physicalUse, true),
		Entry("allows authorized workflow containing a physical schedule", "Workflow", admissionv1.Create, workflowWithSchedule, physicalUse, true),
		Entry("allows authorized schedule containing a physical workflow", "Schedule", admissionv1.Create, scheduleWithWorkflow, physicalUse, true),
		Entry("allows a manager to create a physical node", "WorkflowNode", admissionv1.Create, physicalNode, managerUse, true),
		Entry("allows a manager to update node status", "WorkflowNode/status", admissionv1.Update, parallelNode, managerUse, true),
	)

	It("enforces both physical machine use and pod target namespace checks on mixed workflows", func() {
		scheme := runtime.NewScheme()
		Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())

		run := func(allowVictimNamespace bool) admission.Response {
			config := &rest.Config{
				Host:          "https://apiserver.example",
				ContentConfig: rest.ContentConfig{ContentType: runtime.ContentTypeJSON},
			}
			auth, err := authorizationv1.NewForConfigAndClient(config, fake.CreateHTTPClient(func(req *http.Request) (*http.Response, error) {
				var review authzv1.SubjectAccessReview
				Expect(json.NewDecoder(req.Body).Decode(&review)).To(Succeed())
				attrs := review.Spec.ResourceAttributes
				allowed := false
				if attrs != nil && attrs.Group == "chaos-mesh.org" {
					if attrs.Verb == "use" && attrs.Namespace == "" && attrs.Resource == "physicalmachinechaos" {
						allowed = true
					}
					if allowVictimNamespace && attrs.Verb == "create" && attrs.Namespace == "victim" && attrs.Resource == "workflows" {
						allowed = true
					}
				}
				verdict := `{"status":{"allowed":false,"denied":true}}`
				if allowed {
					verdict = `{"status":{"allowed":true}}`
				}
				return &http.Response{
					StatusCode: http.StatusCreated,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(verdict)),
				}, nil
			}))
			Expect(err).NotTo(HaveOccurred())

			validator := NewAuthValidator(true, auth, scheme, false, "tenant", false, logr.Discard())
			req := admissionRequest("Workflow", admissionv1.Create, mixedWorkflow)
			req.Resource = metav1.GroupVersionResource{Group: req.Kind.Group, Version: req.Kind.Version, Resource: "workflows"}
			return validator.Handle(context.Background(), req)
		}

		denied := run(false)
		Expect(denied.Allowed).To(BeFalse())
		Expect(denied.Result.Code).To(Equal(int32(http.StatusForbidden)))

		allowed := run(true)
		Expect(allowed.Allowed).To(BeTrue())
	})

	DescribeTable("handles garbage collector cleanup without cluster-wide use permission",
		func(username string, setup func(*v1alpha1.WorkflowNode), mutate func(*v1alpha1.WorkflowNode), allowed bool) {
			scheme := runtime.NewScheme()
			Expect(v1alpha1.AddToScheme(scheme)).To(Succeed())
			auth, err := authorizationv1.NewForConfigAndClient(&rest.Config{Host: "https://apiserver.example"}, fake.CreateHTTPClient(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusCreated,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"status":{"allowed":false,"denied":true}}`)),
				}, nil
			}))
			Expect(err).NotTo(HaveOccurred())

			deletedAt := metav1.Now()
			old := &v1alpha1.WorkflowNode{
				TypeMeta: metav1.TypeMeta{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "WorkflowNode"},
				ObjectMeta: metav1.ObjectMeta{
					Name: "test", Namespace: "tenant", DeletionTimestamp: &deletedAt,
					Finalizers: []string{metav1.FinalizerDeleteDependents, "example.com/cleanup"},
					ManagedFields: []metav1.ManagedFieldsEntry{{
						Manager:    "chaos-controller-manager",
						Operation:  metav1.ManagedFieldsOperationUpdate,
						APIVersion: "chaos-mesh.org/v1alpha1",
					}},
				},
				Spec: v1alpha1.WorkflowNodeSpec{TemplateName: "wait"},
			}
			if setup != nil {
				setup(old)
			}
			next := old.DeepCopy()
			next.ManagedFields = append(next.ManagedFields, metav1.ManagedFieldsEntry{
				Manager:    "kube-controller-manager",
				Operation:  metav1.ManagedFieldsOperationUpdate,
				APIVersion: "chaos-mesh.org/v1alpha1",
			})
			if mutate != nil {
				mutate(next)
			}
			oldRaw, err := json.Marshal(old)
			Expect(err).NotTo(HaveOccurred())
			newRaw, err := json.Marshal(next)
			Expect(err).NotTo(HaveOccurred())

			req := admissionRequest("WorkflowNode", admissionv1.Update, "{}")
			if username != "" {
				req.UserInfo.Username = username
			}
			req.OldObject.Raw = oldRaw
			req.Object.Raw = newRaw
			validator := NewAuthValidator(true, auth, scheme, false, "tenant", false, logr.Discard())
			response := validator.Handle(context.Background(), req)
			Expect(response.Allowed).To(Equal(allowed))
			if !allowed {
				Expect(response.Result.Code).To(Equal(int32(http.StatusForbidden)))
			}
		},
		Entry("allows removing foregroundDeletion when managedFields change",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			nil,
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = []string{"example.com/cleanup"} },
			true,
		),
		Entry("allows removing sole foregroundDeletion finalizer",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = []string{metav1.FinalizerDeleteDependents} },
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = nil },
			true,
		),
		Entry("allows removing orphan finalizer on terminating object",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			func(node *v1alpha1.WorkflowNode) {
				node.Finalizers = []string{metav1.FinalizerOrphanDependents, "example.com/cleanup"}
			},
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = []string{"example.com/cleanup"} },
			true,
		),
		Entry("rejects removing foregroundDeletion when object is not terminating",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			func(node *v1alpha1.WorkflowNode) { node.DeletionTimestamp = nil },
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = []string{"example.com/cleanup"} },
			false,
		),
		Entry("rejects tenant user removing foregroundDeletion on a terminating object",
			"tenant-user",
			nil,
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = []string{"example.com/cleanup"} },
			false,
		),
		Entry("rejects editing the node spec",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			nil,
			func(node *v1alpha1.WorkflowNode) {
				node.Finalizers = []string{"example.com/cleanup"}
				node.Spec.TemplateName = "other"
			},
			false,
		),
		Entry("rejects editing metadata",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			nil,
			func(node *v1alpha1.WorkflowNode) {
				node.Finalizers = []string{"example.com/cleanup"}
				node.Labels = map[string]string{"test": "changed"}
			},
			false,
		),
		Entry("rejects removing another finalizer",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			nil,
			func(node *v1alpha1.WorkflowNode) { node.Finalizers = nil },
			false,
		),
		Entry("allows garbage collector to remove ownerReference during orphan deletion",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			func(node *v1alpha1.WorkflowNode) {
				node.DeletionTimestamp = nil
				node.OwnerReferences = []metav1.OwnerReference{
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "Workflow", Name: "parent", UID: "parent-uid"},
				}
			},
			func(node *v1alpha1.WorkflowNode) { node.OwnerReferences = nil },
			true,
		),
		Entry("allows kube-controller-manager to remove ownerReference during orphan deletion",
			"system:kube-controller-manager",
			func(node *v1alpha1.WorkflowNode) {
				node.DeletionTimestamp = nil
				node.OwnerReferences = []metav1.OwnerReference{
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "Workflow", Name: "parent", UID: "parent-uid"},
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "WorkflowNode", Name: "other", UID: "other-uid"},
				}
			},
			func(node *v1alpha1.WorkflowNode) {
				node.OwnerReferences = []metav1.OwnerReference{
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "WorkflowNode", Name: "other", UID: "other-uid"},
				}
			},
			true,
		),
		Entry("rejects tenant user removing ownerReference on a live object",
			"tenant-user",
			func(node *v1alpha1.WorkflowNode) {
				node.DeletionTimestamp = nil
				node.OwnerReferences = []metav1.OwnerReference{
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "Workflow", Name: "parent", UID: "parent-uid"},
				}
			},
			func(node *v1alpha1.WorkflowNode) { node.OwnerReferences = nil },
			false,
		),
		Entry("rejects garbage collector modifying ownerReference instead of removing it",
			"system:serviceaccount:kube-system:generic-garbage-collector",
			func(node *v1alpha1.WorkflowNode) {
				node.DeletionTimestamp = nil
				node.OwnerReferences = []metav1.OwnerReference{
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "Workflow", Name: "parent", UID: "parent-uid"},
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "WorkflowNode", Name: "other", UID: "other-uid"},
				}
			},
			func(node *v1alpha1.WorkflowNode) {
				node.OwnerReferences = []metav1.OwnerReference{
					{APIVersion: "chaos-mesh.org/v1alpha1", Kind: "Workflow", Name: "forged", UID: "forged-uid"},
				}
			},
			false,
		),
	)
})

func admissionRequest(kind string, operation admissionv1.Operation, spec string) admission.Request {
	kind, subResource, _ := strings.Cut(kind, "/")
	const group = "chaos-mesh.org"
	const version = "v1alpha1"
	return admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{
		Kind:        metav1.GroupVersionKind{Group: group, Version: version, Kind: kind},
		Operation:   operation,
		SubResource: subResource,
		Namespace:   "tenant",
		UserInfo:    authnv1.UserInfo{Username: "tenant-user"},
		Object:      runtime.RawExtension{Raw: []byte(`{"apiVersion":"` + group + "/" + version + `","kind":"` + kind + `","metadata":{"namespace":"tenant","name":"test"},"spec":` + spec + `}`)},
	}}
}
