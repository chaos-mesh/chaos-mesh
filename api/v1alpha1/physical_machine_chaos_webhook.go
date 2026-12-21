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
	"encoding/json"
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

	// A template may be used for many runs. Assign an ID only to a concrete experiment.
	if _, actual := root.(*PhysicalMachineChaos); actual && in.UID == nil {
		in.UID = new(uuid.New().String())
	}

	in.Value = strings.TrimSpace(in.Value)
	if in.Duration != nil {
		*in.Duration = strings.TrimSpace(*in.Duration)
	}
	for i, address := range in.Address {
		address = strings.TrimSpace(address)
		if address != "" && !strings.HasPrefix(address, "http") {
			address = "http://" + address
		}
		in.Address[i] = address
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
		if len(address) == 0 {
			allErrs = append(allErrs,
				field.Invalid(path.Child("address"), in.Address, "the address is required"))
		}
	}

	// Verify that the selected action has a configuration before dereferencing it.
	actionPath := path.Child(string(in.Action))
	data, err := json.Marshal(in.ExpInfo)
	if err != nil {
		return append(allErrs, field.InternalError(actionPath, err))
	}
	var configured map[string]json.RawMessage
	if err := json.Unmarshal(data, &configured); err != nil {
		return append(allErrs, field.InternalError(actionPath, err))
	}
	if _, ok := configured[string(in.Action)]; !ok {
		return append(allErrs, field.Required(actionPath, "the configuration corresponding to action is required"))
	}

	var validateConfigErr error
	switch in.Action {
	case PMStressCPUAction:
		validateConfigErr = validateStressCPUAction(in.StressCPU)
	case PMStressMemAction:
		validateConfigErr = validateStressMemAction(in.StressMemory)
	case PMDiskWritePayloadAction:
		validateConfigErr = validateDiskPayloadAction(in.DiskWritePayload)
	case PMDiskReadPayloadAction:
		validateConfigErr = validateDiskPayloadAction(in.DiskReadPayload)
	case PMDiskFillAction:
		_, validateConfigErr = ParseUnit(in.DiskFill.Size)
	case PMNetworkCorruptAction:
		validateConfigErr = validateNetworkPercent(&in.NetworkCorrupt.NetworkCommonSpec, in.NetworkCorrupt.Percent)
	case PMNetworkDuplicateAction:
		validateConfigErr = validateNetworkPercent(&in.NetworkDuplicate.NetworkCommonSpec, in.NetworkDuplicate.Percent)
	case PMNetworkLossAction:
		validateConfigErr = validateNetworkPercent(&in.NetworkLoss.NetworkCommonSpec, in.NetworkLoss.Percent)
	case PMNetworkDelayAction:
		validateConfigErr = validateNetworkDelayAction(in.NetworkDelay)
	case PMNetworkPartitionAction:
		validateConfigErr = validateNetworkPartitionAction(in.NetworkPartition)
	case PMNetworkBandwidthAction:
		validateConfigErr = validateNetworkBandwidthAction(in.NetworkBandwidth)
	case PMNetworkDNSAction:
		validateConfigErr = validateNetworkDNSAction(in.NetworkDNS)
	case PMNetworkFloodAction:
		validateConfigErr = validateNetworkFlood(in.NetworkFlood)
	case PMNetworkDownAction:
		validateConfigErr = validateNetworkDownAction(in.NetworkDown)
	case PMProcessAction:
		validateConfigErr = validateProcessAction(in.Process)
	case PMJVMExceptionAction:
		validateConfigErr = validateJVMExceptionAction(in.JVMException)
	case PMJVMGCAction:
		validateConfigErr = CheckPid(in.JVMGC.Pid)
	case PMJVMLatencyAction:
		validateConfigErr = validateJVMLatencyAction(in.JVMLatency)
	case PMJVMReturnAction:
		validateConfigErr = validateJVMReturnAction(in.JVMReturn)
	case PMJVMStressAction:
		validateConfigErr = validateJVMStressAction(in.JVMStress)
	case PMJVMRuleDataAction:
		validateConfigErr = validateJVMRuleDataAction(in.JVMRuleData)
	case PMJVMMySQLAction:
		validateConfigErr = validateJVMMySQLAction(in.JVMMySQL)
	case PMClockAction:
		validateConfigErr = validateClockAction(in.Clock)
	case PMRedisExpirationAction:
		validateConfigErr = validateRedisExpirationAction(in.RedisExpiration)
	case PMRedisCacheLimitAction:
		validateConfigErr = validateRedisCacheLimitAction(in.RedisCacheLimit)
	case PMRedisPenetrationAction:
		validateConfigErr = validateRedisPenetrationAction(in.RedisPenetration)
	case PMRedisSentinelStopAction:
		validateConfigErr = validateRedisSentinelAction(&in.RedisSentinelStop.RedisCommonSpec, in.RedisSentinelStop.Conf)
	case PMRedisSentinelRestartAction:
		validateConfigErr = validateRedisSentinelAction(&in.RedisSentinelRestart.RedisCommonSpec, in.RedisSentinelRestart.Conf)
	case PMKafkaFillAction:
		validateConfigErr = validateKafkaFillAction(in.KafkaFill)
	case PMKafkaFloodAction:
		validateConfigErr = validateKafkaFloodAction(in.KafkaFlood)
	case PMKafkaIOAction:
		validateConfigErr = validateKafkaIOAction(in.KafkaIO)
	case PMHTTPAbortAction:
		validateConfigErr = validateHTTPProxy(&in.HTTPAbort.HTTPCommonSpec)
	case PMHTTPDelayAction:
		validateConfigErr = validateHTTPProxy(&in.HTTPDelay.HTTPCommonSpec)
		if validateConfigErr == nil {
			validateConfigErr = validateNonNegativeDuration("delay", in.HTTPDelay.Delay)
		}
	case PMHTTPConfigAction:
		if !strings.HasSuffix(in.HTTPConfig.FilePath, ".json") {
			validateConfigErr = errors.New("file_path must specify a .json file")
		}
	case PMHTTPRequestAction:
		if strings.TrimSpace(in.HTTPRequest.URL) == "" {
			validateConfigErr = errors.New("url is required")
		} else if in.HTTPRequest.Count <= 0 {
			validateConfigErr = errors.New("count must be positive")
		}
	case PMFileCreateAction:
		validateConfigErr = validateFileTarget(in.FileCreate.FileName, in.FileCreate.DirName)
	case PMFileModifyPrivilegeAction:
		validateConfigErr = validateFileModifyPrivilegeAction(in.FileModifyPrivilege)
	case PMFileDeleteAction:
		validateConfigErr = validateFileTarget(in.FileDelete.FileName, in.FileDelete.DirName)
	case PMFileRenameAction:
		validateConfigErr = validateFileRenameAction(in.FileRename)
	case PMFileAppendAction:
		validateConfigErr = validateFileAppendAction(in.FileAppend)
	case PMFileReplaceAction:
		validateConfigErr = validateFileReplaceAction(in.FileReplace)
	case PMVMAction:
		if strings.TrimSpace(in.VM.VMName) == "" {
			validateConfigErr = errors.New("vm-name is required")
		}
	case PMUserDefinedAction:
		validateConfigErr = validateUserDefinedAction(in.UserDefined)
	default:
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
	if d, err := time.ParseDuration(strings.TrimSpace(value)); err != nil || d < 0 {
		return errors.Errorf("%s must be a non-negative duration", name)
	}
	return nil
}

func validateStressMemAction(spec *StressMemorySpec) error {
	rawSize := strings.TrimSpace(spec.Size)
	if spec.Options != nil {
		return errors.New("memory stress no longer accepts options. Use size, workers and time directly")
	}
	if rawSize == "" {
		return errors.New("size is required")
	}

	workers := 1
	if spec.Workers != nil {
		workers = *spec.Workers
	}
	if workers <= 0 {
		return errors.New("workers must be positive")
	}
	size, err := humanize.ParseBytes(rawSize)
	if err != nil || strings.ContainsFunc(rawSize, unicode.IsSpace) {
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

func validateNetworkTargets(device, addresses, hostname string) error {
	if strings.TrimSpace(device) == "" {
		return errors.New("device is required")
	}
	if hostname != "" && strings.TrimSpace(hostname) == "" {
		return errors.New("hostname must not be blank")
	}
	if addresses == "" {
		return nil
	}
	for address := range strings.SplitSeq(strings.TrimSpace(addresses), ",") {
		if net.ParseIP(address) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(address); err != nil {
			return errors.New("ip-address must contain comma-separated IP addresses or CIDRs")
		}
	}
	return nil
}

func validateNetworkProtocol(raw, flags string, portFilters ...string) error {
	protocol := strings.TrimSpace(raw)
	if flags != "" {
		if strings.TrimSpace(flags) == "" {
			return errors.New("accept-tcp-flags must not be blank")
		}
		if protocol != "tcp" {
			return errors.New("protocol should be 'tcp' when set accept-tcp-flags")
		}
	} else if raw != "" && !slices.Contains([]string{"tcp", "udp", "icmp", "all"}, protocol) {
		return errors.New("ip-protocol must be tcp, udp, icmp or all")
	}
	for _, ports := range portFilters {
		if ports == "" {
			continue
		}
		if protocol != "tcp" && protocol != "udp" {
			return errors.New("source-port and egress-port require ip-protocol tcp or udp")
		}
		for item := range strings.SplitSeq(strings.TrimSpace(ports), ",") {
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

	if err := validateNetworkTargets(spec.Device, spec.IPAddress, spec.Hostname); err != nil {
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
	if err := validateNetworkTargets(spec.Device, spec.IPAddress, spec.Hostname); err != nil {
		return err
	}
	if spec.IPAddress == "" && spec.Hostname == "" {
		return errors.New("one of ip-address and hostname is required")
	}

	if !slices.Contains([]string{"to", "from", "both"}, strings.TrimSpace(spec.Direction)) {
		return errors.New("direction must be 'to', 'from' or 'both'")
	}

	return validateNetworkProtocol(spec.IPProtocol, spec.AcceptTCPFlags)
}

// chaosd converts these byte rates to uint64 using powers of 1024.
func validBandwidthRate(rate string) bool {
	lower := strings.ToLower(rate)
	for _, unit := range []struct {
		suffix string
		shift  uint
	}{{"tbps", 40}, {"gbps", 30}, {"mbps", 20}, {"kbps", 10}, {"bps", 0}} {
		if value, ok := strings.CutSuffix(lower, unit.suffix); ok && len(rate)-len(value) == len(unit.suffix) {
			n, err := strconv.ParseUint(value, 10, 64)
			return err == nil && n > 0 && n <= math.MaxUint64>>unit.shift
		}
	}
	return false
}

func validateNetworkBandwidthAction(spec *NetworkBandwidthSpec) error {
	if err := validateNetworkTargets(spec.Device, spec.IPAddress, spec.Hostname); err != nil {
		return err
	}
	if spec.Limit == 0 || spec.Buffer == 0 {
		return errors.New("limit and buffer are required")
	}
	if spec.Rate != "" && !validBandwidthRate(strings.TrimSpace(spec.Rate)) {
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
	domain := strings.TrimSpace(spec.DNSDomainName)
	if (spec.DNSDomainName == "") != (spec.DNSIp == "") {
		return errors.New("dns-domain-name and dns-ip must be set together")
	}
	if spec.DNSServer == "" && spec.DNSIp == "" {
		return errors.New("specify dns-server or both dns-domain-name and dns-ip")
	}
	if spec.DNSServer != "" && net.ParseIP(strings.TrimSpace(spec.DNSServer)) == nil {
		return errors.New("dns-server must be a single IP address")
	}
	if spec.DNSIp != "" && net.ParseIP(strings.TrimSpace(spec.DNSIp)) == nil {
		return errors.New("dns-ip must be a single IP address")
	}
	if spec.DNSDomainName != "" && (domain == "" || strings.ContainsFunc(domain, func(r rune) bool {
		return r == '#' || r == ',' || unicode.IsSpace(r) || unicode.IsControl(r)
	})) {
		return errors.New("dns-domain-name must be a single hostname")
	}

	return nil
}

// Both network-down and network-flood accept Go durations and bare seconds.
func parseNetworkDuration(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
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
	if net.ParseIP(strings.TrimSpace(spec.IPAddress)) == nil {
		return errors.New("ip-address must be a single IP address")
	}

	if port, err := strconv.ParseUint(strings.TrimSpace(spec.Port), 10, 16); err != nil || port == 0 {
		return errors.New("port must be between 1 and 65535")
	}

	// Leave the units and the numeric value of the deviation to iperf.
	mean, deviation, _ := strings.Cut(spec.Rate, ",")
	number := strings.TrimRightFunc(strings.TrimSpace(mean), func(r rune) bool {
		return ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z')
	})
	rate, err := strconv.ParseFloat(number, 64)
	if err != nil || rate <= 0 || strings.Contains(number, "_") ||
		strings.ContainsFunc(strings.TrimSpace(deviation), unicode.IsSpace) {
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
	if strings.TrimSpace(spec.Device) == "" {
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

	if strings.TrimSpace(spec.Class) == "" {
		return errors.New("class is required")
	}

	if strings.TrimSpace(spec.Method) == "" {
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
	if err := validateJVMMethodTarget(spec.Pid, &spec.JVMClassMethodSpec); err != nil {
		return err
	}

	if len(spec.ReturnValue) == 0 {
		return errors.New("value is required")
	}

	return nil
}

func validateJVMStressAction(spec *JVMStressSpec) error {
	if err := CheckPid(spec.Pid); err != nil {
		return err
	}

	if spec.CPUCount < 0 {
		return errors.New("cpu-count cannot be negative")
	}
	if spec.MemoryType != "" && !slices.Contains([]string{"heap", "stack"}, strings.TrimSpace(spec.MemoryType)) {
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

	if !slices.Contains([]string{"5", "8"}, strings.TrimSpace(spec.MySQLConnectorVersion)) {
		return errors.New("mysqlConnectorVersion must be 5 or 8")
	}
	if spec.SQLType != "" && strings.TrimSpace(spec.SQLType) == "" {
		return errors.New("sqlType must not be blank")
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
	timeOffset := strings.TrimSpace(spec.TimeOffset)
	if err := CheckPid(spec.Pid); err != nil {
		return err
	}

	if timeOffset == "" {
		return errors.New("time-offset is required")
	}
	if _, err := time.ParseDuration(timeOffset); err != nil {
		return errors.New("time-offset must be a duration")
	}
	if spec.ClockIdsSlice != nil {
		for id := range strings.SplitSeq(strings.TrimSpace(*spec.ClockIdsSlice), ",") {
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
	if p == "" {
		return allowZero
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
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
	s = strings.TrimSpace(s)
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

func (in *NetworkBandwidthSpec) Validate(_ any, path *field.Path) field.ErrorList {
	if in.Rate == "" {
		return field.ErrorList{field.Invalid(path.Child("rate"), in.Rate, "rate is required")}
	}
	return nil
}

var ValidOptions = map[string]bool{"XX": true, "NX": true, "GT": true, "LT": true}

func validateRedisCommonAction(spec *RedisCommonSpec) error {
	if strings.TrimSpace(spec.Addr) == "" {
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
	if spec.Option != "" && !ValidOptions[strings.TrimSpace(spec.Option)] {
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
		size := strings.TrimSpace(*spec.Size)
		if size == "0" {
			return nil
		}
		suffix := strings.TrimLeft(size, "0123456789")
		digits := strings.TrimSuffix(size, suffix)
		unit, ok := redisSizeUnits[strings.ToLower(suffix)]
		n, err := strconv.ParseUint(digits, 10, 64)
		// Redis memtoull accepts up to 127 digits and units of at most two ASCII bytes.
		if len(digits) > 127 || len(suffix) > 2 || !ok || err != nil || n == 0 || n > math.MaxUint64/unit {
			return errors.New("cacheSize must be a positive Redis size such as 100mb, or 0 to remove the limit")
		}
		return nil
	}
	// Redis scales the original limit and therefore allows percentages above 100.
	number, ok := strings.CutSuffix(strings.TrimSpace(*spec.Percent), "%")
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
	if strings.TrimSpace(spec.Host) == "" {
		return errors.New("host is required")
	}

	if spec.Port == 0 {
		return errors.New("port is required")
	}
	if strings.TrimSpace(spec.Topic) == "" {
		return errors.New("topic is required")
	}
	if spec.AuthMechanism == "" && spec.Username != "" {
		return errors.New("authMechanism is required when username is set")
	}
	mechanisms := []string{"sasl/plain", "sasl/scram-sha-256", "sasl/scram-sha-512"}
	if spec.AuthMechanism != "" && !slices.Contains(mechanisms, strings.TrimSpace(spec.AuthMechanism)) {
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
	if !slices.Contains([]string{"Request", "Response"}, strings.TrimSpace(spec.Target)) {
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
	if spec.Method != nil && strings.TrimSpace(*spec.Method) == "" {
		return errors.New("method must not be blank")
	}
	if spec.Code != nil {
		if code, err := strconv.Atoi(strings.TrimSpace(*spec.Code)); err != nil || code < 100 || code > 599 {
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
