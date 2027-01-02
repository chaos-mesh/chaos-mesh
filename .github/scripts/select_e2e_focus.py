#!/usr/bin/env python3
# Copyright 2026 Chaos Mesh Authors.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

import json
import os
from fnmatch import fnmatchcase
from typing import NamedTuple


class FocusGroup(NamedTuple):
    label: str
    paths: tuple[str, ...]


IOCHAOS_PATHS = (
    "api/v1alpha1/iochaos_*.go",
    "api/v1alpha1/podiochaos_*.go",
    "controllers/chaosimpl/iochaos/*",
    "controllers/podiochaos/*",
    "pkg/chaosdaemon/iochaos_*.go",
    "helm/chaos-mesh/crds/chaos-mesh.org_iochaos.yaml",
    "helm/chaos-mesh/crds/chaos-mesh.org_podiochaos.yaml",
    "e2e-test/e2e/chaos/iochaos/*",
)
HTTPCHAOS_PATHS = (
    "api/v1alpha1/httpchaos_*.go",
    "api/v1alpha1/podhttpchaos_*.go",
    "controllers/chaosimpl/httpchaos/*",
    "controllers/podhttpchaos/*",
    "pkg/chaosdaemon/httpchaos_*.go",
    "pkg/chaosdaemon/tproxyconfig/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_httpchaos.yaml",
    "helm/chaos-mesh/crds/chaos-mesh.org_podhttpchaos.yaml",
    "e2e-test/e2e/chaos/httpchaos/*",
)
GRACEFUL_SHUTDOWN_TEST = "e2e-test/e2e/chaos/graceful-shutdown.go"
BASIC_TEST = "e2e-test/e2e/chaos/basic.go"

FOCUS_GROUPS = (
    FocusGroup("[Graceful-Shutdown] [IOChaos]", (*IOCHAOS_PATHS, GRACEFUL_SHUTDOWN_TEST)),
    FocusGroup("[Graceful-Shutdown] [HTTPChaos]", (*HTTPCHAOS_PATHS, GRACEFUL_SHUTDOWN_TEST)),
    FocusGroup("[Basic] [PodChaos]", (
        "api/v1alpha1/podchaos_*.go",
        "controllers/chaosimpl/podchaos/*",
        "helm/chaos-mesh/crds/chaos-mesh.org_podchaos.yaml",
        "e2e-test/e2e/chaos/podchaos/*",
        "e2e-test/e2e-gherkin/features/podchaos.feature",
        "e2e-test/e2e-gherkin/steps/podchaos_steps.go",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [TimeChaos]", (
        "api/v1alpha1/timechaos_*.go",
        "controllers/chaosimpl/timechaos/*",
        "pkg/chaosdaemon/time_server_*.go",
        "pkg/chaosdaemon/tasks/*",
        "pkg/time/*",
        "pkg/ptrace/*",
        "cmd/watchmaker/*",
        "helm/chaos-mesh/crds/chaos-mesh.org_timechaos.yaml",
        "e2e-test/e2e/chaos/timechaos/*",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [IOChaos]", (*IOCHAOS_PATHS, BASIC_TEST)),
    FocusGroup("[Basic] [HTTPChaos]", (*HTTPCHAOS_PATHS, BASIC_TEST)),
    FocusGroup("[Basic] [Sidecar Config]", ("e2e-test/e2e/chaos/sidecar/*", BASIC_TEST)),
    FocusGroup("[Basic] [NetworkChaos]", (
        "api/v1alpha1/networkchaos_*.go",
        "api/v1alpha1/podnetworkchaos_*.go",
        "controllers/chaosimpl/networkchaos/*",
        "controllers/podnetworkchaos/*",
        "pkg/chaosdaemon/tc_server.go",
        "pkg/chaosdaemon/ipset_server.go",
        "pkg/chaosdaemon/iptables_server.go",
        "pkg/chaosdaemon/netem/*",
        "pkg/netem/*",
        "helm/chaos-mesh/crds/chaos-mesh.org_networkchaos.yaml",
        "helm/chaos-mesh/crds/chaos-mesh.org_podnetworkchaos.yaml",
        "e2e-test/e2e/chaos/networkchaos/*",
        "e2e-test/e2e-gherkin/features/networkchaos.feature",
        "e2e-test/e2e-gherkin/steps/networkchaos_steps.go",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [DNSChaos]", (
        "api/v1alpha1/dnschaos_*.go",
        "controllers/chaosimpl/dnschaos/*",
        "pkg/chaosdaemon/dns_server*.go",
        "pkg/chaosdaemon/containerfs/*",
        "helm/chaos-mesh/crds/chaos-mesh.org_dnschaos.yaml",
        "e2e-test/e2e/chaos/dnschaos/*",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [StressChaos]", (
        "api/v1alpha1/stresschaos_*.go",
        "controllers/chaosimpl/stresschaos/*",
        "pkg/chaosdaemon/stress_server_*.go",
        "helm/chaos-mesh/crds/chaos-mesh.org_stresschaos.yaml",
        "e2e-test/e2e/chaos/stresschaos/*",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [JVMChaos]", (
        "api/v1alpha1/jvmchaos_*.go",
        "api/v1alpha1/workflow*.go",
        "controllers/chaosimpl/jvmchaos/*",
        "controllers/utils/recorder/workflow.go",
        "pkg/chaosdaemon/jvm_server*.go",
        "pkg/chaosdaemon/containerfs/*",
        "pkg/workflow/*",
        "helm/chaos-mesh/crds/chaos-mesh.org_jvmchaos.yaml",
        "helm/chaos-mesh/crds/chaos-mesh.org_workflow*.yaml",
        "e2e-test/e2e-gherkin/features/jvmchaos.feature",
        "e2e-test/e2e-gherkin/steps/jvmchaos_steps.go",
    )),
)

# Paths not exercised by any E2E test suite (many are covered by unit or
# integration tests instead). On master pull requests, changes exclusively in
# these paths skip E2E, and mixed changes ignore them instead of falling back
# to the full matrix. Merge queue, release PRs, and manual runs still run the
# full matrix whenever E2E is triggered.
NO_E2E_PATHS = (
    # Chaos types without E2E suites
    "api/v1alpha1/physical_machine*.go",
    "controllers/chaosimpl/physicalmachinechaos/*",
    "pkg/selector/physicalmachine/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_physicalmachine*.yaml",
    "api/v1alpha1/awschaos_*.go",
    "controllers/chaosimpl/awschaos/*",
    "pkg/selector/aws/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_awschaos.yaml",
    "api/v1alpha1/azurechaos_*.go",
    "controllers/chaosimpl/azurechaos/*",
    "pkg/selector/azure/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_azurechaos.yaml",
    "api/v1alpha1/gcpchaos_*.go",
    "controllers/chaosimpl/gcpchaos/*",
    "pkg/selector/gcp/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_gcpchaos.yaml",
    "api/v1alpha1/blockchaos_*.go",
    "controllers/chaosimpl/blockchaos/*",
    "pkg/chaosdaemon/blockchaos_server_*.go",
    "pkg/chaosdaemon/helper/blockchaos.go",
    "cmd/chaos-daemon-helper/*",
    "pkg/selector/nodevolumepath/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_blockchaos.yaml",
    "api/v1alpha1/kernelchaos_*.go",
    "controllers/chaosimpl/kernelchaos/*",
    "pkg/chaoskernel/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_kernelchaos.yaml",
    # Control-plane subsystems without E2E suites
    "api/v1alpha1/statuscheck*.go",
    "controllers/statuscheck/*",
    "controllers/utils/recorder/statuscheck.go",
    "helm/chaos-mesh/crds/chaos-mesh.org_statuschecks.yaml",
    "api/v1alpha1/schedule_*.go",
    "controllers/schedule/*",
    "controllers/utils/recorder/schedule.go",
    "helm/chaos-mesh/crds/chaos-mesh.org_schedules.yaml",
    "api/v1alpha1/remote_cluster_*.go",
    "controllers/multicluster/*",
    "helm/chaos-mesh/crds/chaos-mesh.org_remoteclusters.yaml",
    # Dashboard (covered by unit and integration tests)
    "cmd/chaos-dashboard/*",
    "images/chaos-dashboard/*",
    "pkg/config/dashboard.go",
    "pkg/dashboard/*",
    # Non-E2E manifests, generators, and test-only helpers
    "config/crd/bases/*",
    "config/samples/*",
    "manifests/crd.yaml",
    "manifests/monitoring/*",
    "cmd/chaos-builder/*",
    "cmd/generate-makefile/*",
    "controllers/test/*",
    "controllers/utils/test/*",
    "pkg/testutils/*",
    "pkg/chaosdaemon/crclients/test/*",
)


def select_focus(files):
    labels = [group.label for group in FOCUS_GROUPS]
    if not isinstance(files, list) or not files:
        return labels

    selected = set()
    for path in files:
        if not isinstance(path, str):
            return labels
        matches = {
            group.label for group in FOCUS_GROUPS
            if any(fnmatchcase(path, pattern) for pattern in group.paths)
        }
        if matches:
            selected.update(matches)
            continue
        if any(fnmatchcase(path, pattern) for pattern in NO_E2E_PATHS):
            continue
        return labels
    return [label for label in labels if label in selected]


if __name__ == "__main__":
    try:
        files = json.loads(os.environ["E2E_FILES"])
    except json.JSONDecodeError:
        files = []
    focus = select_focus(files)
    print(f"Selected E2E focus groups ({len(focus)}): {json.dumps(focus)}")
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print(f"focus={json.dumps(focus)}", file=output)
