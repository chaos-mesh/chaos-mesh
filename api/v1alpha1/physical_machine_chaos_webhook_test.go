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
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionv1 "k8s.io/api/admission/v1"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

var _ = Describe("PhysicalMachineChaos action admission", func() {
	redis := RedisCommonSpec{Addr: "redis.example:6379", Password: "fixture-password"}
	kafka := KafkaCommonSpec{Host: "broker.example", Port: 9092, Topic: "events"}
	DescribeTable("validates the optional experiment duration", func(duration *string, valid bool) {
		chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
			PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{"agent.example:31767"}},
			Action:                  PMStressCPUAction,
			ExpInfo:                 ExpInfo{StressCPU: &StressCPUSpec{Load: 50, Workers: 1}},
			Duration:                duration,
		}}
		_, err := chaos.ValidateCreate(context.Background(), chaos)
		if valid {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(MatchError(ContainSubstring("duration must be positive")))
		}
	},
		Entry("omitted", (*string)(nil), true),
		Entry("positive", new("1m30s"), true),
		Entry("empty", new(""), false),
		Entry("negative", new("-1s"), false),
		Entry("zero", new("0s"), false),
		Entry("unitless", new("30"), false),
	)

	DescribeTable("parses positive network durations", func(value string, want time.Duration) {
		got, err := parseNetworkDuration(value)
		if want == 0 {
			Expect(err).To(HaveOccurred())
			return
		}
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(want))
	},
		Entry("seconds with a unit", "6s", 6*time.Second),
		Entry("bare seconds", "30", 30*time.Second),
		Entry("fractional seconds", "1.5", 1500*time.Millisecond),
		Entry("milliseconds", "500ms", 500*time.Millisecond),
		Entry("zero seconds", "0", time.Duration(0)),
		Entry("negative duration", "-1s", time.Duration(0)),
		Entry("invalid duration", "abc", time.Duration(0)),
	)

	DescribeTable("validates network flood settings", func(rate, duration, message string) {
		err := validateNetworkFlood(&NetworkFloodSpec{IPAddress: "192.0.2.1", Port: "5001", Rate: rate, Duration: duration})
		if message == "" {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(MatchError(ContainSubstring(message)))
		}
	},
		Entry("at the iperf time resolution", "1m", "10ms", ""),
		Entry("packets per second", "1000pps", "0.5", ""),
		Entry("leaves nonstandard units to iperf", "1mbps", "30", ""),
		Entry("negative rate", "-1M", "5s", "rate"),
		Entry("zero rate", "0pps", "5s", "rate"),
		Entry("zero mean rate", "0M,1M", "5s", "rate"),
		Entry("non-numeric rate", "abc", "5s", "rate"),
		Entry("space between number and unit", "10 m", "5s", "rate"),
		Entry("space before the deviation unit", "10M, 1 M", "5s", "rate"),
		Entry("missing duration", "1m", "", "duration"),
		Entry("unlimited duration", "1m", "0", "duration"),
		Entry("negative duration", "1m", "-1s", "duration"),
		Entry("below iperf time resolution", "1m", "0.009", "10ms"),
	)

	DescribeTable("validates action-specific required settings",
		func(action PhysicalMachineChaosAction, info ExpInfo, message string) {
			chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{"agent.example:31767"}},
				Action:                  action,
				ExpInfo:                 info,
			}}
			Expect(chaos.Default(context.Background(), chaos)).To(Succeed())
			_, err := chaos.ValidateCreate(context.Background(), chaos)
			if message == "" {
				Expect(err).NotTo(HaveOccurred())
				return
			}
			Expect(err).To(MatchError(ContainSubstring(message)))
			Expect(err.Error()).NotTo(ContainSubstring(redis.Password))
		},
		Entry("requires the selected configuration", PMStressCPUAction, ExpInfo{}, "the configuration corresponding to action is required"),
		Entry("StressCPU load must be between 1 and 100", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 0}}, "load must be between 1 and 100"),
		Entry("StressCPU workers can't be 0", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 1, Workers: 0}}, "workers can't be 0"),
		Entry("StressCPU valid parameters", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 1, Workers: 1}}, ""),
		Entry("StressMem size is required", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: ""}}, "size is required"),
		Entry("DiskReadPayload payload-process-num can't be 0", PMDiskReadPayloadAction,
			ExpInfo{DiskReadPayload: &DiskPayloadSpec{PayloadProcessNum: 0}}, "payload-process-num can't be 0"),
		Entry("DiskReadPayload size is required", PMDiskReadPayloadAction,
			ExpInfo{DiskReadPayload: &DiskPayloadSpec{PayloadProcessNum: 1, Size: ""}}, "size is required"),
		Entry("DiskReadPayload unknown unit", PMDiskReadPayloadAction,
			ExpInfo{DiskReadPayload: &DiskPayloadSpec{PayloadProcessNum: 1, Size: "100HB"}}, "unknown unit"),
		Entry("DiskReadPayload valid parameters", PMDiskReadPayloadAction,
			ExpInfo{DiskReadPayload: &DiskPayloadSpec{PayloadProcessNum: 1, Size: "100MB"}}, ""),
		Entry("DiskFill size is required", PMDiskFillAction,
			ExpInfo{DiskFill: &DiskFillSpec{Size: ""}}, "size is required"),
		Entry("DiskFill unknown unit", PMDiskFillAction,
			ExpInfo{DiskFill: &DiskFillSpec{Size: "100HB"}}, "unknown unit"),
		Entry("DiskFill valid parameters", PMDiskFillAction,
			ExpInfo{DiskFill: &DiskFillSpec{Size: "100MB"}}, ""),
		Entry("NetworkCorrupt correlation -1 is invalid", PMNetworkCorruptAction,
			ExpInfo{NetworkCorrupt: &NetworkCorruptSpec{Correlation: new("-1")}}, "correlation -1 is invalid"),
		Entry("NetworkCorrupt device is required", PMNetworkCorruptAction,
			ExpInfo{NetworkCorrupt: &NetworkCorruptSpec{Correlation: new("100"), Device: ""}}, "device is required"),
		Entry("NetworkCorrupt percent is invalid", PMNetworkCorruptAction,
			ExpInfo{NetworkCorrupt: &NetworkCorruptSpec{Correlation: new("100"), Device: "eth0", IPAddress: "123.123.123.123", Percent: "0"}}, "percent is invalid"),
		Entry("NetworkCorrupt valid parameters", PMNetworkCorruptAction,
			ExpInfo{NetworkCorrupt: &NetworkCorruptSpec{Correlation: new("100"), Device: "eth0", IPAddress: "123.123.123.123", Percent: "10"}}, ""),
		Entry("NetworkDuplicate percent is invalid", PMNetworkDuplicateAction,
			ExpInfo{NetworkDuplicate: &NetworkDuplicateSpec{Correlation: new("100"), Device: "eth0", IPAddress: "123.123.123.123", Percent: "0"}}, "percent is invalid"),
		Entry("NetworkDuplicate valid parameters", PMNetworkDuplicateAction,
			ExpInfo{NetworkDuplicate: &NetworkDuplicateSpec{Correlation: new("100"), Device: "eth0", IPAddress: "123.123.123.123", Percent: "10"}}, ""),
		Entry("NetworkLoss percent is invalid", PMNetworkLossAction,
			ExpInfo{NetworkLoss: &NetworkLossSpec{Correlation: new("100"), Device: "eth0", IPAddress: "123.123.123.123", Percent: "0"}}, "percent is invalid"),
		Entry("NetworkLoss valid parameters", PMNetworkLossAction,
			ExpInfo{NetworkLoss: &NetworkLossSpec{Correlation: new("100"), Device: "eth0", IPAddress: "123.123.123.123", Percent: "10"}}, ""),
		Entry("NetworkDelay latency must be a non-negative duration", PMNetworkDelayAction,
			ExpInfo{NetworkDelay: &NetworkDelaySpec{Correlation: new("100"), Device: "eth0", Hostname: "chaos-mesh.org"}}, "latency must be a non-negative duration"),
		Entry("NetworkDelay valid parameters", PMNetworkDelayAction,
			ExpInfo{NetworkDelay: &NetworkDelaySpec{Correlation: new("100"), Device: "eth0", Hostname: "chaos-mesh.org", Latency: "10ms"}}, ""),
		Entry("NetworkPartition device is required", PMNetworkPartitionAction,
			ExpInfo{NetworkPartition: &NetworkPartitionSpec{Device: ""}}, "device is required"),
		Entry("partition requires a target after trimming", PMNetworkPartitionAction,
			ExpInfo{NetworkPartition: &NetworkPartitionSpec{Device: "eth0", Hostname: " "}}, "one of ip-address and hostname is required"),
		Entry("NetworkPartition direction must be 'to', 'from' or 'both'", PMNetworkPartitionAction,
			ExpInfo{NetworkPartition: &NetworkPartitionSpec{Device: "eth0", Hostname: "chaos-mesh.org", Direction: "nil"}}, "direction must be 'to', 'from' or 'both'"),
		Entry("NetworkPartition protocol should be 'tcp' when set accept-tcp-flags", PMNetworkPartitionAction,
			ExpInfo{NetworkPartition: &NetworkPartitionSpec{Device: "eth0", Hostname: "chaos-mesh.org", Direction: "to", AcceptTCPFlags: "SYN,ACK SYN,ACK", IPProtocol: "udp"}}, "protocol should be 'tcp' when set accept-tcp-flags"),
		Entry("NetworkPartition valid parameters", PMNetworkPartitionAction,
			ExpInfo{NetworkPartition: &NetworkPartitionSpec{Device: " eth0 ", Hostname: " db,cache ", Direction: " to ", AcceptTCPFlags: " SYN,ACK SYN,ACK ", IPProtocol: " tcp "}}, ""),
		Entry("NetworkDNS missing IP", PMNetworkDNSAction,
			ExpInfo{NetworkDNS: &NetworkDNSSpec{DNSDomainName: "chaos-mesh.org", DNSIp: ""}}, "dns-domain-name and dns-ip must be set together"),
		Entry("NetworkDNS missing domain", PMNetworkDNSAction,
			ExpInfo{NetworkDNS: &NetworkDNSSpec{DNSDomainName: "", DNSIp: "123.123.123.123"}}, "dns-domain-name and dns-ip must be set together"),
		Entry("NetworkDNS valid parameters", PMNetworkDNSAction,
			ExpInfo{NetworkDNS: &NetworkDNSSpec{DNSDomainName: "chaos-mesh.org", DNSIp: "123.123.123.123"}}, ""),
		Entry("Process process is required", PMProcessAction,
			ExpInfo{Process: &ProcessSpec{Process: ""}}, "process is required"),
		Entry("Process signal must be positive", PMProcessAction,
			ExpInfo{Process: &ProcessSpec{Process: "123", Signal: 0}}, "signal must be positive"),
		Entry("Process valid parameters", PMProcessAction,
			ExpInfo{Process: &ProcessSpec{Process: "123", Signal: 19}}, ""),
		Entry("JVMException pid is required", PMJVMExceptionAction,
			ExpInfo{JVMException: &JVMExceptionSpec{Pid: 0}}, "pid is required"),
		Entry("JVMException class is required", PMJVMExceptionAction,
			ExpInfo{JVMException: &JVMExceptionSpec{Pid: 123, Class: ""}}, "class is required"),
		Entry("JVMException method is required", PMJVMExceptionAction,
			ExpInfo{JVMException: &JVMExceptionSpec{Pid: 123, Class: "Main", Method: ""}}, "method is required"),
		Entry("JVMException exception is required", PMJVMExceptionAction,
			ExpInfo{JVMException: &JVMExceptionSpec{Pid: 123, Class: "Main", Method: "test", ThrowException: ""}}, "exception is required"),
		Entry("JVMException valid parameters", PMJVMExceptionAction,
			ExpInfo{JVMException: &JVMExceptionSpec{Pid: 123, Class: "Main", Method: "test", ThrowException: "java.io.IOException(\"BOOM\")"}}, ""),
		Entry("JVMGC pid is required", PMJVMGCAction,
			ExpInfo{JVMGC: &JVMGCSpec{Pid: 0}}, "pid is required"),
		Entry("JVMGC valid parameters", PMJVMGCAction,
			ExpInfo{JVMGC: &JVMGCSpec{Pid: 10}}, ""),
		Entry("JVMLatency latency must be positive", PMJVMLatencyAction,
			ExpInfo{JVMLatency: &JVMLatencySpec{Pid: 123, Class: "Main", Method: "test", LatencyDuration: 0}}, "latency must be positive"),
		Entry("JVMLatency valid parameters", PMJVMLatencyAction,
			ExpInfo{JVMLatency: &JVMLatencySpec{Pid: 123, Class: "Main", Method: "test", LatencyDuration: 1000}}, ""),
		Entry("JVMReturn void method", PMJVMReturnAction,
			ExpInfo{JVMReturn: &JVMReturnSpec{Pid: 123, Class: "Main", Method: "test", ReturnValue: ""}}, ""),
		Entry("JVMReturn valid parameters", PMJVMReturnAction,
			ExpInfo{JVMReturn: &JVMReturnSpec{Pid: 123, Class: "Main", Method: "test", ReturnValue: "123"}}, ""),
		Entry("JVMStress pid is required", PMJVMStressAction,
			ExpInfo{JVMStress: &JVMStressSpec{Pid: 0}}, "pid is required"),
		Entry("JVMStress one of cpu-count and mem-type is required", PMJVMStressAction,
			ExpInfo{JVMStress: &JVMStressSpec{Pid: 10, CPUCount: 0, MemoryType: ""}}, "one of cpu-count and mem-type is required"),
		Entry("JVM stress rejects simultaneous CPU and memory stress", PMJVMStressAction,
			ExpInfo{JVMStress: &JVMStressSpec{Pid: 10, CPUCount: 1, MemoryType: "heap"}}, "inject stress on both CPU and memory is not support"),
		Entry("JVMStress valid parameters", PMJVMStressAction,
			ExpInfo{JVMStress: &JVMStressSpec{Pid: 10, CPUCount: 0, MemoryType: "heap"}}, ""),
		Entry("JVMRuleData pid is required", PMJVMRuleDataAction,
			ExpInfo{JVMRuleData: &JVMRuleDataSpec{Pid: 0}}, "pid is required"),
		Entry("JVMRuleData rule-data is required", PMJVMRuleDataAction,
			ExpInfo{JVMRuleData: &JVMRuleDataSpec{Pid: 10, RuleData: ""}}, "rule-data is required"),
		Entry("JVMRuleData valid parameters", PMJVMRuleDataAction,
			ExpInfo{JVMRuleData: &JVMRuleDataSpec{Pid: 10, RuleData: "RULE modify return value\nCLASS Main\nMETHOD getnum\nAT ENTRY\nIF true\nDO\n return 9999\nENDRULE"}}, ""),
		Entry("Clock pid is required", PMClockAction,
			ExpInfo{Clock: &ClockSpec{Pid: 0}}, "pid is required"),
		Entry("Clock time-offset is required", PMClockAction,
			ExpInfo{Clock: &ClockSpec{Pid: 123, TimeOffset: ""}}, "time-offset is required"),
		Entry("Clock valid parameters", PMClockAction,
			ExpInfo{Clock: &ClockSpec{Pid: 123, TimeOffset: "10m"}}, ""),
		Entry("stress-cpu rejects negative load", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: -1, Workers: 1}}, "load must be between 1 and 100"),
		Entry("stress-cpu rejects load above 100", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 101, Workers: 1}}, "load must be between 1 and 100"),
		Entry("stress-cpu accepts full load with automatic worker count", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 100, Workers: -1}}, ""),
		Entry("memory accepts bytes without units", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "1024"}}, ""),
		Entry("memory shares the total and allows an immediate start", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "2B", Workers: new(2), Time: new("0s")}}, ""),
		Entry("memory accepts a ramp duration", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: " 100MiB ", Workers: new(2), Time: new(" 5s ")}}, ""),
		Entry("memory rejects percentages", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "25%"}}, "fixed byte size"),
		Entry("memory rejects split units", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "100 MiB"}}, "without spaces"),
		Entry("memory rejects zero workers", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "1MiB", Workers: new(0)}}, "workers must be positive"),
		Entry("memory requires at least one byte per worker", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "1B", Workers: new(2)}}, "per worker"),
		Entry("memory rejects negative ramp duration", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "1MiB", Time: new("-1s")}}, "time must be"),
		Entry("memory rejects legacy options with migration guidance", PMStressMemAction,
			ExpInfo{StressMemory: &StressMemorySpec{Size: "100MiB", Options: []string{"--time 5s"}}}, "size, workers and time"),
		Entry("disk fill rejects negative sizes", PMDiskFillAction,
			ExpInfo{DiskFill: &DiskFillSpec{Size: "-1MiB"}}, "disk size must be positive"),
		Entry("disk payload accepts bare integer size as MiB", PMDiskWritePayloadAction,
			ExpInfo{DiskWritePayload: &DiskPayloadSpec{DiskFileSpec: DiskFileSpec{Size: "1"}, PayloadProcessNum: 2}}, ""),
		Entry("disk payload requires a byte per process", PMDiskWritePayloadAction,
			ExpInfo{DiskWritePayload: &DiskPayloadSpec{DiskFileSpec: DiskFileSpec{Size: "1c"}, PayloadProcessNum: 2}}, "byte per process"),
		Entry("network ports require a transport protocol", PMNetworkLossAction,
			ExpInfo{NetworkLoss: &NetworkLossSpec{Device: "eth0", Percent: "5", SourcePort: "80"}}, "require ip-protocol"),
		Entry("network accepts port ranges and multiple targets", PMNetworkDelayAction,
			ExpInfo{NetworkDelay: &NetworkDelaySpec{Device: "eth0", Latency: "0s", Jitter: new("0s"),
				IPAddress: "192.0.2.1,192.0.2.2/32", IPProtocol: "tcp", SourcePort: "0:65535", EgressPort: "80,8080:8088"}}, ""),
		Entry("network delay rejects a blank device", PMNetworkDelayAction,
			ExpInfo{NetworkDelay: &NetworkDelaySpec{Device: " ", Latency: "1s"}}, "device"),
		Entry("network delay rejects blank correlation", PMNetworkDelayAction,
			ExpInfo{NetworkDelay: &NetworkDelaySpec{Device: "eth0", Latency: "1s", Correlation: new(" ")}}, "correlation"),
		Entry("network delay rejects negative jitter", PMNetworkDelayAction,
			ExpInfo{NetworkDelay: &NetworkDelaySpec{Device: "eth0", Latency: "100ms", Jitter: new("-1ms")}}, "jitter"),
		Entry("network DNS requires a server or mapping", PMNetworkDNSAction,
			ExpInfo{NetworkDNS: &NetworkDNSSpec{}}, "specify dns-server"),
		Entry("network DNS accepts a server alone", PMNetworkDNSAction,
			ExpInfo{NetworkDNS: &NetworkDNSSpec{DNSServer: "192.0.2.1"}}, ""),
		Entry("network DNS requires a single server IP", PMNetworkDNSAction,
			ExpInfo{NetworkDNS: &NetworkDNSSpec{DNSServer: "192.0.2.1,192.0.2.2"}}, "single IP"),
		Entry("bandwidth requires a device", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{}}, "device is required"),
		Entry("bandwidth requires all limits", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbps", Limit: 128}}, "limit and buffer"),
		Entry("partition accepts both directions", PMNetworkPartitionAction,
			ExpInfo{NetworkPartition: &NetworkPartitionSpec{Device: "eth0", IPAddress: "192.0.2.1", Direction: "both"}}, ""),
		Entry("bandwidth accepts a complete configuration", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbps", Limit: 128, Buffer: 64}}, ""),
		Entry("bandwidth requires a rate", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Limit: 128, Buffer: 64}}, "rate is required"),
		Entry("bandwidth requires a byte rate", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbit", Limit: 1, Buffer: 1}},
			"rate must be positive"),
		Entry("ignores unused bandwidth settings", PMStressCPUAction,
			ExpInfo{StressCPU: &StressCPUSpec{Load: 50, Workers: 1}, NetworkBandwidth: &NetworkBandwidthSpec{Limit: 1, Buffer: 1}}, ""),
		Entry("bandwidth rejects a space before the unit", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "10 Mbps", Limit: 1, Buffer: 1}}, "10mbps"),
		Entry("bandwidth allows both positive peak settings", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: " 10Mbps ", Limit: 1, Buffer: 1,
				Minburst: new(uint32(1)), Peakrate: new(uint64(1))}}, ""),
		Entry("bandwidth requires both peak settings", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbps", Limit: 1, Buffer: 1,
				Minburst: new(uint32(1))}}, "must be set together"),
		Entry("bandwidth rejects a zero peak rate", PMNetworkBandwidthAction,
			ExpInfo{NetworkBandwidth: &NetworkBandwidthSpec{Device: "eth0", Rate: "1mbps", Limit: 1, Buffer: 1,
				Minburst: new(uint32(1)), Peakrate: new(uint64(0))}}, "must be positive"),
		Entry("flood accepts spaces around the rate and comma", PMNetworkFloodAction,
			ExpInfo{NetworkFlood: &NetworkFloodSpec{IPAddress: "192.0.2.1", Port: "5001", Rate: " 10M , 1M ", Duration: " 1m30s "}}, ""),
		Entry("flood rejects out-of-range ports", PMNetworkFloodAction,
			ExpInfo{NetworkFlood: &NetworkFloodSpec{IPAddress: "192.0.2.1", Port: "65536", Rate: "1m", Duration: "5"}}, "port"),
		Entry("network down requires an interface", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Duration: "1s"}}, "device is required"),
		Entry("network down rejects a blank interface", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: " ", Duration: "1s"}}, "device"),
		Entry("network down requires a duration", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0"}}, "duration is required"),
		Entry("network down accepts an interface and duration", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0", Duration: "1s"}}, ""),
		Entry("network down rejects manual recovery", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0", Duration: "-1"}}, "duration"),
		Entry("network down rejects zero duration", PMNetworkDownAction,
			ExpInfo{NetworkDown: &NetworkDownSpec{Device: "eth0", Duration: "0s"}}, "duration"),
		Entry("JVM latency rejects a blank class", PMJVMLatencyAction,
			ExpInfo{JVMLatency: &JVMLatencySpec{Pid: 10, Class: " ", Method: "run", LatencyDuration: 1}}, "class"),
		Entry("JVM latency rejects a blank method", PMJVMLatencyAction,
			ExpInfo{JVMLatency: &JVMLatencySpec{Pid: 10, Class: "Worker", Method: " ", LatencyDuration: 1}}, "method"),
		Entry("JVM MySQL rejects unrecognized connector versions", PMJVMMySQLAction,
			ExpInfo{JVMMySQL: &PMJVMMySQLSpec{Pid: 10, MySQLConnectorVersion: "7", LatencyDuration: 100}}, "mysqlConnectorVersion"),
		Entry("JVM MySQL allows an exception without latency", PMJVMMySQLAction,
			ExpInfo{JVMMySQL: &PMJVMMySQLSpec{Pid: 10, MySQLConnectorVersion: "8", ThrowException: "fixture"}}, ""),
		Entry("JVM stress rejects invalid memory targets", PMJVMStressAction,
			ExpInfo{JVMStress: &JVMStressSpec{Pid: 10, MemoryType: "invalid"}}, "mem-type"),
		Entry("clock accepts negative offsets", PMClockAction,
			ExpInfo{Clock: &ClockSpec{Pid: 10, TimeOffset: "-2h", ClockIdsSlice: new("CLOCK_MONOTONIC,CLOCK_REALTIME")}}, ""),
		Entry("clock rejects unknown clock IDs", PMClockAction,
			ExpInfo{Clock: &ClockSpec{Pid: 10, TimeOffset: "1m", ClockIdsSlice: new("bad")}}, "unknown clock id"),
		Entry("Redis expiration requires a duration", PMRedisExpirationAction,
			ExpInfo{RedisExpiration: &RedisExpirationSpec{RedisCommonSpec: redis}}, "expiration is required"),
		Entry("Redis expiration rejects negative duration", PMRedisExpirationAction,
			ExpInfo{RedisExpiration: &RedisExpirationSpec{RedisCommonSpec: redis, Expiration: "-1s"}}, "non-negative"),
		Entry("Redis expiration accepts immediate expiry", PMRedisExpirationAction,
			ExpInfo{RedisExpiration: &RedisExpirationSpec{RedisCommonSpec: redis, Expiration: "0"}}, ""),
		Entry("Redis penetration requires an address", PMRedisPenetrationAction,
			ExpInfo{RedisPenetration: &RedisPenetrationSpec{RequestNum: 1}}, "addr of redis server is required"),
		Entry("Redis penetration requires a request count", PMRedisPenetrationAction,
			ExpInfo{RedisPenetration: &RedisPenetrationSpec{RedisCommonSpec: redis}}, "requestNum must be positive"),
		Entry("Redis penetration accepts an address and request count", PMRedisPenetrationAction,
			ExpInfo{RedisPenetration: &RedisPenetrationSpec{RedisCommonSpec: redis, RequestNum: 1}}, ""),
		Entry("Redis stop validates the server address", PMRedisSentinelStopAction,
			ExpInfo{RedisSentinelStop: &RedisSentinelStopSpec{}}, "addr of redis server is required"),
		Entry("Redis stop requires a config path even without flushing", PMRedisSentinelStopAction,
			ExpInfo{RedisSentinelStop: &RedisSentinelStopSpec{RedisCommonSpec: redis, FlushConfig: new(false)}}, "conf is required"),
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
		Entry("Kafka fill requires a topic", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{Host: kafka.Host, Port: kafka.Port}}, "topic is required"),
		Entry("Kafka fill requires a message size", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka}}, "messageSize"),
		Entry("Kafka fill requires a byte limit", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka, MessageSize: 8}}, "max bytes is required"),
		Entry("Kafka fill requires a reload command", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka, MessageSize: 8, MaxBytes: 32}}, "reload command is required"),
		Entry("Kafka fill accepts a complete configuration", PMKafkaFillAction,
			ExpInfo{KafkaFill: &KafkaFillSpec{KafkaCommonSpec: kafka, MessageSize: 8, MaxBytes: 32, ReloadCommand: "reload-fixture", ConfigFile: "/fixture/kafka.properties"}}, ""),
		Entry("Kafka flood validates the broker", PMKafkaFloodAction,
			ExpInfo{KafkaFlood: &KafkaFloodSpec{Threads: 1}}, "host is required"),
		Entry("Kafka flood requires a thread count", PMKafkaFloodAction,
			ExpInfo{KafkaFlood: &KafkaFloodSpec{KafkaCommonSpec: kafka, MessageSize: 8}}, "threads must be a positive integer"),
		Entry("Kafka flood accepts a broker and thread count", PMKafkaFloodAction,
			ExpInfo{KafkaFlood: &KafkaFloodSpec{KafkaCommonSpec: kafka, MessageSize: 8, Threads: 1}}, ""),
		Entry("Kafka IO requires the broker", PMKafkaIOAction,
			ExpInfo{KafkaIO: &KafkaIOSpec{NonReadable: true, Topic: kafka.Topic, ConfigFile: "server.properties"}}, "host is required"),
		Entry("Kafka IO requires a mechanism with a username", PMKafkaIOAction,
			ExpInfo{KafkaIO: &KafkaIOSpec{Host: kafka.Host, Port: kafka.Port, Topic: kafka.Topic, Username: "client"}}, "authMechanism"),
		Entry("Kafka IO requires a config path", PMKafkaIOAction,
			ExpInfo{KafkaIO: &KafkaIOSpec{Host: kafka.Host, Port: kafka.Port, Topic: kafka.Topic, NonWritable: true}}, "configFile"),
		Entry("HTTP abort rejects an empty proxy port list", PMHTTPAbortAction,
			ExpInfo{HTTPAbort: &HTTPAbortSpec{Target: "Request"}}, "proxy_ports"),
		Entry("HTTP abort rejects invalid proxy ports", PMHTTPAbortAction,
			ExpInfo{HTTPAbort: &HTTPAbortSpec{Target: "Request", ProxyPorts: []uint{80, 65536}}}, "proxy_ports"),
		Entry("HTTP abort rejects a blank method", PMHTTPAbortAction,
			ExpInfo{HTTPAbort: &HTTPAbortSpec{Target: "Request", ProxyPorts: []uint{80}, Method: new(" ")}}, "method"),
		Entry("HTTP abort rejects invalid status codes", PMHTTPAbortAction,
			ExpInfo{HTTPAbort: &HTTPAbortSpec{Target: "Response", ProxyPorts: []uint{80}, Code: new("600")}}, "code"),
		Entry("HTTP delay rejects negative durations", PMHTTPDelayAction,
			ExpInfo{HTTPDelay: &HTTPDelaySpec{Target: "Request", ProxyPorts: []uint{80}, Delay: "-2ms"}}, "delay"),
		Entry("HTTP delay accepts zero duration and valid ports", PMHTTPDelayAction,
			ExpInfo{HTTPDelay: &HTTPDelaySpec{Target: "Response", ProxyPorts: []uint{1, 65535}, Code: new("599"), Delay: "0s"}}, ""),
		Entry("HTTP request rejects a blank URL", PMHTTPRequestAction,
			ExpInfo{HTTPRequest: &HTTPRequestSpec{URL: " ", Count: 1}}, "url"),
		Entry("HTTP request requires a count", PMHTTPRequestAction,
			ExpInfo{HTTPRequest: &HTTPRequestSpec{URL: "http://example.test/"}}, "count"),
		Entry("HTTP config requires a JSON file", PMHTTPConfigAction,
			ExpInfo{HTTPConfig: &HTTPConfigSpec{FilePath: "config.yaml"}}, "file_path"),
		Entry("file creation requires a single target", PMFileCreateAction,
			ExpInfo{FileCreate: &FileCreateSpec{FileName: new("file"), DirName: new("dir")}}, "exactly one"),
		Entry("file deletion accepts a directory", PMFileDeleteAction,
			ExpInfo{FileDelete: &FileDeleteSpec{DirName: new("dir")}}, ""),
		Entry("file mode rejects non-octal digits", PMFileModifyPrivilegeAction,
			ExpInfo{FileModifyPrivilege: &FileModifyPrivilegeSpec{FileName: "file", Privilege: 888}}, "octal"),
		Entry("file replace rejects negative lines", PMFileReplaceAction,
			ExpInfo{FileReplace: &FileReplaceSpec{FileName: "file", OriginStr: "a", DestStr: "b", Line: -1}}, "line"),
		Entry("VM requires a name", PMVMAction, ExpInfo{VM: &VMSpec{}}, "vm-name"),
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
	Context("PhysicalMachineChaos defaulting", func() {
		It("preserves an explicitly supplied UID for admission", func() {
			for _, uid := range []string{"", "user-supplied"} {
				spec := PhysicalMachineChaosSpec{ExpInfo: ExpInfo{UID: new(uid)}}
				spec.Default(&PhysicalMachineChaos{}, nil)
				Expect(spec.UID).To(HaveValue(Equal(uid)))
			}
		})

		It("trims structured fields on create", func() {
			ctx := context.Background()
			chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				Action: PMStressMemAction, Duration: new(" 30s "),
				PhysicalMachineSelector: PhysicalMachineSelector{
					Address: []string{" 1.2.3.4:123 ", " http://234.234.234.234:234 "},
					Mode:    FixedMode, Value: " 1 ",
				},
				ExpInfo: ExpInfo{StressMemory: &StressMemorySpec{Size: " 10MiB ", Time: new(" 1s ")}},
			}}
			Expect(chaos.Default(ctx, chaos)).To(Succeed())
			Expect(chaos.ValidateCreate(ctx, chaos)).Error().NotTo(HaveOccurred())
			Expect(chaos.Spec.UID).To(HaveValue(Not(BeEmpty())))
			Expect(chaos.Spec.Duration).To(HaveValue(Equal("30s")))
			Expect(chaos.Spec.Value).To(Equal("1"))
			Expect(chaos.Spec.Address).To(Equal([]string{"http://1.2.3.4:123", "http://234.234.234.234:234"}))

			Expect(chaos.Spec.StressMemory.Size).To(Equal("10MiB"))
			Expect(chaos.Spec.StressMemory.Time).To(HaveValue(Equal("1s")))
		})

		It("preserves Redis socket paths, credentials, keys and unselected actions", func() {
			spec := PhysicalMachineChaosSpec{Action: PMRedisExpirationAction, ExpInfo: ExpInfo{
				RedisExpiration: &RedisExpirationSpec{Addr: "/tmp/redis.sock ", Password: " secret ", Key: " key ", Expiration: " 1s "},
				NetworkDown:     &NetworkDownSpec{Device: " eth0 "},
			}}
			spec.Default(&spec, nil)
			Expect(spec.RedisExpiration.Addr).To(Equal("/tmp/redis.sock "))
			Expect(spec.RedisExpiration.Password).To(Equal(" secret "))
			Expect(spec.RedisExpiration.Key).To(Equal(" key "))
			Expect(spec.RedisExpiration.Expiration).To(Equal("1s"))
			Expect(spec.NetworkDown.Device).To(Equal(" eth0 "))
		})

		It("allows finalizer removal on legacy experiments without rewriting their spec", func() {
			ctx := admission.NewContextWithRequest(context.Background(), admission.Request{
				AdmissionRequest: admissionv1.AdmissionRequest{Operation: admissionv1.Update},
			})
			chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				Action:                  PMStressMemAction,
				PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{" agent:31767 "}},
				ExpInfo:                 ExpInfo{StressMemory: &StressMemorySpec{Options: []string{"--time 5s"}}},
			}}
			chaos.Finalizers = []string{"chaos-mesh.org/finalizer"}
			next := chaos.DeepCopy()
			next.Finalizers = nil
			Expect(next.Default(ctx, next)).To(Succeed())
			Expect(next.Spec).To(Equal(chaos.Spec))
			Expect(next.ValidateUpdate(ctx, chaos, next)).Error().NotTo(HaveOccurred())
			next.Spec.StressMemory.Size = "10MiB"
			Expect(next.ValidateUpdate(ctx, chaos, next)).Error().To(MatchError(ErrCanNotUpdateChaos))
		})

		It("rejects a blank address after defaulting", func() {
			ctx := context.Background()
			chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
				PhysicalMachineSelector: PhysicalMachineSelector{Address: []string{" "}},
				Action:                  PMNetworkDelayAction,
				ExpInfo:                 ExpInfo{NetworkDelay: &NetworkDelaySpec{Device: "eth0", Latency: "1s"}},
			}}
			Expect(chaos.Default(ctx, chaos)).To(Succeed())
			Expect(chaos.Spec.Address).To(Equal([]string{""}))
			Expect(chaos.ValidateCreate(ctx, chaos)).Error().To(MatchError(ContainSubstring("address is required")))
		})
	})
	Context("webhook.Validator of physicalmachinechaos", func() {
		addresses := []string{"123.123.123.123:123", "234.234.234.234:234"}
		selector := PhysicalMachineSelectorSpec{
			PhysicalMachines: map[string][]string{"default": {"physical-machine1"}},
		}
		DescribeTable("validates the selector",
			func(ctx SpecContext, target PhysicalMachineSelector, wantErr string) {
				chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
					Action:                  PMStressCPUAction,
					PhysicalMachineSelector: target,
					ExpInfo:                 ExpInfo{StressCPU: &StressCPUSpec{Load: 10, Workers: 1}},
				}}
				_, err := chaos.ValidateCreate(ctx, chaos)
				if wantErr == "" {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(HaveOccurred())
					Expect(strings.Contains(err.Error(), wantErr)).To(BeTrue(), "expected %q in %v", wantErr, err)
				}
			},
			Entry("both", PhysicalMachineSelector{Address: addresses, Selector: selector}, "only one of address or selector could be specified"),
			Entry("selector only", PhysicalMachineSelector{Selector: selector}, ""),
			Entry("addresses only", PhysicalMachineSelector{Address: addresses}, ""),
			Entry("neither", PhysicalMachineSelector{}, "one of address or selector should be specified"),
		)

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
		{name: "NX", option: " NX "},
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
					Expiration: "60s",
					Option:     tc.option,
				}},
			}}
			if err := chaos.Default(context.Background(), &chaos); err != nil {
				t.Fatal(err)
			}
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
		{name: "missing limit", wantErr: true},
		{name: "percent with omitted size", percent: new("50%")},
		{name: "increase limit", percent: new("125%")},
		{name: "missing percent sign", percent: new("50"), wantErr: true},
		{name: "zero percent", percent: new("0%"), wantErr: true},
		{name: "remove limit", size: new("0")},
		{name: "require explicit zero to remove limit", size: new("0mb"), wantErr: true},
		{name: "percent with zero size", size: new("0"), percent: new("50%"), wantErr: true},
		{name: "size only", size: new("100mb")},
		{name: "bytes", size: new("1024")},
		{name: "mixed case", size: new("1Gb")},
		{name: "negative size", size: new("-1"), wantErr: true},
		{name: "negative with unit", size: new("-10MB"), wantErr: true},
		{name: "fractional size", size: new("1.5mb"), wantErr: true},
		{name: "unknown unit", size: new("1MiB"), wantErr: true},
		{name: "size and percent", size: new("100mb"), percent: new("50%"), wantErr: true},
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
			if err := chaos.Default(context.Background(), &chaos); err != nil {
				t.Fatal(err)
			}
			_, err := chaos.ValidateCreate(context.Background(), &chaos)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateCreate() error = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}

func TestPhysicalMachineChaosTrimming(t *testing.T) {
	ctx := context.Background()

	t.Run("trims top-level and embedded action fields", func(t *testing.T) {
		chaos := &PhysicalMachineChaos{Spec: PhysicalMachineChaosSpec{
			Action:   PMNetworkDelayAction,
			Duration: new(" 30s "),
			PhysicalMachineSelector: PhysicalMachineSelector{
				Address: []string{" 1.2.3.4:123 ", " http://5.6.7.8:456 "},
				Mode:    FixedMode,
				Value:   " 1 ",
			},
			ExpInfo: ExpInfo{
				UID: new(" 12345678-1234-1234-1234-1234567890ab "),
				NetworkDelay: &NetworkDelaySpec{
					NetworkCommonSpec: NetworkCommonSpec{
						Correlation: new(" 10 "),
						Device:      " eth0 ",
						SourcePort:  " 80 ",
						EgressPort:  " 443 ",
						IPAddress:   " 192.0.2.1 ",
						IPProtocol:  " tcp ",
						Hostname:    " db.example ",
					},
					Jitter:         new(" 1ms "),
					Latency:        " 10ms ",
					AcceptTCPFlags: " SYN,ACK SYN,ACK ",
				},
				NetworkDown: &NetworkDownSpec{Device: " eth1 ", Duration: " 5s "},
			},
		}}
		if err := chaos.Default(ctx, chaos); err != nil {
			t.Fatalf("Default() unexpected error: %v", err)
		}
		if _, err := chaos.ValidateCreate(ctx, chaos); err != nil {
			t.Fatalf("ValidateCreate() unexpected error: %v", err)
		}
		if *chaos.Spec.Duration != "30s" || *chaos.Spec.UID != "12345678-1234-1234-1234-1234567890ab" || chaos.Spec.Value != "1" {
			t.Fatalf("unexpected top-level trimmed values: duration=%q uid=%q value=%q", *chaos.Spec.Duration, *chaos.Spec.UID, chaos.Spec.Value)
		}
		if want := []string{"http://1.2.3.4:123", "http://5.6.7.8:456"}; len(chaos.Spec.Address) != len(want) || chaos.Spec.Address[0] != want[0] || chaos.Spec.Address[1] != want[1] {
			t.Fatalf("Address = %v, want %v", chaos.Spec.Address, want)
		}
		delay := chaos.Spec.NetworkDelay
		if *delay.Correlation != "10" || delay.Device != "eth0" || delay.SourcePort != "80" || delay.EgressPort != "443" ||
			delay.IPAddress != "192.0.2.1" || delay.IPProtocol != "tcp" || delay.Hostname != "db.example" ||
			*delay.Jitter != "1ms" || delay.Latency != "10ms" || delay.AcceptTCPFlags != "SYN,ACK SYN,ACK" {
			t.Fatalf("unexpected NetworkDelay after trim: %+v", *delay)
		}
		if chaos.Spec.NetworkDown.Device != " eth1 " || chaos.Spec.NetworkDown.Duration != " 5s " {
			t.Fatalf("unselected action was modified: %+v", *chaos.Spec.NetworkDown)
		}
	})

	t.Run("trims shared JVM embedded structs and preserves non-trimmed fields", func(t *testing.T) {
		spec := PhysicalMachineChaosSpec{
			Action: PMJVMMySQLAction,
			ExpInfo: ExpInfo{
				JVMMySQL: &PMJVMMySQLSpec{
					PMJVMCommonSpec: PMJVMCommonSpec{Pid: 10},
					JVMMySQLSpec: JVMMySQLSpec{
						MySQLConnectorVersion: " 8 ",
						Database:              " db ",
						Table:                 " tbl ",
						SQLType:               " select ",
					},
					ThrowException: " err ",
				},
			},
		}
		spec.Default(&spec, nil)
		got := spec.JVMMySQL
		if got.MySQLConnectorVersion != "8" || got.SQLType != "select" {
			t.Fatalf("expected trimmed connector/sqlType, got %+v", *got)
		}
		if got.Database != " db " || got.Table != " tbl " || got.ThrowException != " err " {
			t.Fatalf("non-trimmed JVM MySQL fields changed: %+v", *got)
		}
	})

	t.Run("trims TCP Redis addr but preserves Unix socket paths and credentials", func(t *testing.T) {
		tcpSpec := PhysicalMachineChaosSpec{
			Action: PMRedisExpirationAction,
			ExpInfo: ExpInfo{RedisExpiration: &RedisExpirationSpec{
				RedisCommonSpec: RedisCommonSpec{Addr: " 127.0.0.1:6379 ", Password: " secret "},
				Expiration:      " 10s ",
				Key:             " k ",
				Option:          " NX ",
			}},
		}
		tcpSpec.Default(&tcpSpec, nil)
		if tcpSpec.RedisExpiration.Addr != "127.0.0.1:6379" || tcpSpec.RedisExpiration.Expiration != "10s" || tcpSpec.RedisExpiration.Option != "NX" {
			t.Fatalf("expected trimmed Redis fields, got %+v", *tcpSpec.RedisExpiration)
		}
		if tcpSpec.RedisExpiration.Password != " secret " || tcpSpec.RedisExpiration.Key != " k " {
			t.Fatalf("expected credentials/key preserved, got %+v", *tcpSpec.RedisExpiration)
		}

		sockSpec := PhysicalMachineChaosSpec{
			Action: PMRedisExpirationAction,
			ExpInfo: ExpInfo{RedisExpiration: &RedisExpirationSpec{
				RedisCommonSpec: RedisCommonSpec{Addr: "/tmp/redis.sock "},
				Expiration:      " 10s ",
			}},
		}
		sockSpec.Default(&sockSpec, nil)
		if sockSpec.RedisExpiration.Addr != "/tmp/redis.sock " {
			t.Fatalf("expected Unix socket path preserved, got %q", sockSpec.RedisExpiration.Addr)
		}
	})
}
