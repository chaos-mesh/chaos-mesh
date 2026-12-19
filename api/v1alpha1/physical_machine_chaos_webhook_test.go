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

package v1alpha1

import (
	"context"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("PhysicalMachineChaos action admission", func() {
	redis := RedisCommonSpec{Addr: "redis.example:6379"}
	kafka := KafkaCommonSpec{Host: "broker.example", Port: 9092}
	DescribeTable("validates action-specific required settings",
		func(action PhysicalMachineChaosAction, info ExpInfo, message string) {
			chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{"agent.example:31767"}},
				Action:                  action,
				ExpInfo:                 info,
			}}
			_, err := chaos.ValidateCreate(context.Background(), chaos)
			if message == "" {
				Expect(err).NotTo(HaveOccurred())
				return
			}
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("stress-cpu rejects negative load", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: -1, Workers: 1}}, "load must be between 1 and 100"),
		Entry("stress-cpu rejects load above 100", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 101, Workers: 1}}, "load must be between 1 and 100"),
		Entry("stress-cpu accepts full load with automatic worker count", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 100, Workers: -1}}, ""),
		Entry("bandwidth requires a device", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{}}, "device is required"),
		Entry("bandwidth requires all limits", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbit", Limit: 128}}, "rate, limit and buffer"),
		Entry("bandwidth accepts a complete configuration", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbit", Limit: 128, Buffer: 64}}, ""),
		Entry("network down requires an interface", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Duration: "1s"}}, "device is required"),
		Entry("network down requires a duration", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0"}}, "duration is required"),
		Entry("network down accepts an interface and duration", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0", Duration: "1s"}}, ""),
		Entry("Redis penetration requires an address", PMRedisPenetrationAction,
			ExpInfo{RedisPenetration: &RedisPenetrationSpec{RequestNum: 1}}, "addr of redis server is required"),
		Entry("Redis penetration requires a request count", PMRedisPenetrationAction,
			ExpInfo{RedisPenetration: &RedisPenetrationSpec{RedisCommonSpec: redis}}, "requestNum is required"),
		Entry("Redis penetration accepts an address and request count", PMRedisPenetrationAction,
			ExpInfo{RedisPenetration: &RedisPenetrationSpec{RedisCommonSpec: redis, RequestNum: 1}}, ""),
		Entry("Redis stop validates the server address", PMRedisSentinelStopAction,
			ExpInfo{RedisSentinelStop: &RedisSentinelStopSpec{}}, "addr of redis server is required"),
		Entry("Redis restart validates the server address", PMRedisSentinelRestartAction,
			ExpInfo{RedisSentinelRestart: &RedisSentinelRestartSpec{Conf: "/fixture/sentinel.conf"}}, "addr of redis server is required"),
		Entry("Redis restart requires a config path", PMRedisSentinelRestartAction,
			ExpInfo{RedisSentinelRestart: &RedisSentinelRestartSpec{RedisCommonSpec: redis}}, "conf is required"),
		Entry("Redis restart accepts an address and config path", PMRedisSentinelRestartAction,
			ExpInfo{RedisSentinelRestart: &RedisSentinelRestartSpec{RedisCommonSpec: redis, Conf: "/fixture/sentinel.conf"}}, ""),
		Entry("Kafka fill requires a host", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{}}, "host is required"),
		Entry("Kafka fill requires a port", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: KafkaCommonSpec{Host: kafka.Host}}}, "port is required"),
		Entry("Kafka fill requires a byte limit", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka}}, "max bytes is required"),
		Entry("Kafka fill requires a reload command", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka, MaxBytes: 32}}, "reload command is required"),
		Entry("Kafka fill accepts a complete configuration", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka, MaxBytes: 32, ReloadCommand: "reload-fixture"}}, ""),
		Entry("Kafka flood validates the broker", PMKafkaFloodAction,
			ExpInfo{KafkaFlood: &KafkaFloodSpec{Threads: 1}}, "host is required"),
		Entry("Kafka flood requires a thread count", PMKafkaFloodAction,
			ExpInfo{KafkaFlood: &KafkaFloodSpec{KafkaCommonSpec: kafka}}, "threads is required"),
		Entry("Kafka flood accepts a broker and thread count", PMKafkaFloodAction,
			ExpInfo{KafkaFlood: &KafkaFloodSpec{KafkaCommonSpec: kafka, Threads: 1}}, ""),
		Entry("file append requires a path", PMFileAppendAction,
			ExpInfo{FileAppend: &FileAppendSpec{Data: "fixture"}}, "file-name is required"),
		Entry("file append requires data", PMFileAppendAction,
			ExpInfo{FileAppend: &FileAppendSpec{FileName: "/fixture/input"}}, "append data is required"),
		Entry("file append accepts a path and data", PMFileAppendAction,
			ExpInfo{FileAppend: &FileAppendSpec{FileName: "/fixture/input", Data: "fixture"}}, ""),
		Entry("file rename requires two paths", PMFileRenameAction,
			ExpInfo{FileRename: &FileRenameSpec{SourceFile: "/fixture/input"}}, "both source file and destination file are required"),
		Entry("file rename accepts two paths", PMFileRenameAction,
			ExpInfo{FileRename: &FileRenameSpec{SourceFile: "/fixture/input", DestFile: "/fixture/output"}}, ""),
	)
})

var _ = Describe("physicalmachinechaos_webhook", func() {
	Context("webhook.Defaultor of physicalmachinechaos", func() {
		It("preserves an explicitly supplied UID for admission", func() {
			for _, uid := range []string{"", "user-supplied"} {
				spec := PhysicalMachineChaosSpec{ExpInfo: ExpInfo{UID: new(uid)}}
				spec.Default(nil, nil)
				Expect(spec.UID).To(HaveValue(Equal(uid)))
			}
		})

		It("Default", func() {
			physicalMachineChaos := &PhysicalMachineChaos{
				Spec: PhysicalMachineChaosSpec{
					Action: "stress-cpu",
					PhysicalMachineSelector: PhysicalMachineSelector{
						Address: []string{
							"123.123.123.123:123",
							"234.234.234.234:234",
						},
					},
					ExpInfo: ExpInfo{
						StressCPU: &StressCPUSpec{
							Load:    10,
							Workers: 1,
						},
					},
				},
			}
			physicalMachineChaos.Default(context.Background(), physicalMachineChaos)
			Expect(physicalMachineChaos.Spec.UID).To(HaveValue(Not(BeEmpty())))
			Expect(physicalMachineChaos.Spec.Address).To(BeEquivalentTo([]string{
				"http://123.123.123.123:123",
				"http://234.234.234.234:234",
			}))
		})
	})
	Context("webhook.Validator of physicalmachinechaos", func() {
		It("Validate common", func() {
			testCases := []struct {
				chaos PhysicalMachineChaos
				err   string
			}{
				{
					PhysicalMachineChaos{
						Spec: PhysicalMachineChaosSpec{
							PhysicalMachineSelector: PhysicalMachineSelector{
								Address: []string{
									"123.123.123.123:123",
									"234.234.234.234:234",
								},
							},
							Action:  "stress-cpu",
							ExpInfo: ExpInfo{},
						},
					},
					"the configuration corresponding to action is required",
				},
			}

			for _, testCase := range testCases {
				_, err := testCase.chaos.ValidateCreate(context.Background(), &testCase.chaos)
				Expect(strings.Contains(err.Error(), testCase.err)).To(BeTrue())
			}
		})

		It("Validate selector", func() {
			testCases := []struct {
				chaos PhysicalMachineChaos
				err   string
			}{
				{
					PhysicalMachineChaos{
						Spec: PhysicalMachineChaosSpec{
							Action: "stress-cpu",
							PhysicalMachineSelector: PhysicalMachineSelector{
								Address: []string{
									"123.123.123.123:123",
									"234.234.234.234:234",
								},
								Selector: PhysicalMachineSelectorSpec{
									PhysicalMachines: map[string][]string{
										"default": {"physical-machine1"},
									},
								},
							},
							ExpInfo: ExpInfo{
								StressCPU: &StressCPUSpec{
									Load:    10,
									Workers: 1,
								},
							},
						},
					},
					"only one of address or selector could be specified",
				},
				{
					PhysicalMachineChaos{
						Spec: PhysicalMachineChaosSpec{
							Action: "stress-cpu",
							PhysicalMachineSelector: PhysicalMachineSelector{
								Selector: PhysicalMachineSelectorSpec{
									PhysicalMachines: map[string][]string{
										"default": {"physical-machine1"},
									},
								},
							},
							ExpInfo: ExpInfo{
								StressCPU: &StressCPUSpec{
									Load:    10,
									Workers: 1,
								},
							},
						},
					},
					"",
				},
				{
					PhysicalMachineChaos{
						Spec: PhysicalMachineChaosSpec{
							Action: "stress-cpu",
							PhysicalMachineSelector: PhysicalMachineSelector{
								Address: []string{
									"123.123.123.123:123",
									"234.234.234.234:234",
								},
							},
							ExpInfo: ExpInfo{
								StressCPU: &StressCPUSpec{
									Load:    10,
									Workers: 1,
								},
							},
						},
					},
					"",
				},
				{
					PhysicalMachineChaos{
						Spec: PhysicalMachineChaosSpec{
							Action:                  "stress-cpu",
							PhysicalMachineSelector: PhysicalMachineSelector{},
							ExpInfo: ExpInfo{
								StressCPU: &StressCPUSpec{
									Load:    10,
									Workers: 1,
								},
							},
						},
					},
					"one of address or selector should be specified",
				},
			}

			for _, testCase := range testCases {
				_, err := testCase.chaos.ValidateCreate(context.Background(), &testCase.chaos)
				if len(testCase.err) != 0 {
					Expect(err).To(HaveOccurred())
					Expect(strings.Contains(err.Error(), testCase.err)).To(BeTrue())
				} else {
					Expect(err).ToNot(HaveOccurred())
				}
			}
		})

		It("Validate config for specified action", func() {
			testCases := []struct {
				action  PhysicalMachineChaosAction
				expInfo ExpInfo
				err     string
			}{
				{
					PMStressCPUAction,
					ExpInfo{
						StressCPU: &StressCPUSpec{
							Load: 0,
						},
					},
					"load must be between 1 and 100",
				},
				{
					PMStressCPUAction,
					ExpInfo{
						StressCPU: &StressCPUSpec{
							Load:    1,
							Workers: 0,
						},
					},
					"workers can't be 0",
				},
				{
					PMStressCPUAction,
					ExpInfo{
						StressCPU: &StressCPUSpec{
							Load:    1,
							Workers: 1,
						},
					},
					"",
				},
				{
					PMStressMemAction,
					ExpInfo{
						StressMemory: &StressMemorySpec{
							Size: "",
						},
					},
					"size is required",
				},
				{
					PMStressMemAction,
					ExpInfo{
						StressMemory: &StressMemorySpec{
							Size: "123HB",
						},
					},
					"unknown unit",
				},
				{
					PMStressMemAction,
					ExpInfo{
						StressMemory: &StressMemorySpec{
							Size: "123MB",
						},
					},
					"",
				},
				{
					PMDiskReadPayloadAction,
					ExpInfo{
						DiskReadPayload: &DiskPayloadSpec{
							PayloadProcessNum: 0,
						},
					},
					"payload-process-num can't be 0",
				},
				{
					PMDiskReadPayloadAction,
					ExpInfo{
						DiskReadPayload: &DiskPayloadSpec{
							PayloadProcessNum: 1,
							Size:              "",
						},
					},
					"size is required",
				},
				{
					PMDiskReadPayloadAction,
					ExpInfo{
						DiskReadPayload: &DiskPayloadSpec{
							PayloadProcessNum: 1,
							Size:              "100HB",
						},
					},
					"unknown unit",
				},
				{
					PMDiskReadPayloadAction,
					ExpInfo{
						DiskReadPayload: &DiskPayloadSpec{
							PayloadProcessNum: 1,
							Size:              "100MB",
						},
					},
					"",
				},
				{
					PMDiskWritePayloadAction,
					ExpInfo{
						DiskWritePayload: &DiskPayloadSpec{
							PayloadProcessNum: 0,
						},
					},
					"payload-process-num can't be 0",
				},
				{
					PMDiskWritePayloadAction,
					ExpInfo{
						DiskWritePayload: &DiskPayloadSpec{
							PayloadProcessNum: 1,
							Size:              "",
						},
					},
					"size is required",
				},
				{
					PMDiskWritePayloadAction,
					ExpInfo{
						DiskWritePayload: &DiskPayloadSpec{
							PayloadProcessNum: 1,
							Size:              "100HB",
						},
					},
					"unknown unit",
				},
				{
					PMDiskWritePayloadAction,
					ExpInfo{
						DiskWritePayload: &DiskPayloadSpec{
							PayloadProcessNum: 1,
							Size:              "100MB",
						},
					},
					"",
				},
				{
					PMDiskFillAction,
					ExpInfo{
						DiskFill: &DiskFillSpec{
							Size: "",
						},
					},
					"size is required",
				},
				{
					PMDiskFillAction,
					ExpInfo{
						DiskFill: &DiskFillSpec{
							Size: "100HB",
						},
					},
					"unknown unit",
				},
				{
					PMDiskFillAction,
					ExpInfo{
						DiskFill: &DiskFillSpec{
							Size: "100MB",
						},
					},
					"",
				},
				{
					PMNetworkCorruptAction,
					ExpInfo{
						NetworkCorrupt: &NetworkCorruptSpec{
							Correlation: new("-1"),
						},
					},
					"correlation -1 is invalid",
				},
				{
					PMNetworkCorruptAction,
					ExpInfo{
						NetworkCorrupt: &NetworkCorruptSpec{
							Correlation: new("100"),
							Device:      "",
						},
					},
					"device is required",
				},
				{
					PMNetworkCorruptAction,
					ExpInfo{
						NetworkCorrupt: &NetworkCorruptSpec{
							Correlation: new("100"),
							Device:      "eth0",
							IPAddress:   "123.123.123.123",
							Percent:     "0",
						},
					},
					"percent is invalid",
				},
				{
					PMNetworkCorruptAction,
					ExpInfo{
						NetworkCorrupt: &NetworkCorruptSpec{
							Correlation: new("100"),
							Device:      "eth0",
							IPAddress:   "123.123.123.123",
							Percent:     "10",
						},
					},
					"",
				},
				{
					PMNetworkDuplicateAction,
					ExpInfo{
						NetworkDuplicate: &NetworkDuplicateSpec{
							Correlation: new("-1"),
						},
					},
					"correlation -1 is invalid",
				},
				{
					PMNetworkDuplicateAction,
					ExpInfo{
						NetworkDuplicate: &NetworkDuplicateSpec{
							Correlation: new("100"),
							Device:      "",
						},
					},
					"device is required",
				},
				{
					PMNetworkDuplicateAction,
					ExpInfo{
						NetworkDuplicate: &NetworkDuplicateSpec{
							Correlation: new("100"),
							Device:      "eth0",
							IPAddress:   "123.123.123.123",
							Percent:     "0",
						},
					},
					"percent is invalid",
				},
				{
					PMNetworkDuplicateAction,
					ExpInfo{
						NetworkDuplicate: &NetworkDuplicateSpec{
							Correlation: new("100"),
							Device:      "eth0",
							IPAddress:   "123.123.123.123",
							Percent:     "10",
						},
					},
					"",
				},
				{
					PMNetworkLossAction,
					ExpInfo{
						NetworkLoss: &NetworkLossSpec{
							Correlation: new("100"),
							Device:      "",
						},
					},
					"device is required",
				},
				{
					PMNetworkLossAction,
					ExpInfo{
						NetworkLoss: &NetworkLossSpec{
							Correlation: new("100"),
							Device:      "eth0",
							IPAddress:   "123.123.123.123",
							Percent:     "0",
						},
					},
					"percent is invalid",
				},
				{
					PMNetworkLossAction,
					ExpInfo{
						NetworkLoss: &NetworkLossSpec{
							Correlation: new("100"),
							Device:      "eth0",
							IPAddress:   "123.123.123.123",
							Percent:     "10",
						},
					},
					"",
				},
				{
					PMNetworkDelayAction,
					ExpInfo{
						NetworkDelay: &NetworkDelaySpec{
							Correlation: new("-1"),
						},
					},
					"correlation -1 is invalid",
				},
				{
					PMNetworkDelayAction,
					ExpInfo{
						NetworkDelay: &NetworkDelaySpec{
							Correlation: new("100"),
							Device:      "",
						},
					},
					"device is required",
				},
				{
					PMNetworkDelayAction,
					ExpInfo{
						NetworkDelay: &NetworkDelaySpec{
							Correlation: new("100"),
							Device:      "eth0",
							Hostname:    "chaos-mesh.org",
						},
					},
					"latency is invalid",
				},
				{
					PMNetworkDelayAction,
					ExpInfo{
						NetworkDelay: &NetworkDelaySpec{
							Correlation: new("100"),
							Device:      "eth0",
							Hostname:    "chaos-mesh.org",
							Latency:     "10ms",
						},
					},
					"",
				},
				{
					PMNetworkPartitionAction,
					ExpInfo{
						NetworkPartition: &NetworkPartitionSpec{

							Device: "",
						},
					},
					"device is required",
				},
				{
					PMNetworkPartitionAction,
					ExpInfo{
						NetworkPartition: &NetworkPartitionSpec{
							Device: "eth0",
						},
					},
					"one of ip-address and hostname is required",
				},
				{
					PMNetworkPartitionAction,
					ExpInfo{
						NetworkPartition: &NetworkPartitionSpec{
							Device:    "eth0",
							Hostname:  "chaos-mesh.org",
							Direction: "nil",
						},
					},
					"direction should be one of 'to' and 'from'",
				},
				{
					PMNetworkPartitionAction,
					ExpInfo{
						NetworkPartition: &NetworkPartitionSpec{
							Device:         "eth0",
							Hostname:       "chaos-mesh.org",
							Direction:      "to",
							AcceptTCPFlags: "SYN,ACK SYN,ACK",
							IPProtocol:     "udp",
						},
					},
					"protocol should be 'tcp' when set accept-tcp-flags",
				},
				{
					PMNetworkPartitionAction,
					ExpInfo{
						NetworkPartition: &NetworkPartitionSpec{
							Device:         "eth0",
							Hostname:       "chaos-mesh.org",
							Direction:      "to",
							AcceptTCPFlags: "SYN,ACK SYN,ACK",
							IPProtocol:     "tcp",
						},
					},
					"",
				},
				{
					PMNetworkDNSAction,
					ExpInfo{
						NetworkDNS: &NetworkDNSSpec{
							DNSDomainName: "chaos-mesh.org",
							DNSIp:         "",
						},
					},
					"DNS host chaos-mesh.org must match a DNS ip",
				},
				{
					PMNetworkDNSAction,
					ExpInfo{
						NetworkDNS: &NetworkDNSSpec{
							DNSDomainName: "",
							DNSIp:         "123.123.123.123",
						},
					},
					"DNS host  must match a DNS ip 123.123.123.123",
				},
				{
					PMNetworkDNSAction,
					ExpInfo{
						NetworkDNS: &NetworkDNSSpec{
							DNSDomainName: "chaos-mesh.org",
							DNSIp:         "123.123.123.123",
						},
					},
					"",
				},
				{
					PMProcessAction,
					ExpInfo{
						Process: &ProcessSpec{
							Process: "",
						},
					},
					"process is required",
				},
				{
					PMProcessAction,
					ExpInfo{
						Process: &ProcessSpec{
							Process: "123",
							Signal:  0,
						},
					},
					"signal is required",
				},
				{
					PMProcessAction,
					ExpInfo{
						Process: &ProcessSpec{
							Process: "123",
							Signal:  19,
						},
					},
					"",
				},
				{
					PMJVMExceptionAction,
					ExpInfo{
						JVMException: &JVMExceptionSpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMJVMExceptionAction,
					ExpInfo{
						JVMException: &JVMExceptionSpec{
							Pid:   123,
							Class: "",
						},
					},
					"class is required",
				},
				{
					PMJVMExceptionAction,
					ExpInfo{
						JVMException: &JVMExceptionSpec{
							Pid:    123,
							Class:  "Main",
							Method: "",
						},
					},
					"method is required",
				},
				{
					PMJVMExceptionAction,
					ExpInfo{
						JVMException: &JVMExceptionSpec{
							Pid:            123,
							Class:          "Main",
							Method:         "test",
							ThrowException: "",
						},
					},
					"exception is required",
				},
				{
					PMJVMExceptionAction,
					ExpInfo{
						JVMException: &JVMExceptionSpec{
							Pid:            123,
							Class:          "Main",
							Method:         "test",
							ThrowException: "java.io.IOException(\"BOOM\")",
						},
					},
					"",
				},
				{
					PMJVMGCAction,
					ExpInfo{
						JVMGC: &JVMGCSpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMJVMGCAction,
					ExpInfo{
						JVMGC: &JVMGCSpec{
							Pid: 10,
						},
					},
					"",
				},
				{
					PMJVMLatencyAction,
					ExpInfo{
						JVMLatency: &JVMLatencySpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMJVMLatencyAction,
					ExpInfo{
						JVMLatency: &JVMLatencySpec{
							Pid:   123,
							Class: "",
						},
					},
					"class is required",
				},
				{
					PMJVMLatencyAction,
					ExpInfo{
						JVMLatency: &JVMLatencySpec{
							Pid:    123,
							Class:  "Main",
							Method: "",
						},
					},
					"method is required",
				},
				{
					PMJVMLatencyAction,
					ExpInfo{
						JVMLatency: &JVMLatencySpec{
							Pid:             123,
							Class:           "Main",
							Method:          "test",
							LatencyDuration: 0,
						},
					},
					"latency is required",
				},
				{
					PMJVMLatencyAction,
					ExpInfo{
						JVMLatency: &JVMLatencySpec{
							Pid:             123,
							Class:           "Main",
							Method:          "test",
							LatencyDuration: 1000,
						},
					},
					"",
				},
				{
					PMJVMReturnAction,
					ExpInfo{
						JVMReturn: &JVMReturnSpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMJVMReturnAction,
					ExpInfo{
						JVMReturn: &JVMReturnSpec{
							Pid:   123,
							Class: "",
						},
					},
					"class is required",
				},
				{
					PMJVMReturnAction,
					ExpInfo{
						JVMReturn: &JVMReturnSpec{
							Pid:    123,
							Class:  "Main",
							Method: "",
						},
					},
					"method is required",
				},
				{
					PMJVMReturnAction,
					ExpInfo{
						JVMReturn: &JVMReturnSpec{
							Pid:         123,
							Class:       "Main",
							Method:      "test",
							ReturnValue: "",
						},
					},
					"value is required",
				},
				{
					PMJVMReturnAction,
					ExpInfo{
						JVMReturn: &JVMReturnSpec{
							Pid:         123,
							Class:       "Main",
							Method:      "test",
							ReturnValue: "123",
						},
					},
					"",
				},
				{
					PMJVMStressAction,
					ExpInfo{
						JVMStress: &JVMStressSpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMJVMStressAction,
					ExpInfo{
						JVMStress: &JVMStressSpec{
							Pid: 10,

							CPUCount:   0,
							MemoryType: "",
						},
					},
					"one of cpu-count and mem-type is required",
				},
				{
					PMJVMStressAction,
					ExpInfo{
						JVMStress: &JVMStressSpec{
							Pid:        10,
							CPUCount:   1,
							MemoryType: "heap",
						},
					},
					"inject stress on both CPU and memory is not support",
				},
				{
					PMJVMStressAction,
					ExpInfo{
						JVMStress: &JVMStressSpec{
							Pid:        10,
							CPUCount:   0,
							MemoryType: "heap",
						},
					},
					"",
				},
				{
					PMJVMRuleDataAction,
					ExpInfo{
						JVMRuleData: &JVMRuleDataSpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMJVMRuleDataAction,
					ExpInfo{
						JVMRuleData: &JVMRuleDataSpec{
							Pid:      10,
							RuleData: "",
						},
					},
					"rule-data is required",
				},
				{
					PMJVMRuleDataAction,
					ExpInfo{
						JVMRuleData: &JVMRuleDataSpec{
							Pid:      10,
							RuleData: "RULE modify return value\nCLASS Main\nMETHOD getnum\nAT ENTRY\nIF true\nDO\n    return 9999\nENDRULE",
						},
					},
					"",
				},
				{
					PMClockAction,
					ExpInfo{
						Clock: &ClockSpec{
							Pid: 0,
						},
					},
					"pid is required",
				},
				{
					PMClockAction,
					ExpInfo{
						Clock: &ClockSpec{
							Pid:        123,
							TimeOffset: "",
						},
					},
					"time-offset is required",
				},
				{
					PMClockAction,
					ExpInfo{
						Clock: &ClockSpec{
							Pid:        123,
							TimeOffset: "10m",
						},
					},
					"",
				},
			}

			for _, testCase := range testCases {
				chaos := PhysicalMachineChaos{
					Spec: PhysicalMachineChaosSpec{
						PhysicalMachineSelector: PhysicalMachineSelector{
							Address: []string{
								"123.123.123.123:123",
								"234.234.234.234:234",
							},
						},
						Action:  testCase.action,
						ExpInfo: testCase.expInfo,
					},
				}
				_, err := chaos.ValidateCreate(context.Background(), &chaos)
				if len(testCase.err) != 0 {
					Expect(err).To(HaveOccurred())
					Expect(strings.Contains(err.Error(), testCase.err)).To(BeTrue())
				} else {
					Expect(err).ToNot(HaveOccurred())
				}
			}
		})
	})
	Context("webhook.Validator of bandwidth physicalmachinechaos", func() {
		It("Validate", func() {
			testCases := []struct {
				chaos PhysicalMachineChaos
				err   string
			}{
				{
					PhysicalMachineChaos{
						Spec: PhysicalMachineChaosSpec{
							PhysicalMachineSelector: PhysicalMachineSelector{
								Address: []string{
									"123.123.123.123:123",
									"234.234.234.234:234",
								},
							},
							Action: "network",
							ExpInfo: ExpInfo{
								NetworkBandwidth: &NetworkBandwidthSpec{
									Rate:   "",
									Limit:  0,
									Buffer: 0,
								},
							},
						},
					},
					"rate is required",
				},
			}

			for _, testCase := range testCases {
				_, err := testCase.chaos.ValidateCreate(context.Background(), &testCase.chaos)
				Expect(strings.Contains(err.Error(), testCase.err)).To(BeTrue())
			}
		})
	})
})

func TestPhysicalMachineRedisExpirationValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		option  string
		wantErr bool
	}{
		{name: "omitted option"},
		{name: "XX", option: "XX"},
		{name: "NX", option: "NX"},
		{name: "GT", option: "GT"},
		{name: "LT", option: "LT"},
		{name: "unknown option", option: "invalid", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chaos := PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{"http://127.0.0.1:31767"}},
				Action:                  PMRedisExpirationAction,
				ExpInfo: ExpInfo{RedisExpiration: &RedisExpirationSpec{
					Addr:       "127.0.0.1:6379",
					Key:        "test-key",
					Expiration: "60",
					Option:     tc.option,
				}},
			}}
			_, err := chaos.ValidateCreate(context.Background(), &chaos)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateCreate() error = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}

func TestPhysicalMachineRedisCacheLimitValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		size    *string
		percent *string
		wantErr bool
	}{
		{name: "percent with omitted size", percent: new("50")},
		{name: "percent with zero size", size: new("0"), percent: new("50")},
		{name: "size only", size: new("100mb")},
		{name: "size and percent", size: new("100mb"), percent: new("50"), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chaos := PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{"http://127.0.0.1:31767"}},
				Action:                  PMRedisCacheLimitAction,
				ExpInfo: ExpInfo{RedisCacheLimit: &RedisCacheLimitSpec{
					Addr:    "127.0.0.1:6379",
					Size:    tc.size,
					Percent: tc.percent,
				}},
			}}
			_, err := chaos.ValidateCreate(context.Background(), &chaos)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateCreate() error = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}
