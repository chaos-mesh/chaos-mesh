# Monitoring Chaos Mesh

Chaos Mesh components expose built-in metrics for monitoring with [Prometheus](https://prometheus.io/).

## Configure with Prometheus Operator

With Prometheus Operator, you can monitor Chaos Mesh components using `ServiceMonitor` CRDs.

If you install Chaos Mesh with Helm, you can enable built-in `ServiceMonitor` rendering directly via `serviceMonitor.enabled=true` (see [helm/chaos-mesh/README.md](../../helm/chaos-mesh/README.md#prometheus-operator-servicemonitors)). For standalone manifests, reference examples are provided under `prometheus-operator/`.

## Configure with Prometheus Kubernetes Service Discovery

Chaos Mesh Services include `prometheus.io/scrape` annotations for annotation-based Prometheus Kubernetes service discovery.

A configuration example is provided under `prometheus-kubernetes-service-discovery/`.

## Setup Grafana Dashboard

There are several Grafana Dashboards available for monitoring Chaos Mesh components:

- Chaos Mesh Overview, [repository copy](grafana/chaos-mesh-overview.json) (also available from [Grafana Dashboard 15918](https://grafana.com/grafana/dashboards/15918))
- Chaos Mesh | Chaos Daemon, [Grafana Dashboard](https://grafana.com/grafana/dashboards/15919)

And there are also other dashboards available for monitoring [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime), which drives Chaos Mesh:

- Controller Runtime Controllers Detail, [Grafana Dashboard](https://grafana.com/grafana/dashboards/15920)
- Controller Runtime Webhooks Detail, [Grafana Dashboard](https://grafana.com/grafana/dashboards/15921)
