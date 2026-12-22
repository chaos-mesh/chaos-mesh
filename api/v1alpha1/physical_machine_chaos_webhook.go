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
	"math"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/alecthomas/units"
	"github.com/dustin/go-humanize"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func (in *PhysicalMachineChaosSpec) Default(root any, _ *reflect.StructField) {
	if in == nil {
		return
	}

	in.trim()

	// A template may be used for many runs. Assign an ID only to a concrete experiment.
	if _, actual := root.(*PhysicalMachineChaos); actual && in.UID == nil {
		in.UID = new(uuid.New().String())
	}

	for i := range in.Address {
		// add http prefix for address
		if in.Address[i] != "" && !strings.HasPrefix(in.Address[i], "http") {
			in.Address[i] = "http://" + in.Address[i]
		}
	}
}

func (in *PhysicalMachineChaosSpec) trim() {
	trim := func(fields ...*string) {
		for _, field := range fields {
			if field != nil {
				*field = strings.TrimSpace(*field)
			}
		}
	}
	trim(in.Duration, in.UID, &in.Value)
	for i := range in.Address {
		trim(&in.Address[i])
	}

	trimNetwork := func(n *NetworkCommonSpec) {
		trim(n.Correlation, &n.Device, &n.SourcePort, &n.EgressPort, &n.IPAddress, &n.IPProtocol, &n.Hostname)
	}
	trimRedis := func(r *RedisCommonSpec) {
		if !strings.HasPrefix(r.Addr, "/") {
			trim(&r.Addr)
		}
	}
	switch {
	case in.Action == PMStressMemAction && in.StressMemory != nil:
		s := in.StressMemory
		trim(&s.Size, s.Time)
	case in.Action == PMDiskWritePayloadAction && in.DiskWritePayload != nil:
		trim(&in.DiskWritePayload.Size)
	case in.Action == PMDiskReadPayloadAction && in.DiskReadPayload != nil:
		trim(&in.DiskReadPayload.Size)
	case in.Action == PMDiskFillAction && in.DiskFill != nil:
		trim(&in.DiskFill.Size)
	case in.Action == PMNetworkCorruptAction && in.NetworkCorrupt != nil:
		trimNetwork(&in.NetworkCorrupt.NetworkCommonSpec)
		trim(&in.NetworkCorrupt.Percent)
	case in.Action == PMNetworkDuplicateAction && in.NetworkDuplicate != nil:
		trimNetwork(&in.NetworkDuplicate.NetworkCommonSpec)
		trim(&in.NetworkDuplicate.Percent)
	case in.Action == PMNetworkLossAction && in.NetworkLoss != nil:
		trimNetwork(&in.NetworkLoss.NetworkCommonSpec)
		trim(&in.NetworkLoss.Percent)
	case in.Action == PMNetworkDelayAction && in.NetworkDelay != nil:
		s := in.NetworkDelay
		trimNetwork(&s.NetworkCommonSpec)
		trim(&s.Latency, s.Jitter, &s.AcceptTCPFlags)
	case in.Action == PMNetworkPartitionAction && in.NetworkPartition != nil:
		s := in.NetworkPartition
		trim(&s.Device, &s.Hostname, &s.IPAddress, &s.Direction, &s.IPProtocol, &s.AcceptTCPFlags)
	case in.Action == PMNetworkBandwidthAction && in.NetworkBandwidth != nil:
		s := in.NetworkBandwidth
		trim(&s.Device, &s.IPAddress, &s.Hostname, &s.Rate)
	case in.Action == PMNetworkDNSAction && in.NetworkDNS != nil:
		s := in.NetworkDNS
		trim(&s.DNSServer, &s.DNSIp, &s.DNSDomainName)
	case in.Action == PMNetworkFloodAction && in.NetworkFlood != nil:
		s := in.NetworkFlood
		trim(&s.IPAddress, &s.Port, &s.Rate, &s.Duration)
	case in.Action == PMNetworkDownAction && in.NetworkDown != nil:
		s := in.NetworkDown
		trim(&s.Device, &s.Duration)
	case in.Action == PMJVMExceptionAction && in.JVMException != nil:
		s := in.JVMException
		trim(&s.Class, &s.Method)
	case in.Action == PMJVMLatencyAction && in.JVMLatency != nil:
		s := in.JVMLatency
		trim(&s.Class, &s.Method)
	case in.Action == PMJVMReturnAction && in.JVMReturn != nil:
		s := in.JVMReturn
		trim(&s.Class, &s.Method)
	case in.Action == PMJVMStressAction && in.JVMStress != nil:
		trim(&in.JVMStress.MemoryType)
	case in.Action == PMJVMMySQLAction && in.JVMMySQL != nil:
		s := in.JVMMySQL
		trim(&s.MySQLConnectorVersion, &s.SQLType)
	case in.Action == PMClockAction && in.Clock != nil:
		s := in.Clock
		trim(&s.TimeOffset, s.ClockIdsSlice)
	case in.Action == PMRedisExpirationAction && in.RedisExpiration != nil:
		s := in.RedisExpiration
		trimRedis(&s.RedisCommonSpec)
		trim(&s.Expiration, &s.Option)
	case in.Action == PMRedisCacheLimitAction && in.RedisCacheLimit != nil:
		s := in.RedisCacheLimit
		trimRedis(&s.RedisCommonSpec)
		trim(s.Size, s.Percent)
	case in.Action == PMRedisPenetrationAction && in.RedisPenetration != nil:
		trimRedis(&in.RedisPenetration.RedisCommonSpec)
	case in.Action == PMRedisSentinelStopAction && in.RedisSentinelStop != nil:
		trimRedis(&in.RedisSentinelStop.RedisCommonSpec)
	case in.Action == PMRedisSentinelRestartAction && in.RedisSentinelRestart != nil:
		trimRedis(&in.RedisSentinelRestart.RedisCommonSpec)
	case in.Action == PMKafkaFillAction && in.KafkaFill != nil:
		s := in.KafkaFill
		trim(&s.Host, &s.Topic, &s.AuthMechanism)
	case in.Action == PMKafkaFloodAction && in.KafkaFlood != nil:
		s := in.KafkaFlood
		trim(&s.Host, &s.Topic, &s.AuthMechanism)
	case in.Action == PMKafkaIOAction && in.KafkaIO != nil:
		s := in.KafkaIO
		trim(&s.Host, &s.Topic, &s.AuthMechanism)
	case in.Action == PMHTTPAbortAction && in.HTTPAbort != nil:
		s := in.HTTPAbort
		trim(&s.Target, s.Method, s.Code)
	case in.Action == PMHTTPDelayAction && in.HTTPDelay != nil:
		s := in.HTTPDelay
		trim(&s.Target, s.Method, s.Code, &s.Delay)
	case in.Action == PMHTTPRequestAction && in.HTTPRequest != nil:
		trim(&in.HTTPRequest.URL)
	case in.Action == PMVMAction && in.VM != nil:
		trim(&in.VM.VMName)
	}
}

func (in *PhysicalMachineChaosSpec) Validate(_ any, path *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if in.Duration != nil {
		if d, err := time.ParseDuration(*in.Duration); err != nil || d <= 0 {
			allErrs = append(allErrs, field.Invalid(path.Child("duration"), *in.Duration, "duration must be positive, e.g. 30s"))
		}
	}

	if in.UID != nil && uuid.Validate(*in.UID) != nil {
		allErrs = append(allErrs, field.Invalid(path.Child("uid"), *in.UID, "provide a valid UUID or omit uid to generate one automatically"))
	}

	if len(in.Address) == 0 && in.Selector.Empty() {
		allErrs = append(allErrs,
			field.Invalid(path.Child("address"), in.Address, "one of address or selector should be specified"))
	}
	if len(in.Address) != 0 && !in.Selector.Empty() {
		allErrs = append(allErrs,
			field.Invalid(path.Child("address"), in.Address, "only one of address or selector could be specified"))
	}
	// make sure address is not empty
	for _, address := range in.Address {
		if address == "" {
			allErrs = append(allErrs,
				field.Invalid(path.Child("address"), in.Address, "the address is required"))
		}
	}

	actionPath := path.Child(string(in.Action))
	var validateConfigErr error
	switch {
	case in.Action == PMStressCPUAction && in.StressCPU != nil:
		validateConfigErr = validateStressCPUAction(in.StressCPU)
	case in.Action == PMStressMemAction && in.StressMemory != nil:
		validateConfigErr = validateStressMemAction(in.StressMemory)
	case in.Action == PMDiskWritePayloadAction && in.DiskWritePayload != nil:
		validateConfigErr = validateDiskPayloadAction(in.DiskWritePayload)
	case in.Action == PMDiskReadPayloadAction && in.DiskReadPayload != nil:
		validateConfigErr = validateDiskPayloadAction(in.DiskReadPayload)
	case in.Action == PMDiskFillAction && in.DiskFill != nil:
		_, validateConfigErr = ParseUnit(in.DiskFill.Size)
	case in.Action == PMNetworkCorruptAction && in.NetworkCorrupt != nil:
		validateConfigErr = validateNetworkPercent(&in.NetworkCorrupt.NetworkCommonSpec, in.NetworkCorrupt.Percent)
	case in.Action == PMNetworkDuplicateAction && in.NetworkDuplicate != nil:
		validateConfigErr = validateNetworkPercent(&in.NetworkDuplicate.NetworkCommonSpec, in.NetworkDuplicate.Percent)
	case in.Action == PMNetworkLossAction && in.NetworkLoss != nil:
		validateConfigErr = validateNetworkPercent(&in.NetworkLoss.NetworkCommonSpec, in.NetworkLoss.Percent)
	case in.Action == PMNetworkDelayAction && in.NetworkDelay != nil:
		validateConfigErr = validateNetworkDelayAction(in.NetworkDelay)
	case in.Action == PMNetworkPartitionAction && in.NetworkPartition != nil:
		validateConfigErr = validateNetworkPartitionAction(in.NetworkPartition)
	case in.Action == PMNetworkBandwidthAction && in.NetworkBandwidth != nil:
		validateConfigErr = validateNetworkBandwidthAction(in.NetworkBandwidth)
	case in.Action == PMNetworkDNSAction && in.NetworkDNS != nil:
		validateConfigErr = validateNetworkDNSAction(in.NetworkDNS)
	case in.Action == PMNetworkFloodAction && in.NetworkFlood != nil:
		validateConfigErr = validateNetworkFlood(in.NetworkFlood)
	case in.Action == PMNetworkDownAction && in.NetworkDown != nil:
		validateConfigErr = validateNetworkDownAction(in.NetworkDown)
	case in.Action == PMProcessAction && in.Process != nil:
		validateConfigErr = validateProcessAction(in.Process)
	case in.Action == PMJVMExceptionAction && in.JVMException != nil:
		validateConfigErr = validateJVMExceptionAction(in.JVMException)
	case in.Action == PMJVMGCAction && in.JVMGC != nil:
		validateConfigErr = CheckPid(in.JVMGC.Pid)
	case in.Action == PMJVMLatencyAction && in.JVMLatency != nil:
		validateConfigErr = validateJVMLatencyAction(in.JVMLatency)
	case in.Action == PMJVMReturnAction && in.JVMReturn != nil:
		validateConfigErr = validateJVMReturnAction(in.JVMReturn)
	case in.Action == PMJVMStressAction && in.JVMStress != nil:
		validateConfigErr = validateJVMStressAction(in.JVMStress)
	case in.Action == PMJVMRuleDataAction && in.JVMRuleData != nil:
		validateConfigErr = validateJVMRuleDataAction(in.JVMRuleData)
	case in.Action == PMJVMMySQLAction && in.JVMMySQL != nil:
		validateConfigErr = validateJVMMySQLAction(in.JVMMySQL)
	case in.Action == PMClockAction && in.Clock != nil:
		validateConfigErr = validateClockAction(in.Clock)
	case in.Action == PMRedisExpirationAction && in.RedisExpiration != nil:
		validateConfigErr = validateRedisExpirationAction(in.RedisExpiration)
	case in.Action == PMRedisCacheLimitAction && in.RedisCacheLimit != nil:
		validateConfigErr = validateRedisCacheLimitAction(in.RedisCacheLimit)
	case in.Action == PMRedisPenetrationAction && in.RedisPenetration != nil:
		validateConfigErr = validateRedisPenetrationAction(in.RedisPenetration)
	case in.Action == PMRedisSentinelStopAction && in.RedisSentinelStop != nil:
		validateConfigErr = validateRedisSentinelAction(&in.RedisSentinelStop.RedisCommonSpec, in.RedisSentinelStop.Conf)
	case in.Action == PMRedisSentinelRestartAction && in.RedisSentinelRestart != nil:
		validateConfigErr = validateRedisSentinelAction(&in.RedisSentinelRestart.RedisCommonSpec, in.RedisSentinelRestart.Conf)
	case in.Action == PMKafkaFillAction && in.KafkaFill != nil:
		validateConfigErr = validateKafkaFillAction(in.KafkaFill)
	case in.Action == PMKafkaFloodAction && in.KafkaFlood != nil:
		validateConfigErr = validateKafkaFloodAction(in.KafkaFlood)
	case in.Action == PMKafkaIOAction && in.KafkaIO != nil:
		validateConfigErr = validateKafkaIOAction(in.KafkaIO)
	case in.Action == PMHTTPAbortAction && in.HTTPAbort != nil:
		validateConfigErr = validateHTTPProxy(&in.HTTPAbort.HTTPCommonSpec)
	case in.Action == PMHTTPDelayAction && in.HTTPDelay != nil:
		validateConfigErr = validateHTTPProxy(&in.HTTPDelay.HTTPCommonSpec)
		if validateConfigErr == nil {
			validateConfigErr = validateNonNegativeDuration("delay", in.HTTPDelay.Delay)
		}
	case in.Action == PMHTTPConfigAction && in.HTTPConfig != nil:
		if !strings.HasSuffix(in.HTTPConfig.FilePath, ".json") {
			validateConfigErr = errors.New("file_path must specify a .json file")
		}
	case in.Action == PMHTTPRequestAction && in.HTTPRequest != nil:
		if in.HTTPRequest.URL == "" {
			validateConfigErr = errors.New("url is required")
		} else if in.HTTPRequest.Count <= 0 {
			validateConfigErr = errors.New("count must be positive")
		}
	case in.Action == PMFileCreateAction && in.FileCreate != nil:
		validateConfigErr = validateFileTarget(in.FileCreate.FileName, in.FileCreate.DirName)
	case in.Action == PMFileModifyPrivilegeAction && in.FileModifyPrivilege != nil:
		validateConfigErr = validateFileModifyPrivilegeAction(in.FileModifyPrivilege)
	case in.Action == PMFileDeleteAction && in.FileDelete != nil:
		validateConfigErr = validateFileTarget(in.FileDelete.FileName, in.FileDelete.DirName)
	case in.Action == PMFileRenameAction && in.FileRename != nil:
		validateConfigErr = validateFileRenameAction(in.FileRename)
	case in.Action == PMFileAppendAction && in.FileAppend != nil:
		validateConfigErr = validateFileAppendAction(in.FileAppend)
	case in.Action == PMFileReplaceAction && in.FileReplace != nil:
		validateConfigErr = validateFileReplaceAction(in.FileReplace)
	case in.Action == PMVMAction && in.VM != nil:
		if in.VM.VMName == "" {
			validateConfigErr = errors.New("vm-name is required")
		}
	case in.Action == PMUserDefinedAction && in.UserDefined != nil:
		validateConfigErr = validateUserDefinedAction(in.UserDefined)
	default:
		return append(allErrs, field.Required(actionPath, "the configuration corresponding to action is required"))
	}

	if validateConfigErr != nil {
		// The action can contain credentials. Do not echo the full spec in errors.
		allErrs = append(allErrs, field.Invalid(actionPath, field.OmitValueType{}, validateConfigErr.Error()))
	}

	return allErrs
}

func validateStressCPUAction(spec *StressCPUSpec) error {
	if spec.Load < 1 || spec.Load > 100 {
		return errors.New("load must be between 1 and 100")
	}

	if spec.Workers == 0 {
		return errors.New("workers can't be 0")
	}

	return nil
}

func validateNonNegativeDuration(name, value string) error {
	if d, err := time.ParseDuration(value); err != nil || d < 0 {
		return errors.Errorf("%s must be a non-negative duration", name)
	}
	return nil
}

func validateStressMemAction(spec *StressMemorySpec) error {
	if len(spec.Options) > 0 {
		return errors.New("memory stress no longer accepts options. Use size, workers and time directly")
	}
	if spec.Size == "" {
		return errors.New("size is required")
	}

	workers := 1
	if spec.Workers != nil {
		workers = *spec.Workers
	}
	if workers <= 0 {
		return errors.New("workers must be positive")
	}
	size, err := humanize.ParseBytes(spec.Size)
	if err != nil || strings.ContainsFunc(spec.Size, unicode.IsSpace) {
		return errors.New("size must be a fixed byte size without spaces, e.g. 100MiB")
	}
	if perWorker := size / uint64(workers); perWorker == 0 || perWorker > math.MaxInt {
		return errors.New("size must provide a positive byte count per worker that fits in int")
	}
	if spec.Time != nil {
		return validateNonNegativeDuration("time", *spec.Time)
	}

	return nil
}

func validateDiskPayloadAction(spec *DiskPayloadSpec) error {
	if spec.PayloadProcessNum == 0 {
		return errors.New("payload-process-num can't be 0")
	}

	size, err := ParseUnit(spec.Size)
	if err != nil {
		return err
	}
	if size < uint64(spec.PayloadProcessNum) {
		return errors.New("size must provide at least one byte per process")
	}

	return nil
}

func validateNetworkTargets(device, addresses string) error {
	if device == "" {
		return errors.New("device is required")
	}
	if addresses == "" {
		return nil
	}
	for address := range strings.SplitSeq(addresses, ",") {
		if net.ParseIP(address) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(address); err != nil {
			return errors.New("ip-address must contain comma-separated IP addresses or CIDRs")
		}
	}
	return nil
}

func validateNetworkProtocol(protocol, flags string, portFilters ...string) error {
	if flags != "" {
		if protocol != "tcp" {
			return errors.New("protocol should be 'tcp' when set accept-tcp-flags")
		}
	} else if protocol != "" && !slices.Contains([]string{"tcp", "udp", "icmp", "all"}, protocol) {
		return errors.New("ip-protocol must be tcp, udp, icmp or all")
	}
	for _, ports := range portFilters {
		if ports == "" {
			continue
		}
		if protocol != "tcp" && protocol != "udp" {
			return errors.New("source-port and egress-port require ip-protocol tcp or udp")
		}
		for item := range strings.SplitSeq(ports, ",") {
			start, end, isRange := strings.Cut(item, ":")
			first, err := strconv.ParseUint(start, 10, 16)
			if err != nil {
				return errors.New("source-port and egress-port must be between 0 and 65535")
			}
			if isRange {
				if last, err := strconv.ParseUint(end, 10, 16); err != nil || last < first {
					return errors.New("invalid source-port or egress-port range")
				}
			}
		}
	}
	return nil
}

func validateNetworkCommon(spec *NetworkCommonSpec, flags string) error {
	if spec.Correlation != nil && !CheckPercent(*spec.Correlation, true) {
		return errors.Errorf("correlation %s is invalid", *spec.Correlation)
	}

	if err := validateNetworkTargets(spec.Device, spec.IPAddress); err != nil {
		return err
	}
	return validateNetworkProtocol(spec.IPProtocol, flags, spec.SourcePort, spec.EgressPort)
}

func validateNetworkPercent(spec *NetworkCommonSpec, percent string) error {
	if err := validateNetworkCommon(spec, ""); err != nil {
		return err
	}

	if !CheckPercent(percent, false) {
		return errors.New("percent is invalid")
	}

	return nil
}

func validateNetworkDelayAction(spec *NetworkDelaySpec) error {
	if err := validateNetworkCommon(&spec.NetworkCommonSpec, spec.AcceptTCPFlags); err != nil {
		return err
	}

	if err := validateNonNegativeDuration("latency", spec.Latency); err != nil {
		return err
	}
	if spec.Jitter != nil {
		return validateNonNegativeDuration("jitter", *spec.Jitter)
	}

	return nil
}

func validateNetworkPartitionAction(spec *NetworkPartitionSpec) error {
	if err := validateNetworkTargets(spec.Device, spec.IPAddress); err != nil {
		return err
	}
	if spec.IPAddress == "" && spec.Hostname == "" {
		return errors.New("one of ip-address and hostname is required")
	}

	if !slices.Contains([]string{"to", "from", "both"}, spec.Direction) {
		return errors.New("direction must be 'to', 'from' or 'both'")
	}

	return validateNetworkProtocol(spec.IPProtocol, spec.AcceptTCPFlags)
}

func validScaledBytes(value string, units map[string]uint64) bool {
	suffix := strings.TrimLeft(value, "0123456789")
	if strings.ContainsFunc(suffix, func(r rune) bool { return r > unicode.MaxASCII }) {
		return false
	}
	unit, ok := units[strings.ToLower(suffix)]
	n, err := strconv.ParseUint(strings.TrimSuffix(value, suffix), 10, 64)
	return ok && err == nil && n > 0 && n <= math.MaxUint64/unit
}

// chaosd converts these byte rates to uint64 using powers of 1024.
func validBandwidthRate(rate string) bool {
	return validScaledBytes(rate, map[string]uint64{
		"bps": 1, "kbps": 1 << 10, "mbps": 1 << 20, "gbps": 1 << 30, "tbps": 1 << 40,
	})
}

func validateNetworkBandwidthAction(spec *NetworkBandwidthSpec) error {
	if err := validateNetworkTargets(spec.Device, spec.IPAddress); err != nil {
		return err
	}
	if spec.Limit == 0 || spec.Buffer == 0 {
		return errors.New("limit and buffer are required")
	}
	if spec.Rate == "" {
		return errors.New("rate is required")
	}
	if !validBandwidthRate(spec.Rate) {
		return errors.New("rate must be positive with a bps, kbps, mbps, gbps or tbps suffix and no spaces, e.g. 10mbps")
	}
	if (spec.Peakrate == nil) != (spec.Minburst == nil) {
		return errors.New("peakrate and minburst must be set together")
	}
	if spec.Peakrate != nil && (*spec.Peakrate == 0 || *spec.Minburst == 0) {
		return errors.New("peakrate and minburst must be positive")
	}

	return nil
}

func validateNetworkDNSAction(spec *NetworkDNSSpec) error {
	if (spec.DNSDomainName == "") != (spec.DNSIp == "") {
		return errors.New("dns-domain-name and dns-ip must be set together")
	}
	if spec.DNSServer == "" && spec.DNSIp == "" {
		return errors.New("specify dns-server or both dns-domain-name and dns-ip")
	}
	if spec.DNSServer != "" && net.ParseIP(spec.DNSServer) == nil {
		return errors.New("dns-server must be a single IP address")
	}
	if spec.DNSIp != "" && net.ParseIP(spec.DNSIp) == nil {
		return errors.New("dns-ip must be a single IP address")
	}
	if strings.ContainsFunc(spec.DNSDomainName, func(r rune) bool {
		return r == '#' || r == ',' || unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return errors.New("dns-domain-name must be a single hostname")
	}

	return nil
}

// Both network-down and network-flood accept Go durations and bare seconds.
func parseNetworkDuration(value string) (time.Duration, error) {
	if value == "" {
		return 0, errors.New("duration is required")
	}
	if d, err := time.ParseDuration(value); err == nil && d > 0 {
		return d, nil
	}
	seconds, err := strconv.ParseFloat(value, 64)
	nanos := seconds * float64(time.Second)
	if err != nil || !(nanos >= 1 && nanos < float64(math.MaxInt64)) {
		return 0, errors.New("duration must be a positive duration or seconds, e.g. 30s or 30")
	}
	return time.Duration(nanos), nil
}

func validateNetworkFlood(spec *NetworkFloodSpec) error {
	if net.ParseIP(spec.IPAddress) == nil {
		return errors.New("ip-address must be a single IP address")
	}

	if port, err := strconv.ParseUint(spec.Port, 10, 16); err != nil || port == 0 {
		return errors.New("port must be between 1 and 65535")
	}

	// Leave the units and the numeric value of the deviation to iperf.
	mean, deviation, _ := strings.Cut(spec.Rate, ",")
	number := strings.TrimRightFunc(strings.TrimSpace(mean), func(r rune) bool {
		return ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z')
	})
	rate, err := strconv.ParseFloat(number, 64)
	if err != nil || rate <= 0 || strings.ContainsFunc(strings.TrimSpace(deviation), unicode.IsSpace) {
		return errors.New("rate must be positive with no spaces before units, e.g. 1m or 10M, 1M")
	}

	duration, err := parseNetworkDuration(spec.Duration)
	if err != nil {
		return err
	}
	// iperf 2 stores the duration in whole centiseconds.
	if duration < 10*time.Millisecond {
		return errors.New("duration must be at least 10ms")
	}
	return nil
}

func validateNetworkDownAction(spec *NetworkDownSpec) error {
	if spec.Device == "" {
		return errors.New("device is required")
	}
	_, err := parseNetworkDuration(spec.Duration)
	return err
}

func validateProcessAction(spec *ProcessSpec) error {
	if len(spec.Process) == 0 {
		return errors.New("process is required")
	}

	if spec.Signal <= 0 {
		return errors.New("signal must be positive")
	}

	return nil
}

func validateJVMMethodTarget(pid int, spec *JVMClassMethodSpec) error {
	if err := CheckPid(pid); err != nil {
		return err
	}

	if spec.Class == "" {
		return errors.New("class is required")
	}

	if spec.Method == "" {
		return errors.New("method is required")
	}

	return nil
}

func validateJVMExceptionAction(spec *JVMExceptionSpec) error {
	if err := validateJVMMethodTarget(spec.Pid, &spec.JVMClassMethodSpec); err != nil {
		return err
	}

	if len(spec.ThrowException) == 0 {
		return errors.New("exception is required")
	}

	return nil
}

func validateJVMLatencyAction(spec *JVMLatencySpec) error {
	if err := validateJVMMethodTarget(spec.Pid, &spec.JVMClassMethodSpec); err != nil {
		return err
	}

	if spec.LatencyDuration <= 0 {
		return errors.New("latency must be positive")
	}

	return nil
}

func validateJVMReturnAction(spec *JVMReturnSpec) error {
	return validateJVMMethodTarget(spec.Pid, &spec.JVMClassMethodSpec)
}

func validateJVMStressAction(spec *JVMStressSpec) error {
	if err := CheckPid(spec.Pid); err != nil {
		return err
	}

	if spec.CPUCount < 0 {
		return errors.New("cpu-count cannot be negative")
	}
	if spec.MemoryType != "" && !slices.Contains([]string{"heap", "stack"}, spec.MemoryType) {
		return errors.New("mem-type must be heap or stack")
	}
	if spec.CPUCount == 0 && spec.MemoryType == "" {
		return errors.New("one of cpu-count and mem-type is required")
	}

	if spec.CPUCount > 0 && spec.MemoryType != "" {
		return errors.New("inject stress on both CPU and memory is not support")
	}

	return nil
}

func validateJVMRuleDataAction(spec *JVMRuleDataSpec) error {
	if err := CheckPid(spec.Pid); err != nil {
		return err
	}

	if len(spec.RuleData) == 0 {
		return errors.New("rule-data is required")
	}

	return nil
}

func validateJVMMySQLAction(spec *PMJVMMySQLSpec) error {
	if err := CheckPid(spec.Pid); err != nil {
		return err
	}

	if !slices.Contains([]string{"5", "8"}, spec.MySQLConnectorVersion) {
		return errors.New("mysqlConnectorVersion must be 5 or 8")
	}
	if spec.LatencyDuration < 0 {
		return errors.New("latency cannot be negative")
	}

	if len(spec.ThrowException) == 0 && spec.LatencyDuration == 0 {
		return errors.New("must set one of exception or latency")
	}

	return nil
}

func validateClockAction(spec *ClockSpec) error {
	if err := CheckPid(spec.Pid); err != nil {
		return err
	}

	if spec.TimeOffset == "" {
		return errors.New("time-offset is required")
	}
	if _, err := time.ParseDuration(spec.TimeOffset); err != nil {
		return errors.New("time-offset must be a duration")
	}
	if spec.ClockIdsSlice != nil {
		for id := range strings.SplitSeq(*spec.ClockIdsSlice, ",") {
			switch id {
			case "CLOCK_REALTIME", "CLOCK_MONOTONIC", "CLOCK_PROCESS_CPUTIME_ID", "CLOCK_THREAD_CPUTIME_ID",
				"CLOCK_MONOTONIC_RAW", "CLOCK_REALTIME_COARSE", "CLOCK_MONOTONIC_COARSE", "CLOCK_BOOTTIME",
				"CLOCK_REALTIME_ALARM", "CLOCK_BOOTTIME_ALARM":
			default:
				return errors.Errorf("unknown clock id %q in clock-ids-slice", id)
			}
		}
	}

	return nil
}

func CheckPid(pid int) error {
	if pid == 0 {
		return errors.New("pid is required")
	}

	if pid < 0 {
		return errors.New("pid is invalid")
	}

	return nil
}

func CheckPercent(p string, allowZero bool) bool {
	v, err := strconv.ParseFloat(p, 32)
	return err == nil && v >= 0 && v <= 100 && (allowZero || v != 0)
}

var (
	// See https://en.wikipedia.org/wiki/Binary_prefix
	shortBinaryUnitMap = units.MakeUnitMap("", "c", 1024)
	binaryUnitMap      = units.MakeUnitMap("iB", "c", 1024)
	decimalUnitMap     = units.MakeUnitMap("B", "c", 1000)
)

// ParseUnit checks the disk size against the positive signed byte range used by chaosd.
// Bare integers are MiB.
func ParseUnit(s string) (uint64, error) {
	if s == "" {
		return 0, errors.New("size is required")
	}
	if _, err := strconv.Atoi(s); err == nil {
		s += "M"
	}
	for _, unitMap := range []map[string]float64{shortBinaryUnitMap, binaryUnitMap, decimalUnitMap} {
		n, err := units.ParseUnit(s, unitMap)
		if err != nil {
			continue
		}
		// units converts via float64, which can round to either signed limit at 2^63.
		if n <= 0 || n == math.MaxInt64 {
			return 0, errors.New("disk size must be positive and fit in int64")
		}
		return uint64(n), nil
	}
	return 0, errors.Wrapf(errInvalidValue, "unknown unit %s", s)
}

var ValidOptions = map[string]bool{"XX": true, "NX": true, "GT": true, "LT": true}

func validateRedisCommonAction(spec *RedisCommonSpec) error {
	if spec.Addr == "" {
		return errors.New("addr of redis server is required")
	}

	return nil
}

func validateRedisExpirationAction(spec *RedisExpirationSpec) error {
	if err := validateRedisCommonAction(&spec.RedisCommonSpec); err != nil {
		return err
	}

	if spec.Expiration == "" {
		return errors.New("expiration is required")
	}
	if err := validateNonNegativeDuration("expiration", spec.Expiration); err != nil {
		return err
	}
	if spec.Option != "" && !ValidOptions[spec.Option] {
		return errors.New("option invalid")
	}

	return nil
}

// Redis uses decimal multiples for k/m/g and binary multiples for kb/mb/gb.
var redisSizeUnits = map[string]uint64{
	"": 1, "b": 1,
	"k": 1_000, "m": 1_000_000, "g": 1_000_000_000,
	"kb": 1 << 10, "mb": 1 << 20, "gb": 1 << 30,
}

func validateRedisCacheLimitAction(spec *RedisCacheLimitSpec) error {
	if err := validateRedisCommonAction(&spec.RedisCommonSpec); err != nil {
		return err
	}

	if (spec.Size == nil) == (spec.Percent == nil) {
		return errors.New("exactly one of cacheSize and percent is required")
	}
	if spec.Size != nil {
		if *spec.Size != "0" && !validScaledBytes(*spec.Size, redisSizeUnits) {
			return errors.New("cacheSize must be a positive Redis size such as 100mb, or 0 to remove the limit")
		}
		return nil
	}
	// Redis scales the original limit and therefore allows percentages above 100.
	number, ok := strings.CutSuffix(*spec.Percent, "%")
	percent, err := strconv.ParseFloat(number, 64)
	if !ok || err != nil || !(percent > 0) || math.IsInf(percent, 0) {
		return errors.New("percent must be a positive percentage such as 50% or 125%")
	}

	return nil
}

func validateRedisPenetrationAction(spec *RedisPenetrationSpec) error {
	if err := validateRedisCommonAction(&spec.RedisCommonSpec); err != nil {
		return err
	}

	if spec.RequestNum <= 0 {
		return errors.New("requestNum must be positive")
	}

	return nil
}

func validateRedisSentinelAction(spec *RedisCommonSpec, conf string) error {
	if err := validateRedisCommonAction(spec); err != nil {
		return err
	}

	if strings.TrimSpace(conf) == "" {
		return errors.New("conf is required")
	}

	return nil
}

func validateKafkaCommonAction(spec *KafkaCommonSpec) error {
	if spec.Host == "" {
		return errors.New("host is required")
	}

	if spec.Port == 0 {
		return errors.New("port is required")
	}
	if spec.Topic == "" {
		return errors.New("topic is required")
	}
	if spec.AuthMechanism == "" && spec.Username != "" {
		return errors.New("authMechanism is required when username is set")
	}
	mechanisms := []string{"sasl/plain", "sasl/scram-sha-256", "sasl/scram-sha-512"}
	if spec.AuthMechanism != "" && !slices.Contains(mechanisms, spec.AuthMechanism) {
		return errors.New("authMechanism must be sasl/plain, sasl/scram-sha-256 or sasl/scram-sha-512")
	}
	return nil
}

func validateKafkaProducer(spec *KafkaCommonSpec, messageSize uint) error {
	if err := validateKafkaCommonAction(spec); err != nil {
		return err
	}
	if messageSize == 0 || messageSize > math.MaxInt {
		return errors.New("messageSize must be a positive integer that fits in int")
	}
	return nil
}

func validateKafkaFillAction(spec *KafkaFillSpec) error {
	if err := validateKafkaProducer(&spec.KafkaCommonSpec, spec.MessageSize); err != nil {
		return err
	}

	if spec.MaxBytes == 0 {
		return errors.New("max bytes is required")
	}

	if strings.TrimSpace(spec.ReloadCommand) == "" {
		return errors.New("reload command is required")
	}
	if strings.TrimSpace(spec.ConfigFile) == "" {
		return errors.New("configFile is required")
	}

	return nil
}

func validateKafkaFloodAction(spec *KafkaFloodSpec) error {
	if err := validateKafkaProducer(&spec.KafkaCommonSpec, spec.MessageSize); err != nil {
		return err
	}

	if spec.Threads == 0 || spec.Threads > math.MaxInt {
		return errors.New("threads must be a positive integer that fits in int")
	}

	return nil
}

func validateKafkaIOAction(spec *KafkaIOSpec) error {
	if err := validateKafkaCommonAction(&KafkaCommonSpec{
		Host: spec.Host, Port: spec.Port, Topic: spec.Topic,
		Username: spec.Username, AuthMechanism: spec.AuthMechanism,
	}); err != nil {
		return err
	}
	if !spec.NonReadable && !spec.NonWritable {
		return errors.New("at least one of non-readable or non-writable is required")
	}
	if strings.TrimSpace(spec.ConfigFile) == "" {
		return errors.New("configFile is required")
	}

	return nil
}

func validateHTTPProxy(spec *HTTPCommonSpec) error {
	if !slices.Contains([]string{"Request", "Response"}, spec.Target) {
		return errors.New("target must be Request or Response")
	}
	if len(spec.ProxyPorts) == 0 {
		return errors.New("proxy_ports must include at least one port")
	}
	for _, port := range spec.ProxyPorts {
		if port < 1 || port > 65535 {
			return errors.New("proxy_ports must be between 1 and 65535")
		}
	}
	if spec.Method != nil && *spec.Method == "" {
		return errors.New("method must not be blank")
	}
	if spec.Code != nil {
		if code, err := strconv.Atoi(*spec.Code); err != nil || code < 100 || code > 599 {
			return errors.New("code must be an HTTP status between 100 and 599")
		}
	}
	return nil
}

func validateFileTarget(fileName, dirName *string) error {
	if (fileName == nil) == (dirName == nil) {
		return errors.New("exactly one of file-name and dir-name is required")
	}
	return nil
}

func validateFileModifyPrivilegeAction(spec *FileModifyPrivilegeSpec) error {
	if len(spec.FileName) == 0 {
		return errors.New("file name is required")
	}

	// chaosd passes the decimal digits to chmod as an octal mode.
	digits := strconv.FormatUint(uint64(spec.Privilege), 10)
	if _, err := strconv.ParseUint(digits, 8, 12); err != nil || spec.Privilege == 0 {
		return errors.New("privilege must be nonzero octal digits up to 7777")
	}

	return nil
}

func validateFileRenameAction(spec *FileRenameSpec) error {
	if len(spec.SourceFile) == 0 || len(spec.DestFile) == 0 {
		return errors.New("both source file and destination file are required")
	}

	return nil
}

func validateFileAppendAction(spec *FileAppendSpec) error {
	if len(spec.FileName) == 0 {
		return errors.New("file-name is required")
	}

	if len(spec.Data) == 0 {
		return errors.New("append data is required")
	}

	return nil
}

func validateFileReplaceAction(spec *FileReplaceSpec) error {
	if len(spec.FileName) == 0 {
		return errors.New("file-name is required")
	}
	if spec.Line < 0 {
		return errors.New("line cannot be negative")
	}

	if len(spec.OriginStr) == 0 || len(spec.DestStr) == 0 {
		return errors.New("both origin and destination string are required")
	}

	return nil
}

func validateUserDefinedAction(spec *UserDefinedSpec) error {
	if len(spec.AttackCmd) == 0 {
		return errors.New("attack command not provided")
	}

	if len(spec.RecoverCmd) == 0 {
		return errors.New("recover command not provided")
	}

	return nil
}
