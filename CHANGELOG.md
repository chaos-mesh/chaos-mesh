# Chaos Mesh Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

For more information and how-to, see [RFC: Keep A Changelog](https://github.com/chaos-mesh/rfcs/blob/main/text/2022-01-17-keep-a-changelog.md).

## [Unreleased]

### Added

- Nothing

### Changed

- Return per-kind `spec` immutability errors on admission updates and remove `v1alpha1.ErrCanNotUpdateChaos`. [#5431](https://github.com/chaos-mesh/chaos-mesh/pull/5431)
- Make Workflow specs immutable and remove the Dashboard `PUT /workflows/{uid}` endpoint. Create a new Workflow or update the Schedule for future runs. [#5430](https://github.com/chaos-mesh/chaos-mesh/pull/5430)
- Apply and recover TimeChaos `clock_gettime` and `gettimeofday` patches atomically in a single `ptrace` pause. [#5428](https://github.com/chaos-mesh/chaos-mesh/pull/5428)

### Deprecated

- Nothing

### Removed

- Remove partial controller, webhook, and CRD enablement. Install all CRDs in `helm/chaos-mesh/crds/` before upgrading. [#5108](https://github.com/chaos-mesh/chaos-mesh/pull/5108)

### Fixed

- Remove unused RemoteCluster webhook rules from Helm templates and allow RemoteCluster spec updates. [#5429](https://github.com/chaos-mesh/chaos-mesh/pull/5429)
- Allow HTTPChaos to start during container restarts when CRI-O pins the Pod network namespace. [#5404](https://github.com/chaos-mesh/chaos-mesh/pull/5404)
- Allow NetworkChaos to be paused or deleted when injection fails or stalls. [#5403](https://github.com/chaos-mesh/chaos-mesh/pull/5403)
- Roll back TimeChaos `clock_gettime` patches when `gettimeofday` injection fails. [#5350](https://github.com/chaos-mesh/chaos-mesh/pull/5350)

### Security

- Nothing

## [2.9.0-beta.1]

### Added

- Apply action-specific constraints, presets and multiline inputs to Dashboard workflow forms. [#5388](https://github.com/chaos-mesh/chaos-mesh/pull/5388)
- Validate generated Workflow experiment fields against Kubernetes constraints in the Dashboard. [#5387](https://github.com/chaos-mesh/chaos-mesh/pull/5387)
- Reuse daemon mTLS Secrets on Helm upgrades, support external Secrets and reload renewed certificates automatically. The first upgrade may restart `chaos-daemon`. [#5336](https://github.com/chaos-mesh/chaos-mesh/pull/5336)
- Block Helm upgrades during active experiments, workflows, pending recoveries or enabled schedules. Emergency overrides apply per revision. [#5334](https://github.com/chaos-mesh/chaos-mesh/pull/5334)
- Make the IOChaos startup timeout configurable via `chaosDaemon.todaStartupTimeout` and raise its default from 2s to 10s. [#5327](https://github.com/chaos-mesh/chaos-mesh/pull/5327)
- Add `containerfs` to restrict filesystem access to the target container's root. [#5322](https://github.com/chaos-mesh/chaos-mesh/pull/5322)
- Evaluate HTTP StatusCheck CEL expressions against JSON response bodies. [#5283](https://github.com/chaos-mesh/chaos-mesh/pull/5283)
- Support `serviceAccountName`, `nodeSelector` and `tolerations` for Workflow Task pods. [#5162](https://github.com/chaos-mesh/chaos-mesh/pull/5162), [#4790](https://github.com/chaos-mesh/chaos-mesh/pull/4790)
- Support Gateway API HTTPRoute for the Dashboard in Helm. [#5158](https://github.com/chaos-mesh/chaos-mesh/pull/5158)
- Support Prometheus Operator ServiceMonitor in Helm. [#5076](https://github.com/chaos-mesh/chaos-mesh/pull/5076)
- Support fail-fast NetworkChaos partitions using TCP resets and platform defaults for other traffic. [#5068](https://github.com/chaos-mesh/chaos-mesh/pull/5068)
- Support IPv6 and dual-stack NetworkChaos. Update CRDs first, then finish rolling out `chaos-daemon` before upgrading `chaos-controller-manager`. [#4966](https://github.com/chaos-mesh/chaos-mesh/pull/4966)
- Expand unit tests for cgroup parsing, network emulation and daemon graphs. [#4926](https://github.com/chaos-mesh/chaos-mesh/pull/4926), [#4915](https://github.com/chaos-mesh/chaos-mesh/pull/4915), [#4906](https://github.com/chaos-mesh/chaos-mesh/pull/4906)
- Toggle between absolute and relative event times in the Dashboard. [#4816](https://github.com/chaos-mesh/chaos-mesh/pull/4816)
- Add customizable resource profiles for `chaos-daemon`. [#4806](https://github.com/chaos-mesh/chaos-mesh/pull/4806)
- Allow PodChaos `container-kill` to target explicitly named init containers with `restartPolicy: Always`. [#4803](https://github.com/chaos-mesh/chaos-mesh/pull/4803)
- Resolve exact domain names to IPv4 or IPv6 addresses with DNSChaos `static`. [#4674](https://github.com/chaos-mesh/chaos-mesh/pull/4674)
- Support OIDC authentication in the Dashboard. [#4427](https://github.com/chaos-mesh/chaos-mesh/pull/4427)

### Changed

- Upgrade to [chaos-tproxy v0.7.0](https://github.com/chaos-mesh/chaos-tproxy/releases/tag/v0.7.0) for native nftables HTTP interception, recovery fixes and improved HTTP handling. [#5394](https://github.com/chaos-mesh/chaos-mesh/pull/5394), [#5242](https://github.com/chaos-mesh/chaos-mesh/pull/5242), [#5170](https://github.com/chaos-mesh/chaos-mesh/pull/5170), [#5113](https://github.com/chaos-mesh/chaos-mesh/pull/5113)
- Upgrade the Go toolchain to 1.27.5. [#5375](https://github.com/chaos-mesh/chaos-mesh/pull/5375), [#5145](https://github.com/chaos-mesh/chaos-mesh/pull/5145), [#4867](https://github.com/chaos-mesh/chaos-mesh/pull/4867), [#4802](https://github.com/chaos-mesh/chaos-mesh/pull/4802)
- Group [examples](https://github.com/chaos-mesh/chaos-mesh/tree/master/examples) by resource kind. Update scripts that use the old paths. [#5372](https://github.com/chaos-mesh/chaos-mesh/pull/5372)
- Align PhysicalMachineChaos with [chaosd v1.7.1](https://github.com/chaos-mesh/chaosd/releases/tag/v1.7.1). Recover incompatible experiments and update CRDs before upgrading. [#5362](https://github.com/chaos-mesh/chaos-mesh/pull/5362), [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- Default Schedule concurrency to `Forbid` and require positive `startingDeadlineSeconds` when specified. [#5360](https://github.com/chaos-mesh/chaos-mesh/pull/5360), [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- Replace PhysicalMachineChaos `stress-mem.options` with a fixed total `size` and optional `workers` and `time`. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- PhysicalMachineChaos requires positive `spec.duration` (if set) and `network-down` durations. `network-flood` requires at least 10ms and positive rates. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- PhysicalMachineChaos Redis `cacheSize` accepts positive sizes or `0` to remove the limit. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- Omit `uid` from PhysicalMachineChaos Schedule and Workflow templates so each run gets a new UUID. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- Validate nested Schedule and Workflow templates on submission. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- The API requires a positive duration for any supplied Workflow template `deadline`. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- PhysicalMachineChaos Go clients must use pointers for affected optional fields and `PMJVMCommonSpec` for JVM actions. [#5355](https://github.com/chaos-mesh/chaos-mesh/pull/5355)
- Require PhysicalMachineChaos `stress-cpu.load` to be between 1 and 100. [#5339](https://github.com/chaos-mesh/chaos-mesh/pull/5339)
- Upgrade to [Toda v0.5.1](https://github.com/chaos-mesh/toda/releases/tag/v0.5.1) for ARM64 IOChaos, ioctl support and fixes for file operations, symlinks and cleanup. [#5328](https://github.com/chaos-mesh/chaos-mesh/pull/5328), [#5311](https://github.com/chaos-mesh/chaos-mesh/pull/5311), [#5304](https://github.com/chaos-mesh/chaos-mesh/pull/5304), [#5138](https://github.com/chaos-mesh/chaos-mesh/pull/5138), [#5128](https://github.com/chaos-mesh/chaos-mesh/pull/5128)
- Expand CRD validation for experiment parameters, including those in Schedules and Workflows. [#5268](https://github.com/chaos-mesh/chaos-mesh/pull/5268), [#5267](https://github.com/chaos-mesh/chaos-mesh/pull/5267), [#5245](https://github.com/chaos-mesh/chaos-mesh/pull/5245)
- Avoid unnecessary Pod restarts when cert-manager manages certificates. [#5246](https://github.com/chaos-mesh/chaos-mesh/pull/5246)
- Support multi-value filters and time sorting for Dashboard events. Use `GET /events/page` for pagination. [#5229](https://github.com/chaos-mesh/chaos-mesh/pull/5229), [#5222](https://github.com/chaos-mesh/chaos-mesh/pull/5222)
- Helm now pulls from `cr.chaos-mesh.dev` by default. Set `images.registry=ghcr.io` to keep using GHCR. [#5226](https://github.com/chaos-mesh/chaos-mesh/pull/5226)
- Drop the redundant `SYS_PTRACE` capability from privileged daemon Helm manifests. [#5215](https://github.com/chaos-mesh/chaos-mesh/pull/5215)
- Adopt Gherkin for PodChaos, NetworkChaos and JVM end-to-end tests. [#5348](https://github.com/chaos-mesh/chaos-mesh/pull/5348), [#5197](https://github.com/chaos-mesh/chaos-mesh/pull/5197), [#5059](https://github.com/chaos-mesh/chaos-mesh/pull/5059), [#5055](https://github.com/chaos-mesh/chaos-mesh/pull/5055), [#5054](https://github.com/chaos-mesh/chaos-mesh/pull/5054), [#5028](https://github.com/chaos-mesh/chaos-mesh/pull/5028), [#5013](https://github.com/chaos-mesh/chaos-mesh/pull/5013)
- Upgrade the containerd Go client to v2.3.7. [#5167](https://github.com/chaos-mesh/chaos-mesh/pull/5167)
- Switch to the Moby SDK. Automatic API negotiation requires Docker Engine 19.03 or later. [#5165](https://github.com/chaos-mesh/chaos-mesh/pull/5165)
- Upgrade Helm tooling and the Go SDK to v4.3.1. [#5156](https://github.com/chaos-mesh/chaos-mesh/pull/5156)
- Upgrade to [chaos-coredns v0.3.0](https://github.com/chaos-mesh/k8s_dns_chaos/releases/tag/v0.3.0) and run `dns_chaos` alongside `kubernetes`. [#5144](https://github.com/chaos-mesh/chaos-mesh/pull/5144), [#4808](https://github.com/chaos-mesh/chaos-mesh/pull/4808)
- Upgrade byteman-helper to v4.0.27-0.12 for Java 25 support. [#5098](https://github.com/chaos-mesh/chaos-mesh/pull/5098)
- Switch the `chaos-dashboard` and `chaos-dlv` base images from Debian to Alpine. [#5027](https://github.com/chaos-mesh/chaos-mesh/pull/5027)
- Update Kubernetes versions for end-to-end tests and simplify test logging and polling. [#5026](https://github.com/chaos-mesh/chaos-mesh/pull/5026), [#4910](https://github.com/chaos-mesh/chaos-mesh/pull/4910), [#4872](https://github.com/chaos-mesh/chaos-mesh/pull/4872)
- Batch Dashboard Workflow event queries. [#5012](https://github.com/chaos-mesh/chaos-mesh/pull/5012)
- Use GitHub-hosted ARM64 runners and share CI build steps. [#5000](https://github.com/chaos-mesh/chaos-mesh/pull/5000), [#4794](https://github.com/chaos-mesh/chaos-mesh/pull/4794)
- Auto-detect the host iptables backend and clean up stale rules. Finish active NetworkChaos experiments before upgrading. [#4959](https://github.com/chaos-mesh/chaos-mesh/pull/4959)
- Override iptables detection via `--iptables-mode` or `chaosDaemon.iptablesMode` (`auto`, `legacy`, `nft`). [#4959](https://github.com/chaos-mesh/chaos-mesh/pull/4959)
- Update the RBAC generator's `kubectl` command for creating tokens. [#4864](https://github.com/chaos-mesh/chaos-mesh/pull/4864)
- Replace go-ethereum JSON-RPC with creachadair/jrpc2. [#4859](https://github.com/chaos-mesh/chaos-mesh/pull/4859)
- Use `pkg/errors` consistently. [#4845](https://github.com/chaos-mesh/chaos-mesh/pull/4845)
- Add OSV-Scanner to CI. [#4807](https://github.com/chaos-mesh/chaos-mesh/pull/4807)
- Remove CGO dependencies from `chaos-dashboard` and `chaos-daemon-helper`. [#4801](https://github.com/chaos-mesh/chaos-mesh/pull/4801), [#4800](https://github.com/chaos-mesh/chaos-mesh/pull/4800)
- Add coding agent guides and a Claude Code workflow. [#4797](https://github.com/chaos-mesh/chaos-mesh/pull/4797)
- Make controller client-go QPS and burst limits configurable. [#4779](https://github.com/chaos-mesh/chaos-mesh/pull/4779)
- The Dashboard now defaults to `/data/chaos-dashboard.sqlite` with GORM v2. Set `dashboard.env.DATABASE_DATASOURCE=/data/core.sqlite` to reuse the previous database. [#4630](https://github.com/chaos-mesh/chaos-mesh/pull/4630)

### Deprecated

- Deprecate the Go method `Stressors.Normalize()`. [#5310](https://github.com/chaos-mesh/chaos-mesh/pull/5310)

### Removed

- Remove the legacy demo and its deployment script. The RemoteCluster example now uses nginx. [#5372](https://github.com/chaos-mesh/chaos-mesh/pull/5372)
- Remove Dashboard StatusCheck template helpers from `api/v1alpha1`. The ConfigMap format is unchanged. [#5309](https://github.com/chaos-mesh/chaos-mesh/pull/5309)
- Remove unused `source_port` and `egress_port` fields from the daemon's `Tc` protobuf message. [#5056](https://github.com/chaos-mesh/chaos-mesh/pull/5056)
- Remove the unused `CopyTaskMap` function. [#4983](https://github.com/chaos-mesh/chaos-mesh/pull/4983)
- Remove `install.sh`, superseding its version check fix. [#4853](https://github.com/chaos-mesh/chaos-mesh/pull/4853), [#4796](https://github.com/chaos-mesh/chaos-mesh/pull/4796)

### Fixed

- Prevent NetworkChaos partitions from blocking traffic between target Pods and external targets. [#5398](https://github.com/chaos-mesh/chaos-mesh/pull/5398)
- Allow IOChaos and HTTPChaos experiments to be paused or deleted when injection fails or stalls. [#5396](https://github.com/chaos-mesh/chaos-mesh/pull/5396), [#5394](https://github.com/chaos-mesh/chaos-mesh/pull/5394)
- Prevent stopped or missing containers from blocking chaos experiment recovery. [#5395](https://github.com/chaos-mesh/chaos-mesh/pull/5395)
- Keep HTTPChaos active across container restarts, and handle deleted or replaced Pods without leaking proxies or getting stuck. [#5392](https://github.com/chaos-mesh/chaos-mesh/pull/5392)
- Record the real error instead of a literal string in the finalizer update failure event. [#5390](https://github.com/chaos-mesh/chaos-mesh/pull/5390)
- Preserve explicit zero and false values in Dashboard experiments, schedules and workflows. [#5387](https://github.com/chaos-mesh/chaos-mesh/pull/5387)
- Recover HTTPChaos after its TLS Secret is deleted and clear TLS settings left on Pods. [#5386](https://github.com/chaos-mesh/chaos-mesh/pull/5386)
- Stop StatusCheck worker goroutines when `chaos-controller-manager` loses leadership or shuts down. [#5382](https://github.com/chaos-mesh/chaos-mesh/pull/5382)
- Reject invalid HTTPChaos patch body, header and query configurations during admission. [#5381](https://github.com/chaos-mesh/chaos-mesh/pull/5381)
- Match annotation selectors directly without rejecting valid non-label annotation values. [#5380](https://github.com/chaos-mesh/chaos-mesh/pull/5380)
- Reject Workflow Task templates without a container and prevent controller panics. [#5379](https://github.com/chaos-mesh/chaos-mesh/pull/5379)
- Fix the JVMChaos return value and missing RemoteCluster chart version in the examples. [#5372](https://github.com/chaos-mesh/chaos-mesh/pull/5372)
- Count HTTP StatusCheck response body read failures as failed checks instead of discarding them. [#5366](https://github.com/chaos-mesh/chaos-mesh/pull/5366)
- Restore raw StressChaos arguments with Dashboard support. Check Schedules and Workflows before upgrading because nonblank `stressngStressors` override `stressors`. [#5364](https://github.com/chaos-mesh/chaos-mesh/pull/5364)
- Allow finalizer removal on immutable experiments that no longer pass creation checks. [#5360](https://github.com/chaos-mesh/chaos-mesh/pull/5360)
- Trim structured PhysicalMachineChaos inputs and send only the selected action's settings to chaosd. [#5360](https://github.com/chaos-mesh/chaos-mesh/pull/5360), [#5359](https://github.com/chaos-mesh/chaos-mesh/pull/5359)
- Allow empty `jvm-return` values and bidirectional network partitions (`direction: both`) in PhysicalMachineChaos. [#5360](https://github.com/chaos-mesh/chaos-mesh/pull/5360), [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- Preserve `flushConfig: false` and large integers such as `kafka-fill.maxBytes` in PhysicalMachineChaos. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356), [#5355](https://github.com/chaos-mesh/chaos-mesh/pull/5355), [#5354](https://github.com/chaos-mesh/chaos-mesh/pull/5354)
- Drop the original UID when copying PhysicalMachineChaos experiments in the Dashboard. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- The Dashboard requires a Workflow node deadline for scheduled PodChaos `pod-kill` and `container-kill` actions. [#5356](https://github.com/chaos-mesh/chaos-mesh/pull/5356)
- Forward `jvm-mysql` settings `mysqlConnectorVersion` and `sqlType` to chaosd. [#5354](https://github.com/chaos-mesh/chaos-mesh/pull/5354)
- Preserve selectors, JVM return values, network source ports and Workflow settings in Dashboard forms. [#5354](https://github.com/chaos-mesh/chaos-mesh/pull/5354)
- Enforce resource and namespace permissions in the Dashboard. Direct experiment links still work with `get` alone. [#5347](https://github.com/chaos-mesh/chaos-mesh/pull/5347), [#5345](https://github.com/chaos-mesh/chaos-mesh/pull/5345), [#5344](https://github.com/chaos-mesh/chaos-mesh/pull/5344)
- Reject Workflow StatusCheck templates with missing or invalid `statusCheck` specs on admission. [#5342](https://github.com/chaos-mesh/chaos-mesh/pull/5342)
- Shut down the Controller Manager and Dashboard gracefully on a single termination signal. [#5340](https://github.com/chaos-mesh/chaos-mesh/pull/5340)
- Report Dashboard listener failures at startup and record API request durations. [#5340](https://github.com/chaos-mesh/chaos-mesh/pull/5340)
- Respect namespace permissions for Dashboard archives. Deleting archives preserves unarchived experiments and their events. [#5338](https://github.com/chaos-mesh/chaos-mesh/pull/5338)
- Fix controller startup with `clusterScoped=false`. [#5333](https://github.com/chaos-mesh/chaos-mesh/pull/5333)
- Allow RemoteCluster kubeconfig Secrets in the installation or target namespace. [#5333](https://github.com/chaos-mesh/chaos-mesh/pull/5333)
- Require `spec` in HTTPChaos, IOChaos and JVMChaos CRDs. [#5331](https://github.com/chaos-mesh/chaos-mesh/pull/5331)
- Fix DNSChaos and JVMChaos injection in containers without a shell. [#5330](https://github.com/chaos-mesh/chaos-mesh/pull/5330), [#4986](https://github.com/chaos-mesh/chaos-mesh/pull/4986)
- Stop Serial and Parallel nodes from advancing after a child or parent Workflow aborts. [#5321](https://github.com/chaos-mesh/chaos-mesh/pull/5321)
- Retry failed experiment creation in Workflow nodes. [#5319](https://github.com/chaos-mesh/chaos-mesh/pull/5319)
- Fix StatusCheck completion when success or failure thresholds exceed `recordsHistoryLimit`. [#5307](https://github.com/chaos-mesh/chaos-mesh/pull/5307)
- Isolate IOChaos rules across containers and mounts within a Pod. Upgrade CRDs, then `chaos-daemon`, then `chaos-controller-manager`. Pause and resume experiments that falsely reported injection. [#5303](https://github.com/chaos-mesh/chaos-mesh/pull/5303)
- Preserve IOChaos `percent: 0` and reject empty `volumePath`. Go clients must use `*int` for `IOChaosSpec.Percent` (`nil` selects the default). [#5302](https://github.com/chaos-mesh/chaos-mesh/pull/5302)
- Apply IOChaos `attrOverride` changes to file timestamps. [#5299](https://github.com/chaos-mesh/chaos-mesh/pull/5299)
- Resume Schedules at the next tick after `concurrencyPolicy: Forbid` skips a run. [#5295](https://github.com/chaos-mesh/chaos-mesh/pull/5295)
- Prevent long commands from obscuring the Dashboard token generator's Copy button. [#5279](https://github.com/chaos-mesh/chaos-mesh/pull/5279)
- Fix Dashboard pause and resume errors during concurrent updates. [#5272](https://github.com/chaos-mesh/chaos-mesh/pull/5272)
- Preserve Schedule runs after failed writes and report missing experiment specs. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Retry Schedule creation and retain AzureChaos and BlockChaos settings in Workflow templates. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Preserve parallel and conditional Workflow branches on retry and wait for stale children to terminate. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Scope Workflow cleanup and StatusChecks to their namespace. Report StatusCheck creation errors and let failed checks abort Workflows. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Keep records linked to their original experiment UIDs and honor reduced or zero event limits. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Preserve recovery status on invalid NetworkChaos partition, HTTPChaos or IOChaos target IDs and failed DNSChaos Pod lookups. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Finish HTTPChaos recovery for stopped Pods without child configuration. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Handle missing Azure Secret names and VMs without data disks. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Reject malformed GCPChaos recovery records before contacting GCP. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Prevent JVMChaos from reporting injection when rule generation fails. [#5265](https://github.com/chaos-mesh/chaos-mesh/pull/5265)
- Keep Dashboard archives separate from newer resources with the same name. [#5264](https://github.com/chaos-mesh/chaos-mesh/pull/5264)
- Handle stale serial nodes in Dashboard Workflow diagrams. [#5264](https://github.com/chaos-mesh/chaos-mesh/pull/5264)
- Retry forced deletion after concurrent updates without losing unrelated annotations. [#5264](https://github.com/chaos-mesh/chaos-mesh/pull/5264)
- Clean up downloaded Helm charts and omit chart values from release errors. [#5264](https://github.com/chaos-mesh/chaos-mesh/pull/5264)
- Prevent overlapping HTTPChaos proxy requests from interfering with response reads. [#5263](https://github.com/chaos-mesh/chaos-mesh/pull/5263)
- Preserve spaces in Linux process mapping paths and reject malformed address ranges. [#5263](https://github.com/chaos-mesh/chaos-mesh/pull/5263)
- Allow TimeChaos retries across overlapping experiments and containers in the same Pod. [#5263](https://github.com/chaos-mesh/chaos-mesh/pull/5263)
- Clean up partially started StressChaos workers after injection failures. [#5263](https://github.com/chaos-mesh/chaos-mesh/pull/5263)
- Reject BlockChaos requests missing the delay specification. [#5263](https://github.com/chaos-mesh/chaos-mesh/pull/5263)
- Retry StressChaos recovery when the daemon cannot cancel a stressor. [#5258](https://github.com/chaos-mesh/chaos-mesh/pull/5258)
- Report HTTP errors from Helm chart repositories. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Set Pod ownership on PodIOChaos resources even when Pod type metadata is missing. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Reject Workflow chaos templates without experiment specs. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Look up Workflow Task Pods only in the WorkflowNode's namespace. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Reject invalid network interface data and stop installing traffic rules if cleanup fails. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Clean up temporary Byteman files after installing or removing JVMChaos rules. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Restrict Schedule reconciliation to its namespace, retry failed reads and ignore missing Schedules. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256), [#5243](https://github.com/chaos-mesh/chaos-mesh/pull/5243)
- Prevent duplicate NetworkChaos partition rules on target-only Pods during retries. [#5256](https://github.com/chaos-mesh/chaos-mesh/pull/5256)
- Require positive StressChaos memory sizes without spaces. Percentages must be whole numbers up to 100%. [#5251](https://github.com/chaos-mesh/chaos-mesh/pull/5251)
- Upgrade to [memStress v0.4.0](https://github.com/chaos-mesh/memStress/releases/tag/v0.4.0) for sub-millisecond memory ramps and concurrent worker startup. [#5249](https://github.com/chaos-mesh/chaos-mesh/pull/5249)
- Support `time` for StressChaos memory stressors. [#5247](https://github.com/chaos-mesh/chaos-mesh/pull/5247)
- PhysicalMachineChaos disk-fill uses `dd` by default and `fallocate` only with `fill-by-fallocate: true`. [#5205](https://github.com/chaos-mesh/chaos-mesh/pull/5205)
- Accept executable directories in Redis Sentinel `redisPath`. Remove boolean values before upgrading. [#5204](https://github.com/chaos-mesh/chaos-mesh/pull/5204)
- Honor PhysicalMachineChaos Kafka authentication, fill and broker settings and keep credentials out of logs. [#5203](https://github.com/chaos-mesh/chaos-mesh/pull/5203)
- Reject malformed headers and missing URLs in Dashboard HTTP tasks without crashing. [#5200](https://github.com/chaos-mesh/chaos-mesh/pull/5200)
- Fix TimeChaos crashes on ARM64 and preserve injection errors. [#5179](https://github.com/chaos-mesh/chaos-mesh/pull/5179)
- Fix JVMChaos preparation in containers using Rust coreutils. [#5161](https://github.com/chaos-mesh/chaos-mesh/pull/5161)
- Correct `RemoteCluster` readiness after setup, reconciliation failures and deletion. [#5157](https://github.com/chaos-mesh/chaos-mesh/pull/5157)
- Skip Succeeded and Failed Pods when `podPhaseSelectors` is unset. [#5150](https://github.com/chaos-mesh/chaos-mesh/pull/5150)
- Preserve `spec.uid` when importing PhysicalMachineChaos YAML in the Dashboard. [#5149](https://github.com/chaos-mesh/chaos-mesh/pull/5149)
- Reject PhysicalMachineChaos injection without `spec.uid` and flag possible webhook misconfiguration. [#5148](https://github.com/chaos-mesh/chaos-mesh/pull/5148)
- Send physical machine process signals without recovery only once to prevent blocked deletion. [#5143](https://github.com/chaos-mesh/chaos-mesh/pull/5143)
- Support PhysicalMachineChaos HTTP actions in experiments, Schedules and Workflows. [#5142](https://github.com/chaos-mesh/chaos-mesh/pull/5142)
- Accept Redis expiration options and percentage-only cache limits in PhysicalMachineChaos. [#5141](https://github.com/chaos-mesh/chaos-mesh/pull/5141)
- Isolate remote cluster outages and retry forwarding and deletion after recovery. [#5134](https://github.com/chaos-mesh/chaos-mesh/pull/5134)
- Restore all enabled remote controllers after restarts and reconnect when kubeconfigs change. [#5132](https://github.com/chaos-mesh/chaos-mesh/pull/5132)
- Respect experiment ownership during multi-cluster status updates and deletion. [#5131](https://github.com/chaos-mesh/chaos-mesh/pull/5131)
- Preserve Dashboard authentication Secret references and support additional environment sources. [#5125](https://github.com/chaos-mesh/chaos-mesh/pull/5125)
- Fix HTTPChaos TLS Secret handling and proxy retries. Keep TLS contents out of daemon logs. [#5114](https://github.com/chaos-mesh/chaos-mesh/pull/5114)
- Clean up background processes after startup or metadata lookup failures. [#5110](https://github.com/chaos-mesh/chaos-mesh/pull/5110)
- Prevent Workflow deletion from stalling when controllers recreate child resources. [#5101](https://github.com/chaos-mesh/chaos-mesh/pull/5101)
- Cancel PhysicalMachineChaos requests to chaosd when reconciliation stops. [#5095](https://github.com/chaos-mesh/chaos-mesh/pull/5095)
- Prevent the authorization webhook from blocking foreground cascading deletion. [#5082](https://github.com/chaos-mesh/chaos-mesh/pull/5082)
- Prevent the Total Experiments Status chart from shrinking during Dashboard navigation. [#5077](https://github.com/chaos-mesh/chaos-mesh/pull/5077)
- Use durations for netem delay and jitter. [#5074](https://github.com/chaos-mesh/chaos-mesh/pull/5074)
- Stabilize StatusCheck tests on slower runners. [#5072](https://github.com/chaos-mesh/chaos-mesh/pull/5072)
- Fix HTTPChaos injection after target container restarts. [#5058](https://github.com/chaos-mesh/chaos-mesh/pull/5058)
- Fix Dashboard token validation and repeated authentication lockouts. [#5046](https://github.com/chaos-mesh/chaos-mesh/pull/5046)
- Prevent controller name collisions when registering multiple RemoteClusters. [#5042](https://github.com/chaos-mesh/chaos-mesh/pull/5042)
- Fix Dashboard crashes when opening Workflow Schedule details. [#5034](https://github.com/chaos-mesh/chaos-mesh/pull/5034)
- Fix serving the Dashboard under a subpath. [#5016](https://github.com/chaos-mesh/chaos-mesh/pull/5016)
- Add missing `omitempty` tags to optional API fields. [#5006](https://github.com/chaos-mesh/chaos-mesh/pull/5006)
- Honor `controllerManager.enabledControllers` for experiment controllers. [#4980](https://github.com/chaos-mesh/chaos-mesh/pull/4980)
- Report cloud target ID encoding errors. Go clients must call `Id()` on the target returned by `Select()`. [#4964](https://github.com/chaos-mesh/chaos-mesh/pull/4964)
- Improve the Dashboard RBAC token generator's copy buttons. [#4941](https://github.com/chaos-mesh/chaos-mesh/pull/4941)
- Prevent StressChaos panics when both stressor fields are empty. [#4936](https://github.com/chaos-mesh/chaos-mesh/pull/4936)
- Collect missing Schedule types in the Dashboard. [#4840](https://github.com/chaos-mesh/chaos-mesh/pull/4840)
- Include `NodeType` in Dashboard Workflow API responses. [#4834](https://github.com/chaos-mesh/chaos-mesh/pull/4834)
- Fix NetworkChaos recovery for containers in `CrashLoopBackOff`. [#4829](https://github.com/chaos-mesh/chaos-mesh/pull/4829)
- Prevent server-side apply conflicts with cert-manager by omitting placeholder `caBundle` values. [#4828](https://github.com/chaos-mesh/chaos-mesh/pull/4828)
- Fix JVMChaos latency injection on JDK 19 and later. [#4821](https://github.com/chaos-mesh/chaos-mesh/pull/4821)
- Fix Helm rendering of extra objects. [#4780](https://github.com/chaos-mesh/chaos-mesh/pull/4780)
- Fix StressChaos injection when inactive cgroup v1 directories exist. [#4407](https://github.com/chaos-mesh/chaos-mesh/pull/4407)

### Security

- Fix cross-namespace and physical machine authorization in security mode. Grant physical machine operators cluster-wide `use` on `chaos-mesh.org/physicalmachinechaos`. [#5320](https://github.com/chaos-mesh/chaos-mesh/pull/5320)
- With custom RBAC, grant the controller cluster-wide `use` on `physicalmachinechaos` and `workflownodes`. [#5320](https://github.com/chaos-mesh/chaos-mesh/pull/5320)
- Allow managers to request physical machine access in the Dashboard token generator. [#5320](https://github.com/chaos-mesh/chaos-mesh/pull/5320)
- Patch critical and high-severity vulnerabilities in container images. [#4996](https://github.com/chaos-mesh/chaos-mesh/pull/4996)
- Update Go and Dashboard dependencies to address security advisories. [#4838](https://github.com/chaos-mesh/chaos-mesh/pull/4838), [#4837](https://github.com/chaos-mesh/chaos-mesh/pull/4837)

## [2.8.0] - 2025-09-30

### Added

- Support for deploying extra Kubernetes objects with the helm chart [#4649](https://github.com/chaos-mesh/chaos-mesh/pull/4649)
- Add labels to `workflow.spec.templates.task` [#4710](https://github.com/chaos-mesh/chaos-mesh/pull/4710)

### Changed

- Upgrade pnpm lockfile version to 9.0 [#4522](https://github.com/chaos-mesh/chaos-mesh/pull/4522)
- Use gauge subsystem in controller/daemon metrics [#4554](https://github.com/chaos-mesh/chaos-mesh/pull/4554)
- Bump kubernetes dependencies to 1.28.12 [#4565](https://github.com/chaos-mesh/chaos-mesh/pull/4565)
- Support for userInfo.Extra in validating webhook [#4559](https://github.com/chaos-mesh/chaos-mesh/pull/4559)
- Bump go to 1.22 [#4578](https://github.com/chaos-mesh/chaos-mesh/pull/4578)
- Upgrade GitHub CI runners to Ubuntu 22.04 [#4516](https://github.com/chaos-mesh/chaos-mesh/pull/4516)
- Upgrade k8s versions in e2e tests [#4648](https://github.com/chaos-mesh/chaos-mesh/pull/4648)
- Update kubernetes dependencies to 1.33.1 and bump go to 1.24 [#4644](https://github.com/chaos-mesh/chaos-mesh/pull/4644)
- Update byteman-helper to v4.0.24 [#4681](https://github.com/chaos-mesh/chaos-mesh/pull/4681)
- Adopt vite and swc in the Dashboard UI [#4688](https://github.com/chaos-mesh/chaos-mesh/pull/4688)
- Add client generated by Client-gen [#4718](https://github.com/chaos-mesh/chaos-mesh/pull/4718)
- Use label templates for rendering chaos-dashboard service [#4708](https://github.com/chaos-mesh/chaos-mesh/pull/4708)
- Update usage about helm-values-schema-json [#4719](https://github.com/chaos-mesh/chaos-mesh/pull/4719)
- Update swag to v1.16.4 [#4725](https://github.com/chaos-mesh/chaos-mesh/pull/4725)
- Update `enableCtrlServer` to `false` by default in the Helm chart [#4702](https://github.com/chaos-mesh/chaos-mesh/pull/4702)
- Upgrade cosign to v2.5.3 [#4736](https://github.com/chaos-mesh/chaos-mesh/pull/4736)
- Upgrade github.com/docker/docker to v26.1.5 [#4766](https://github.com/chaos-mesh/chaos-mesh/pull/4766)

### Deprecated

- Remove schedule migration [#4686](https://github.com/chaos-mesh/chaos-mesh/pull/4686)
- Remove the Predefined component in the Dashboard UI [#4696](https://github.com/chaos-mesh/chaos-mesh/pull/4696)
- Remove old `New Workflow` UI [#4698](https://github.com/chaos-mesh/chaos-mesh/pull/4698)
- Replace Redux with Zustand in the Dashboard UI [#4700](https://github.com/chaos-mesh/chaos-mesh/pull/4700)

### Removed

- Remove `chaosctl` [#4724](https://github.com/chaos-mesh/chaos-mesh/pull/4724)

### Fixed

- Issue with getting a single archive in the Dashboard UI [#4521](https://github.com/chaos-mesh/chaos-mesh/pull/4521)
- Wrong references of helm values in the prometheus template [#4543](https://github.com/chaos-mesh/chaos-mesh/pull/4543)
- Fix inconsistent units for latency and jitter values in Network Chaos [#4546](https://github.com/chaos-mesh/chaos-mesh/pull/4546)
- Return 404 when the archive schedule was not found [#4553](https://github.com/chaos-mesh/chaos-mesh/pull/4553)
- Changed JVMParameter.ReturnValue json tag field name to `returnValue` [#4525](https://github.com/chaos-mesh/chaos-mesh/pull/4525)
- Correct the parsing of the physical machines in the Dashboard UI [#4580](https://github.com/chaos-mesh/chaos-mesh/pull/4580)
- Correct the processing of no-selector chaos experiments in the Dashboard UI [#4671](https://github.com/chaos-mesh/chaos-mesh/pull/4671)
- Re-add the `ExpressionSelectors` to the OpenAPI spec [#4683](https://github.com/chaos-mesh/chaos-mesh/pull/4683)
- Set the correct env when parsing `PhysicalMachineChaos` in the Dashboard UI [#4706](https://github.com/chaos-mesh/chaos-mesh/pull/4706)
- Sync swag updates to ui/openapi [#4727](https://github.com/chaos-mesh/chaos-mesh/pull/4727)
- Re-generate OpenAPI types and fix an API call in the Dashboard UI [#4743](https://github.com/chaos-mesh/chaos-mesh/pull/4743)
- Fix the order of swag generated enums [#4758](https://github.com/chaos-mesh/chaos-mesh/pull/4758)

### Security

- Upgrade all bullseye-slim to bookworm-slim [#4676](https://github.com/chaos-mesh/chaos-mesh/pull/4676)

## [2.7.0] - 2024-09-20

### Added

- Allow annotations on chaos-controller-manager and chaos-daemon ServiceAccount [#4106](https://github.com/chaos-mesh/chaos-mesh/pull/4106)
- Support for deploying chaos-dashboard under the subpath [#4093](https://github.com/chaos-mesh/chaos-mesh/pull/4093)
- Support more rate units for networkchaos [#4129](https://github.com/chaos-mesh/chaos-mesh/pull/4129)
- Support for deploying chaos-dashboard with sidecar containers in helm chart [#4164](https://github.com/chaos-mesh/chaos-mesh/pull/4164)
- Add `values.schema.json` [#4205](https://github.com/chaos-mesh/chaos-mesh/pull/4205)
- Add [`GreptimeDB`](https://greptime.com) to ADOPTERS.md [#4245](https://github.com/chaos-mesh/chaos-mesh/pull/4245)
- Support configurable chaos-dns-server pod affinities [#4260](https://github.com/chaos-mesh/chaos-mesh/pull/4260)
- Add experiment `name`, `namespace` and `kind` to "apply chaos" and "recover chaos" log messages [#4278](https://github.com/chaos-mesh/chaos-mesh/pull/4278)
- Support for watching remote status of chaos experiments to local [#4188](https://github.com/chaos-mesh/chaos-mesh/pull/4188)
- Add netem/rate support for NetworkChaos [#4017](https://github.com/chaos-mesh/chaos-mesh/pull/4017)
- Support for setting `loadBalancerSourceRanges` in chaos-dashboard service in helm chart [#4172](https://github.com/chaos-mesh/chaos-mesh/pull/4172)
- Helm: allow templating of dashboard rootUrl [#4370](https://github.com/chaos-mesh/chaos-mesh/pull/4370)
- Support for reading database connection string from secret [#4363](https://github.com/chaos-mesh/chaos-mesh/pull/4363)
- Allow if condition for creating chaos-controller-manager ServiceAccount and allow setting securityContext for chaos-daemon pods [#4390](https://github.com/chaos-mesh/chaos-mesh/pull/4390)
- Integrate helm-values-schema-json to generate schema for values.yaml [#4435](https://github.com/chaos-mesh/chaos-mesh/pull/4435)
- Add an option to toggle metric scraping of Chaos Daemon [#4488](https://github.com/chaos-mesh/chaos-mesh/pull/4488)

### Changed

- Change `awschaos/*/impl.go` to use `aws_session_token` with static credentials provider so that users can perform awschaos using [temporary AWS credentials](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_credentials_temp_use-resources.html) [#4066](https://github.com/chaos-mesh/chaos-mesh/pull/4066)
- Enable consistency for ghcr.io registry [#4091](https://github.com/chaos-mesh/chaos-mesh/pull/4091) [#4134](https://github.com/chaos-mesh/chaos-mesh/pull/4134)
- Prevent mousewheel scroll from changing numeric input values. [#4133](https://github.com/chaos-mesh/chaos-mesh/pull/4133)
- Set the database column type to text for 'Workflow/Experiment/Schedule' [#4151](https://github.com/chaos-mesh/chaos-mesh/pull/4151)
- Bump go to v1.20 [#4157](https://github.com/chaos-mesh/chaos-mesh/pull/4157)
- Upgrade docker/login-action to v2 [#4167](https://github.com/chaos-mesh/chaos-mesh/pull/4167)
- Update k8s dependencies to 1.28.0 [#4154](https://github.com/chaos-mesh/chaos-mesh/pull/4154)
- Update lru dependency [#4189](https://github.com/chaos-mesh/chaos-mesh/pull/4189)
- Update swag dependency [#4191](https://github.com/chaos-mesh/chaos-mesh/pull/4191)
- Update ginkgo to 2.12.0 [#4190](https://github.com/chaos-mesh/chaos-mesh/pull/4190)
- Update k8s controller-runtime dependency [#4198](https://github.com/chaos-mesh/chaos-mesh/pull/4198)
- Automatically remove the token from the dashboard when it expires [#4193](https://github.com/chaos-mesh/chaos-mesh/pull/4193)
- Optimize `allInjected` and `allRecovered` states when targets are not selected [#4199](https://github.com/chaos-mesh/chaos-mesh/pull/4199)
- Upgrade byteman-helper to v4.0.22 [#4299](https://github.com/chaos-mesh/chaos-mesh/pull/4299)
- GCP auth is changed to object with additional key `existingSecret` in helm chart values [#4303](https://github.com/chaos-mesh/chaos-mesh/pull/4303)
- Add context to the http request to download the chart [#4304](https://github.com/chaos-mesh/chaos-mesh/pull/4304)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Set `replicas: 1` automatically when HA is not enabled [#4079](https://github.com/chaos-mesh/chaos-mesh/pull/4079)
- Remove redundant where statements [#4084](https://github.com/chaos-mesh/chaos-mesh/pull/4084)
- Fix dashboard panic when exec delete action by finish_time [#4100](https://github.com/chaos-mesh/chaos-mesh/pull/4100)
- Fix remote cluster cannot upgrade helm release [#4075](https://github.com/chaos-mesh/chaos-mesh/pull/4075)
- Fix goroutine leak [#4229](https://github.com/chaos-mesh/chaos-mesh/pull/4229)
- Remove the duplicate `make test` [#4234](https://github.com/chaos-mesh/chaos-mesh/pull/4234)
- Fix daemon-server `SetDNSServer` endpoint to validate provided server address [#4246](https://github.com/chaos-mesh/chaos-mesh/pull/4246)
- Enable prometheus directive within CoreDNS [#4321](https://github.com/chaos-mesh/chaos-mesh/pull/4321)
- Fix TTL configuration from environment variables [#4338](https://github.com/chaos-mesh/chaos-mesh/pull/4338)
- Fix dashboard panic while replacing query namespace with targetNamespace in namespace scoped mode [#4409](https://github.com/chaos-mesh/chaos-mesh/issues/4409)
- Fix incorrect mmap args for IOChaos [#3680](https://github.com/chaos-mesh/chaos-mesh/issues/3680)
- Fix excessive records by adding the `MaxEvents` field [#4402](https://github.com/chaos-mesh/chaos-mesh/pull/4402)
- Fix chaos controller can't find daemonIP over 1000 nodes using endpoints [#4421](https://github.com/chaos-mesh/chaos-mesh/pull/4421)
- Minor fixes in certificates to make them ArgoCD friendly [#4482](https://github.com/chaos-mesh/chaos-mesh/pull/4482)

### Security

- Remove `-k` from `curl` command lines in chaos-daemon Dockerfile [#4241](https://github.com/chaos-mesh/chaos-mesh/pull/4241)
- Upgrade the base image of dev/build-env [#4388](https://github.com/chaos-mesh/chaos-mesh/pull/4388)

## [2.6.0] - 2023-05-30

### Added

- Install offline Helm Chart for a multi-cluster [#3897](https://github.com/chaos-mesh/chaos-mesh/pull/3897)

### Changed

- Change CoreDNS listen port from 53 to 5353 [#4022](https://github.com/chaos-mesh/chaos-mesh/pull/4022)
- Bump go to v1.19.3 [#3770](https://github.com/chaos-mesh/chaos-mesh/pull/3770)
- Change ubuntu version from latest to 20.04 [#3817](https://github.com/chaos-mesh/chaos-mesh/pull/3817)
- Switch views between k8s and host nodes [#3830](https://github.com/chaos-mesh/chaos-mesh/pull/3830)
- New CI for finding merge conflicts [#3850](https://github.com/chaos-mesh/chaos-mesh/pull/3850)
- Upgrade byteman-helper to v4.0.20 [#3863](https://github.com/chaos-mesh/chaos-mesh/pull/3863)
- Helm: change default webhook port to 10250 [#3877](https://github.com/chaos-mesh/chaos-mesh/pull/3877)
- Upgrade base image for chaos-mesh to alpine:3.17 [#3893](https://github.com/chaos-mesh/chaos-mesh/pull/3893)
- Slow down releasing the latest version [#3900](https://github.com/chaos-mesh/chaos-mesh/pull/3900)
- Update k8s.io dependencies to v0.26.1 [#3902](https://github.com/chaos-mesh/chaos-mesh/pull/3902)
- Update sigs.k8s.io/controller-runtime to v0.14.1 and sigs.k8s.io/controller-tools to v0.11.1 [#3902](https://github.com/chaos-mesh/chaos-mesh/pull/3902)
- Change the package manager from `yarn` to `pnpm`. [#3965](https://github.com/chaos-mesh/chaos-mesh/pull/3965)
- Upgrade DNS CoreDNS image url to ghcr.io [#3488](https://github.com/chaos-mesh/chaos-mesh/pull/3488)
- Upgrade OS image for chaos-daemon container image [#3905](https://github.com/chaos-mesh/chaos-mesh/pull/3905)
- Replace openapi-generator with Orval and React Query [#3748](https://github.com/chaos-mesh/chaos-mesh/pull/3748)
- Cleanup makefile and provide `make help` [#3888](https://github.com/chaos-mesh/chaos-mesh/pull/3888)
- Remove `IN_DOCKER` environment variable in `Makefile` [#3992](https://github.com/chaos-mesh/chaos-mesh/pull/3992)
- Refine TTL config of Chaos dashboard [#4008](https://github.com/chaos-mesh/chaos-mesh/pull/4008)
- `pause` would return a nonzero exit code when the subcommand failed [#4018](https://github.com/chaos-mesh/chaos-mesh/pull/4018)
- use helm values to set chaos-daemon capabilities [#4030](https://github.com/chaos-mesh/chaos-mesh/pull/4030)
- Build binaries locally with `local/` prefix targets in `Makefile` [#4004](https://github.com/chaos-mesh/chaos-mesh/pull/4004)
- Use kubectl cluster-info dump to enhance e2e profiling [#3759](https://github.com/chaos-mesh/chaos-mesh/pull/3759)
- Upgrade fx event logger [#4036](https://github.com/chaos-mesh/chaos-mesh/pull/4036)
- Refine logging in `pkg/selector/physicalmachine` [#4037](https://github.com/chaos-mesh/chaos-mesh/pull/4037)
- Set up OWNERS and OWNERS_ALIASES [#4039](https://github.com/chaos-mesh/chaos-mesh/pull/4039)

### Deprecated

- Nothing

### Removed

- Remove the unused file crd-v1beta1.yaml [#3807](https://github.com/chaos-mesh/chaos-mesh/pull/3807)
- Remove useless kubebuilder comment in webhook [#3816](https://github.com/chaos-mesh/chaos-mesh/pull/3816)
- Remove the unused inject-v1-pod webhook. [#3885](https://github.com/chaos-mesh/chaos-mesh/issues/3885)

### Fixed

- Fix version comparison in install.sh [#3901](https://github.com/chaos-mesh/chaos-mesh/pull/3901)
- Fix stuck dashboard updates when using ReadWriteOnce PVCs [#3876](https://github.com/chaos-mesh/chaos-mesh/issues/3876)
- Fix MySQL NO_ZERO_IN_DATE by using `*time.Time` to represent finish time [#4056](https://github.com/chaos-mesh/chaos-mesh/pull/4056)

### Security

- Bump go to v1.19.7 to fix CVE-2022-41723 [#3978](https://github.com/chaos-mesh/chaos-mesh/pull/3978) [#3981](https://github.com/chaos-mesh/chaos-mesh/pull/3981)
- Bump github.com/opencontainers/runc from 1.1.4 to 1.1.5 [#3987](https://github.com/chaos-mesh/chaos-mesh/pull/3987)

## [2.5.0] - 2022-11-22

### Added

- Add `controller.securityContext` and `dashboard.securityContext` to Helm chart [#3603](https://github.com/chaos-mesh/chaos-mesh/pull/3603)
- Add `RemoteCluster` resource type [#3342](https://github.com/chaos-mesh/chaos-mesh/pull/3342)
- Add `clusterregistry` package to help developers to develop multi-cluster reconciler [#3342](https://github.com/chaos-mesh/chaos-mesh/pull/3342)
- Add features about integration with helm to install Chaos Mesh in remote cluster [#3384](https://github.com/chaos-mesh/chaos-mesh/pull/3384)
- Add new CI "Manually Sign Container Images" to sign existing container images [#3708](https://github.com/chaos-mesh/chaos-mesh/pull/3708)
- Install and uninstall chaos mesh in remote cluster through `RemoteCluster` resource [#3414](https://github.com/chaos-mesh/chaos-mesh/pull/3414)
- MultiCluster: support inject / recover on remote cluster [#3453](https://github.com/chaos-mesh/chaos-mesh/pull/3453)
- Add TLS support for HTTPChaos [#3549](https://github.com/chaos-mesh/chaos-mesh/pull/3549)

### Changed

- Use the next generation `New Workflow` UI by default [#3718](https://github.com/chaos-mesh/chaos-mesh/pull/3718)
- StressChaos: Support cgroup v2 for docker and crio [#3698](https://github.com/chaos-mesh/chaos-mesh/pull/3698)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Remove the explicit use of pingcap/log [#3674](https://github.com/chaos-mesh/chaos-mesh/pull/3674)
- Fix typo in controller error message [#3704](https://github.com/chaos-mesh/chaos-mesh/pull/3704)
- Fix panic when logging, log kvs as pair [#3716](https://github.com/chaos-mesh/chaos-mesh/pull/3716)
- Fix timechaos not injected into the child process [#3725](https://github.com/chaos-mesh/chaos-mesh/pull/3725)
- Ignore `ScheduleSkipRemoveHistory` events to fix the memory of controller-manager keep increasing [#3761](https://github.com/chaos-mesh/chaos-mesh/issues/3761)
- Update `is mandatory` to true in a swagger comment [#3743](https://github.com/chaos-mesh/chaos-mesh/pull/3743)
- Enable mode when creating PhysicalMachineChaos with addresses in UI [#3797](https://github.com/chaos-mesh/chaos-mesh/pull/3797)

### Security

- Sign images and generate sbom when uploading images in CI [#3766](https://github.com/chaos-mesh/chaos-mesh/pull/3766)

## [2.4.2] - 2022-11-07

### Added

- Nothing

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix timechaos not injected into the child process [#3730](https://github.com/chaos-mesh/chaos-mesh/pull/3730)
- Update `is mandatory` to true in a swagger comment [#3743](https://github.com/chaos-mesh/chaos-mesh/pull/3743)

### Security

- Nothing

## [2.4.1] - 2022-09-27

### Added

- Nothing

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix: mark 2.4.1 not as pre-release version [#3679](https://github.com/chaos-mesh/chaos-mesh/pull/3679)

### Security

- Nothing

## [2.4.0] - 2022-09-23

### Added

- Add support for `PhysicalMachine` in UI [#3624](https://github.com/chaos-mesh/chaos-mesh/pull/3624)

### Changed

- Replace io/ioutil package with os package. [#3539](https://github.com/chaos-mesh/chaos-mesh/pull/3539)
- Refine logging in pkg/dashboard/apiserver/event, moved package level variable log into struct Service as a field. [#3528](https://github.com/chaos-mesh/chaos-mesh/pull/3528)
- Refine logging in pkg/dashboard/apiserver/auth/gcp, moved package level variable log into struct Service as a field [#3527](https://github.com/chaos-mesh/chaos-mesh/pull/3527)
- Change e2e config settings to append "pause image" args. [#3567](https://github.com/chaos-mesh/chaos-mesh/pull/3567)
- Update display of disabled scope in UI [#3621](https://github.com/chaos-mesh/chaos-mesh/pull/3621)
- Make the Scope render conditionally [#3622](https://github.com/chaos-mesh/chaos-mesh/pull/3622)
- Refine logging, remove the usage of klog in chaosctl [#3628](https://github.com/chaos-mesh/chaos-mesh/pull/3628)
- Dashboard: Fix rbac.yaml for token generation verbs/resources [#3370](https://github.com/chaos-mesh/chaos-mesh/pull/3370)
- Refine logging, remove the usage of klog in event recorder [#3629](https://github.com/chaos-mesh/chaos-mesh/pull/3629)
- Use int64 to restore latency for BlockChaos [#3638](https://github.com/chaos-mesh/chaos-mesh/pull/3638)
- Remove CRD v1beta1 support [#3630](https://github.com/chaos-mesh/chaos-mesh/pull/3630)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix NetworkChaos fail with @ifXX in the device [#3605](https://github.com/chaos-mesh/chaos-mesh/pull/3605)
- Fix BlockChaos can't show Chinese name. [#3536](https://github.com/chaos-mesh/chaos-mesh/pull/3536)
- Add `omitempty` JSON tag to optional fields of the CRD objects. [#3531](https://github.com/chaos-mesh/chaos-mesh/pull/3531)
- Fix failing "sidecar config" e2e tests in some scenarios. [#3564](https://github.com/chaos-mesh/chaos-mesh/pull/3564)
- Fix Integration test with bumping kubectl version. [#3589](https://github.com/chaos-mesh/chaos-mesh/pull/3589)

### Security

- Nothing

## [2.3.3] - 2022-11-07

### Added

- Nothing

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Remove `limit` action of `BlockChaos` in the dashboard [#3655](https://github.com/chaos-mesh/chaos-mesh/pull/3655)
- Sync PhysicalMachineChaos to API client and forms [#3660](https://github.com/chaos-mesh/chaos-mesh/pull/3660)
- Fix timechaos not injected into the child process [#3729](https://github.com/chaos-mesh/chaos-mesh/pull/3729)
- Update `is mandatory` to true in a swagger comment [#3743](https://github.com/chaos-mesh/chaos-mesh/pull/3743)

### Security

- Nothing

## [2.3.2] - 2022-09-20

### Added

- Nothing

### Changed

- Use int64 to restore latency for BlockChaos [#3638](https://github.com/chaos-mesh/chaos-mesh/pull/3638)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix: update helm chart annotation artifacthub.io/prerelease to false [#3626](https://github.com/chaos-mesh/chaos-mesh/pull/3626)

### Security

- Nothing

## [2.3.1] - 2022-09-02

### Added

- Nothing

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Protect chaos available namespace and filter namespaces if needed [#3473](https://github.com/chaos-mesh/chaos-mesh/pull/3473)
- Respect flag `enableProfiling` and do not register profiler endpoints when it's false [#3474](https://github.com/chaos-mesh/chaos-mesh/pull/3474)
- Fix the blank screen after creating chaos experiment with "By YAML" [#3489](https://github.com/chaos-mesh/chaos-mesh/pull/3489)
- Update hint text about the manual token generating process for Kubernetes 1.24+ [#3505](https://github.com/chaos-mesh/chaos-mesh/pull/3505)
- Fix IOChaos `containerNames` field in UI [#3533](https://github.com/chaos-mesh/chaos-mesh/pull/3533)
- Fix BlockChaos can't show Chinese name. [#3536](https://github.com/chaos-mesh/chaos-mesh/pull/3536)
- Fix recover bug when setting force recover to true [#3578](https://github.com/chaos-mesh/chaos-mesh/pull/3578)
- Fix generate token failed on chaos dashboard [#3595](https://github.com/chaos-mesh/chaos-mesh/pull/3595)

### Security

- Nothing

## [2.3.0] - 2022-07-29

### Added

- Add more status for record [#3170](https://github.com/chaos-mesh/chaos-mesh/pull/3170)
- Add `chaosDaemon.updateStrategy` to Helm chart to allow configuring `DaemonSetUpdateStrategy` for chaos-daemon [#3108](https://github.com/chaos-mesh/chaos-mesh/pull/3108)
- Add AArch64 support for TimeChaos [#3088](https://github.com/chaos-mesh/chaos-mesh/pull/3088)
- Add integration test and link test on arm [#3177](https://github.com/chaos-mesh/chaos-mesh/pull/3177)
- Add `spec.privateKey.rotationPolicy` to Certificates, to comply with requirements in cert-manager 1.8 [#3325](https://github.com/chaos-mesh/chaos-mesh/pull/3325)
- Add `clusterregistry` package to help developers to develop multi-cluster reconciler [#3342](https://github.com/chaos-mesh/chaos-mesh/pull/3342)
- Support `Suspend` in next generation `New Workflow`'s UI [#3254](https://github.com/chaos-mesh/chaos-mesh/pull/3254)
- Add helm annotations for Artifact Hub [#3355](https://github.com/chaos-mesh/chaos-mesh/pull/3355)
- Add implementation of blockchaos in chaos-daemon [#2907](https://github.com/chaos-mesh/chaos-mesh/pull/2907)
- Bump chaos-tproxy to v0.5.1 [#3412](https://github.com/chaos-mesh/chaos-mesh/pull/3412)
- Allow importing external workflows and copying flow nodes in next generation `New Workflow` [#3368](https://github.com/chaos-mesh/chaos-mesh/pull/3368)
- Add `QPS` and `Burst` for Chaos Dashboard Configuration [#3476](https://github.com/chaos-mesh/chaos-mesh/pull/3476)
- Add guide and example for monitoring Chaos Mesh [#3030](https://github.com/chaos-mesh/chaos-mesh/pull/3030)
- Support `KernelChaos` in `AutoForm` [#3449](https://github.com/chaos-mesh/chaos-mesh/pull/3449)
- Sync latest Chaosd and PhysicalMachineChaos [#3477](https://github.com/chaos-mesh/chaos-mesh/pull/3477)
- Add accept-tcp-flag to network delay in PhysicalMachineChaos [#3588](https://github.com/chaos-mesh/chaos-mesh/pull/3588)

### Changed

- Helm charts: update validate-auth to chaos-mesh-validation-auth [#3193](https://github.com/chaos-mesh/chaos-mesh/pull/3193)
- Helm charts: support latest api version of dashboard ingress [#3066](https://github.com/chaos-mesh/chaos-mesh/pull/3066)
- Update shell script to support shellchecks [#3230](https://github.com/chaos-mesh/chaos-mesh/pull/3230)
- CI: build dev-env and build-env for e2e tests if required [#3264](https://github.com/chaos-mesh/chaos-mesh/pull/3264)
- CI: version unrelated manifests [#3293](https://github.com/chaos-mesh/chaos-mesh/pull/3293)
- Bump chaos-tproxy to v0.4.6 [#3272](https://github.com/chaos-mesh/chaos-mesh/pull/3272)
- Helm charts: using 0.0.0 as version and appVersion [#3311](https://github.com/chaos-mesh/chaos-mesh/pull/3311)
- Add a comment to the flag size of memory stress in the dashboard [#3359](https://github.com/chaos-mesh/chaos-mesh/pull/3359)
- Refine logging in pkg/dashboard/store, removed the global logger [#3143](https://github.com/chaos-mesh/chaos-mesh/pull/3143)
- Renamed namespace from chaos-testing to chaos-mesh [#3353](https://github.com/chaos-mesh/chaos-mesh/pull/3353)
- Use ContainerSelector in kernel chaos [#3395](https://github.com/chaos-mesh/chaos-mesh/pull/3395)
- Make it possible to have more than one DNS chaos server [#3381](https://github.com/chaos-mesh/chaos-mesh/pull/3381)
- Helm charts: Relax allowedHostPaths in chaos-daemon PSP [#3350](https://github.com/chaos-mesh/chaos-mesh/pull/3350)
- Run build image ci on self-hosted machine [#3429](https://github.com/chaos-mesh/chaos-mesh/pull/3429)
- Simplified logic and add test case about finalizers. [#3422](https://github.com/chaos-mesh/chaos-mesh/pull/3422)
- Update API requests with OpenAPI generated client [#2926](https://github.com/chaos-mesh/chaos-mesh/pull/2926)
- Implement some missing methods in ctrl server [#3462](https://github.com/chaos-mesh/chaos-mesh/pull/3462)
- Use `net.Interfaces()` to implement `getAllInterfaces()` [#3484](https://github.com/chaos-mesh/chaos-mesh/pull/3484)

### Deprecated

- Nothing

### Removed

- Removed extra import of common pkg in chaosctl/cmd/logs.go
- Removed unused local function from statuscheck/manager.go [#3228](https://github.com/chaos-mesh/chaos-mesh/pull/3228)
- Removed ui build and test for arm64 [#3305](https://github.com/chaos-mesh/chaos-mesh/pull/3305)
- Remove sed need (SC2001) [#3248](https://github.com/chaos-mesh/chaos-mesh/pull/3248)
- Removed not used clientset in cmd/chaos-controller-manager/main.go [#3334](https://github.com/chaos-mesh/chaos-mesh/pull/3334)
- Removed not used globalCacheReader in cmd/chaos-controller-manager/provider/controller.go [#3343](https://github.com/chaos-mesh/chaos-mesh/pull/3343)
- Removed unsupported action comments of blockchaos [#3435](https://github.com/chaos-mesh/chaos-mesh/pull/3435)

### Fixed

- Update description of memory stressors [#3225](https://github.com/chaos-mesh/chaos-mesh/pull/3225)
- Isolate `target` field and `Scope` when creating `NetworkChaos` in UI [#3223](https://github.com/chaos-mesh/chaos-mesh/pull/3223)
- Add arm64 architecture to ci_skip to pass required test [#3305](https://github.com/chaos-mesh/chaos-mesh/pull/3305)
- Adapt install.sh for kubectl/kubernetes cluster greater than 1.24 [#3177](https://github.com/chaos-mesh/chaos-mesh/pull/3177)
- SC2166: Use || or && rather than -o or -a [#3235](https://github.com/chaos-mesh/chaos-mesh/pull/3235)
- SC2206: Use quote to prevent word splitting/globbing [#3234](https://github.com/chaos-mesh/chaos-mesh/pull/3234)
- Fix make check does not respect the env-images.yaml [#3210](https://github.com/chaos-mesh/chaos-mesh/issues/3210)
- SC2004: Remove unnecessary $ on arithmetic variables [#3247](https://github.com/chaos-mesh/chaos-mesh/pull/3247)
- PhysicalMachineChaos: update stress options type [#3347](https://github.com/chaos-mesh/chaos-mesh/pull/3347)
- PhysicalMachineChaos: remove validate for IP and host for delay, loss, duplicate, corruption [#3483](https://github.com/chaos-mesh/chaos-mesh/pull/3483)
- StressChaos: run `pause` before `choom` [#3405](https://github.com/chaos-mesh/chaos-mesh/pull/3405)
- JVMChaos: update the error message that can be ignored [#3415](https://github.com/chaos-mesh/chaos-mesh/pull/3415)
- Fix Workflow Validating Webhook Panic [#3413](https://github.com/chaos-mesh/chaos-mesh/pull/3413)
- Overwrite $IMAGE_BUILD_ENV_TAG with $IMAGE_TAG-$ARCH in `upload_env_image.yml` github action [#3444](https://github.com/chaos-mesh/chaos-mesh/pull/3444)
- Add a judgement of `enterNS` in `getAllInterfaces()` [#3459](https://github.com/chaos-mesh/chaos-mesh/pull/3459)
- Fix JVMChaos loading missing jar file for injection [#3491](https://github.com/chaos-mesh/chaos-mesh/pull/3491)

### Security

- Nothing

## [2.2.3] - 2022-08-04

### Added

- Add `QPS` and `Burst` for Chaos Dashboard Configuration [#3476](https://github.com/chaos-mesh/chaos-mesh/pull/3476)

### Changed

- Implement some missing methods in ctrl server [#3470](https://github.com/chaos-mesh/chaos-mesh/pull/3470)

### Deprecated

- Nothing

### Changed

- Nothing

### Removed

- Nothing

### Fixed

- Protect chaos available namespace and filter namespaces if needed [#3473](https://github.com/chaos-mesh/chaos-mesh/pull/3473)
- Respect flag `enableProfiling` and do not register profiler endpoints when it's false [#3474](https://github.com/chaos-mesh/chaos-mesh/pull/3474)
- Fix the blank screen after creating chaos experiment with "By YAML" [#3489](https://github.com/chaos-mesh/chaos-mesh/pull/3489)
- Update hint text about the manual token generating process for Kubernetes 1.24+ [#3505](https://github.com/chaos-mesh/chaos-mesh/pull/3505)

### Security

- Nothing

## [2.2.2] - 2022-07-07

### Changed

- Bump chaos-tproxy to v0.5.1 [#3426](https://github.com/chaos-mesh/chaos-mesh/pull/3426)
- Run build image ci on self-hosted machine [#3429](https://github.com/chaos-mesh/chaos-mesh/pull/3429)

## [2.2.1] - 2022-06-29

### Added

- JVMChaos: support inject fault into MySQL client [#3189](https://github.com/chaos-mesh/chaos-mesh/pull/3189)

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- PhysicalMachineChaos: update stress options type [#3354](https://github.com/chaos-mesh/chaos-mesh/pull/3354)
- StressChaos: run `pause` before `choom` [#3405](https://github.com/chaos-mesh/chaos-mesh/pull/3405)

### Security

- Nothing

## [2.2.0] - 2022-04-29

### Added

- Add metrics for archived objects in chaos-dashboard [#2568](https://github.com/chaos-mesh/chaos-mesh/pull/2568)
- Add metrics for iptables, ipset and tc metrics in chaos-daemon [#2540](https://github.com/chaos-mesh/chaos-mesh/pull/2540)
- Add metrics for emitted event counter in chaos-controller-manager [#2435](https://github.com/chaos-mesh/chaos-mesh/pull/2435)
- Add metrics for grpc client [#2458](https://github.com/chaos-mesh/chaos-mesh/pull/2458)
- Add metrics for grpc and HTTP request duration histogram [#2543](https://github.com/chaos-mesh/chaos-mesh/pull/2543)
- Add metrics for bpm controlled processes [#2497](https://github.com/chaos-mesh/chaos-mesh/pull/2497)
- Provide additional printer columns for `action` and `duration` [#2526](https://github.com/chaos-mesh/chaos-mesh/pull/2526)
- Add PhysicalMachine CRD [#2587](https://github.com/chaos-mesh/chaos-mesh/pull/2587)
- New command `physical-machine` to `chaosctl` [#2624](https://github.com/chaos-mesh/chaos-mesh/pull/2624)
- Add status "Deleting" for chaos experiments on Chaos Dashboard [#2708](https://github.com/chaos-mesh/chaos-mesh/pull/2708)
- Add time skew for gettimeofday [#2742](https://github.com/chaos-mesh/chaos-mesh/pull/2742)
- Add support of the Unified cgroup mode (tested with containerd runtime only) for linux stress experiments [#2928](https://github.com/chaos-mesh/chaos-mesh/pull/2928)
- Add `StatusCheck` CRD [#2954](https://github.com/chaos-mesh/chaos-mesh/pull/2954)
- Add support for declaring ports in external targets in NetworkChaos experiments [#2932](https://github.com/chaos-mesh/chaos-mesh/pull/2932)
- Add forced recovery of httpchaos, iochaos, stresschaos, and networkchaos for chaosctl [#2992](https://github.com/chaos-mesh/chaos-mesh/pull/2992)
- Add namespace and pod name in failed event for podxxxchaos crd [#3178](https://github.com/chaos-mesh/chaos-mesh/pull/3178)
- Add next generation `New Workflow` in UI [#3185](https://github.com/chaos-mesh/chaos-mesh/pull/3185)
- JVMChaos: support inject fault into MySQL client [#3189](https://github.com/chaos-mesh/chaos-mesh/pull/3189)

### Changed

- Use pipeline controller to serialize common controllers [#2465](https://github.com/chaos-mesh/chaos-mesh/pull/2465)
- Enable mTLS between chaos-controller-manager and chaosd [#2580](https://github.com/chaos-mesh/chaos-mesh/pull/2580)
- Rename Physics to Host in Chaos Dashboard [#2645](https://github.com/chaos-mesh/chaos-mesh/pull/2645)
- Retry oneshot chaos if it's not selected [#2618](https://github.com/chaos-mesh/chaos-mesh/pull/2618)
- Bump gopsutil to v3 [#2681](https://github.com/chaos-mesh/chaos-mesh/pull/2681)
- Add prefix for identifier of toda and tproxy in bpm [#2673](https://github.com/chaos-mesh/chaos-mesh/pull/2673)
- Bump toda to v0.2.2 [#2747](https://github.com/chaos-mesh/chaos-mesh/pull/2747)
- Bump go to 1.17 [#2754](https://github.com/chaos-mesh/chaos-mesh/pull/2754)
- Use github.com/pkg/errors to replace fmt.Errorf and "errors" [#2779](https://github.com/chaos-mesh/chaos-mesh/issues/2779)
- Kill chaos-tproxy while failing to apply config [#2672](https://github.com/chaos-mesh/chaos-mesh/pull/2672)
- JVMChaos: ignore AgentLoadException when install agent [#2701](https://github.com/chaos-mesh/chaos-mesh/pull/2701)
- Bump container-runtime to v0.11.0 [#2778](https://github.com/chaos-mesh/chaos-mesh/pull/2778)
- Bump kubernetes dependencies to v1.23.1 [#2778](https://github.com/chaos-mesh/chaos-mesh/pull/2778)
- Removed docker registry mirror [#2797](https://github.com/chaos-mesh/chaos-mesh/pull/2797)
- Use OpenAPI definitions to generate API Client and Form data in UI [#2770](https://github.com/chaos-mesh/chaos-mesh/pull/2770)
- Refine logging in pkg/selector/pod [#3002](https://github.com/chaos-mesh/chaos-mesh/pull/3002)
- Add `envFollowKubernetesPattern` to handle k8s-like format env in helm templates [#2955](https://github.com/chaos-mesh/chaos-mesh/pull/2955)
- Bump chaos-tproxy to v0.4.5 [#2555](https://github.com/chaos-mesh/chaos-mesh/pull/2555)
- Re-implement chaosctl based on ctrlserver [#2950](https://github.com/chaos-mesh/chaos-mesh/pull/2950)
- Fix wrong zero value of httpchaos replace-body-action [#2990](https://github.com/chaos-mesh/chaos-mesh/pull/2990)
- Bump gqlgen to v0.17.2 [#3038](https://github.com/chaos-mesh/chaos-mesh/pull/3038)
- Bump go to v1.18 [#3055](https://github.com/chaos-mesh/chaos-mesh/pull/3055)
- Bump toda to v0.2.3 [#3131](https://github.com/chaos-mesh/chaos-mesh/pull/3131)
- refactor: rename reconcileContext to reconcileInfo [#3154](https://github.com/chaos-mesh/chaos-mesh/pull/3154)
- Migrate e2e tests from self-hosted Jenkins to GitHub Actions [#2986](https://github.com/chaos-mesh/chaos-mesh/pull/2986)
- Bump minimist from 1.2.5 to 1.2.6 in /ui [#3058](https://github.com/chaos-mesh/chaos-mesh/pull/3058)
- Specify image tag of `build-env` and `dev-env` for each branch [#3071](https://github.com/chaos-mesh/chaos-mesh/pull/3071)
- Specify image tag in e2e tests [#3147](https://github.com/chaos-mesh/chaos-mesh/pull/3147)
- Must update CHANGELOG [#3148](https://github.com/chaos-mesh/chaos-mesh/pull/3148)
- Use chaosDaemon.mtls.enabled instead of dashboard.securityMode for chaos-daemon mtls [#3168](https://github.com/chaos-mesh/chaos-mesh/pull/3168)
- Helm charts: component chaos-dashboard use certain service account and roles [#3145](https://github.com/chaos-mesh/chaos-mesh/pull/3145)
- Refactor helm charts template, split out webhook configuration and secrets [#3159](https://github.com/chaos-mesh/chaos-mesh/pull/3159)
- Helm charts: apply webhook.FailurePolicy to all the webhooks with default value `Fail` [#3184](https://github.com/chaos-mesh/chaos-mesh/pull/3184)
- Bump memStress from v0.2.1 to v0.3 [#3186](https://github.com/chaos-mesh/chaos-mesh/pull/3186)
- Helm charts: configure ca bundle for webhook explicitly [#3190](https://github.com/chaos-mesh/chaos-mesh/pull/3190)
- Refine logging in pkg/selector/generic/namespace [#3214](https://github.com/chaos-mesh/chaos-mesh/pull/3214)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Unable to load from saved objects [#2585](https://github.com/chaos-mesh/chaos-mesh/pull/2585)
- Fix helm install error [#2591](https://github.com/chaos-mesh/chaos-mesh/pull/2591)
- Fix helm conditions in ingress [#2604](https://github.com/chaos-mesh/chaos-mesh/pull/2604)
- Fix typo in NewExperiment [#2535](https://github.com/chaos-mesh/chaos-mesh/pull/2535)
- Fix chaos-kernel build, mark bcc version [#2693](https://github.com/chaos-mesh/chaos-mesh/pull/2693)
- Fix wrong field name of PhysicalMachineChaos on Chaos Dashboard [#2724](https://github.com/chaos-mesh/chaos-mesh/pull/2724)
- Fix field descriptions of GCPChaos [#2791](https://github.com/chaos-mesh/chaos-mesh/pull/2791)
- Fix `real_gettimeofday` on arm64 [#2849](https://github.com/chaos-mesh/chaos-mesh/pull/2849)
- Fix GitHub Action `upload-image` [#2935](https://github.com/chaos-mesh/chaos-mesh/pull/2935)
- Fix JVMChaos to handle the situation that the container which holds the JVM rules has been deleted [#2981](https://github.com/chaos-mesh/chaos-mesh/pull/2981)
- Fix typo in comments for Chaos API [#3109](https://github.com/chaos-mesh/chaos-mesh/pull/3109)

### Security

- Nothing

## [v2.1.8] - 2022-08-30

### Added

- Nothing

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix recover bug when setting force recover to true [#3578](https://github.com/chaos-mesh/chaos-mesh/pull/3578)
- Uniformly use Enter to add item in LabelField [#3580](https://github.com/chaos-mesh/chaos-mesh/pull/3580)

## [2.1.7] - 2022-07-29

### Added

- Add `QPS` and `Burst` for Chaos Dashboard Configuration [#3476](https://github.com/chaos-mesh/chaos-mesh/pull/3476)

### Changed

- Nothing

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Nothing

## [2.1.6] - 2022-07-22

### Added

- Add e2e build image cache [#3151](https://github.com/chaos-mesh/chaos-mesh/pull/3151)
- PhysicalMachineChaos: add recover command in process [#3468](https://github.com/chaos-mesh/chaos-mesh/pull/3468)

### Changed

- Must update CHANGELOG [#3181](https://github.com/chaos-mesh/chaos-mesh/pull/3181)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix: find the correct pid by CommName [#3336](https://github.com/chaos-mesh/chaos-mesh/pull/3336)

### Security

- Nothing

## [2.1.5] - 2022-04-18

### Added

- Nothing

### Changed

- Migrate e2e tests from self-hosted Jenkins to GitHub Actions [#2986](https://github.com/chaos-mesh/chaos-mesh/pull/2986)
- Bump minimist from 1.2.5 to 1.2.6 in /ui [#3058](https://github.com/chaos-mesh/chaos-mesh/pull/3058)
- Specify image tag of `build-env` and `dev-env` for each branch [#3071](https://github.com/chaos-mesh/chaos-mesh/pull/3071)
- Bump toda to v0.2.3 [#3131](https://github.com/chaos-mesh/chaos-mesh/pull/3131)
- Specify image tag in e2e tests [#3147](https://github.com/chaos-mesh/chaos-mesh/pull/3147)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix `real_gettimeofday` on arm64 [#2849](https://github.com/chaos-mesh/chaos-mesh/pull/2849)
- Fix GitHub Action `upload-image` [#2935](https://github.com/chaos-mesh/chaos-mesh/pull/2935)
- Fix JVMChaos to handle the situation that the container which holds the JVM rules has been deleted [#2981](https://github.com/chaos-mesh/chaos-mesh/pull/2981)
- Fix typo in comments for Chaos API [#3109](https://github.com/chaos-mesh/chaos-mesh/pull/3109)

### Security

- Nothing

## [2.1.4] - 2022-03-21

### Added

- Add time skew for gettimeofday [#2742](https://github.com/chaos-mesh/chaos-mesh/pull/2742)

### Changed

- Removed docker registry mirror [#2797](https://github.com/chaos-mesh/chaos-mesh/pull/2797)

### Deprecated

- Nothing

### Removed

- Nothing

### Fixed

- Fix default value for concurrencyPolicy [#2622](https://github.com/chaos-mesh/chaos-mesh/pull/2622)
- Enable the webhooks for `Schedule` and `Workflow` [#2622](https://github.com/chaos-mesh/chaos-mesh/pull/2622)
- Fix PhysicalMachineChaos to make it able to create network bandwidth experiment. [#2850](https://github.com/chaos-mesh/chaos-mesh/pull/2850)
- Fix workflow emit new events after accomplished [#2911](https://github.com/chaos-mesh/chaos-mesh/pull/2911)
- Fix human unreadable logging timestamp [#2808](https://github.com/chaos-mesh/chaos-mesh/pull/2808) [#2902](https://github.com/chaos-mesh/chaos-mesh/pull/2902) [#2973](https://github.com/chaos-mesh/chaos-mesh/pull/2973)
- Fix default value of percent field in iochaos [#3018](https://github.com/chaos-mesh/chaos-mesh/pull/3018)
- Fix the unexpected CPU stress for StressChaos with cpu resource limit [#3102](https://github.com/chaos-mesh/chaos-mesh/pull/3102)
- Fix the bug that create JVMChaos failed in workflow [#3156](https://github.com/chaos-mesh/chaos-mesh/pull/3156)

### Security

- Nothing

## [2.1.3] - 2022-01-27

### Added

- Add status "Deleting" for chaos experiments on Chaos Dashboard [#2708](https://github.com/chaos-mesh/chaos-mesh/pull/2708)

### Changed

- Add prefix for identifier of toda and tproxy in bpm [#2673](https://github.com/chaos-mesh/chaos-mesh/pull/2673)
- Bump toda to v0.2.2 [#2747](https://github.com/chaos-mesh/chaos-mesh/pull/2747)
- Bump go to 1.17 [#2754](https://github.com/chaos-mesh/chaos-mesh/pull/2754)
- JVMChaos ignore AgentLoadException when install agent [#2701](https://github.com/chaos-mesh/chaos-mesh/pull/2701)
- Bump container-runtime to v0.11.0 [#2807](https://github.com/chaos-mesh/chaos-mesh/pull/2807)
- Bump kubernetes dependencies to v1.23.1 [#2807](https://github.com/chaos-mesh/chaos-mesh/pull/2807)
- Kill chaos-tproxy while failing to apply config [#2672](https://github.com/chaos-mesh/chaos-mesh/pull/2672)

### Fixed

- Fix wrong field name of PhysicalMachineChaos on Chaos Dashboard [#2724](https://github.com/chaos-mesh/chaos-mesh/pull/2724)
- Fix field descriptions of GCPChaos [#2791](https://github.com/chaos-mesh/chaos-mesh/pull/2791)
- Fix chaos experiment "not found" on Chaos Dashboard [#2698](https://github.com/chaos-mesh/chaos-mesh/pull/2698)

## [2.1.2] - 2021-12-29

### Changed

- Provide additional print columns for chaos experiments [#2526](https://github.com/chaos-mesh/chaos-mesh/pull/2526)
- Refactor pkg/time [#2570](https://github.com/chaos-mesh/chaos-mesh/pull/2570)
- Rename “physic” to “host” on Chaos Dashboard [#2645](https://github.com/chaos-mesh/chaos-mesh/pull/2645)
- Restructure UI codebase [#2590](https://github.com/chaos-mesh/chaos-mesh/pull/2590)
- Upgrade UI dependencies [#2685](https://github.com/chaos-mesh/chaos-mesh/pull/2685)
- Set default selector mode from “one” to “all” [#2680](https://github.com/chaos-mesh/chaos-mesh/pull/2680)
- Workflow now ordered by creation time [#2680](https://github.com/chaos-mesh/chaos-mesh/pull/2680)
- Set up codecov for testing coverage reports [#2679](https://github.com/chaos-mesh/chaos-mesh/pull/2679)
- Speed up e2e tests [#2617](https://github.com/chaos-mesh/chaos-mesh/pull/2617) [#2702](https://github.com/chaos-mesh/chaos-mesh/pull/2702)

### Fixed

- Fixed: error when using Schedule and PodChaos for injecting PodChaos as a cron job [#2618](https://github.com/chaos-mesh/chaos-mesh/pull/2618)
- Fixed: chaos-kernel build failure [#2693](https://github.com/chaos-mesh/chaos-mesh/pull/2693)

## [2.0.7] - 2022-01-27

### Added

- Add status "Deleting" for chaos experiments on Chaos Dashboard [#2708](https://github.com/chaos-mesh/chaos-mesh/pull/2708)

### Changed

- Add prefix for identifier of toda and tproxy in bpm [#2673](https://github.com/chaos-mesh/chaos-mesh/pull/2673)
- Kill chaos-tproxy while failing to apply config [#2672](https://github.com/chaos-mesh/chaos-mesh/pull/2672)

### Fixed

- Fix chaos experiment "not found" on Chaos Dashboard [#2698](https://github.com/chaos-mesh/chaos-mesh/pull/2698)
- Fix field descriptions of GCPChaos [#2791](https://github.com/chaos-mesh/chaos-mesh/pull/2791)

## [2.0.6] - 2021-12-29

### Changed

- Provide additional print columns for chaos experiments [#2526](https://github.com/chaos-mesh/chaos-mesh/pull/2526)
- Remove redundant code [#2704](https://github.com/chaos-mesh/chaos-mesh/pull/2704)
- Speed up e2e tests #2617 [#2718](https://github.com/chaos-mesh/chaos-mesh/pull/2718)

### Fixed

- Fixed: error when using Schedule and PodChaos for injecting PodChaos as a cron job [#2618](https://github.com/chaos-mesh/chaos-mesh/pull/2618)
- Fixed: fail to recover when Chaos CR was deleted before appending finalizers [#2624](https://github.com/chaos-mesh/chaos-mesh/pull/2624)
- Fixed: chaos-kernel build failure [#2693](https://github.com/chaos-mesh/chaos-mesh/pull/2693)
- Fixed: Chaos Dashboard panic when creating StressChaos [#2655](https://github.com/chaos-mesh/chaos-mesh/pull/2655)
