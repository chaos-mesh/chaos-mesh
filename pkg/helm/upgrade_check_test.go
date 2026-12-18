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

package helm

import (
	"errors"
	"strings"
	"text/template"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
)

var _ = Describe("Helm upgrade safety check", func() {
	type object = map[string]any
	var (
		release common.ReleaseOptions
		values  object
		lists   map[string][]object
		queries []string
		lookup  func(string, string, string, string) (object, error)
	)

	BeforeEach(func() {
		release = common.ReleaseOptions{Name: "mesh", Namespace: "cm", IsUpgrade: true, Revision: 2}
		values = object{}
		lists = map[string][]object{}
		queries = nil
		lookup = func(version, kind, namespace, _ string) (object, error) {
			if kind == "Secret" {
				return nil, nil
			}
			queries = append(queries, namespace+"/"+kind)
			return object{"apiVersion": version, "kind": kind + "List", "items": lists[kind]}, nil
		}
	})

	render := func() error {
		chart, err := loader.Load("../../helm/chaos-mesh")
		Expect(err).NotTo(HaveOccurred())
		data, err := chartutil.ToRenderValues(chart, values, release, nil)
		Expect(err).NotTo(HaveOccurred())
		e := engine.Engine{CustomTemplateFuncs: template.FuncMap{"lookup": lookup}}
		_, err = e.Render(chart, data)
		return err
	}

	It("does not query the cluster on install or offline template previews", func() {
		release = common.ReleaseOptions{Name: "mesh", Namespace: "cm", IsInstall: true, Revision: 1}
		Expect(render()).To(Succeed())
		release.IsInstall, release.IsUpgrade = false, true
		Expect(render()).To(Succeed())
		Expect(queries).To(BeEmpty())
	})

	It("checks every experiment kind and internal resource without requiring StatusCheck access", func() {
		Expect(render()).To(Succeed())
		expected := []string{"/WorkflowNode", "/PodIOChaos", "/PodHttpChaos", "/PodNetworkChaos"}
		for kind := range v1alpha1.AllKindsIncludeScheduleAndWorkflow() {
			expected = append(expected, "/"+kind)
		}
		Expect(queries).To(ConsistOf(expected))
	})

	It("lists all unsafe resources even when their parent is paused or finished", func() {
		Expect(yaml.Unmarshal([]byte(`
IOChaos:
- kind: IOChaos
  metadata: {namespace: lab, name: partial, annotations: {experiment.chaos-mesh.org/pause: "true"}}
  status:
    experiment: {desiredPhase: Stop, containerRecords: [{phase: Not Injected}, {phase: Injected}]}
- kind: IOChaos
  metadata: {namespace: lab, name: unknown}
- kind: IOChaos
  metadata: {namespace: lab, name: deleting, deletionTimestamp: "2026-01-01T00:00:00Z", finalizers: [chaos-mesh/records]}
  status:
    experiment: {desiredPhase: Stop, containerRecords: [{phase: Not Injected}]}
PodChaos:
- kind: PodChaos
  metadata: {namespace: lab, name: retry}
  spec: {action: pod-kill}
  status:
    experiment: {desiredPhase: Run, containerRecords: [{phase: Injected}, {phase: Not Injected}]}
PodIOChaos:
- kind: PodIOChaos
  metadata: {namespace: lab, name: writer, generation: 2}
  status: {observedGeneration: 2, pid: 123}
Schedule:
- kind: Schedule
  metadata: {namespace: lab, name: hourly}
Workflow:
- kind: Workflow
  metadata: {namespace: lab, name: parent}
  status: {conditions: [{type: Accomplished, status: "True"}]}
WorkflowNode:
- kind: WorkflowNode
  metadata: {namespace: lab, name: child}
`), &lists)).To(Succeed())
		err := render()
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(And(
			ContainSubstring("IOChaos lab/partial - recovery unconfirmed"),
			ContainSubstring("IOChaos lab/deleting - deletion or recovery pending"),
			ContainSubstring("PodChaos lab/retry - one-shot action incomplete"),
			ContainSubstring("IOChaos lab/unknown - missing or unknown"),
			ContainSubstring("PodIOChaos lab/writer - I/O mount cleanup unconfirmed"),
			ContainSubstring("Schedule lab/hourly - enabled schedule"),
			ContainSubstring("WorkflowNode lab/child - workflow node unfinished"),
			Not(ContainSubstring("lab/parent")),
			ContainSubstring("--set skipCheckForRevision=2"),
		))
	})

	It("allows recovered, expired and completed one-shot experiments", func() {
		Expect(yaml.Unmarshal([]byte(`
IOChaos:
- kind: IOChaos
  metadata: {namespace: lab, name: paused, annotations: {experiment.chaos-mesh.org/pause: "true"}}
  status:
    experiment: {desiredPhase: Stop, containerRecords: [{phase: Not Injected}]}
PodChaos:
- kind: PodChaos
  metadata: {namespace: lab, name: once}
  spec: {action: pod-kill}
  status:
    experiment: {desiredPhase: Run, containerRecords: [{phase: Injected}]}
- kind: PodChaos
  metadata: {namespace: lab, name: expired, creationTimestamp: "2020-01-01T00:00:00Z"}
  spec: {action: pod-failure, duration: 1h}
  status:
    conditions: [{type: Selected, status: "False"}]
    experiment: {desiredPhase: Stop}
Schedule:
- kind: Schedule
  metadata: {namespace: lab, name: paused, annotations: {experiment.chaos-mesh.org/pause: "true"}}
`), &lists)).To(Succeed())
		Expect(render()).To(Succeed())
	})

	It("matches the controller's completion check for injected actions", func() {
		kinds := v1alpha1.AllKinds()
		completed := map[string]bool{}
		for _, tc := range []struct{ kind, name, spec string }{
			{"AWSChaos", "restart", "{action: ec2-restart}"},
			{"AzureChaos", "restart", "{action: vm-restart}"},
			{"GCPChaos", "reset", "{action: node-reset}"},
			{"PodChaos", "kill", "{action: pod-kill}"},
			{"PodChaos", "container", "{action: container-kill}"},
			{"PodChaos", "failure", "{action: pod-failure}"},
			{"PhysicalMachineChaos", "kill", "{action: process, process: {signal: 9}}"},
			{"PhysicalMachineChaos", "stop", "{action: process, process: {signal: 19}}"},
			{"PhysicalMachineChaos", "recover", "{action: process, process: {signal: 9, recoverCmd: restart}}"},
		} {
			obj := kinds[tc.kind].SpawnObject().(v1alpha1.InnerObject)
			Expect(yaml.Unmarshal([]byte("spec: "+tc.spec), obj)).To(Succeed())
			obj.SetName(tc.name)
			obj.SetNamespace("lab")
			obj.GetObjectKind().SetGroupVersionKind(v1alpha1.SchemeGroupVersion.WithKind(tc.kind))
			obj.GetStatus().Experiment = v1alpha1.ExperimentStatus{
				DesiredPhase: v1alpha1.RunningPhase,
				Records:      []*v1alpha1.Record{{Phase: v1alpha1.Injected}},
			}
			completed[tc.kind+" lab/"+tc.name+" -"] = controller.IsChaosFinished(obj, time.Now())
			item, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
			Expect(err).NotTo(HaveOccurred())
			lists[tc.kind] = append(lists[tc.kind], item)
		}
		err := render()
		Expect(err).To(HaveOccurred())
		for name, done := range completed {
			Expect(strings.Contains(err.Error(), name)).To(Equal(!done), name)
		}
	})

	It("checks the current and requested namespaces when changing scope", func() {
		values = object{"clusterScoped": false, "controllerManager": object{"targetNamespace": "next"}}
		list := lookup
		lookup = func(version, kind, namespace, name string) (object, error) {
			if kind != "Deployment" {
				return list(version, kind, namespace, name)
			}
			Expect(namespace + "/" + name).To(Equal("cm/chaos-controller-manager"))
			var deployment object
			Expect(yaml.Unmarshal([]byte(`
spec:
  template:
    spec:
      containers:
      - name: chaos-mesh
        env:
        - {name: CLUSTER_SCOPED, value: "false"}
        - {name: TARGET_NAMESPACE, value: old}
`), &deployment)).To(Succeed())
			return deployment, nil
		}
		Expect(render()).To(Succeed())
		Expect(queries).To(ContainElements("old/IOChaos", "next/IOChaos"))
		Expect(queries).NotTo(ContainElement("/IOChaos"))
	})

	It("rejects discovery responses when the CRD is missing", func() {
		lookup = func(string, string, string, string) (object, error) {
			return object{"kind": "APIVersions", "items": []object{}}, nil
		}
		Expect(render()).To(MatchError(ContainSubstring("Upgrade check incomplete")))
	})

	It("skips safety checks only for the requested revision and propagates access errors on the next upgrade", func() {
		lookup = func(_, kind, _, _ string) (object, error) {
			if kind == "Secret" {
				return nil, nil
			}
			return nil, errors.New("forbidden")
		}
		values["skipCheckForRevision"] = 2
		Expect(render()).To(Succeed())
		release.Revision++
		Expect(render()).To(MatchError(ContainSubstring("forbidden")))
	})
})
