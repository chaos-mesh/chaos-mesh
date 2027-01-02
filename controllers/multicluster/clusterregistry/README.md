# Multicluster controller registry

This package manages one in-process controller-runtime manager for each configured remote cluster. It is part of a larger multicluster flow involving:

- `remotecluster`, which reads a `RemoteCluster` resource, installs or upgrades Chaos Mesh in the remote cluster through Helm, and starts or stops the remote manager;
- `remotechaos`, which watches management-cluster chaos objects with a non-empty remote-cluster field and creates or deletes their remote copies;
- `clusterregistry`, which owns the remote Fx applications, managers, and clients; and
- `remotechaosmonitor`, which runs inside each remote manager and mirrors remote status/finalizers back to the management-cluster object.

The common local chaos pipeline filters out objects whose remote-cluster field is non-empty. The copied remote object has that field cleared, so the remote cluster's normal Chaos Mesh controllers execute it.

## Registry lifecycle

`RemoteClusterRegistry` exposes:

- `Ensure(ctx, name, kubeconfig)` — starts a manager or replaces it when the decoded kubeconfig changes;
- `Spawn(name, restConfig)` — starts a manager only when its name is unregistered;
- `Stop(ctx, name)` — stops the manager and removes it from the registry;
- `WithClient(name, callback)` — runs a callback with a live, uncached remote-cluster client.

Entries are keyed by remote-cluster name:

- `Ensure` stores an independent kubeconfig snapshot, keeps a ready manager running when the configuration is unchanged, and validates a changed configuration before replacing the old manager (invalid config leaves the existing manager running).
- Starting or stopping entries reject `Ensure`, `Spawn`, and `WithClient` with `ErrBusy`; `Spawn` returns `ErrAlreadyExist` for a ready entry; `Stop` and `WithClient` return `ErrNotExist` for an unknown name.
- Failed startup cleans up and permits retry; a shutdown error keeps the name unavailable and is returned by subsequent `Ensure` and `Stop` calls.

The `remotecluster` reconciler ensures its cleanup finalizer before external operations and calls `Ensure` for every live `RemoteCluster`, rebuilding managers after a controller restart. Helm install/upgrade runs only when `.metadata.generation` advances; Secret changes refresh the connection without migrating an existing Helm release. Deletion sets `Ready=False`, stops the manager, runs Helm cleanup, and removes only its own finalizer once cleanup succeeds.

`RemoteCluster` sets `Ready=True` once setup for the current generation and manager registration succeed, and `Ready=False` with a stable reason on setup failure (preserving the last successful installation status and observed generation). `Ready` reflects the latest reconciliation rather than continuous API connectivity or remote workload health.

## Remote Fx application

The shared startup path constructs a separate Fx application for the remote cluster. It supplies:

- the remote `*rest.Config`;
- the remote cluster name as `name:"cluster-name"`;
- the main manager's client as `name:"manage-client"`;
- a controller-runtime scheme containing the registered Chaos Mesh objects; and
- an unnamed manager and client configured for the remote cluster.

The remote manager currently:

- disables metrics serving;
- disables leader election;
- permits reuse of stable controller names after a manager stops;
- does not register admission webhooks; and
- loads `remotechaosmonitor.Module` to watch remote chaos objects.

The Fx lifecycle starts the manager with a cancelable context and waits for it to stop during `app.Stop`.

## Client identities

Inside a remote-controller Fx module:

| Dependency | Cluster |
| --- | --- |
| unnamed `client.Client` | Remote cluster watched by that manager |
| `client.Client name:"manage-client"` | Main management cluster |
| `string name:"cluster-name"` | Registry key for the remote cluster |

Keep these identities explicit in Fx annotations. Mixing the two clients can create or delete resources in the wrong cluster.

From a management-cluster reconciler, use `WithClient` for a short operation against the remote cluster:

```go
err := registry.WithClient(clusterName, func(remoteClient client.Client) error {
    return remoteClient.Get(ctx, key, object)
})
```

`WithClient` serializes callbacks per cluster (without blocking other clusters) and returns `ErrBusy` if a callback is already active. The registry lock is released before running callbacks or lifecycle transitions. Callbacks must not perform unbounded work, stop the same cluster, or recursively call `WithClient` on it.

Remote chaos forwarding runs 4 workers per chaos kind with a 10-second reconciliation context and an uncached HTTP client/discovery mapper capped at 10 seconds (preserving any stricter REST timeout). The remote manager and monitor controllers keep the original REST timeout and cached client. API failures, missing registrations, and `ErrBusy` trigger rate-limited retries; deletion rechecks after 1 second. Local finalizers remain until a live remote read confirms absence or forwarding no longer owns the remote experiment.

## Registering another remote reconciler

To add a controller that runs in every remote manager:

1. create a package with an Fx module that provides its reconciler and invokes its bootstrap;
2. accept the unnamed client for remote-cluster operations;
3. request the named management client or cluster name only when required;
4. add the module to the Fx application in the registry startup path, alongside `remotechaosmonitor.Module`; and
5. add tests that prove resources are read from and written to the intended cluster.

Use `controllers/multicluster/remotechaosmonitor/fx.go` as the active registration example. `remotepodreconciler.Module` exists in the tree but is not currently included in the remote application, so it is not an example of an active remote controller.

If the new controller requires webhooks, metrics, leader election, a no-cache reader, or another typed client, add those dependencies deliberately to the remote application; they are not inherited automatically from the main manager.

## Security and shutdown

With `clusterScoped=false`, the kubeconfig Secret must live in the installation namespace or `controllerManager.targetNamespace` (both are watched for credential changes). References to other namespaces fail with `Ready=False` (`SecretNamespaceNotAllowed`) and stop any active connection; restore an allowed reference before deleting the `RemoteCluster` so Helm cleanup can run.

Grant the referenced kubeconfig only the permissions needed for Helm operations and remote reconcilers.

`Stop` closes admission, waits for any active callback, cancels the remote manager, and waits for it to exit. Concurrent callers share one shutdown operation. If a caller's context expires before shutdown finishes, the cluster name remains reserved until shutdown completes (or stays unavailable if shutdown errors). The manager starts in the Fx `OnStart` hook, and controller code should honor its reconcile context so shutdown completes promptly.

Focused validation:

```bash
go test ./controllers/multicluster/...
```
