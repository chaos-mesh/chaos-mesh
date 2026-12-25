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

package chaosdaemon

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/containerfs"
)

var _ = Describe("jvm server", func() {
	var (
		containerRoot string
		bytemanHome   string
		server        *DaemonServer
		openedPID     uint32
		openedEnterNS bool
	)

	BeforeEach(func() {
		containerRoot = GinkgoT().TempDir()
		bytemanHome = GinkgoT().TempDir()
		Expect(os.MkdirAll(filepath.Join(bytemanHome, "lib"), 0o755)).To(Succeed())
		for _, jar := range []string{"byteman.jar", "byteman-helper.jar", "chaos-agent.jar"} {
			Expect(os.WriteFile(filepath.Join(bytemanHome, "lib", jar), []byte(jar), 0o644)).To(Succeed())
		}

		openedPID = 0
		openedEnterNS = false
		server = &DaemonServer{
			containerRootOpener: func(pid uint32, enterNS bool) (*containerfs.Root, error) {
				openedPID = pid
				openedEnterNS = enterNS
				return containerfs.OpenDir(containerRoot)
			},
		}
	})

	Context("copyBytemanJarsIntoContainer", func() {
		It("creates byteman lib dir and copies jars through containerfs without target-rootfs shell commands", func() {
			Expect(server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)).To(Succeed())

			Expect(openedPID).To(Equal(uint32(123)))
			Expect(openedEnterNS).To(BeTrue())

			for _, jar := range []string{"byteman.jar", "byteman-helper.jar", "chaos-agent.jar"} {
				content, err := os.ReadFile(filepath.Join(containerRoot, "usr/local/byteman/lib", jar))
				Expect(err).ToNot(HaveOccurred())
				Expect(string(content)).To(Equal(jar))
			}

			info, err := os.Stat(filepath.Join(containerRoot, bytemanHome, "lib"))
			Expect(err).ToNot(HaveOccurred())
			Expect(info.IsDir()).To(BeTrue())
		})

		It("returns an error when opening the container root fails", func() {
			server.containerRootOpener = func(uint32, bool) (*containerfs.Root, error) {
				return nil, errors.New("boom")
			}

			err := server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("open container root"))
		})

		It("returns an error when the byteman lib directory cannot be created", func() {
			blockingPath := filepath.Join(containerRoot, bytemanHome)
			Expect(os.MkdirAll(filepath.Dir(blockingPath), 0o755)).To(Succeed())
			Expect(os.WriteFile(blockingPath, []byte("not a directory"), 0o644)).To(Succeed())

			err := server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("create Byteman directory"))
		})

		It("returns an error when a source jar is missing", func() {
			Expect(os.Remove(filepath.Join(bytemanHome, "lib", "chaos-agent.jar"))).To(Succeed())

			err := server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("copy file to /usr/local/byteman/lib/chaos-agent.jar"))
		})

		It("returns an error when the destination directory cannot be created", func() {
			Expect(os.WriteFile(filepath.Join(containerRoot, "usr"), []byte("not a directory"), 0o644)).To(Succeed())

			err := server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("copy file to /usr/local/byteman/lib/byteman.jar"))
		})

		It("returns an error when the destination file path is an existing directory", func() {
			Expect(os.MkdirAll(filepath.Join(containerRoot, "usr/local/byteman/lib/byteman.jar"), 0o755)).To(Succeed())

			err := server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("copy file to /usr/local/byteman/lib/byteman.jar"))
		})

		It("rejects symlinks escaping the container root", func() {
			outsideDir := GinkgoT().TempDir()
			Expect(os.MkdirAll(filepath.Join(containerRoot, "usr/local/byteman"), 0o755)).To(Succeed())
			Expect(os.Symlink(outsideDir, filepath.Join(containerRoot, "usr/local/byteman/lib"))).To(Succeed())

			err := server.copyBytemanJarsIntoContainer(logr.Discard(), bytemanHome, 123, true)
			Expect(err).To(HaveOccurred())

			_, statErr := os.Stat(filepath.Join(outsideDir, "byteman.jar"))
			Expect(os.IsNotExist(statErr)).To(BeTrue())
		})
	})
})
