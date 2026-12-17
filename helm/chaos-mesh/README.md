# Chaos Mesh

[Chaos Mesh](https://github.com/chaos-mesh/chaos-mesh) is a cloud-native Chaos Engineering platform that orchestrates chaos on Kubernetes environments.

## Introduction

This chart bootstraps a [Chaos Mesh](https://github.com/chaos-mesh/chaos-mesh) deployment on a [Kubernetes](http://kubernetes.io) cluster using the [Helm](https://helm.sh) package manager.

## Deploy

Before deploying Chaos Mesh, make sure you have installed the [Prerequisites](https://chaos-mesh.org/docs/production-installation-using-helm#prerequisites). And then follow the [install-by-helm](https://chaos-mesh.org/docs/production-installation-using-helm#install-chaos-mesh-using-helm) doc step by step.

## Configuration

The following tables list the configurable parameters of the Chaos Mesh chart and their default values.

| Parameter | Description | Default |
| --- | --- | --- |
| `nameOverride` |  | `` |
| `fullnameOverride` |  | `` |
| `customLabels` | Customized labels that will be tagged on all the resources of Chaos Mesh | `{}` |
| `clusterScoped` | Whether chaos-mesh should manage kubernetes cluster wide chaos.Also see rbac.create and controllerManager.serviceAccount | `true` |
| `rbac.create` | Creating rbac API Objects. Also see clusterScoped and controllerManager.serviceAccount | `true` |
| `timezone` | The timezone where controller-manager, chaos-daemon and dashboard uses. For example: `UTC`, `Asia/Shanghai` | `UTC` |
| `enableProfiling` | A flag to enable pprof in controller-manager and chaos-daemon | `true` |
| `images.registry` | The global container registry for the images, you could replace it with your self-hosted container registry. `cr.chaos-mesh.dev` proxies `ghcr.io`; set `ghcr.io` to pull from GitHub Container Registry directly. | `cr.chaos-mesh.dev` |
| `images.tag` | The global image tag (for example, semiVer with prefix v, or latest). | `latest` |
| `imagePullSecrets` | Global Docker registry secret names as an array | [] (does not add image pull secrets to deployed pods) |
| `extraObjects` | Extra Kubernetes objects to deploy with the helm chart | [] |
| `controllerManager.securityContext` | Pod securityContext if needed | `{}` |
| `controllerManager.hostNetwork` | Running chaos-controller-manager on host network | `false` |
| `controllerManager.allowHostNetworkTesting`   | Allow testing on `hostNetwork` pods | `false` |
| `controllerManager.serviceAccount` | The serviceAccount for chaos-controller-manager | `chaos-controller-manager` |
| `controllerManager.serviceAccountAnnotations` | ServiceAccount annotations for chaos-controller-manager | `{}` |
| `controllerManager.serviceAccountCreate` | Create the serviceAccount for chaos-controller-manager | `true` |
| `controllerManager.priorityClassName` | Custom priorityClassName for using pod priorities | `` |
| `controllerManager.replicaCount` | Replicas for chaos-controller-manager | `3` |
| `controllerManager.image.registry` | Override global registry, empty value means using the global images.registry | `` |
| `controllerManager.image.repository` | Repository part for image of chaos-controller-manager | `chaos-mesh/chaos-mesh` |
| `controllerManager.image.tag` | Override global tag, empty value means using the global images.tag | `` |
| `controllerManager.imagePullPolicy` | Image pull policy | `Always` |
| `controllerManager.enableFilterNamespace` | If enabled, only pods in the namespace annotated with `"chaos-mesh.org/inject": "enabled"` could be injected | false |
| `controllerManager.service.type` | Kubernetes Service type for service chaos-controller-manager | `ClusterIP` |
| `controllerManager.resources` | CPU/Memory resource requests/limits for chaos-controller-manager pod | `{requests: { cpu: "25m", memory: "256Mi" }, limits:{}}` |
| `controllerManager.nodeSelector` | Node labels for chaos-controller-manager pod assignment | `{}` |
| `controllerManager.tolerations` | Toleration labels for chaos-controller-manager pod assignment | `[]` |
| `controllerManager.affinity` | Map of chaos-controller-manager node/pod affinities | `{}` |
| `controllerManager.podAnnotations` | Pod annotations of chaos-controller-manager | `{}` |
| `controllerManager.enabledControllers` | A list of controllers to enable. "\*" enables all controllers by default. | `["*"]` |
| `controllerManager.enabledWebhooks` | A list of webhooks to enable. "\*" enables all webhooks by default. | `["*"]` |
| `controllerManager.podChaos.podFailure.pauseImage` | Custom Pause Container Image for Pod Failure Chaos | `gcr.io/google-containers/pause:latest` |
| `controllerManager.leaderElection.enabled` | Enable leader election for controller manager. | `true` |
| `controllerManager.leaderElection.leaseDuration` | The duration that non-leader candidates will wait to force acquire leadership. This is measured against time of last observed ack. | `15s` |
| `controllerManager.leaderElection.renewDeadline` | The duration that the acting control-plane will retry refreshing leadership before giving up. | `10s` |
| `controllerManager.leaderElection.retryPeriod` | The duration the LeaderElector clients should wait between tries of actions. | `2s` |
| `controllerManager.chaosdSecurityMode` | Enabled for mTLS connection between chaos-controller-manager and chaosd | `true` |
| `controllerManager.burst` | Configure client-go burst | `50` |
| `controllerManager.qps` | Configure client-go qps| `30` |
| `chaosDaemon.image.registry` | Override global registry, empty value means using the global images.registry | `` |
| `chaosDaemon.image.repository` | Repository part for image of chaos-daemon | `chaos-mesh/chaos-daemon` |
| `chaosDaemon.image.tag` | Override global tag, empty value means using the global images.tag | `` |
| `chaosDaemon.imagePullPolicy` | Image pull policy | `Always` |
| `chaosDaemon.grpcPort` | The port which grpc server listens on | `31767` |
| `chaosDaemon.httpPort` | The port which http server listens on | `31766` |
| `chaosDaemon.env` | Extra chaosDaemon envs | `{}` |
| `chaosDaemon.securityContext` | Pod securityContext if needed | `{}`|
| `chaosDaemon.hostNetwork` | Running chaosDaemon on host network | `false` |
| `chaosDaemon.mtls.enabled` | Enable mtls on the grpc connection between chaos-controller-manager and chaos-daemon | `true` |
| `chaosDaemon.mtls.existingServerSecret` | Existing daemon server Secret, set together with the client Secret | `""` |
| `chaosDaemon.mtls.existingClientSecret` | Existing controller client Secret | `""` |
| `chaosDaemon.privileged` | Run chaos-daemon container in privileged mode. If it is set to false, chaos-daemon will be run in some specified capabilities. capabilities: SYS_PTRACE, NET_ADMIN, MKNOD, SYS_CHROOT, SYS_ADMIN, KILL, IPC_LOCK | `true` |
| `chaosDaemon.priorityClassName` | Custom priorityClassName for using pod priorities | `` |
| `chaosDaemon.podAnnotations` | Pod annotations of chaos-daemon | `{}` |
| `chaosDaemon.serviceAccount` | ServiceAccount name for chaos-daemon | `chaos-daemon` |
| `chaosDaemon.serviceAccountAnnotations` | ServiceAccount annotations for chaos-daemon | `{}` |
| `chaosDaemon.podSecurityPolicy` | Specify PodSecurityPolicy(psp) on chaos-daemon pods | `false`|
| `chaosDaemon.runtime` | Runtime specifies which container runtime to use. Currently we only supports docker, containerd and CRI-O. | `docker` |
| `chaosDaemon.todaStartupTimeout` | Maximum wait for Toda to apply the initial IOChaos rules and report readiness. Set a positive duration such as `30s` or leave empty for the daemon default of `10s`. | `""` |
| `chaosDaemon.socketPath` | Specifiesthe path of container runtime socket on the host. | `/var/run/docker.sock` |
| `chaosDaemon.resources` | CPU/Memory resource requests/limits for chaosDaemon container | `{}` |
| `chaosDaemon.nodeSelector` | Node labels for chaos-daemon pod assignment | `{}` |
| `chaosDaemon.tolerations` | Toleration labels for chaos-daemon pod assignment | `[]` |
| `chaosDaemon.affinity` | Map of chaos-daemon node/pod affinities | `{}` |
| `chaosDaemon.updateStrategy` | Specify DaemonSetUpdateStrategy for chaos-daemon | `{}` |
| `chaosDaemon.service.scrape.enabled` | Enable metric scraping from Promethues by annotations | `true` |
| `dashboard.create` | Enable chaos-dashboard | `true` |
| `dashboard.databaseSecretName` | Optional, the secret name that has `DATABASE_DATASOURCE` defined | `` |
| `dashboard.rootUrl` | Specify the base url for openid/oauth2 (like GCP Auth Integration) callback URL. | `http://localhost:2333` |
| `dashboard.securityContext` | Pod securityContext if needed | `{}` |
| `dashboard.hostNetwork` | Running chaos-dashboard on host network | `false` |
| `dashboard.replicaCount` | Replicas of chaos-dashboard | `1` |
| `dashboard.priorityClassName` | Custom priorityClassName for using pod priorities | `` |
| `dashboard.serviceAccount` | The serviceAccount for chaos-dashboard | `chaos-dashboard` |
| `dashboard.image.registry` | Override global registry, empty value means using the global images.registry | `` |
| `dashboard.image.repository` | Repository part for image of chaos-dashboard | `chaos-mesh/chaos-dashboard` |
| `dashboard.image.tag` | Override global tag, empty value means using the global images.tag | `` |
| `dashboard.imagePullPolicy` | Image pull policy | `Always` |
| `dashboard.securityMode` | Require user to provide credentials on Chaos Dashboard, instead of using chaos-dashboard service account | `true` |
| `dashboard.gcpSecurityMode` | Enable GCP Authentication Integration, see: <https://chaos-mesh.org/docs/gcp-authentication/> for more details | `false` |
| `dashboard.gcpClientId` | GCP app's client ID with GCP Authentication Integration | `` |
| `dashboard.gcpClientSecret` | GCP app's client secret with GCP Authentication Integration | `` |
| `dashboard.nodeSelector` | Node labels for chaos-dashboard pod assignment | `{}` |
| `dashboard.tolerations` | Toleration labels for chaos-dashboard pod assignment | `[]` |
| `dashboard.affinity` | Map of chaos-dashboard node/pod affinities | `{}` |
| `dashboard.podAnnotations` | Deployment chaos-dashboard annotations | `{}` |
| `dashboard.service.annotations` | Service annotations for the dashboard | `{}` |
| `dashboard.service.type` | Service type of the service created for exposing the dashboard | `NodePort` |
| `dashboard.service.clusterIP` | Set the `clusterIP` of the dashboard service if the type is `ClusterIP` | `nil` |
| `dashboard.service.nodePort` | Set the `nodePort` of the dashboard service if the type is `NodePort` | `nil` |
| `dashboard.resources` | CPU/Memory resource requests/limits for chaos-dashboard pod | `requests: { cpu: "25m", memory: "256Mi" }, limits:{}` |
| `dashboard.persistentVolume.enabled` | Enable storage volume for chaos-dashboard. If you are using SQLite as your DB for Chaos Dashboard, it is recommended to enable persistence | `false` |
| `dashboard.persistentVolume.existingClaim` | Use the existing PVC for persisting chaos event | `` |
| `dashboard.persistentVolume.size` | Chaos Dashboard data Persistent Volume size | `8Gi` |
| `dashboard.persistentVolume.storageClassName` | Chaos Dashboard data Persistent Volume Storage Class | `standard` |
| `dashboard.persistentVolume.mountPath` | Chaos Dashboard data Persistent Volume mount root path | `/data` |
| `dashboard.persistentVolume.subPath` | Subdirectory of Chaos Dashboard data Persistent Volume to mount | `` |
| `dashboard.envFollowKubernetesPattern` | Additional environment variables in Kubernetes format, including Secret references | `[]` |
| `dashboard.envFrom` | Additional Secret and ConfigMap environment sources | `[]` |
| `dashboard.env` | The keys within the `env` map are mounted as environment variables on the Chaos Dashboard pod | `` |
| `dashboard.env.LISTEN_HOST` | The address which chaos-dashboard would listen on. | `0.0.0.0` |
| `dashboard.env.LISTEN_PORT` | The port which chaos-dashboard would listen on. | `2333` |
| `dashboard.env.METRIC_HOST` | The address which metrics endpoints would listen on. | `0.0.0.0` |
| `dashboard.env.METRIC_PORT` | The address which metrics endpoints would listen on. | `2334` |
| `dashboard.env.DATABASE_DRIVER` | The db driver used for Chaos Dashboard, support db: sqlite3, mysql, postgres | `sqlite3` |
| `dashboard.env.DATABASE_DATASOURCE` | (**Deprecated**, use `dashboard.databaseSecretName` instead) Database DSN used for Chaos Dashboard | `/data/core.sqlite` |
| `dashboard.env.CLEAN_SYNC_PERIOD` | Set the sync period to clean up archived data | `12h` |
| `dashboard.env.TTL_EVENT` | Set TTL of archived event data | `168h` |
| `dashboard.env.TTL_EXPERIMENT` | Set TTL of archived experiment data | `336h` |
| `dashboard.env.TTL_SCHEDULE` | Set TTL of archived schedule data | `336h` |
| `dashboard.env.TTL_WORKFLOW` | Set TTL of archived workflow data | `336h` |
| `dashboard.ingress.enabled` | Enable the use of the ingress controller to access the dashboard | `false` |
| `dashboard.ingress.certManager` | Enable Cert-Manager for ingress | `false` |
| `dashboard.ingress.annotations` | Annotations for the dashboard Ingress | `{}` |
| `dashboard.ingress.hosts[0].name` | Hostname to your dashboard installation | `dashboard.local` |
| `dashboard.ingress.hosts[0].tls` | Utilize TLS backend in ingress | `false` |
| `dashboard.ingress.hosts[0].tlsHosts` | Array of TLS hosts for ingress record (defaults to `ingress.hosts[0].name` if `nil`) | `nil` |
| `dashboard.ingress.hosts[0].tlsSecret` | TLS Secret (certificates) | `dashboard.local-tls` |
| `dashboard.ingress.paths` | Paths that map requests to chaos dashboard | `["/"]` |
| `dashboard.ingress.apiVersionOverrides` | Override apiVersion of ingress rendered by this helm chart | `` |
| `dashboard.ingress.ingressClassName` | Defines which ingress controller will implement the resource | `` |
| `dashboard.httpRoute.enabled` | Creates a dashboard Gateway API HTTPRoute | `false` |
| `dnsServer.create` | Enable DNS Server which required by DNSChaos | `true` |
| `dnsServer.serviceAccount` | Name of serviceaccount for chaos-dns-server. | `chaos-dns-server` |
| `dnsServer.image.registry` | Override global registry, empty value means using the global images.registry | `` |
| `dnsServer.image.repository` | Repository part for image of chaos-dns-server | `chaos-mesh/chaos-coredns` |
| `dnsServer.image.tag` | Override global tag, empty value means using the global images.tag | `v0.2.8` |
| `dnsServer.imagePullPolicy` | Image pull policy | `IfNotPresent` |
| `dnsServer.priorityClassName` | Customized priorityClassName for chaos-dns-server | `` |
| `dnsServer.nodeSelector` | Node labels for chaos-dns-server pod assignment | `` |
| `dnsServer.tolerations` | Toleration labels for chaos-dns-server pod assignment | `[]` |
| `dnsServer.podAnnotations` | Pod annotations of chaos-dns-server | `` |
| `dnsServer.name` | The service name of chaos-dns-server | `chaos-mesh-dns-server` |
| `dnsServer.grpcPort` | Grpc port for chaos-dns-server | `9288` |
| `dnsServer.resources` | CPU/Memory resource requests/limits for chaos-dns-server pod | `requests: { cpu: "100m", memory: "70Mi" }, limits:{}` |
| `dnsServer.env.LISTEN_HOST` | The address of chaos-dns-server listen on | `0.0.0.0` |
| `dnsServer.env.LISTEN_PORT` | The port of chaos-dns-server listen on | `53` |
| `prometheus.create` | Enable prometheus | `false` |
| `prometheus.serviceAccount` | The serviceAccount for prometheus | `prometheus` |
| `prometheus.image` | Docker image for prometheus | `prom/prometheus:v2.15.2` |
| `prometheus.imagePullPolicy` | Image pull policy | `IfNotPresent` |
| `prometheus.priorityClassName` | Custom priorityClassName for using pod priorities | `` |
| `prometheus.nodeSelector` | Node labels for prometheus pod assignment | `{}` |
| `prometheus.tolerations` | Toleration labels for prometheus pod assignment | `[]` |
| `prometheus.affinity` | Map of prometheus node/pod affinities | `{}` |
| `prometheus.podAnnotations` | Deployment prometheus annotations | `{}` |
| `prometheus.resources` | CPU/Memory resource requests/limits for prometheus pod | `requests: { cpu: "250m", memory: "512Mi" }, limits:{ cpu: "500m", memory: "1024Mi" }` |
| `prometheus.service.type` | Kubernetes Service type | `ClusterIP` |
| `prometheus.volume.storage` | Storage size of PVC | `2Gi` |
| `prometheus.volume.storageClassName` | Storage class of PVC | `standard` |
| `webhook.certManager.enabled` | Use cert-manager for the webhook and, unless external Secrets are specified, daemon certificates | `false` |
| `webhook.timeoutSeconds` | Timeout for admission webhooks in seconds | `5` |
| `webhook.FailurePolicy` | Defines how unrecognized errors and timeout errors from the admission webhook are handled | `Fail` |
| `webhook.CRDS` | Define a list of chaos types that implement admission webhook | `[podchaos,iochaos,timechaos,networkchaos,kernelchaos,stresschaos,awschaos,azurechaos,gcpchaos,dnschaos,jvmchaos,schedule,workflow,httpchaos,bnlockchaos,physicalmachinechaos,phsicalmachine,statuscheck]` |
| `bpfki.create` | Enable chaos-kernel | `false` |
| `bpfki.image.registry` | Override global registry, empty value means using the global images.registry | `` |
| `bpfki.image.repository` | Repository part for image of chaos-kernel | `chaos-mesh/chaos-kernel` |
| `bpfki.image.tag` | Override global tag, empty value means using the global images.tag | `` |
| `bpfki.imagePullPolicy` | Image pull policy | `IfNotPresent` |
| `bpfki.grpcPort` | The port which grpc server listens on | `50051` |
| `bpfki.resources` | CPU/Memory resource requests/limits for chaos-kernel container | `{}` |
| `chaosDlv.enable` | Create sidecar remote debugging container | `false` |
| `chaosDlv.image.registry` | Override global registry, empty value means using the global images.registry | `false` |
| `chaosDlv.repository` | Repository part for image of chaos-dlv | `chaos-mesh/chaos-dlv` |
| `chaosDlv.tag` | Override global tag, empty value means using the global images.tag | `false` |
| `chaosDlv.imagePullPolicy` | Image pull policy | `IfNotPresent` |

Specify each parameter using the `--set key=value[,key=value]` argument to `helm install`. For example,

```console
# helm 2.X
helm install helm/chaos-mesh --name=chaos-mesh --namespace=chaos-mesh
# helm 3.X
helm install chaos-mesh helm/chaos-mesh --namespace=chaos-mesh
```

The above command enable the Chaos Dashboard.

Alternatively, a YAML file that specifies the values for the parameters can be provided while installing the chart. For example,

```console
# helm 2.X
helm install helm/chaos-mesh --name=chaos-mesh --namespace=chaos-mesh -f values.yaml
# helm 3.X
helm install chaos-mesh helm/chaos-mesh --namespace=chaos-mesh -f values.yaml
```

> **Tip**: You can use the default [values.yaml](values.yaml)

## Configuration and installation details

### Dashboard authentication

GCP authentication is configured under `dashboard.gcpSecurityMode`. Use inline credentials or set `existingSecret` to a Secret containing `GCP_CLIENT_ID` and `GCP_CLIENT_SECRET`.

To keep the client ID in values while reading the client secret from a custom Secret key, use `dashboard.envFollowKubernetesPattern`:

```yaml
dashboard:
  gcpSecurityMode:
    enabled: true
    clientId: dashboard-client
  envFollowKubernetesPattern:
    - name: GCP_CLIENT_SECRET
      valueFrom:
        secretKeyRef:
          name: dashboard-auth
          key: client-secret
```

`dashboard.envFollowKubernetesPattern` accepts Kubernetes `EnvVar` entries. `dashboard.env` accepts scalar values and converts names to uppercase. Explicit entries in either field replace the corresponding inline `GCP_CLIENT_ID` or `GCP_CLIENT_SECRET` variable. Define each name only once across these two fields.

To import additional environment variables from Secrets or ConfigMaps, set `dashboard.envFrom`:

```yaml
dashboard:
  envFrom:
    - configMapRef:
        name: dashboard-config
    - secretRef:
        name: dashboard-extra
```

These entries are appended after the authentication `existingSecret` reference. Variables in `env`, including generated inline authentication values, take precedence over `envFrom`. Use `envFollowKubernetesPattern` for individual authentication credentials or `existingSecret` for a complete authentication configuration.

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

### Certificate management

#### Default Helm installs

Helm issues the daemon server and controller client certificates together. The initial self-signed CA also signs the default webhook certificate. You can supply `webhook.caBundlePEM`, `webhook.crtPEM`, and `webhook.keyPEM` together for the webhook. Subsequent webhook issuance is independent of the daemon pair. The controller and the separate Chaosd client may still change on upgrade.

Live Helm upgrades need permission to get both daemon Secrets. Helm reuses the pair if the checksum of both Secrets' data and the five-year expiry recorded on the server Secret still match and the expiry has not passed. This detects changes to chart-issued credentials. Helm cannot validate arbitrary X.509 chains. Protect write access to the Secrets and annotations. Missing, modified, expired or legacy pairs without this metadata are reissued together under a new CA. Lookup errors fail the upgrade. Helm does not schedule renewals.

**Plan a maintenance window for the first upgrade.** Removing the old random Pod annotation can roll the daemon once. Use a daemon image with certificate reload support before relying on in-place updates. Changing the image, arguments or mounted Secret names still changes the Pod template.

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

### Using cert-manager for certificate management

[Cert-manager](https://github.com/jetstack/cert-manager) may be the default in the K8s world for certificate management now. If you want to install Cert-manager using the [Helm](https://helm.sh) package manager, please refer to the [official documents](https://github.com/jetstack/cert-manager/tree/master/deploy/charts/cert-manager).

Example for deploy Cert-manager

```bash
helm repo add jetstack https://charts.jetstack.io
helm repo update

# if Kubernetes > 1.18/Helm 3.2
helm install cert-manager jetstack/cert-manager --namespace cert-manager --create-namespace --version v1.6.1 --set installCRDs=true

# else
kubectl apply -f https://github.com/jetstack/cert-manager/releases/download/v1.6.1/cert-manager.crds.yaml
helm install cert-manager jetstack/cert-manager --namespace cert-manager --create-namespace --version v1.6.1
```

In case you want to using Cert-manager for certificate management, you can use the `webhook.certManager.enabled` property.

```yaml
webhook:
  certManager:
    enabled: true
```

The webhook's cert and the [MutatingAdmissionWebhook](https://kubernetes.io/docs/reference/access-authn-authz/admission-controllers/#mutatingadmissionwebhook)'s `caBundle` property will be managed by the [Certificate](https://cert-manager.io/docs/usage/certificate/) of Cert-manager.

In case your Cert-manager's option `enable-certificate-owner-ref` is true, it means that deleting a certificate resource will also delete its secret.

The Cert-manager's option `enable-certificate-owner-ref` refer to the following:

> <https://github.com/jetstack/cert-manager/issues/296>
>
> <https://github.com/jetstack/cert-manager/pull/819>

You can install your Cert-manager looks like this.

```bash
helm install cert-manager jetstack/cert-manager --namespace cert-manager --version v0.13.1 --set extraArgs={"--enable-certificate-owner-ref"="true"}
```
