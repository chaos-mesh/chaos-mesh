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
	"strings"

	"github.com/pkg/errors"
	flag "github.com/spf13/pflag"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

func parseCommands(command Commands) (*CommandFlags, error) {
	flagset := flag.NewFlagSet("curl", flag.ContinueOnError)
	flagset.ParseErrorsWhitelist.UnknownFlags = true

	flagset.BoolP("silent", "s", true, "Suppress the progress meter and error messages")
	location := flagset.BoolP("location", "L", false, "Follow HTTP redirects to the URL specified in the Location header")
	requestMethod := flagset.StringP("request", "X", "GET", "Set the HTTP request method, such as GET, POST, or PUT")
	rawHeader := flagset.StringArrayP("header", "H", []string{}, "Add an HTTP request header in 'Name: Value' format. Repeat to add more headers")
	data := flagset.StringP("data", "d", "", "Send the specified data in the HTTP request body")
	err := flagset.Parse(command)
	if err != nil {
		return nil, err
	}

	// first non-flag arg is the command itself, use the second non-flag arg as the url.
	if flagset.NArg() < 2 || flagset.Arg(1) == "" {
		return nil, errors.New("can not find the url")
	}
	url := flagset.Arg(1)

	isJSON := false
	var header Header
	if len(*rawHeader) > 0 {
		header = Header{}
	}
	for _, item := range *rawHeader {
		k, v, err := parseHeader(item)
		if err != nil {
			return nil, err
		}
		if k == HeaderContentType && v == ApplicationJSON {
			isJSON = true
			continue
		}
		header[k] = append(header[k], v)
	}
	if len(header) == 0 {
		header = nil
	}

	return &CommandFlags{
		Method:         *requestMethod,
		URL:            url,
		Header:         header,
		Body:           *data,
		FollowLocation: *location,
		JSONContent:    isJSON,
	}, nil
}

func ParseWorkflowTaskTemplate(template *v1alpha1.Template) (*RequestForm, error) {
	if !IsValidRenderedTask(template) {
		return nil, errors.New("invalid request, this task is not rendered by curl-render")
	}
	parsedFlags, err := parseCommands(template.Task.Container.Command)
	if err != nil {
		return nil, err
	}
	return &RequestForm{
		CommandFlags: *parsedFlags,
		Name:         template.Name,
	}, nil
}

func IsValidRenderedTask(template *v1alpha1.Template) bool {
	return template.Type == v1alpha1.TypeTask &&
		template.Task != nil &&
		template.Task.Container != nil &&
		strings.HasSuffix(template.Task.Container.Name, nameSuffix)
}

func parseHeader(headerKV string) (string, string, error) {
	key, value, found := strings.Cut(headerKV, ":")
	if !found {
		return "", "", errors.Errorf("invalid header %q, expected the format \"Key: Value\"", headerKV)
	}

	return strings.TrimSpace(key), strings.TrimSpace(value), nil
}
