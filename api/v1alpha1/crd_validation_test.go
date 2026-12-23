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

package v1alpha1

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// These specs exercise the CRD schemas against the envtest API server,
// without the validating webhook.
var _ = Describe("CRD validation rules", func() {
	meta := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: "default"}
	}

	containerKill := func(names ...string) *PodChaosSpec {
		return &PodChaosSpec{
			Action: ContainerKillAction,
			ContainerSelector: ContainerSelector{
				PodSelector:    PodSelector{Mode: OneMode},
				ContainerNames: names,
			},
		}
	}

	pmChaos := func(action PhysicalMachineChaosAction, info ExpInfo) *PhysicalMachineChaosSpec {
		return &PhysicalMachineChaosSpec{
			Action: action,
			PhysicalMachineSelector: PhysicalMachineSelector{
				Address: []string{"http://192.0.2.1:31767"},
				Mode:    OneMode,
			},
			ExpInfo: info,
		}
	}

	expectRejected := func(obj client.Object, message string) {
		err := k8sClient.Create(context.TODO(), obj)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(message))
	}

	expectAccepted := func(obj client.Object) {
		Expect(k8sClient.Create(context.TODO(), obj)).To(Succeed())
		Expect(k8sClient.Delete(context.TODO(), obj)).To(Succeed())
	}

	for _, kind := range []string{"HTTPChaos", "IOChaos", "JVMChaos"} {
		It("rejects "+kind+" without a spec", func() {
			obj := &unstructured.Unstructured{}
			obj.SetGroupVersionKind(SchemeGroupVersion.WithKind(kind))
			obj.SetNamespace("default")
			obj.SetName("missing-spec")
			expectRejected(obj, "spec: Required value")
		})
	}

	Context("PhysicalMachineChaos", func() {
		pm := func(name string, action PhysicalMachineChaosAction, info ExpInfo) *PhysicalMachineChaos {
			return &PhysicalMachineChaos{ObjectMeta: meta(name), Spec: *pmChaos(action, info)}
		}

		DescribeTable("rejects invalid action settings",
			func(name string, action PhysicalMachineChaosAction, info ExpInfo, message string) {
				expectRejected(pm(name, action, info), message)
			},
			Entry("empty UID", "pm-uid-empty", PMJVMGCAction,
				ExpInfo{UID: new(""), JVMGC: &JVMGCSpec{PMJVMCommonSpec: PMJVMCommonSpec{Pid: 1}}}, "spec.uid"),
			Entry("explicit zero JVM port", "pm-jvm-port-zero", PMJVMGCAction,
				ExpInfo{JVMGC: &JVMGCSpec{PMJVMCommonSpec: PMJVMCommonSpec{Pid: 1, Port: new(int32(0))}}}, "spec.jvm-gc.port"),
			Entry("HTTP port above 65535", "pm-http-port-high", PMHTTPAbortAction,
				ExpInfo{HTTPAbort: &HTTPAbortSpec{HTTPCommonSpec: HTTPCommonSpec{Target: "Request", ProxyPorts: []uint{8080}, Port: new(int32(65536))}}}, "spec.http-abort.port"),
			Entry("zero flood parallelism", "pm-parallel-zero", PMNetworkFloodAction,
				ExpInfo{NetworkFlood: &NetworkFloodSpec{IPAddress: "192.0.2.1", Port: "5001", Rate: "1M", Duration: "1s", Parallel: new(int32(0))}}, "spec.network-flood.parallel"),
			Entry("zero append count", "pm-append-zero", PMFileAppendAction,
				ExpInfo{FileAppend: &FileAppendSpec{FileName: "file", Data: "test", Count: new(0)}}, "spec.file-append.count"),
			Entry("empty disk path", "pm-disk-path-empty", PMDiskFillAction,
				ExpInfo{DiskFill: &DiskFillSpec{DiskFileSpec: DiskFileSpec{Size: "1MiB", Path: new("")}}}, "spec.disk-fill.path"),
			Entry("empty filename alongside a directory", "pm-file-empty", PMFileCreateAction,
				ExpInfo{FileCreate: &FileCreateSpec{FileName: new(""), DirName: new("dir")}}, "spec.file-create.file-name"),
			Entry("empty cache size alongside a percentage", "pm-cache-empty", PMRedisCacheLimitAction,
				ExpInfo{RedisCacheLimit: &RedisCacheLimitSpec{RedisCommonSpec: RedisCommonSpec{Addr: "redis:6379"}, Size: new(""), Percent: new("50%")}}, "spec.redis-cacheLimit.cacheSize"),
			Entry("process signal", "cel-pm-process-signal", PMProcessAction,
				ExpInfo{Process: &ProcessSpec{Process: "nginx"}}, "signal must be positive"),
			Entry("negative process signal", "cel-pm-process-signal-negative", PMProcessAction,
				ExpInfo{Process: &ProcessSpec{Process: "nginx", Signal: -1}}, "signal must be positive"),
		)

		DescribeTable("accepts actions with their required fields",
			func(name string, action PhysicalMachineChaosAction, info ExpInfo) {
				expectAccepted(pm(name, action, info))
			},
			Entry("omitted JVM port and UID", "pm-jvm-default", PMJVMGCAction,
				ExpInfo{JVMGC: &JVMGCSpec{PMJVMCommonSpec: PMJVMCommonSpec{Pid: 1}}}),
			Entry("maximum JVM port", "pm-jvm-max", PMJVMGCAction,
				ExpInfo{JVMGC: &JVMGCSpec{PMJVMCommonSpec: PMJVMCommonSpec{Pid: 1, Port: new(int32(65535))}}}),
			Entry("zero correlation and jitter", "pm-delay-zero", PMNetworkDelayAction,
				ExpInfo{NetworkDelay: &NetworkDelaySpec{NetworkCommonSpec: NetworkCommonSpec{Device: "eth0", Correlation: new("0")}, Latency: "1ms", Jitter: new("0ms")}}),
		)
	})

	Context("Schedule", func() {
		schedule := func(name string, embed EmbedChaos, scheduleType ScheduleTemplateType) *Schedule {
			return &Schedule{
				ObjectMeta: meta(name),
				Spec: ScheduleSpec{
					Schedule:          "* * * * 1",
					ScheduleItem:      ScheduleItem{EmbedChaos: embed},
					Type:              scheduleType,
					ConcurrencyPolicy: ForbidConcurrent,
				},
			}
		}

		It("rejects an embedded process action without a signal", func() {
			expectRejected(schedule("cel-schedule-pm", EmbedChaos{PhysicalMachineChaos: pmChaos(PMProcessAction, ExpInfo{Process: &ProcessSpec{Process: "nginx"}})}, ScheduleTypePhysicalMachineChaos), "signal must be positive")
		})

		It("rejects an explicit zero starting deadline in both standalone and workflow schedules", func() {
			embed := EmbedChaos{PodChaos: containerKill("app")}
			standalone := schedule("schedule-zero-deadline", embed, ScheduleTypePodChaos)
			standalone.Spec.StartingDeadlineSeconds = new(int64(0))
			expectRejected(standalone, "spec.startingDeadlineSeconds")
			nested := &ChaosOnlyScheduleSpec{
				Schedule: "* * * * *", Type: ScheduleTypePodChaos, EmbedChaos: embed,
				ConcurrencyPolicy: ForbidConcurrent, StartingDeadlineSeconds: new(int64(0)),
			}
			workflow := &Workflow{
				ObjectMeta: meta("workflow-zero-deadline"),
				Spec: WorkflowSpec{Entry: "run", Templates: []Template{{
					Name: "run", Type: TypeSchedule, Deadline: new("10m"), Schedule: nested,
				}}},
			}
			expectRejected(workflow, "spec.templates[0].schedule.startingDeadlineSeconds")
			nested.StartingDeadlineSeconds = new(int64(1))
			expectAccepted(workflow)
		})

		It("defaults an omitted concurrency policy in a scheduled workflow without overriding Allow", func() {
			s := schedule("nested-schedule-policy", EmbedChaos{}, ScheduleTypeWorkflow)
			s.Spec.ConcurrencyPolicy = ""
			s.Spec.Workflow = &WorkflowSpec{Entry: "run", Templates: []Template{
				{Name: "run", Type: TypeSchedule, Schedule: &ChaosOnlyScheduleSpec{
					Schedule: "@every 1m", Type: ScheduleTypePodChaos, EmbedChaos: EmbedChaos{PodChaos: containerKill("app")},
				}},
			}}
			ctx := context.Background()
			Expect(k8sClient.Create(ctx, s)).To(Succeed())
			DeferCleanup(k8sClient.Delete, ctx, s)
			Expect(s.Spec.ConcurrencyPolicy).To(Equal(ForbidConcurrent))
			Expect(s.Spec.Workflow.Templates[0].Schedule.ConcurrencyPolicy).To(Equal(ForbidConcurrent))
			s.Spec.Workflow.Templates[0].Schedule.ConcurrencyPolicy = AllowConcurrent
			Expect(k8sClient.Update(ctx, s)).To(Succeed())
			Expect(s.Spec.Workflow.Templates[0].Schedule.ConcurrencyPolicy).To(Equal(AllowConcurrent))
		})
	})
})
