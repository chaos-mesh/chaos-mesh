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

//go:build linux

package bpm

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/log"
)

func RandomeIdentifier() string {
	var letters = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")

	s := make([]rune, 10)
	for i := range s {
		s[i] = letters[rand.Intn(len(letters))]
	}
	return string(s)
}

var _ = Describe("background process manager", func() {
	logger := log.NewZapLoggerWithWriter(GinkgoWriter)
	m := StartBackgroundProcessManager(nil, logger)

	Context("failed process startup", func() {
		It("should allow retrying the same identifier", func() {
			ctx := context.Background()
			manager := StartBackgroundProcessManager(nil, logger)
			defer manager.Shutdown(ctx)

			cmd := DefaultProcessBuilder(filepath.Join(GinkgoT().TempDir(), "missing-command")).
				SetIdentifier("failed-start").
				Build(ctx)
			p, err := manager.StartProcess(ctx, cmd)
			Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue())
			Expect(p).To(BeNil())

			cmd = DefaultProcessBuilder("sleep", "60").
				SetIdentifier("failed-start").
				Build(ctx)
			p, err = manager.StartProcess(ctx, cmd)
			Expect(err).To(BeNil())
			Expect(manager.GetIdentifiers()).To(Equal([]string{"failed-start"}))

			duplicate := DefaultProcessBuilder("sleep", "60").
				SetIdentifier("failed-start").
				Build(ctx)
			_, err = manager.StartProcess(ctx, duplicate)
			Expect(err).To(MatchError("process with identifier failed-start is running"))
			Expect(manager.GetIdentifiers()).To(Equal([]string{"failed-start"}))

			Expect(manager.KillBackgroundProcess(ctx, p.UID)).To(Succeed())
		})

		It("should return the startup error with a nil identifier", func() {
			ctx := context.Background()
			manager := StartBackgroundProcessManager(nil, logger)
			defer manager.Shutdown(ctx)

			cmd := DefaultProcessBuilder(filepath.Join(GinkgoT().TempDir(), "missing-command")).Build(ctx)
			p, err := manager.StartProcess(ctx, cmd)
			Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue())
			Expect(p).To(BeNil())
		})
	})

	Context("normally exited process", func() {
		It("should work", func() {
			cmd := DefaultProcessBuilder("sleep", "2").Build(context.Background())
			p, err := m.StartProcess(context.Background(), cmd)
			Expect(err).To(BeNil())

			Eventually(p.Stopped(), 3*time.Second).Should(BeClosed())
		})

		It("processes with the same identifier", func() {
			identifier := RandomeIdentifier()

			cmd := DefaultProcessBuilder("sleep", "2").
				SetIdentifier(identifier).
				Build(context.Background())
			p1, err := m.StartProcess(context.Background(), cmd)
			Expect(err).To(BeNil())

			// get error
			cmd2 := DefaultProcessBuilder("sleep", "2").
				SetIdentifier(identifier).
				Build(context.Background())
			_, err = m.StartProcess(context.Background(), cmd2)
			Expect(err).NotTo(BeNil())
			Expect(strings.Contains(err.Error(), fmt.Sprintf("process with identifier %s is running", identifier))).To(BeTrue())

			Eventually(p1.Stopped(), 3*time.Second).Should(BeClosed())
			cmd3 := DefaultProcessBuilder("sleep", "2").
				SetIdentifier(identifier).
				Build(context.TODO())
			p3, err := m.StartProcess(context.Background(), cmd3)
			Expect(err).To(BeNil())

			Eventually(p3.Stopped(), 3*time.Second).Should(BeClosed())
		})
	})

	Context("kill process", func() {
		It("looks up the UID and kills an anonymous process", func() {
			ctx := context.Background()
			cmd := DefaultProcessBuilder("sleep", "60").Build(ctx)
			p, err := m.StartProcess(ctx, cmd)
			Expect(err).NotTo(HaveOccurred())

			uid, loaded := m.GetUID(p.Pair)
			Expect(loaded).To(BeTrue())
			Expect(uid).To(Equal(p.UID))
			Expect(m.KillBackgroundProcess(ctx, uid)).To(Succeed())
			Expect(p.Stopped()).To(BeClosed())
		})

		It("allows reusing an identifier immediately after killing the process", func() {
			ctx := context.Background()
			builder := DefaultProcessBuilder("sleep", "60").SetIdentifier(RandomeIdentifier())
			for range 2 {
				p, err := m.StartProcess(ctx, builder.Build(ctx))
				Expect(err).NotTo(HaveOccurred())
				Expect(m.KillBackgroundProcess(ctx, p.UID)).To(Succeed())
			}
		})
	})

	Context("get identifiers", func() {
		It("should work", func() {
			identifier := RandomeIdentifier()
			cmd := DefaultProcessBuilder("sleep", "2").
				SetIdentifier(identifier).
				Build(context.Background())

			p, err := m.StartProcess(context.Background(), cmd)
			Expect(err).To(BeNil())

			ids := m.GetIdentifiers()
			Expect(ids).To(Equal([]string{identifier}))

			Eventually(p.Stopped(), 3*time.Second).Should(BeClosed())

			Expect(m.GetIdentifiers()).To(BeEmpty())
		})

		It("should work with nil identifier", func() {
			cmd := DefaultProcessBuilder("sleep", "2").Build(context.Background())

			p, err := m.StartProcess(context.Background(), cmd)
			Expect(err).To(BeNil())

			ids := m.GetIdentifiers()
			Expect(len(ids)).To(Equal(0))

			Eventually(p.Stopped(), 5*time.Second).Should(BeClosed())
		})
	})
})
