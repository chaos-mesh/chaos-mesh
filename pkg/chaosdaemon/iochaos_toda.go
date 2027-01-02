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

import "github.com/chaos-mesh/chaos-mesh/api/v1alpha1"

type todaTimestamp struct {
	Sec  int64 `json:"secs_since_epoch"`
	Nsec int64 `json:"nanos_since_epoch"`
}

type todaIOChaosAction struct {
	v1alpha1.IOChaosAction
	Atime *todaTimestamp `json:"atime,omitempty"`
	Mtime *todaTimestamp `json:"mtime,omitempty"`
	Ctime *todaTimestamp `json:"ctime,omitempty"`
}

func todaUpdateParams(actions []v1alpha1.IOChaosAction) []any {
	converted := make([]todaIOChaosAction, len(actions))
	for i, action := range actions {
		converted[i].IOChaosAction = action
		if attr := action.AttrOverrideSpec; attr != nil {
			converted[i].Atime = (*todaTimestamp)(attr.Atime)
			converted[i].Mtime = (*todaTimestamp)(attr.Mtime)
			converted[i].Ctime = (*todaTimestamp)(attr.Ctime)
		}
	}
	return []any{converted}
}
