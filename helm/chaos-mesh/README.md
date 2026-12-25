# Chaos Mesh Helm Chart

[Chaos Mesh](https://chaos-mesh.org) is a cloud-native Chaos Engineering platform for Kubernetes. This directory contains its Chart API v2 package, installable with Helm 4, for deploying the control plane, node daemon, dashboard, admission webhooks, CRDs, and optional supporting components.

For production prerequisites and platform-specific runtime settings, read the [official installation guide](https://chaos-mesh.org/docs/production-installation-using-helm/) before installing the chart.

## Prerequisites

- Helm 4.3.1, matching the repository tooling and CI
- A supported Kubernetes cluster and container runtime
- Permission to create cluster-scoped resources, including CRDs, ClusterRoles, ClusterRoleBindings, and admission webhook configurations
- Privileged workloads allowed on the nodes where `chaos-daemon` runs, unless you have deliberately configured a restricted capability set

## Install

### Install a released chart

Choose a version from the [Chaos Mesh Helm repository](https://charts.chaos-mesh.org/) and pin it for reproducible installations:

```bash
helm repo add chaos-mesh https://charts.chaos-mesh.org
helm repo update
helm search repo chaos-mesh/chaos-mesh --versions
helm install chaos-mesh chaos-mesh/chaos-mesh \
  --namespace chaos-mesh \
  --create-namespace \
  --version <version>
```

### Install the chart from this repository

Run the following command from the repository root when developing or testing local chart changes:

```bash
helm upgrade --install chaos-mesh ./helm/chaos-mesh \
  --namespace chaos-mesh \
  --create-namespace
```

The source chart defaults to the `latest` Chaos Mesh image tag. Set `images.tag` or the component-specific image tags when you need a reproducible or locally built image:

```bash
helm upgrade --install chaos-mesh ./helm/chaos-mesh \
  --namespace chaos-mesh \
  --create-namespace \
  --set images.tag=<tag>
```

For non-trivial configuration, keep overrides in a file instead of a long list of `--set` flags:

```bash
helm upgrade --install chaos-mesh ./helm/chaos-mesh \
  --namespace chaos-mesh \
  --create-namespace \
  --values my-values.yaml
```

Verify the installation with:

```bash
kubectl get pods --namespace chaos-mesh \
  --selector app.kubernetes.io/instance=chaos-mesh
```

## Upgrade and uninstall

Review the release notes, CRD changes and [upgrade safety check](#upgrade-safety-check) before upgrading. Reuse the same values file used for installation:

```bash
helm upgrade chaos-mesh chaos-mesh/chaos-mesh \
  --namespace chaos-mesh \
  --version <version> \
  --values my-values.yaml
```

Remove the Helm-managed resources with:

```bash
helm uninstall chaos-mesh --namespace chaos-mesh
```

The chart's CRDs carry the `helm.sh/resource-policy: "keep"` annotation, so Helm upgrades them with the release but does not delete them on uninstall. See [CRD lifecycle](#crd-lifecycle) before upgrading or removing an installation.

### Upgrade safety check

An upgrade can restart the daemon and interrupt injected faults, even when only configuration changes. Before applying CRD updates or upgrading workloads, preview your upgrade command with `--dry-run=server` and avoid starting new experiments or workflows until the rollout finishes.

During Helm rendering, the target chart inspects the live cluster (including upgrades from older charts and `upgrade --install` on an existing release). If active work is found, rendering fails with each blocking resource's kind, namespace, name, and reason, leaving the release unchanged:

- Pause enabled schedules, even with no active runs (e.g., `kubectl annotate schedule inventory -n lab experiment.chaos-mesh.org/pause=true --overwrite`).
- Wait for active workflows (and their children) to finish or abort them. Pause or finish experiments and verify recovery. If a pod-level resource still has rules or errors, check its source experiment and controller logs rather than removing internal resources or finalizers manually.
- Completed runs, recovered experiments, and standalone `StatusCheck` resources do not block upgrades (though status check samples may be missed during rollout).

The Helm identity needs `list` access to all experiment kinds, `Schedule`, `Workflow`, `WorkflowNode`, `PodIOChaos`, `PodHttpChaos`, and `PodNetworkChaos` in the controller scope (cluster-wide installs inspect all namespaces).

For an emergency bypass, append `--set skipCheckForRevision=N` using the revision shown in the error (or the latest revision in `helm history` plus one). **Running faults may stop.** Because Helm may retain `--set` values under `--reuse-values`, keep this flag out of persistent values files; it applies only to revision `N`.

First installs, `helm rollback`, and offline rendering (`helm template`) skip this check. Client-side `--dry-run` cannot read the cluster and fails; use `--dry-run=server`.

## What the chart installs

| Component | Workload | Default | Purpose |
| --- | --- | --- | --- |
| Controller manager | Deployment | Enabled, 3 replicas | Reconciles Chaos Mesh resources and serves admission webhooks |
| Chaos daemon | DaemonSet | Enabled, privileged | Performs node- and container-level fault injection |
| Dashboard | Deployment | Enabled | Provides the web UI and API |
| DNS server | Deployment | Enabled | Supports DNSChaos |
| Prometheus | Deployment | Disabled | Provides an optional in-chart Prometheus instance |
| BPF kernel helper | DaemonSet sidecar | Disabled | Enables kernel fault injection through `chaos-kernel` |
| Delve sidecars | Sidecars | Disabled | Support remote debugging of Chaos Mesh components |

The chart also creates the required Services, RBAC resources, certificate Secrets or cert-manager resources, admission webhook configurations, and, unless `crds.create=false`, the CRDs stored in [`files/crds/`](files/crds/).

## Configuration

[`values.yaml`](values.yaml) is the primary commented configuration reference and the source of defaults. [`values.schema.json`](values.schema.json) is generated from it and is used by Helm to validate value types. Avoid duplicating every nested value in this README; update `values.yaml` and regenerate the schema when adding or changing a value.

The most important top-level settings are summarized below.

| Value | Default | Purpose |
| --- | --- | --- |
| `images.registry` | `cr.chaos-mesh.dev` | Global registry used unless a component overrides it |
| `images.tag` | `latest` | Global image tag used unless a component overrides it |
| `imagePullSecrets` | `[]` | Registry credentials added to component Pods |
| `clusterScoped` | `true` | Controls cluster-wide versus namespace-scoped reconciliation and RBAC |
| `crds.create` | `true` | Installs the CRDs from this chart. Set `false` when CRDs are managed separately, for example by the `chaos-mesh-crds` chart |
| `rbac.create` | `true` | Creates chart RBAC resources and, subject to component settings, ServiceAccounts |
| `timezone` | `UTC` | Sets the component time zone |
| `enableProfiling` | `true` | Enables profiling endpoints in supported components |
| `extraObjects` | `[]` | Renders additional Kubernetes objects with chart context |

Key component settings:

| Value | Default | Purpose |
| --- | --- | --- |
| `controllerManager.replicaCount` | `3` | Controller manager replicas |
| `controllerManager.imagePullPolicy` | `IfNotPresent` | Controller manager image pull policy |
| `controllerManager.targetNamespace` | `chaos-mesh` | Namespace watched when `clusterScoped=false` |
| `controllerManager.enableFilterNamespace` | `false` | Limits injection to namespaces annotated with `chaos-mesh.org/inject=enabled` |
| `controllerManager.leaderElection.enabled` | `true` | Enables controller leader election |
| `controllerManager.localHelmChart.enabled` | `false` | Mounts a local chart for offline multi-cluster installation |
| `chaosDaemon.imagePullPolicy` | `IfNotPresent` | Chaos daemon image pull policy |
| `chaosDaemon.runtime` | `docker` | Container runtime adapter |
| `chaosDaemon.iptablesMode` | `auto` | Host iptables backend (`auto`, `legacy`, or `nft`) |
| `chaosDaemon.todaStartupTimeout` | `""` | Maximum wait for toda to apply initial IOChaos rules and report readiness (empty uses the `10s` default) |
| `chaosDaemon.socketPath` | `/var/run/docker.sock` | Host container runtime socket |
| `chaosDaemon.privileged` | `true` | Runs the daemon as a privileged container |
| `chaosDaemon.mtls.enabled` | `true` | Enables mTLS between the controller manager and daemon |
| `chaosDaemon.mtls.existingServerSecret` | `""` | Existing daemon server Secret, set together with the client Secret |
| `chaosDaemon.mtls.existingClientSecret` | `""` | Existing controller client Secret |
| `chaosDaemon.resourceProfile` | `light` | Resource baseline: `light`, `standard`, or `intensive` |
| `dashboard.create` | `true` | Installs the dashboard |
| `dashboard.securityMode` | `true` | Requires dashboard credentials |
| `dashboard.service.type` | `NodePort` | Dashboard Service type |
| `dashboard.persistentVolume.enabled` | `false` | Persists the default SQLite database |
| `dashboard.gcpSecurityMode.enabled` | `false` | Enables GCP authentication |
| `dashboard.oidcSecurityMode.enabled` | `false` | Enables generic OIDC authentication |
| `dashboard.ingress.enabled` | `false` | Creates a dashboard Ingress |
| `dashboard.httpRoute.enabled` | `false` | Creates a dashboard Gateway API HTTPRoute |
| `dnsServer.create` | `true` | Installs the DNSChaos server |
| `prometheus.create` | `false` | Installs the bundled Prometheus instance |
| `serviceMonitor.enabled` | `false` | Creates Prometheus Operator ServiceMonitors |
| `serviceMonitor.additionalLabels` | `{}` | Extra ServiceMonitor labels, e.g. the one Prometheus selects on |
| `serviceMonitor.interval` | `""` | Scrape interval; empty uses the operator default |
| `webhook.certManager.enabled` | `false` | Uses cert-manager for the webhook and, unless external Secrets are specified, daemon certificates |
| `bpfki.create` | `false` | Enables the `chaos-kernel` helper |
| `chaosDlv.enable` | `false` | Adds the Delve debugging sidecar |

Component image settings follow the same pattern:

```yaml
images:
  registry: cr.chaos-mesh.dev
  tag: latest

controllerManager:
  image:
    registry: "" # Empty means images.registry.
    repository: chaos-mesh/chaos-mesh
    tag: "" # Empty means images.tag.
```

`cr.chaos-mesh.dev` is a proxy in front of `ghcr.io` that serves the same images. To pull from GitHub Container Registry directly, set `--set images.registry=ghcr.io`.

## Common configurations

### Container runtime

The default runtime is Docker. Configure both the runtime and its host socket for containerd or CRI-O:

```yaml
chaosDaemon:
  runtime: containerd
  socketPath: /run/containerd/containerd.sock
```

```yaml
chaosDaemon:
  runtime: crio
  socketPath: /var/run/crio/crio.sock
```

### Namespace-scoped mode

Set `clusterScoped=false` to restrict reconciliation and target bindings to one namespace. CRDs and several control-plane resources remain cluster-scoped and still require cluster-level installation permissions.

The current DNS RBAC template also reads `dnsServer.targetNamespace`, although that value is not yet declared in `values.yaml`. Pass it explicitly and keep it identical to `controllerManager.targetNamespace`:

```yaml
clusterScoped: false

controllerManager:
  targetNamespace: testing

dnsServer:
  targetNamespace: testing
```

To keep cluster-scoped operation while allowing injection only in opted-in namespaces, use `controllerManager.enableFilterNamespace=true` and annotate each allowed namespace:

```bash
kubectl annotate namespace testing chaos-mesh.org/inject=enabled
```

### Chaos daemon resources

`chaosDaemon.resourceProfile` supplies a baseline that can be partially overridden by `chaosDaemon.resources`:

| Profile     | Requests               | Limits                |
| ----------- | ---------------------- | --------------------- |
| `light`     | 100m CPU, 256Mi memory | None                  |
| `standard`  | 250m CPU, 512Mi memory | None                  |
| `intensive` | 500m CPU, 1Gi memory   | 1000m CPU, 2Gi memory |

```yaml
chaosDaemon:
  resourceProfile: standard
  resources:
    limits:
      memory: 1Gi
```

An unsupported non-empty profile causes chart rendering to fail. Set the profile to an empty string if you want `chaosDaemon.resources` to be the only source of resource settings.

### Dashboard persistence and database credentials

The dashboard uses SQLite by default. Enable `dashboard.persistentVolume.enabled` to retain that database across Pod replacement, or configure an external database. Prefer a Secret over putting a database DSN directly in values:

```yaml
dashboard:
  databaseSecretName: chaos-dashboard-database
```

The referenced Secret must contain a `DATABASE_DATASOURCE` key. `dashboard.env.DATABASE_DATASOURCE` remains available for compatibility but is deprecated.

### Dashboard authentication

GCP and generic OIDC authentication are configured under `dashboard.gcpSecurityMode` and `dashboard.oidcSecurityMode`. Each supports inline credentials or an existing Secret. The existing GCP Secret must provide `GCP_CLIENT_ID` and `GCP_CLIENT_SECRET`; the OIDC Secret must provide `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, and `OIDC_ISSUER_URL`.

To keep the client ID and issuer URL in values while reading the client secret from a custom Secret key, use `dashboard.envFollowKubernetesPattern`:

```yaml
dashboard:
  oidcSecurityMode:
    enabled: true
    clientId: dashboard-client
    issuerUrl: https://issuer.example.com
  envFollowKubernetesPattern:
    - name: OIDC_CLIENT_SECRET
      valueFrom:
        secretKeyRef:
          name: dashboard-auth
          key: client-secret
```

`dashboard.envFollowKubernetesPattern` accepts Kubernetes `EnvVar` entries. `dashboard.env` accepts scalar values and converts names to uppercase. Explicit entries in either field replace the corresponding inline `GCP_CLIENT_ID`, `GCP_CLIENT_SECRET`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, or `OIDC_ISSUER_URL` variable. Define each name only once across these two fields.

To import additional environment variables from Secrets or ConfigMaps, set `dashboard.envFrom` to a list of Kubernetes `EnvFromSource` entries:

```yaml
dashboard:
  envFrom:
    - configMapRef:
        name: dashboard-config
    - secretRef:
        name: dashboard-extra
```

These entries are appended after the authentication `existingSecret` references. Variables in `env`, including generated inline authentication values, take precedence over `envFrom`. Use `envFollowKubernetesPattern` for individual authentication credentials or `existingSecret` for a complete authentication configuration.

For an OIDC provider that uses a private CA, set `dashboard.oidcSecurityMode.caBundlePEM`. The chart creates and mounts a CA Secret only when this value is non-empty.

### Certificate management

#### Default Helm installs

Helm issues the daemon server and controller client certificates together, using the same initial self-signed CA for the default webhook certificate (or supply `webhook.caBundlePEM`, `webhook.crtPEM`, and `webhook.keyPEM` together).

On live upgrades, Helm needs `get` permission on both daemon Secrets. It reuses the pair when both exist and contain `ca.crt`, `tls.crt`, and `tls.key`; missing or incomplete pairs are reissued together under a new CA, and lookup errors fail the upgrade. Helm does not schedule automatic renewals.

**Plan a maintenance window for the first upgrade** from an older chart: removing the legacy random Pod annotation can roll the daemon once. Use a daemon image with certificate reload support before relying on in-place updates.

#### External Secrets and offline rendering

Because `helm template` and Argo CD cannot read live Secrets, default offline renders generate new credentials each time. For stable daemon credentials, use cert-manager or pre-create two Secrets in the release namespace and set both names:

```yaml
chaosDaemon:
  mtls:
    existingServerSecret: mesh-daemon-server
    existingClientSecret: mesh-controller-client
```

Each Secret must contain PEM files named `ca.crt`, `tls.crt` (leaf first, then intermediates), and `tls.key` — signed by a shared CA bundle, with a server certificate valid for `chaos-daemon.chaos-mesh.org` and a client certificate valid for client authentication. Keep CA private keys outside these Secrets. To migrate, create the external pair under new names before upgrading; the chart neither creates nor rotates external Secrets.

#### Renewal

Update each Secret in place. Once Kubernetes projects the updated files, new daemon handshakes reload the server key pair and verify its chain and DNS name against the mounted CA bundle, while new controller clients read their mounted files. Existing connections are not renegotiated.

With the same CA, renew either leaf first. For a root rotation, add both roots to the CA bundle on both sides, wait for projection, replace both leaves, and then remove the old root. Replacing the CA directly can briefly interrupt new connections while the Secrets propagate.

#### cert-manager

To delegate certificate creation to cert-manager, install cert-manager and its CRDs first, following the [cert-manager installation guide](https://cert-manager.io/docs/installation/helm/), then set:

```yaml
webhook:
  certManager:
    enabled: true
```

The chart then creates namespaced Issuers and Certificates for the admission webhook. It also issues the daemon pair unless external Secret names are set. Do not use Helm's `--dry-run` alone to validate this mode because Helm cannot discover CRDs that are not installed in the cluster; use `helm template` with the relevant API version when testing locally.

### Pod Security Policy compatibility

`chaosDaemon.podSecurityPolicy` is a legacy compatibility option and defaults to `false`. Enabling it renders a `policy/v1beta1` PodSecurityPolicy, which is unavailable in modern Kubernetes releases. Prefer the security controls supported by your cluster.

### Gateway API HTTPRoute

As an alternative to `dashboard.ingress`, the dashboard can be exposed through a Gateway API `HTTPRoute`. It requires the `gateway.networking.k8s.io/v1` CRDs and an existing Gateway, which `parentRefs` must reference. TLS is configured on the Gateway listener rather than on the route.

```yaml
dashboard:
  httpRoute:
    enabled: true
    parentRefs:
      - name: gateway
        namespace: gateway-system
        sectionName: https
    hostnames:
      - dashboard.example.com
    paths:
      - type: PathPrefix
        value: /
```

`paths` is a list of up to 64 Gateway API `HTTPPathMatch` objects with `type` and `value` fields. Each entry requires `value`. An omitted `type` defaults to `PathPrefix`. The default list is `[{type: PathPrefix, value: /}]`. An empty list uses the same default. Supported types are `PathPrefix`, `Exact`, and `RegularExpression`. Support for `RegularExpression` depends on the Gateway implementation.

When the Gateway is in another namespace, its listener must allow routes from the release namespace.

### Prometheus Operator ServiceMonitors

The chart annotates its Services with `prometheus.io/scrape`, which only a Prometheus configured for annotation-based service discovery acts on. Prometheus Operator ignores those annotations and discovers targets through `ServiceMonitor` resources, so set `serviceMonitor.enabled` when running the operator. It requires the `monitoring.coreos.com/v1` ServiceMonitor CRD and is disabled by default.

```yaml
serviceMonitor:
  enabled: true
  # The label the Prometheus instance selects ServiceMonitors on.
  additionalLabels:
    release: kube-prometheus-stack
  interval: 30s
```

One ServiceMonitor is created per component — controller manager, chaos daemon, dashboard, and DNS server — each pointed at that component's metrics port. Components the chart does not install are skipped, and each can be turned off individually:

```yaml
serviceMonitor:
  enabled: true
  dnsServer:
    enabled: false
```

`interval`, `scrapeTimeout`, `scheme`, `tlsConfig`, `honorLabels`, `metricRelabelings`, and `relabelings` can be set globally and overridden per component, so one component can be scraped differently from the rest:

```yaml
serviceMonitor:
  enabled: true
  interval: 30s
  metricRelabelings:
    - sourceLabels: [__name__]
      regex: go_.*
      action: drop
  chaosDaemon:
    # The daemon runs on every node; scrape it less often than the rest.
    interval: 1m
```

Settings left empty are omitted from the rendered resource so the operator applies its own defaults.

### Extra objects

`extraObjects` accepts arbitrary Kubernetes objects. String values inside each object are evaluated with Helm's `tpl` function, so chart values and release metadata can be referenced:

```yaml
extraObjects:
  - apiVersion: v1
    kind: ConfigMap
    metadata:
      name: "{{ .Release.Name }}-extra"
    data:
      environment: test
```

## CRD lifecycle

The CRDs in [`files/crds/`](files/crds/) are rendered by `templates/crds.yaml` when `crds.create=true` (the default), so Helm installs and upgrades them with the release, before the workloads that use them. Each CRD carries the `helm.sh/resource-policy: "keep"` annotation.

Chaos Mesh requires every CRD in [`files/crds/`](files/crds/). Installing only a subset of the CRDs is not supported, because every controller and webhook always runs. To restrict which chaos types users can create, use Kubernetes RBAC or admission policies (such as `ValidatingAdmissionPolicy`, Kyverno, or OPA Gatekeeper).

Consequences for operators:

- Run the [upgrade safety check](#upgrade-safety-check) with `--dry-run=server`, and review CRD changes before upgrading, because an upgrade now applies changed CRDs as part of the release.
- `helm uninstall` intentionally leaves the CRDs and all Chaos Mesh custom resources in the cluster.
- Treat CRD deletion as a separate, destructive operation; deleting a CRD also deletes its custom resources.
- Set `crds.create=false` on this chart when CRDs are managed through another process, for example the dedicated [`chaos-mesh-crds`](../chaos-mesh-crds/README.md) chart. Installing CRDs from a separate release lets GitOps tooling sync them independently from the controller workloads.

When testing this source tree, update installed CRDs with:

```bash
kubectl apply --filename helm/chaos-mesh/files/crds/
```

## Developing the chart

Chart files have distinct sources of truth:

- `values.yaml` defines documented defaults and supported values.
- `values.schema.json` is generated from `values.yaml`; do not update it by hand.
- `templates/` contains rendered Kubernetes resources and helpers.
- `files/crds/` in this chart and in `chaos-mesh-crds` is generated from API definitions under `api/` and `config/crd/bases/`.
- `Chart.yaml` contains chart metadata. Its `version` and `appVersion` are development placeholders in this source tree, not released version numbers.

Run focused checks for the part you changed:

```bash
helm lint helm/chaos-mesh
helm template chaos-mesh helm/chaos-mesh --namespace chaos-mesh
```

Render every conditional path affected by a change. For example:

```bash
helm template chaos-mesh helm/chaos-mesh \
  --namespace chaos-mesh \
  --set clusterScoped=false \
  --set controllerManager.targetNamespace=testing \
  --set dnsServer.targetNamespace=testing

helm template chaos-mesh helm/chaos-mesh \
  --namespace chaos-mesh \
  --set webhook.certManager.enabled=true \
  --api-versions cert-manager.io/v1

helm template chaos-mesh helm/chaos-mesh \
  --namespace chaos-mesh \
  --set crds.create=false

helm template chaos-mesh-crds helm/chaos-mesh-crds \
  --namespace chaos-mesh
```

After changing `values.yaml`, regenerate and verify the schema and chart rendering:

```bash
make helm-check
git diff -- helm/chaos-mesh/values.schema.json
```

`make helm-check` runs `make helm-values-schema`, `helm lint`, and `helm template`.

After changing CRD API definitions, run `make generate`, which refreshes `config/crd/bases/`, `helm/chaos-mesh/files/crds/`, `helm/chaos-mesh-crds/files/crds/`, and `manifests/crd.yaml`; inspect those outputs together.
