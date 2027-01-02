// Copyright 2026 Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package physicalmachinechaos

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

// buildChaosdAttackRequest converts a PhysicalMachineChaos action into a chaosd path and JSON body.
func buildChaosdAttackRequest(spec v1alpha1.PhysicalMachineChaosSpec) (path string, body []byte, err error) {
	// For example, disk-read-payload goes to /api/attack/disk with action "read-payload".
	action := string(spec.Action)
	kind, subAction, _ := strings.Cut(action, "-")

	data, err := json.Marshal(spec.ExpInfo)
	if err != nil {
		return "", nil, fmt.Errorf("marshal experiment info: %w", err)
	}

	// Preserve integer parameters such as kafka-fill.maxBytes when flattening the action.
	var info map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&info); err != nil {
		return "", nil, fmt.Errorf("decode experiment info: %w", err)
	}
	payload, ok := info[action].(map[string]any)
	if !ok {
		return "", nil, fmt.Errorf("missing configuration for action %q", action)
	}
	if spec.UID != nil {
		payload["uid"] = *spec.UID
	}
	if subAction != "" {
		payload["action"] = subAction
	}

	switch spec.Action {
	case v1alpha1.PMDiskFillAction:
		// chaosd defaults to true, so send false even when the CRD omits it.
		delete(payload, "fill-by-fallocate")
		payload["fallocate"] = spec.DiskFill.FillByFallocate
	case v1alpha1.PMJVMMySQLAction:
		if version, ok := payload["mysqlConnectorVersion"]; ok {
			payload["mysql-connector-version"] = version
			delete(payload, "mysqlConnectorVersion")
		}
		if sqlType, ok := payload["sqlType"]; ok {
			payload["sql-type"] = sqlType
			delete(payload, "sqlType")
		}
	}

	body, err = json.Marshal(payload)
	if err != nil {
		return "", nil, fmt.Errorf("marshal chaosd request: %w", err)
	}
	return "/api/attack/" + kind, body, nil
}
