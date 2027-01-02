# Integration Test

## Preparation

Run commands from the repository root. Use a disposable Linux test host and Kubernetes cluster because these tests inject faults and change configuration. The physical-machine case starts `chaosd` on the host and ends by running `killall chaosd`.

The default suite requires a minikube cluster with the Docker driver, and locally built Chaos Mesh images loaded into its nodes. Install `minikube`, `docker`, `kubectl`, `helm`, `yq` v4, `openssl`, `curl`, `python3`, `envsubst`, `jq`, `ifconfig`, and `killall`. The physical-machine case runs an amd64 Linux `chaosd` binary and is skipped on aarch64.

The [CI workflow](../../.github/workflows/integration_test.yml) uses one job and one minikube cluster. It runs the default suite first, then OIDC in a separate step. See the workflow for image build and loading steps.

The `oidc` case deploys Keycloak, patches the minikube API server's OIDC settings, and reinstalls the dashboard with OIDC authentication. On a shared disposable cluster, run OIDC last. Reset the cluster before running the default suite again.

1. Install Chaos Mesh

   Install the chart with `images.registry=ghcr.io` to use the locally built images (add `--set chaosDaemon.runtime=containerd,chaosDaemon.socketPath=/run/containerd/containerd.sock` if minikube uses containerd):

   ```bash
   helm install --wait --create-namespace chaos-mesh helm/chaos-mesh -n=chaos-mesh \
     --set images.registry=ghcr.io,images.tag=latest,controllerManager.chaosdSecurityMode=false
   # Forward the dashboard port
   kubectl port-forward -n chaos-mesh svc/chaos-dashboard 2333:2333 &
   ```

2. Install localstack & AWS client (optional)

   LocalStack and the AWS CLI are required for the `aws` case, including a default suite run. Install them with:

   ```bash
   helm repo add localstack https://localstack.github.io/helm-charts
   helm upgrade --install localstack localstack/localstack --version 0.6.27 --set image.tag=4.14.0
   pip install awscli
   ```

   The `aws` case runs `aws configure set`, which would overwrite your default AWS CLI credentials and configuration. Before running this case or the default suite, use temporary files in the same shell:

   ```bash
   AWS_TEST_CONFIG_DIR=$(mktemp -d)
   export AWS_CONFIG_FILE="${AWS_TEST_CONFIG_DIR}/config"
   export AWS_SHARED_CREDENTIALS_FILE="${AWS_TEST_CONFIG_DIR}/credentials"
   ```

## Run the default suite

After preparing the case dependencies above, run the default suite. It excludes the OIDC case:

```bash
./test/integration_test/run.sh
```

Run OIDC with a separate command. Stop any existing dashboard port-forward first because the OIDC script starts its own. Extra arguments are passed directly to `helm upgrade --install`:

```bash
bash test/integration_test/oidc/run.sh --set images.registry=ghcr.io
```

## Run a specified test

To run one case, replace `${case_name}` with its directory name, such as `network` or `statuscheck`. Prepare only that case's dependencies:

```bash
./test/integration_test/run.sh ${case_name}
```
