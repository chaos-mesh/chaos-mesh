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

package containerfs_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/containerfs"
)

func TestContainerFS(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "containerfs Suite")
}

var _ = Describe("containerfs.Root", func() {
	var (
		rootDir    string
		outsideDir string
		root       *containerfs.Root
	)

	BeforeEach(func() {
		parent := GinkgoT().TempDir()
		rootDir = filepath.Join(parent, "container-root")
		outsideDir = filepath.Join(parent, "outside")
		Expect(os.MkdirAll(rootDir, 0o755)).To(Succeed())
		Expect(os.MkdirAll(outsideDir, 0o755)).To(Succeed())

		var err error
		root, err = containerfs.OpenDir(rootDir)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() {
			Expect(root.Close()).To(Succeed())
		})
	})

	Context("Open and OpenForTarget", func() {
		It("rejects pid 0", func() {
			r, err := containerfs.Open(0)
			Expect(err).To(MatchError(containerfs.ErrInvalidPID))
			Expect(r).To(BeNil())

			r, err = containerfs.OpenForTarget(0, true)
			Expect(err).To(MatchError(containerfs.ErrInvalidPID))
			Expect(r).To(BeNil())
		})

		It("returns an error when opening a missing directory", func() {
			r, err := containerfs.OpenDir(filepath.Join(outsideDir, "does-not-exist"))
			Expect(err).To(MatchError(os.ErrNotExist))
			Expect(r).To(BeNil())
		})

		It("opens the local root when enterNS is false", func() {
			r, err := containerfs.OpenForTarget(0, false)
			Expect(err).NotTo(HaveOccurred())
			defer r.Close()

			// Read a temporary file inside the host root to confirm "/" was opened.
			hostFile := filepath.Join(outsideDir, "host-probe.txt")
			Expect(os.WriteFile(hostFile, []byte("ok"), 0o644)).To(Succeed())
			data, err := r.ReadFile(hostFile)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("ok"))
		})

		It("opens /proc/<pid>/root on Linux", func() {
			if runtime.GOOS != "linux" {
				Skip("/proc/<pid>/root requires Linux")
			}

			r, err := containerfs.Open(uint32(os.Getpid()))
			Expect(err).NotTo(HaveOccurred())
			defer r.Close()

			probe := filepath.Join(rootDir, "proc-probe.txt")
			Expect(os.WriteFile(probe, []byte("from-proc"), 0o644)).To(Succeed())

			data, err := r.ReadFile(probe)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("from-proc"))
		})

		It("allows closing a nil Root safely", func() {
			var nilRoot *containerfs.Root
			Expect(nilRoot.Close()).To(Succeed())
		})
	})

	Context("ReadFile, WriteFile, and Remove", func() {
		It("reads, overwrites in place without changing file identity, and removes files", func() {
			Expect(root.MkdirAll("/etc", 0o755)).To(Succeed())
			Expect(root.WriteFile("/etc/resolv.conf", []byte("nameserver 1.1.1.1\n"), 0o644)).To(Succeed())

			beforeInfo, err := os.Stat(filepath.Join(rootDir, "etc", "resolv.conf"))
			Expect(err).NotTo(HaveOccurred())

			data, err := root.ReadFile("/etc/resolv.conf")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("nameserver 1.1.1.1\n"))

			Expect(root.WriteFile("/etc/resolv.conf", []byte("nameserver 8.6.4.2\n"), 0o644)).To(Succeed())

			afterInfo, err := os.Stat(filepath.Join(rootDir, "etc", "resolv.conf"))
			Expect(err).NotTo(HaveOccurred())
			Expect(os.SameFile(beforeInfo, afterInfo)).To(BeTrue(), "WriteFile must overwrite in place to stay compatible with bind mounts")

			data, err = root.ReadFile("etc/resolv.conf")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("nameserver 8.6.4.2\n"))

			Expect(root.Remove("/etc/resolv.conf")).To(Succeed())
			_, err = root.ReadFile("/etc/resolv.conf")
			Expect(err).To(MatchError(os.ErrNotExist))
		})

		It("returns os.ErrNotExist when removing a missing file", func() {
			err := root.Remove("/etc/missing.bak")
			Expect(err).To(MatchError(os.ErrNotExist))
		})

		It("rejects empty and root paths across operations", func() {
			for _, badPath := range []string{"", "/", "///", "."} {
				_, err := root.ReadFile(badPath)
				Expect(err).To(MatchError(containerfs.ErrInvalidPath))

				Expect(root.WriteFile(badPath, []byte("x"), 0o644)).To(MatchError(containerfs.ErrInvalidPath))
				Expect(root.WriteFileExclusive(badPath, []byte("x"), 0o644)).To(MatchError(containerfs.ErrInvalidPath))
				Expect(root.Remove(badPath)).To(MatchError(containerfs.ErrInvalidPath))
				Expect(root.MkdirAll(badPath, 0o755)).To(MatchError(containerfs.ErrInvalidPath))
			}
		})
	})

	Context("WriteFileExclusive", func() {
		It("creates a file once and fails with os.ErrExist without overwriting on subsequent calls", func() {
			Expect(root.MkdirAll("/etc", 0o755)).To(Succeed())

			Expect(root.WriteFileExclusive("/etc/resolv.conf.chaos.bak", []byte("original"), 0o644)).To(Succeed())

			err := root.WriteFileExclusive("/etc/resolv.conf.chaos.bak", []byte("overwritten"), 0o644)
			Expect(err).To(MatchError(os.ErrExist))

			data, err := root.ReadFile("/etc/resolv.conf.chaos.bak")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("original"))
		})

		It("refuses to follow or overwrite an existing dangling symlink", func() {
			Expect(root.MkdirAll("/etc", 0o755)).To(Succeed())
			Expect(os.Symlink("nonexistent-target", filepath.Join(rootDir, "etc", "resolv.conf.chaos.bak"))).To(Succeed())

			err := root.WriteFileExclusive("/etc/resolv.conf.chaos.bak", []byte("data"), 0o644)
			Expect(err).To(MatchError(os.ErrExist))

			_, statErr := os.Stat(filepath.Join(rootDir, "etc", "nonexistent-target"))
			Expect(os.IsNotExist(statErr)).To(BeTrue())
		})
	})

	Context("MkdirAll and CopyIn", func() {
		It("streams a daemon file into the container and creates missing parent directories", func() {
			srcFile := filepath.Join(outsideDir, "byteman.jar")
			Expect(os.WriteFile(srcFile, []byte("jar-bytes"), 0o644)).To(Succeed())

			Expect(root.CopyIn(srcFile, "/usr/local/byteman/lib/byteman.jar", 0o644)).To(Succeed())

			data, err := root.ReadFile("/usr/local/byteman/lib/byteman.jar")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("jar-bytes"))
		})

		It("copies into the container root directory directly when there is no parent directory", func() {
			srcFile := filepath.Join(outsideDir, "agent.jar")
			Expect(os.WriteFile(srcFile, []byte("root-jar"), 0o644)).To(Succeed())

			Expect(root.CopyIn(srcFile, "/agent.jar", 0o644)).To(Succeed())

			data, err := root.ReadFile("/agent.jar")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("root-jar"))
		})

		It("overwrites an existing destination file cleanly", func() {
			srcFile := filepath.Join(outsideDir, "updated.jar")
			Expect(os.WriteFile(srcFile, []byte("short"), 0o644)).To(Succeed())

			Expect(root.MkdirAll("/usr/local/byteman/lib", 0o755)).To(Succeed())
			Expect(root.WriteFile("/usr/local/byteman/lib/agent.jar", []byte("much-longer-previous-content"), 0o644)).To(Succeed())

			Expect(root.CopyIn(srcFile, "/usr/local/byteman/lib/agent.jar", 0o644)).To(Succeed())

			data, err := root.ReadFile("/usr/local/byteman/lib/agent.jar")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("short"))
		})

		It("rejects missing source files and directory-style destination paths", func() {
			Expect(root.CopyIn(filepath.Join(outsideDir, "missing.jar"), "/usr/local/byteman/lib/missing.jar", 0o644)).To(MatchError(os.ErrNotExist))

			srcFile := filepath.Join(outsideDir, "valid.jar")
			Expect(os.WriteFile(srcFile, []byte("ok"), 0o644)).To(Succeed())

			Expect(root.CopyIn(srcFile, "/usr/local/byteman/lib/", 0o644)).To(MatchError(containerfs.ErrInvalidPath))
			_, err := os.Stat(filepath.Join(rootDir, "usr"))
			Expect(os.IsNotExist(err)).To(BeTrue(), "invalid destination must fail before creating directories")
		})
	})

	Context("symlink and path traversal containment", func() {
		var outsideSecret string

		BeforeEach(func() {
			outsideSecret = filepath.Join(outsideDir, "secret.txt")
			Expect(os.WriteFile(outsideSecret, []byte("host-secret"), 0o644)).To(Succeed())
			Expect(root.MkdirAll("/etc", 0o755)).To(Succeed())
		})

		It("blocks path traversal above the container root", func() {
			for _, escapePath := range []string{
				"../outside/secret.txt",
				"/../outside/secret.txt",
				"/etc/../../outside/secret.txt",
			} {
				_, err := root.ReadFile(escapePath)
				Expect(err).To(HaveOccurred(), "ReadFile must reject %q", escapePath)

				Expect(root.WriteFile(escapePath, []byte("pwn"), 0o644)).To(HaveOccurred(), "WriteFile must reject %q", escapePath)
				Expect(root.WriteFileExclusive(escapePath, []byte("pwn"), 0o644)).To(HaveOccurred(), "WriteFileExclusive must reject %q", escapePath)
				Expect(root.Remove(escapePath)).To(HaveOccurred(), "Remove must reject %q", escapePath)
				Expect(root.CopyIn(outsideSecret, escapePath, 0o644)).To(HaveOccurred(), "CopyIn must reject %q", escapePath)
			}

			Expect(os.ReadFile(outsideSecret)).To(Equal([]byte("host-secret")))
		})

		It("blocks absolute symlinks inside the container root", func() {
			Expect(os.Symlink(outsideSecret, filepath.Join(rootDir, "etc", "abs-link"))).To(Succeed())

			_, err := root.ReadFile("/etc/abs-link")
			Expect(err).To(HaveOccurred())

			Expect(root.WriteFile("/etc/abs-link", []byte("pwn"), 0o644)).To(HaveOccurred())
			Expect(root.WriteFileExclusive("/etc/abs-link", []byte("pwn"), 0o644)).To(HaveOccurred())
			Expect(root.CopyIn(outsideSecret, "/etc/abs-link", 0o644)).To(HaveOccurred())

			Expect(os.ReadFile(outsideSecret)).To(Equal([]byte("host-secret")))
		})

		It("blocks relative symlinks that escape the container root", func() {
			Expect(os.Symlink("../../outside/secret.txt", filepath.Join(rootDir, "etc", "rel-escape"))).To(Succeed())

			_, err := root.ReadFile("/etc/rel-escape")
			Expect(err).To(HaveOccurred())

			Expect(root.WriteFile("/etc/rel-escape", []byte("pwn"), 0o644)).To(HaveOccurred())
			Expect(root.CopyIn(outsideSecret, "/etc/rel-escape", 0o644)).To(HaveOccurred())

			Expect(os.ReadFile(outsideSecret)).To(Equal([]byte("host-secret")))
		})

		It("allows relative symlinks that stay within the container root", func() {
			Expect(root.MkdirAll("/run/dns", 0o755)).To(Succeed())
			Expect(root.WriteFile("/run/dns/resolv.conf", []byte("nameserver 10.96.0.10\n"), 0o644)).To(Succeed())
			Expect(os.Symlink("../run/dns/resolv.conf", filepath.Join(rootDir, "etc", "resolv.conf"))).To(Succeed())

			data, err := root.ReadFile("/etc/resolv.conf")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(data)).To(Equal("nameserver 10.96.0.10\n"))

			Expect(root.WriteFile("/etc/resolv.conf", []byte("nameserver 8.6.4.2\n"), 0o644)).To(Succeed())

			updated, err := root.ReadFile("/run/dns/resolv.conf")
			Expect(err).NotTo(HaveOccurred())
			Expect(string(updated)).To(Equal("nameserver 8.6.4.2\n"))
		})
	})
})
