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
    "controllers/chaosimpl/iochaos/*",
    "controllers/podiochaos/*",
    "pkg/chaosdaemon/iochaos_*.go",
    "e2e-test/e2e/chaos/iochaos/*",
)
HTTPCHAOS_PATHS = (
    "controllers/chaosimpl/httpchaos/*",
    "controllers/podhttpchaos/*",
    "pkg/chaosdaemon/httpchaos_*.go",
    "pkg/chaosdaemon/tproxyconfig/*",
    "e2e-test/e2e/chaos/httpchaos/*",
)
GRACEFUL_SHUTDOWN_TEST = "e2e-test/e2e/chaos/graceful-shutdown.go"
BASIC_TEST = "e2e-test/e2e/chaos/basic.go"

FOCUS_GROUPS = (
    FocusGroup("[Graceful-Shutdown] [IOChaos]", (*IOCHAOS_PATHS, GRACEFUL_SHUTDOWN_TEST)),
    FocusGroup("[Graceful-Shutdown] [HTTPChaos]", (*HTTPCHAOS_PATHS, GRACEFUL_SHUTDOWN_TEST)),
    FocusGroup("[Basic] [PodChaos]", (
        "controllers/chaosimpl/podchaos/*",
        "e2e-test/e2e/chaos/podchaos/*",
        "e2e-test/e2e-gherkin/features/podchaos.feature",
        "e2e-test/e2e-gherkin/steps/podchaos_steps.go",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [TimeChaos]", (
        "controllers/chaosimpl/timechaos/*",
        "pkg/chaosdaemon/time_server_*.go",
        "e2e-test/e2e/chaos/timechaos/*",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [IOChaos]", (*IOCHAOS_PATHS, BASIC_TEST)),
    FocusGroup("[Basic] [HTTPChaos]", (*HTTPCHAOS_PATHS, BASIC_TEST)),
    FocusGroup("[Basic] [Sidecar Config]", ("e2e-test/e2e/chaos/sidecar/*", BASIC_TEST)),
    FocusGroup("[Basic] [NetworkChaos]", (
        "controllers/chaosimpl/networkchaos/*",
        "controllers/podnetworkchaos/*",
        "pkg/chaosdaemon/tc_server.go",
        "pkg/chaosdaemon/ipset_server.go",
        "pkg/chaosdaemon/iptables_server.go",
        "pkg/chaosdaemon/netem/*",
        "e2e-test/e2e/chaos/networkchaos/*",
        "e2e-test/e2e-gherkin/features/networkchaos.feature",
        "e2e-test/e2e-gherkin/steps/networkchaos_steps.go",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [DNSChaos]", (
        "controllers/chaosimpl/dnschaos/*",
        "pkg/chaosdaemon/dns_server*.go",
        "e2e-test/e2e/chaos/dnschaos/*",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [StressChaos]", (
        "controllers/chaosimpl/stresschaos/*",
        "pkg/chaosdaemon/stress_server_*.go",
        "e2e-test/e2e/chaos/stresschaos/*",
        BASIC_TEST,
    )),
    FocusGroup("[Basic] [JVMChaos]", (
        "controllers/chaosimpl/jvmchaos/*",
        "pkg/chaosdaemon/jvm_server*.go",
        "e2e-test/e2e-gherkin/features/jvmchaos.feature",
        "e2e-test/e2e-gherkin/steps/jvmchaos_steps.go",
    )),
)


def select_focus(files):
    labels = [group.label for group in FOCUS_GROUPS]
    if not isinstance(files, list) or not files:
        return labels

    selected = set()
    for path in files:
        if not isinstance(path, str) or path.startswith(
            "controllers/chaosimpl/iochaos/podiochaosmanager/"
        ):
            return labels
        matches = {
            group.label for group in FOCUS_GROUPS
            if any(fnmatchcase(path, pattern) for pattern in group.paths)
        }
        if not matches:
            return labels
        selected.update(matches)
    return [label for label in labels if label in selected]


if __name__ == "__main__":
    try:
        files = json.loads(os.environ["E2E_FILES"])
    except json.JSONDecodeError:
        files = []
    with open(os.environ["GITHUB_OUTPUT"], "a") as output:
        print(f"focus={json.dumps(select_focus(files))}", file=output)
