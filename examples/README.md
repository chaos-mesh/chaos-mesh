# Chaos Mesh examples

Use a disposable cluster with Chaos Mesh installed. Check your kubectl context,
namespace, and selectors before applying a manifest. Choose one experiment at a
time. Some directories contain several experiments targeting the same workload.

- [Kubernetes experiments](#kubernetes-experiments)
- [Schedules, workflows, and status checks](#schedules-workflows-and-status-checks)
- [Physical machines and remote clusters](#physical-machines-and-remote-clusters)
- [Dashboard and Go client](#dashboard-and-go-client)
- [Try an HTTP response patch](#try-an-http-response-patch)

## Kubernetes experiments

Deploy the workload and experiment in the same namespace unless the selector
specifies another namespace. To stop an experiment, run `kubectl delete -f` with
the same manifest, namespace, and context before removing the workload.

| Type | Examples | Target or prerequisite |
| --- | --- | --- |
| PodChaos | [Pod kill](podchaos/pod-kill.yaml), [Pod failure](podchaos/pod-failure.yaml), [container kill](podchaos/container-kill.yaml) | TiKV Pods or the `prometheus` container in a monitor Pod. |
| StressChaos | [CPU load](stresschaos/burn-cpu.yaml), [out of memory](stresschaos/cause-pod-oom.yaml) | One TiKV Pod. The memory example tries to allocate 10 GB. |
| TimeChaos | [Clock shift](timechaos/time-shift.yaml) | One TiKV Pod. |
| DNSChaos | [Random answers](dnschaos/random.yaml), [static mappings](dnschaos/static.yaml) | Enable the Chaos DNS Server and prepare test Pods in `busybox`. |
| HTTPChaos | [Patch a response](httpchaos/patch-response.yaml) | Deploy [nginx](httpchaos/nginx.yaml). See the [walkthrough](#try-an-http-response-patch). |
| IOChaos | [Latency](iochaos/latency.yaml), [I/O errors](iochaos/fault.yaml), [attribute overrides](iochaos/attr-override.yaml) | Deploy [etcd](iochaos/etcd.yaml) and wait for the Deployment to become ready. |
| BlockChaos | [Block I/O delay](blockchaos/delay.yaml) | Use a test node with the `chaos_driver` module loaded. Create the [PV](blockchaos/hostpath-persistent-volume.yaml), then the [Pod and PVC](blockchaos/pod.yaml). |
| JVMChaos | [Exception](jvmchaos/jvm-exception-example.yaml), [return value](jvmchaos/jvm-return-example.yaml), [Byteman rule](jvmchaos/jvm-rule-data-example.yaml) | Create the `helloworld` namespace and deploy the [Java application](jvmchaos/app.yaml). |

### NetworkChaos

Check both ends of the connection. Most examples select TiKV as the source.
Replace external addresses and ports with destinations used by your test workload.

| Traffic | Examples |
| --- | --- |
| All outbound traffic from the selected Pod | [Delay](networkchaos/delay.yaml), [loss](networkchaos/loss.yaml), [duplication](networkchaos/duplicate.yaml), [corruption](networkchaos/corrupt.yaml), [bandwidth limit](networkchaos/bandwidth.yaml), [delay and loss](networkchaos/netem.yaml) |
| Traffic to selected Pods | [Delay across namespaces](networkchaos/delay-with-target.yaml), [delay and loss](networkchaos/netem-with-target.yaml), [partition](networkchaos/partition.yaml) |
| Traffic to external targets | [Delay](networkchaos/delay-with-external-targets.yaml), [partition](networkchaos/partition-with-external-targets.yaml), [reject connections](networkchaos/partition-reject.yaml) |

## Schedules, workflows, and status checks

| Type | Examples | Setup |
| --- | --- | --- |
| Schedule | [Pod kill every 5 seconds](schedule/pod-kill.yaml), [I/O delay every 10 minutes](schedule/io-delay.yaml) | Select TiKV or deploy [etcd](iochaos/etcd.yaml), respectively. Pause or delete the Schedule to stop new runs. |
| Workflow | [Serial](workflow/serial.yaml), [parallel](workflow/parallel.yaml), [conditional task](workflow/custom-task.yaml) | Prepare Pods labeled `app=hello-kubernetes`. The task prints `branch-b` for network delay. Change it to `branch-a` for CPU stress. |
| StatusCheck | [HTTP check](statuscheck/http.yaml), [check during network delay](workflow/status-check.yaml) | Deploy [nginx](httpchaos/nginx.yaml) in `default` or change the Service URL and workflow selector together. |

## Physical machines and remote clusters

- **PhysicalMachineChaos** — Set the chaosd URL in the [machine manifest](physicalmachinechaos/physical-machine.yaml)
  and register the machine. Choose a network delay [by name](physicalmachinechaos/network-delay-by-name.yaml)
  or [by label](physicalmachinechaos/network-delay-by-label.yaml). Set the device and destination IP before applying it.
- **RemoteCluster** — Deploy [nginx](remotecluster/deployment.yaml) on the remote cluster.
  On the management cluster, create the kubeconfig Secret referenced by the
  [RemoteCluster manifest](remotecluster/remote-cluster.yaml), check the chart version,
  and apply that manifest. Once the cluster is ready, apply [PodChaos](remotecluster/remote-podchaos.yaml)
  on the management cluster in the namespace matching the remote Deployment.

## Dashboard and Go client

- [Dashboard Ingress](dashboard/ingress-subpath.yaml) requires an ingress-nginx controller
  that accepts snippet annotations and the Dashboard Service in `chaos-mesh`.
- Run the [Go client](client-go/main.go) with `go run ./examples/client-go` from the repository
  root. It targets one Pod labeled `app=test-app-client-go` in `default` and deletes
  the experiment on exit.

## Try an HTTP response patch

Run these commands from the repository root. If `chaos-demo` already exists,
choose a new namespace throughout the example before continuing.
The client sends requests through the nginx Service before and during the experiment.

```sh
kubectl create namespace chaos-demo
kubectl -n chaos-demo apply -f examples/httpchaos/nginx.yaml
kubectl -n chaos-demo rollout status deployment/nginx
kubectl -n chaos-demo run client --image=busybox:1.37 --restart=Never -- sleep 600
kubectl -n chaos-demo wait --for=condition=Ready pod/client --timeout=1m
kubectl -n chaos-demo exec client -- wget -qO- http://nginx/
kubectl -n chaos-demo apply -f examples/httpchaos/patch-response.yaml
kubectl -n chaos-demo wait --for=condition=AllInjected httpchaos/nginx-http-patch --timeout=1m
kubectl -n chaos-demo exec client -- wget -qO- http://nginx/
kubectl -n chaos-demo delete -f examples/httpchaos/patch-response.yaml
kubectl delete namespace chaos-demo
```

The JSON `status` changes from `Running` to `Failed`.
