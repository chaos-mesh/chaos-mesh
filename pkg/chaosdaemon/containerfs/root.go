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

// Package containerfs provides symlink-contained filesystem access to a target
// container's root filesystem through Go's os.Root.
package containerfs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/chaos-mesh/chaos-mesh/pkg/bpm"
)

var (
	// ErrInvalidPID indicates that a container PID is zero.
	ErrInvalidPID = errors.New("container pid must be greater than 0")
	// ErrInvalidPath indicates that a container path is empty or refers to the root itself.
	ErrInvalidPath = errors.New("container path must not be empty or root")
)

const defaultDirPerm os.FileMode = 0o755

// Root provides scoped filesystem operations rooted at a target container's
// root directory (typically /proc/<pid>/root). Path resolution rejects
// traversal above the root and does not follow absolute symlinks or relative
// symlinks that escape the root. Remove may unlink a trailing symlink itself
// without affecting its target.
type Root struct {
	root *os.Root
}

// Open opens the root filesystem of the container process identified by pid
// via /proc/<pid>/root.
func Open(pid uint32) (*Root, error) {
	if pid == 0 {
		return nil, ErrInvalidPID
	}
	return OpenDir(fmt.Sprintf("%s/%d/root", bpm.DefaultProcPrefix, pid))
}

// OpenDir opens an arbitrary directory as a scoped root. It is used both for
// local filesystem access (when enterNS is false) and for isolated unit tests.
func OpenDir(dir string) (*Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open root %q: %w", dir, err)
	}
	return &Root{root: root}, nil
}

// OpenForTarget opens /proc/<pid>/root when enterNS is true, or "/" when
// enterNS is false.
func OpenForTarget(pid uint32, enterNS bool) (*Root, error) {
	if enterNS {
		return Open(pid)
	}
	return OpenDir("/")
}

// Close releases the underlying root directory handle.
func (r *Root) Close() error {
	if r == nil || r.root == nil {
		return nil
	}
	return r.root.Close()
}

// ReadFile reads the named file inside the container root.
func (r *Root) ReadFile(containerPath string) ([]byte, error) {
	rel, err := normalizePath(containerPath)
	if err != nil {
		return nil, err
	}
	data, err := r.root.ReadFile(rel)
	if err != nil {
		return nil, fmt.Errorf("read container file %q: %w", containerPath, err)
	}
	return data, nil
}

// WriteFile writes data to the named file inside the container root, creating
// it if necessary and truncating in place if it already exists. Writing in
// place preserves bind-mounted files such as /etc/resolv.conf without EBUSY.
func (r *Root) WriteFile(containerPath string, data []byte, perm os.FileMode) error {
	rel, err := normalizePath(containerPath)
	if err != nil {
		return err
	}
	if err := r.root.WriteFile(rel, data, perm); err != nil {
		return fmt.Errorf("write container file %q: %w", containerPath, err)
	}
	return nil
}

// WriteFileExclusive atomically creates the named file inside the container
// root and writes data to it. If the file (or a symlink, including a dangling
// symlink) already exists at containerPath, it fails with an error matching
// os.ErrExist without modifying the existing entry.
func (r *Root) WriteFileExclusive(containerPath string, data []byte, perm os.FileMode) error {
	rel, err := normalizePath(containerPath)
	if err != nil {
		return err
	}
	f, err := r.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("create container file %q: %w", containerPath, err)
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		_ = r.root.Remove(rel)
		return fmt.Errorf("write container file %q: %w", containerPath, writeErr)
	}
	if closeErr != nil {
		_ = r.root.Remove(rel)
		return fmt.Errorf("close container file %q: %w", containerPath, closeErr)
	}
	return nil
}

// Remove deletes the named file or empty directory inside the container root.
func (r *Root) Remove(containerPath string) error {
	rel, err := normalizePath(containerPath)
	if err != nil {
		return err
	}
	if err := r.root.Remove(rel); err != nil {
		return fmt.Errorf("remove container file %q: %w", containerPath, err)
	}
	return nil
}

// MkdirAll creates a directory named containerPath inside the container root,
// along with any necessary parents.
func (r *Root) MkdirAll(containerPath string, perm os.FileMode) error {
	rel, err := normalizePath(containerPath)
	if err != nil {
		return err
	}
	if err := r.root.MkdirAll(rel, perm); err != nil {
		return fmt.Errorf("create container directory %q: %w", containerPath, err)
	}
	return nil
}

// CopyIn streams a file from the daemon's filesystem at srcPath into
// containerDst inside the container root, creating missing parent directories
// with mode 0755.
func (r *Root) CopyIn(srcPath, containerDst string, perm os.FileMode) error {
	rel, err := normalizePath(containerDst)
	if err != nil {
		return err
	}
	if strings.HasSuffix(rel, "/") {
		return ErrInvalidPath
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source file %q: %w", srcPath, err)
	}
	defer src.Close()

	if i := strings.LastIndexByte(rel, '/'); i > 0 {
		if err := r.root.MkdirAll(rel[:i], defaultDirPerm); err != nil {
			return fmt.Errorf("create container parent directory for %q: %w", containerDst, err)
		}
	}

	dst, err := r.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("open container destination %q: %w", containerDst, err)
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		return fmt.Errorf("copy %q into container %q: %w", srcPath, containerDst, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close container destination %q: %w", containerDst, closeErr)
	}
	return nil
}

// normalizePath converts a container path (typically starting with "/") into a
// non-empty relative path for os.Root without lexically cleaning ".." segments,
// so os.Root enforces full traversal and symlink containment itself.
func normalizePath(containerPath string) (string, error) {
	rel := strings.TrimLeft(containerPath, "/")
	if rel == "" || rel == "." {
		return "", ErrInvalidPath
	}
	return rel, nil
}
