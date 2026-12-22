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

// Package errors defines sentinel errors for container runtime operations.
package errors

import "github.com/pkg/errors"

// Errors for container runtime operations.
var (
	// ErrContainerNotFound indicates the target container does not exist in the runtime.
	ErrContainerNotFound = errors.New("container not found")

	// ErrSandboxNotFound indicates no sandbox/pause container found for the pod.
	ErrSandboxNotFound = errors.New("sandbox container not found")

	// ErrNotSupported indicates the operation is not supported by this runtime.
	ErrNotSupported = errors.New("operation not supported")
)

// HTTPStatusError represents an unexpected non-200 HTTP status returned by a container runtime API.
type HTTPStatusError struct {
	StatusCode int
	Message    string
}

func (e *HTTPStatusError) Error() string {
	return e.Message
}
