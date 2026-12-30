// Copyright 2021 Chaos Mesh Authors.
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

package expr

import "testing"

func TestEvalBool(t *testing.T) {
	tests := []struct {
		expression string
		env        map[string]any
		want       bool
		wantErr    bool
	}{
		{expression: "0 == 0", want: true},
		{expression: "0 != 0"},
		{expression: "exitCode == 0", env: map[string]any{"exitCode": 0}, want: true},
		{expression: `len(stdout) == 0 && stdout == ""`, env: map[string]any{"stdout": ""}, want: true},
		{expression: `obj.name == "foo"`, env: map[string]any{"obj": map[string]any{"name": "foo"}}, want: true},
		{expression: "0", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.expression, func(t *testing.T) {
			got, err := EvalBool(tt.expression, tt.env)
			if (err != nil) != tt.wantErr {
				t.Errorf("EvalBool() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("EvalBool() got = %v, want %v", got, tt.want)
			}
		})
	}
}
