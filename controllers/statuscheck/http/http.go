// Copyright Chaos Mesh Authors.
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

package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
)

// Executor runs an HTTP status check.
type Executor struct {
	logger logr.Logger

	timeoutSeconds  int
	httpStatusCheck v1alpha1.HTTPStatusCheck
}

func NewExecutor(logger logr.Logger, timeoutSeconds int, httpStatusCheck v1alpha1.HTTPStatusCheck) *Executor {
	return &Executor{logger: logger, timeoutSeconds: timeoutSeconds, httpStatusCheck: httpStatusCheck}
}

type response struct {
	statusCode int
	body       string
}

// Type identifies this executor as an HTTP status check.
func (e *Executor) Type() string {
	return "HTTP"
}

// Do runs the configured HTTP status check.
func (e *Executor) Do() (bool, string, error) {
	client := &http.Client{
		Timeout: time.Duration(e.timeoutSeconds) * time.Second,
	}

	httpStatusCheck := e.httpStatusCheck
	return e.DoHTTPRequest(client,
		httpStatusCheck.RequestUrl,
		string(httpStatusCheck.RequestMethod),
		httpStatusCheck.RequestHeaders,
		[]byte(httpStatusCheck.RequestBody),
		httpStatusCheck.Criteria)
}

// DoHTTPRequest sends the request and evaluates its response against criteria.
func (e *Executor) DoHTTPRequest(client *http.Client, url, method string,
	headers http.Header, body []byte, criteria v1alpha1.HTTPCriteria) (bool, string, error) {
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return false, errors.Wrap(err, "new http request").Error(), nil
	}
	req.Header = headers
	resp, err := client.Do(req)
	if err != nil {
		return false, errors.Wrap(err, "do http request").Error(), nil
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, errors.Wrap(err, "read response body").Error(), nil
	}

	return validate(e.logger.WithValues("url", url),
		criteria, response{statusCode: resp.StatusCode, body: string(responseBody)})
}

func validate(logger logr.Logger, criteria v1alpha1.HTTPCriteria, resp response) (bool, string, error) {
	ok := validateStatusCode(criteria.StatusCode, resp)
	if !ok {
		logger.Info("validate status code failed",
			"criteria", criteria.StatusCode,
			"statusCode", resp.statusCode)
		return false, fmt.Sprintf("unexpected status code: %d", resp.statusCode), nil
	}
	if criteria.Expression != "" {
		return validateExpression(logger, criteria.Expression, resp)
	}
	return ok, "", nil
}

func validateExpression(logger logr.Logger, expression string, resp response) (bool, string, error) {
	program, err := v1alpha1.CompileHTTPCriteriaExpression(expression)
	if err != nil {
		return false, fmt.Sprintf("invalid expression: %s", err), nil
	}
	var body any
	if err := json.Unmarshal([]byte(resp.body), &body); err != nil {
		return false, fmt.Sprintf("decode response body as JSON: %s", err), nil
	}
	out, _, err := program.Eval(map[string]any{v1alpha1.HTTPCriteriaResponseVariable: body})
	if err != nil {
		return false, fmt.Sprintf("evaluate expression: %s", err), nil
	}
	result, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Sprintf("expression returned %s, not a bool", out.Type().TypeName()), nil
	}
	if !result {
		logger.Info("validate expression failed", "expression", expression)
		return false, "expression evaluated to false", nil
	}
	return true, "", nil
}

// validateStatusCode validate whether the result is as expected.
// A criteria(statusCode) string could be a single code (e.g. 200), or
// an inclusive range (e.g. 200-400, both `200` and `400` are included).
// The format of the criteria field will be validated in webhook.
func validateStatusCode(criteria string, resp response) bool {
	if code, err := strconv.Atoi(criteria); err == nil {
		return code == resp.statusCode
	}
	start, end, ok := strings.Cut(criteria, "-")
	if !ok {
		return false
	}
	startStatusCode, err := strconv.Atoi(start)
	if err != nil {
		return false
	}
	endStatusCode, err := strconv.Atoi(end)
	if err != nil {
		return false
	}
	return resp.statusCode >= startStatusCode &&
		resp.statusCode <= endStatusCode
}
