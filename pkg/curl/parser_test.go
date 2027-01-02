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

package curl

import (
	"fmt"
	"testing"

	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func TestIsValidRenderedTask(t *testing.T) {
	tests := []struct {
		name     string
		template *v1alpha1.Template
		want     bool
	}{
		{
			name:     "task type with nil Task",
			template: &v1alpha1.Template{Type: v1alpha1.TypeTask},
			want:     false,
		},
		{
			name:     "task type with nil Container",
			template: &v1alpha1.Template{Type: v1alpha1.TypeTask, Task: &v1alpha1.Task{}},
			want:     false,
		},
		{
			name: "rendered task",
			template: &v1alpha1.Template{
				Type: v1alpha1.TypeTask,
				Task: &v1alpha1.Task{Container: &corev1.Container{Name: "foo" + nameSuffix}},
			},
			want: true,
		},
		{
			name: "task type with unrelated container name",
			template: &v1alpha1.Template{
				Type: v1alpha1.TypeTask,
				Task: &v1alpha1.Task{Container: &corev1.Container{Name: "foo"}},
			},
			want: false,
		},
		{
			name:     "non-task type",
			template: &v1alpha1.Template{Type: v1alpha1.TypeSerial},
			want:     false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			var got bool
			g.Expect(func() { got = IsValidRenderedTask(test.template) }).ShouldNot(Panic())
			g.Expect(got).Should(Equal(test.want))
		})
	}
}

func Example_parseCommands() {
	cmd := []string{"curl", "-i", "-s", "-L", "https://github.com/chaos-mesh/chaos-mesh"}
	flags, err := parseCommands(cmd)
	if err != nil {
		fmt.Println(err.Error())
	}

	fmt.Printf("%+v", flags)
	// Output: &{Method:GET URL:https://github.com/chaos-mesh/chaos-mesh Header:map[] Body: FollowLocation:true JSONContent:false}
}

func Example_parseCommands_withCustomHeader() {
	cmd := []string{"curl", "-i", "-s", "-L", "-H", "User-Agent: Go-http-client/1.1", "https://github.com/chaos-mesh/chaos-mesh"}
	flags, err := parseCommands(cmd)
	if err != nil {
		fmt.Println(err.Error())
	}

	fmt.Printf("%+v", flags)
	// Output: &{Method:GET URL:https://github.com/chaos-mesh/chaos-mesh Header:map[User-Agent:[Go-http-client/1.1]] Body: FollowLocation:true JSONContent:false}
}

func Example_parseCommands_postJson() {
	cmd := []string{"curl", "-i", "-s", "-X", "POST", "-d", "{\"foo\": \"bar\"}", "-H", "Content-Type: application/json", "https://jsonplaceholder.typicode.com/posts"}
	flags, err := parseCommands(cmd)
	if err != nil {
		fmt.Println(err.Error())
	}

	fmt.Printf("%+v", flags)
	// Output: &{Method:POST URL:https://jsonplaceholder.typicode.com/posts Header:map[] Body:{"foo": "bar"} FollowLocation:false JSONContent:true}
}

func TestParseCommandsRejectsInvalidCommands(t *testing.T) {
	tests := []struct {
		name    string
		command Commands
	}{
		{
			name:    "header without colon",
			command: []string{"curl", "-i", "-s", "-H", "User-Agent", "https://github.com/chaos-mesh/chaos-mesh"},
		}, {
			name:    "missing url",
			command: []string{"curl", "-i", "-s", "-L"},
		}, {
			name:    "empty url",
			command: []string{"curl", "-i", "-s", "-L", ""},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := NewWithT(t)
			var (
				flags *CommandFlags
				err   error
			)
			g.Expect(func() { flags, err = parseCommands(test.command) }).ShouldNot(Panic())
			g.Expect(err).Should(HaveOccurred())
			g.Expect(flags).Should(BeNil())
		})
	}
}
