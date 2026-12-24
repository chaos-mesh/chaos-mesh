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

Helm does not upgrade or delete CRDs placed in the chart's `crds/` directory. See [CRD lifecycle](#crd-lifecycle) before upgrading or removing an installation.

### Upgrade safety check

An upgrade can restart the daemon and interrupt injected faults, even when only configuration changes. Before changing CRDs or workloads, run your intended upgrade command with `--dry-run=server`. Keep new experiments and workflows from starting until the rollout finishes. The real upgrade repeats the check, but it cannot lock out new work or protect separately applied CRDs.

The target chart checks the live cluster during Helm rendering, including the first upgrade from an older chart and `upgrade --install` on an existing release. A blocked upgrade lists each resource by kind, namespace, name and reason. It leaves the release and experiments unchanged.

- Pause enabled schedules, even those with no active runs. For example, run `kubectl annotate schedule inventory -n lab experiment.chaos-mesh.org/pause=true --overwrite`.
- Let workflows finish or abort them and wait for their children to finish. Pause or finish experiments and verify recovery before retrying. If a pod-level resource still has rules or an error, investigate its source experiment and controller logs. Leave internal resources and finalizers to the controllers.
- Keep completed runs and successfully recovered experiments. Standalone StatusChecks can resume after a controller restart and do not block upgrades. Samples may be missed during the rollout.

The Helm identity needs `list` access to all experiment kinds, Schedules, Workflows, WorkflowNodes, PodIOChaos, PodHttpChaos and PodNetworkChaos in the configured controller scope. A cluster-wide scope includes resources from other installations. If the check cannot read a required resource, verify API availability, CRDs and permissions, then retry.

For an emergency upgrade, append `--set skipCheckForRevision=N` to the same command with your normal values. **Running faults may stop.** Use the revision shown in the error or add one to the latest revision in `helm history`, including failed revisions. Helm may retain this value with `--reuse-values`. It only matches that revision, including retries before Helm records it. Keep it out of persistent values files.

First installs, `helm rollback` and offline rendering such as `helm template` do not run this check. Client-side upgrade previews cannot read the cluster and fail the check. Use `--dry-run=server` for previews.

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

The chart also creates the required Services, RBAC resources, certificate Secrets or cert-manager resources, admission webhook configurations, and the CRDs stored in [`crds/`](crds/).

## Configuration

[`values.yaml`](values.yaml) is the primary commented configuration reference and the source of defaults. [`values.schema.json`](values.schema.json) is generated from it and is used by Helm to validate value types. Avoid duplicating every nested value in this README; update `values.yaml` and regenerate the schema when adding or changing a value.

The most important top-level settings are summarized below.

| Value | Default | Purpose |
| --- | --- | --- |
| `images.registry` | `cr.chaos-mesh.dev` | Global registry used unless a component overrides it |
| `images.tag` | `latest` | Global image tag used unless a component overrides it |
| `imagePullSecrets` | `[]` | Registry credentials added to component Pods |
| `clusterScoped` | `true` | Controls cluster-wide versus namespace-scoped reconciliation and RBAC |
| `rbac.create` | `true` | Creates chart RBAC resources and, subject to component settings, ServiceAccounts |
| `timezone` | `UTC` | Sets the component time zone |
| `enableProfiling` | `true` | Enables profiling endpoints in supported components |
| `extraObjects` | `[]` | Renders additional Kubernetes objects with chart context |

Key component settings:

| Value | Default | Purpose |
| --- | --- | --- |
| `controllerManager.replicaCount` | `3` | Controller manager replicas |
| `controllerManager.imagePullPolicy` | `IfNotPresent` | Controller manager image pull policy |
| `controllerManager.targetNamespace` | `chaos-mesh` | Single namespace watched when `clusterScoped=false` and `namespaceScope` is omitted |
| `namespaceScope.managedNamespaces` | `null` | Namespaces where the controller watches experiment objects and the chart creates target RoleBindings |
| `namespaceScope.injectionNamespaces` | `null` | Allowed target namespaces. Defaults to all managed namespaces |
| `controllerManager.enableFilterNamespace` | `false` | Limits injection to namespaces annotated with `chaos-mesh.org/inject=enabled` |
| `controllerManager.enabledControllers` | `["*"]` | Controllers to start |
| `controllerManager.enabledWebhooks` | `["*"]` | Webhooks to start |
| `controllerManager.leaderElection.enabled` | `true` | Enables controller leader election |
| `controllerManager.localHelmChart.enabled` | `false` | Mounts a local chart for offline multi-cluster installation |
| `chaosDaemon.imagePullPolicy` | `IfNotPresent` | Chaos daemon image pull policy |
| `chaosDaemon.runtime` | `docker` | Container runtime adapter |
| `chaosDaemon.todaStartupTimeout` | `""` | Maximum wait for toda to apply the initial IOChaos rules and report readiness. Set a positive duration such as `30s` or leave empty for the daemon default of `10s`. |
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

For a single namespace, set `clusterScoped=false` and `controllerManager.targetNamespace=testing`. The DNS RoleBinding uses the same namespace unless you set `dnsServer.targetNamespace` explicitly.

To manage experiments in both `team-a` and `team-b` but allow faults only in `team-b`, use the following values.

```yaml
clusterScoped: false
namespaceScope:
  managedNamespaces: [team-a, team-b]
  injectionNamespaces: [team-b]
```

An experiment in `team-a` must select its targets in `team-b` explicitly. For example, set `spec.selector.namespaces: [team-b]` on a PodChaos. The usual selector default is the experiment's own namespace.

- `managedNamespaces` replaces both legacy target namespace settings. The chart creates controller, Dashboard and DNS RoleBindings in each managed namespace. The Dashboard still uses the first managed namespace as its single target.
- Omit `injectionNamespaces` to allow every managed namespace, or set it to `[]` to disable injection into all namespaces. Helm rejects any entry outside `managedNamespaces`.
- With `controllerManager.enableFilterNamespace=true`, each target namespace must also have the opt-in annotation. For example, run `kubectl annotate namespace team-b chaos-mesh.org/inject=enabled`. In cluster-wide mode, use this filter without `namespaceScope`.

Before removing a namespace or its opt-in annotation, stop all experiments targeting it and verify recovery. When several experiments share pod rules, cleanup can wait until the last rule is removed. The Helm upgrade check only inspects the incoming list of managed namespaces. CRDs and several control-plane resources still require cluster-level installation permissions.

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

Helm issues the daemon server and controller client certificates together. The initial self-signed CA also signs the default webhook certificate. You can supply `webhook.caBundlePEM`, `webhook.crtPEM`, and `webhook.keyPEM` together for the webhook. Subsequent webhook issuance is independent of the daemon pair. The controller and the separate Chaosd client may still change on upgrade.

Live Helm upgrades need permission to get both daemon Secrets. Helm reuses the pair when both Secrets exist and contain `ca.crt`, `tls.crt`, and `tls.key`. Missing or incomplete pairs are reissued together under a new CA. Lookup errors fail the upgrade. Helm does not schedule renewals.

**Plan a maintenance window for the first upgrade.** Removing the old random Pod annotation can roll the daemon once. Use a daemon image with certificate reload support before relying on in-place updates. Changing the image, arguments or mounted Secret names still changes the Pod template. Follow the [upgrade safety check](#upgrade-safety-check) even for configuration-only upgrades.

#### External Secrets and offline rendering

`helm template` and Argo CD cannot read live Secrets. Default offline renders still generate new credentials. For stable daemon credentials, use cert-manager or pre-create two Secrets in the release namespace and set both names:

```yaml
chaosDaemon:
  mtls:
    existingServerSecret: mesh-daemon-server
    existingClientSecret: mesh-controller-client
```

Each Secret must contain PEM files named `ca.crt`, `tls.crt` (leaf first, then intermediates) and `tls.key`. Use a dedicated shared CA bundle, a server certificate valid for `chaos-daemon.chaos-mesh.org` and a client certificate valid for client authentication. Keep CA private keys outside these Secrets. To migrate, provision the pair under new names before upgrading. Helm can remove old chart-owned Secrets. The chart neither creates nor rotates the external pair. These settings do not stabilize unrelated webhook or Chaosd credentials.

#### Renewal

Update each Secret in place. Once Kubernetes projects the files, new daemon handshakes load the server key pair and verify its chain and DNS name against the mounted CA bundle. Invalid updates leave the previous configuration active only while its chain remains valid. Startup requires valid files. New controller clients read their mounted files. Existing connections are not renegotiated.

With the same CA, renew either leaf first. For a root change, distribute a bundle containing both roots to both sides, wait for projection, replace both leaves, then remove the old root after both sides have switched. A direct CA replacement, including Helm reissuance, can interrupt new connections while the Secrets propagate. The chart does not coordinate root rotation.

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

The CRDs in [`crds/`](crds/) are installed before chart templates on the first `helm install`. If a CRD already exists, Helm leaves it in place. Helm does not template, upgrade, or delete CRDs from this directory.

Consequences for operators:

- Run the [upgrade safety check](#upgrade-safety-check) with `--dry-run=server`, then review and apply changed CRDs separately before upgrading the controller workloads.
- `helm uninstall` intentionally leaves the CRDs and all Chaos Mesh custom resources in the cluster.
- Treat CRD deletion as a separate, destructive operation; deleting a CRD also deletes its custom resources.
- `helm install --skip-crds` is appropriate only when CRDs are managed through another process.

When testing this source tree, update installed CRDs with:

```bash
kubectl apply --filename helm/chaos-mesh/crds/
```

## Developing the chart

Chart files have distinct sources of truth:

- `values.yaml` defines documented defaults and supported values.
- `values.schema.json` is generated from `values.yaml`; do not update it by hand.
- `templates/` contains rendered Kubernetes resources and helpers.
- `crds/` is generated from API definitions under `api/` and `config/crd/bases/`.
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
  --set 'namespaceScope.managedNamespaces={team-a,team-b}' \
  --set 'namespaceScope.injectionNamespaces={team-b}'

helm template chaos-mesh helm/chaos-mesh \
  --namespace chaos-mesh \
  --set webhook.certManager.enabled=true \
  --api-versions cert-manager.io/v1
```

After changing `values.yaml`, regenerate and inspect the schema:

```bash
make helm-values-schema
git diff -- helm/chaos-mesh/values.schema.json
```

After changing CRD API definitions, run the relevant generation target. `make generate` includes CRD generation and refreshes `config/crd/bases/`, `helm/chaos-mesh/crds/`, and `manifests/crd.yaml`; inspect those outputs together.

The full `make check` target is the final repository-wide verification. During chart development, prefer the focused Helm commands above plus tests for the code you changed, then run `make check` before submitting the final change when practical.
