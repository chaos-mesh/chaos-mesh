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

package genericwebhook

import "testing"

func TestGetDefaulterGuardsNilAndUnconvertible(t *testing.T) {
	if got := getDefaulter(nil, "nonexistent", false); got != nil {
		t.Fatalf("expected nil for nil obj, got %v", got)
	}

	// Unknown webhook name should not panic on nil reflect.Type
	x := 42
	if got := getDefaulter(&x, "unknown-webhook-name", true); got != nil {
		t.Fatalf("expected nil for unknown webhook, got %v", got)
	}
}
