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

package chaosdaemon

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func TestTodaUpdateParams(t *testing.T) {
	var actions []v1alpha1.IOChaosAction
	require.NoError(t, json.Unmarshal([]byte(`[
		{"type":"attrOverride","path":"/data/file","percent":100,"size":0,
		 "atime":{"sec":0,"nsec":0},"mtime":{"sec":1700000000,"nsec":123},"ctime":{"sec":1700000001,"nsec":456}},
		{"type":"attrOverride","path":"/data/other","percent":100,"mtime":{"sec":1700000002,"nsec":0}},
		{"type":"latency","path":"/data/file","percent":50,"methods":["write"],"latency":"100ms"}
	]`), &actions))

	params, err := json.Marshal(todaUpdateParams(actions))
	require.NoError(t, err)
	require.JSONEq(t, `[[
		{"type":"attrOverride","path":"/data/file","percent":100,"size":0,
		 "atime":{"secs_since_epoch":0,"nanos_since_epoch":0},
		 "mtime":{"secs_since_epoch":1700000000,"nanos_since_epoch":123},
		 "ctime":{"secs_since_epoch":1700000001,"nanos_since_epoch":456}},
		{"type":"attrOverride","path":"/data/other","percent":100,
		 "mtime":{"secs_since_epoch":1700000002,"nanos_since_epoch":0}},
		{"type":"latency","path":"/data/file","percent":50,"methods":["write"],"latency":"100ms"}
	]]`, string(params))
}
