# Chaos Mesh CRDs Helm Chart

This chart installs only the [Chaos Mesh](https://chaos-mesh.org) CustomResourceDefinitions (CRDs). It contains the same CRDs as the [`chaos-mesh`](../chaos-mesh/) chart, without any controller, daemon, dashboard, or webhook resources.

Use it when CRDs should be managed separately from the Chaos Mesh workloads, for example as a separate GitOps application with its own sync policy. On the `chaos-mesh` chart, set `crds.create=false` so its CRDs are not installed twice:

```bash
helm upgrade --install chaos-mesh-crds chaos-mesh/chaos-mesh-crds \
  --namespace chaos-mesh

helm upgrade --install chaos-mesh chaos-mesh/chaos-mesh \
  --namespace chaos-mesh \
  --create-namespace \
  --set crds.create=false
```

## CRD lifecycle

Each CRD carries the `helm.sh/resource-policy: "keep"` annotation, so Helm upgrades the CRDs with this release but does not delete them on uninstall. Deleting a CRD also deletes its custom resources, so treat CRD deletion as a separate, destructive operation.

## Development

The CRD files in [`files/crds/`](files/crds/) are generated from the API definitions under `api/` and `config/crd/bases/`, together with the copies in the `chaos-mesh` chart. After changing CRD API definitions, run `make generate` and inspect `config/crd/bases/`, both charts' `files/crds/` directories, and `manifests/crd.yaml` together. Do not edit the generated CRD files by hand.

```bash
helm lint helm/chaos-mesh-crds
helm template chaos-mesh-crds helm/chaos-mesh-crds --namespace chaos-mesh
```
