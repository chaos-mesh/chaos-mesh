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

from fnmatch import fnmatchcase
from pathlib import Path
import subprocess
import unittest

import select_e2e_focus as sel

ALL_LABELS = [group.label for group in sel.FOCUS_GROUPS]
REPO_ROOT = Path(__file__).resolve().parents[2]


class SelectE2EFocusTest(unittest.TestCase):
    def test_empty_or_invalid_inputs_fall_back_to_full_matrix(self):
        for value in ([], None, "api/v1alpha1/podchaos_types.go", [123]):
            self.assertEqual(sel.select_focus(value), ALL_LABELS)

    def test_no_e2e_paths_skip_e2e(self):
        cases = [
            # Pure PhysicalMachine / PhysicalMachineChaos changes
            [
                "api/v1alpha1/physical_machine_chaos_types.go",
                "api/v1alpha1/physical_machine_chaos_webhook.go",
                "api/v1alpha1/physical_machine_types.go",
                "controllers/chaosimpl/physicalmachinechaos/impl.go",
                "pkg/selector/physicalmachine/selector.go",
                "helm/chaos-mesh/crds/chaos-mesh.org_physicalmachinechaos.yaml",
            ],
            # Cloud / Block / Kernel chaos
            [
                "api/v1alpha1/awschaos_types.go",
                "controllers/chaosimpl/awschaos/impl.go",
                "api/v1alpha1/azurechaos_webhook.go",
                "api/v1alpha1/gcpchaos_types.go",
                "api/v1alpha1/blockchaos_webhook.go",
                "pkg/chaosdaemon/blockchaos_server_linux.go",
                "pkg/chaosdaemon/helper/blockchaos.go",
                "cmd/chaos-daemon-helper/main.go",
                "api/v1alpha1/kernelchaos_types.go",
                "pkg/chaoskernel/pb/bpfki.proto",
            ],
            # PR #5382: StatusCheck only
            [
                "controllers/statuscheck/fx.go",
                "controllers/statuscheck/manager.go",
            ],
            # Schedule & multicluster
            [
                "api/v1alpha1/schedule_webhook.go",
                "controllers/schedule/cron/controller.go",
                "api/v1alpha1/remote_cluster_types.go",
                "controllers/multicluster/remotecluster/controller.go",
            ],
            # PR #5406: Dashboard only
            [
                "pkg/dashboard/core/workflow.go",
                "cmd/chaos-dashboard/main.go",
                "pkg/config/dashboard.go",
            ],
            # Non-E2E manifests, generators, and test-only helpers
            [
                "config/crd/bases/chaos-mesh.org_podchaos.yaml",
                "manifests/crd.yaml",
                "pkg/dashboard/swaggerdocs/swagger.json",
                "cmd/chaos-builder/main.go",
                "controllers/utils/test/manager/test_manager.go",
            ],
        ]
        for files in cases:
            with self.subTest(files=files):
                self.assertEqual(sel.select_focus(files), [])

    def test_pr_5407_selects_only_jvmchaos(self):
        # PR #5407 modified jvmchaos_types.go (embedded by PhysicalMachineChaos)
        # alongside physical_machine_chaos_{types,webhook}.go.
        files = [
            "api/v1alpha1/jvmchaos_types.go",
            "api/v1alpha1/physical_machine_chaos_types.go",
            "api/v1alpha1/physical_machine_chaos_webhook.go",
        ]
        self.assertEqual(sel.select_focus(files), ["[Basic] [JVMChaos]"])

    def test_pr_5381_selects_httpchaos_and_jvmchaos(self):
        # PR #5381 changed HTTPChaos webhook/types and regenerated CRDs & swaggerdocs.
        # Workflow CRDs are exercised by [Basic] [JVMChaos].
        files = [
            "api/v1alpha1/httpchaos_webhook.go",
            "api/v1alpha1/podhttpchaos_types.go",
            "config/crd/bases/chaos-mesh.org_httpchaos.yaml",
            "config/crd/bases/chaos-mesh.org_podhttpchaos.yaml",
            "config/crd/bases/chaos-mesh.org_schedules.yaml",
            "config/crd/bases/chaos-mesh.org_workflownodes.yaml",
            "config/crd/bases/chaos-mesh.org_workflows.yaml",
            "helm/chaos-mesh/crds/chaos-mesh.org_httpchaos.yaml",
            "helm/chaos-mesh/crds/chaos-mesh.org_podhttpchaos.yaml",
            "helm/chaos-mesh/crds/chaos-mesh.org_schedules.yaml",
            "helm/chaos-mesh/crds/chaos-mesh.org_workflownodes.yaml",
            "helm/chaos-mesh/crds/chaos-mesh.org_workflows.yaml",
            "manifests/crd.yaml",
            "pkg/dashboard/swaggerdocs/docs.go",
            "pkg/dashboard/swaggerdocs/swagger.json",
            "pkg/dashboard/swaggerdocs/swagger.yaml",
        ]
        self.assertEqual(
            sel.select_focus(files),
            [
                "[Graceful-Shutdown] [HTTPChaos]",
                "[Basic] [HTTPChaos]",
                "[Basic] [JVMChaos]",
            ],
        )

    def test_dedicated_chaos_paths_select_expected_groups(self):
        cases = [
            (
                ["api/v1alpha1/podchaos_webhook.go"],
                ["[Basic] [PodChaos]"],
            ),
            (
                ["api/v1alpha1/dnschaos_type.go"],
                ["[Basic] [DNSChaos]"],
            ),
            (
                ["api/v1alpha1/stresschaos_types.go"],
                ["[Basic] [StressChaos]"],
            ),
            (
                ["pkg/time/time_skew_linux.go", "pkg/ptrace/ptrace_linux.go", "cmd/watchmaker/main_linux.go"],
                ["[Basic] [TimeChaos]"],
            ),
            (
                ["pkg/chaosdaemon/tasks/task_manager.go"],
                ["[Basic] [TimeChaos]"],
            ),
            (
                ["controllers/chaosimpl/iochaos/podiochaosmanager/transaction.go"],
                ["[Graceful-Shutdown] [IOChaos]", "[Basic] [IOChaos]"],
            ),
            (
                ["pkg/netem/convert.go", "api/v1alpha1/podnetworkchaos_types.go"],
                ["[Basic] [NetworkChaos]"],
            ),
            (
                ["pkg/chaosdaemon/containerfs/root.go"],
                ["[Basic] [DNSChaos]", "[Basic] [JVMChaos]"],
            ),
            (
                ["pkg/workflow/controllers/chaos_node_reconciler.go"],
                ["[Basic] [JVMChaos]"],
            ),
        ]
        for files, expected in cases:
            with self.subTest(files=files):
                self.assertEqual(sel.select_focus(files), expected)

    def test_shared_and_unknown_paths_fall_back_to_full_matrix(self):
        shared_paths = [
            "api/v1alpha1/common_types.go",
            "api/v1alpha1/zz_generated.chaosmesh.go",
            "api/genericwebhook/webhook.go",
            "controllers/common/records/controller.go",
            "controllers/fx.go",
            "controllers/chaosimpl/fx.go",
            "pkg/chaosdaemon/server.go",
            "pkg/chaosdaemon/iptables_mode.go",
            "pkg/bpm/bpm.go",
            "pkg/fusedev/fusedev_linux.go",
            "pkg/mock/mock.go",
            "e2e-test/e2e/e2e.go",
            "unclassified/new_file.go",
        ]
        for path in shared_paths:
            with self.subTest(path=path):
                self.assertEqual(sel.select_focus([path]), ALL_LABELS)
                self.assertEqual(
                    sel.select_focus(["api/v1alpha1/physical_machine_chaos_types.go", path]),
                    ALL_LABELS,
                )

    def test_patterns_are_disjoint_and_match_tracked_files(self):
        tracked = subprocess.check_output(
            ["git", "ls-files"], cwd=REPO_ROOT, text=True
        ).splitlines()

        all_focus_patterns = [
            pattern for group in sel.FOCUS_GROUPS for pattern in group.paths
        ]
        for pattern in all_focus_patterns:
            with self.subTest(focus_pattern=pattern):
                self.assertTrue(
                    any(fnmatchcase(path, pattern) for path in tracked),
                    f"FOCUS_GROUPS pattern matches no tracked file: {pattern}",
                )

        for pattern in sel.NO_E2E_PATHS:
            with self.subTest(no_e2e_pattern=pattern):
                self.assertTrue(
                    any(fnmatchcase(path, pattern) for path in tracked),
                    f"NO_E2E_PATHS pattern matches no tracked file: {pattern}",
                )

        overlap = [
            path
            for path in tracked
            if any(fnmatchcase(path, p) for p in all_focus_patterns)
            and any(fnmatchcase(path, p) for p in sel.NO_E2E_PATHS)
        ]
        self.assertEqual(overlap, [], f"Paths matched both FOCUS_GROUPS and NO_E2E_PATHS: {overlap}")


if __name__ == "__main__":
    unittest.main()
