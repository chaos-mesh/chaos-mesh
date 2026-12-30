// Copyright 2023 Chaos Mesh Authors.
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

package config

import (
	"testing"
	"time"

	"github.com/kelseyhightower/envconfig"
)

func TestChaosDashboardConfig(t *testing.T) {
	config := ChaosDashboardConfig{}
	err := envconfig.Process("", &config)
	if err != nil {
		t.Fatal("Error parsing empty ChaosDashboardConfig", err)
	}

	if config.ListenHost != "0.0.0.0" {
		t.Error("ListenHost is not set")
	}

	if config.ListenPort != 2333 {
		t.Error("ListenPort is not set")
	}

	if config.ClusterScoped != true {
		t.Error("ClusterScoped is not set")
	}

	if config.EnableFilterNamespace != false {
		t.Error("EnableFilterNamespace is not set")
	}

	if config.SecurityMode != true {
		t.Error("SecurityMode is not set")
	}

	if config.DNSServerCreate != true {
		t.Error("DNSServerCreate is not set")
	}
}

func TestTTLConfigWithStringTime(t *testing.T) {
	config := TTLConfigWithStringTime{}
	err := envconfig.Process("", &config)
	if err != nil {
		t.Fatal("Error parsing empty TTLConfigWithStringTime", err)
	}

	defaults := TTLConfigWithStringTime{
		ResyncPeriod:  "12h",
		EventTTL:      "168h",
		ExperimentTTL: "336h",
		ScheduleTTL:   "336h",
		WorkflowTTL:   "336h",
	}
	if config != defaults {
		t.Errorf("default TTL config = %+v, want %+v", config, defaults)
	}

	parsed, err := config.Parse()
	if err != nil {
		t.Fatal("Error parsing config", err)
	}
	want := TTLConfig{
		ResyncPeriod:  12 * time.Hour,
		EventTTL:      168 * time.Hour,
		ExperimentTTL: 336 * time.Hour,
		ScheduleTTL:   336 * time.Hour,
		WorkflowTTL:   336 * time.Hour,
	}
	if *parsed != want {
		t.Errorf("parsed TTL config = %+v, want %+v", *parsed, want)
	}
}
