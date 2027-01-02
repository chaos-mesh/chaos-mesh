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
package time

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/tasks"
	"github.com/chaos-mesh/chaos-mesh/pkg/mapreader"
)

func TestModifyTime(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Time skew tests")
}

type fakeProcessMemory struct {
	pid     int
	nextMap uint64
	entries []mapreader.Entry
	symbols map[string]uint64
	mem     map[uint64][]byte

	traceCount  int
	detachCount int
	mmapCount   int
	jumpCount   int

	mmapErrOnCall   int
	mmapErr         error
	jumpErrOnAddr   uint64
	jumpErr         error
	writeVarErrAddr uint64
	writeVarErr     error
	rewriteErrAddr  uint64
	rewriteErr      error
	detachErr       error
}

func newFakeProcessMemory(pid int) *fakeProcessMemory {
	const (
		vdsoStart      = uint64(0x70000000)
		clockAddr      = uint64(0x70000100)
		timeOfDayAddr  = uint64(0x70000200)
		initialMapBase = uint64(0x80000000)
	)
	return &fakeProcessMemory{
		pid:     pid,
		nextMap: initialMapBase,
		entries: []mapreader.Entry{
			{StartAddress: vdsoStart, EndAddress: vdsoStart + 0x1000, Path: vdsoEntryName},
		},
		symbols: map[string]uint64{
			clockGettime: clockAddr,
			getTimeOfDay: timeOfDayAddr,
		},
		mem: map[uint64][]byte{
			clockAddr:     []byte("ORIG_CLOCK_GETT!"),
			timeOfDayAddr: []byte("ORIG_GETTIMEOFD!"),
		},
	}
}

func (p *fakeProcessMemory) Pid() int                         { return p.pid }
func (p *fakeProcessMemory) MemoryEntries() []mapreader.Entry { return p.entries }

func (p *fakeProcessMemory) Detach() error {
	p.detachCount++
	return p.detachErr
}

func (p *fakeProcessMemory) findRegion(addr uint64, size uint64) ([]byte, uint64, bool) {
	for base, buf := range p.mem {
		if addr >= base && addr+size <= base+uint64(len(buf)) {
			return buf, addr - base, true
		}
	}
	return nil, 0, false
}

func (p *fakeProcessMemory) ReadSlice(addr uint64, size uint64) (*[]byte, error) {
	buf, off, ok := p.findRegion(addr, size)
	if !ok {
		return nil, errors.New("bad address")
	}
	cp := append([]byte(nil), buf[off:off+size]...)
	return &cp, nil
}

func (p *fakeProcessMemory) WriteSlice(addr uint64, buffer []byte) error {
	buf, off, ok := p.findRegion(addr, uint64(len(buffer)))
	if !ok {
		return errors.New("bad address")
	}
	copy(buf[off:], buffer)
	return nil
}

func (p *fakeProcessMemory) PtraceWriteSlice(addr uint64, buffer []byte) error {
	if p.rewriteErr != nil && (p.rewriteErrAddr == 0 || p.rewriteErrAddr == addr) {
		return p.rewriteErr
	}
	return p.WriteSlice(addr, buffer)
}

func (p *fakeProcessMemory) MmapSlice(slice []byte) (*mapreader.Entry, error) {
	p.mmapCount++
	if p.mmapErr != nil && (p.mmapErrOnCall == 0 || p.mmapErrOnCall == p.mmapCount) {
		return nil, p.mmapErr
	}
	base := p.nextMap
	p.nextMap += 0x1000
	p.mem[base] = append([]byte(nil), slice...)
	return &mapreader.Entry{
		StartAddress: base,
		EndAddress:   base + uint64(len(slice)),
		Privilege:    "rwxp",
	}, nil
}

func (p *fakeProcessMemory) FindSymbolInEntry(symbolName string, _ *mapreader.Entry) (uint64, uint64, error) {
	addr, ok := p.symbols[symbolName]
	if !ok {
		return 0, 0, errors.New("cannot find symbol")
	}
	return addr, uint64(len(p.mem[addr])), nil
}

func (p *fakeProcessMemory) WriteUint64ToAddr(addr uint64, value uint64) error {
	if p.writeVarErr != nil && (p.writeVarErrAddr == 0 || addr >= p.writeVarErrAddr) {
		return p.writeVarErr
	}
	var raw [8]byte
	binary.LittleEndian.PutUint64(raw[:], value)
	return p.WriteSlice(addr, raw[:])
}

func (p *fakeProcessMemory) JumpToFakeFunc(originAddr uint64, targetAddr uint64) error {
	p.jumpCount++
	if p.jumpErr != nil && (p.jumpErrOnAddr == 0 || p.jumpErrOnAddr == originAddr) {
		// Simulate a partial jump write to verify in-session rollback restores origin bytes.
		_ = p.WriteSlice(originAddr, []byte("PARTIAL!"))
		return p.jumpErr
	}
	jump := make([]byte, 16)
	copy(jump[:8], "JUMP_TO:")
	binary.LittleEndian.PutUint64(jump[8:], targetAddr)
	return p.WriteSlice(originAddr, jump)
}

func (p *fakeProcessMemory) readVar(img *FakeImage, symbol string) uint64 {
	Expect(img.fakeEntry).NotTo(BeNil())
	valAddr := img.fakeEntry.StartAddress + uint64(img.offset[symbol]) + uint64(varLength-8)
	raw, err := p.ReadSlice(valAddr, 8)
	Expect(err).NotTo(HaveOccurred())
	return binary.LittleEndian.Uint64(*raw)
}

func newTestFakeImage(symbolName string, codePrefix string, vars ...string) *FakeImage {
	content := []byte(codePrefix)
	offsets := make(map[string]int, len(vars))
	for _, name := range vars {
		offsets[name] = len(content)
		content = append(content, make([]byte, varLength)...)
	}
	return NewFakeImage(symbolName, content, offsets, logr.Discard())
}

var _ = Describe("Single-ptrace two-phase time skew injection and recovery", func() {
	const pid = tasks.SysPID(42)

	var (
		procs     map[int]*fakeProcessMemory
		proc      *fakeProcessMemory
		clockImg  *FakeImage
		todImg    *FakeImage
		skew      *Skew
		origClock []byte
		origTOD   []byte
		clockAddr uint64
		todAddr   uint64
	)

	BeforeEach(func() {
		proc = newFakeProcessMemory(int(pid))
		procs = map[int]*fakeProcessMemory{int(pid): proc}

		clockAddr = proc.symbols[clockGettime]
		todAddr = proc.symbols[getTimeOfDay]
		origClock = append([]byte(nil), proc.mem[clockAddr]...)
		origTOD = append([]byte(nil), proc.mem[todAddr]...)

		clockImg = newTestFakeImage(clockGettime, "FAKE_CLOCK_CODE!", externVarClockIDsMask, externVarTvSecDelta, externVarTvNsecDelta)
		todImg = newTestFakeImage(getTimeOfDay, "FAKE_GTOD_CODE!!", externVarTvSecDelta, externVarTvNsecDelta)

		skew = &Skew{
			SkewConfig:   NewConfig(-2, 123, 5),
			clockGetTime: clockImg,
			getTimeOfDay: todImg,
			trace: func(targetPID int, _ logr.Logger) (tracedProgram, error) {
				p, ok := procs[targetPID]
				if !ok {
					return nil, errors.New("no such process")
				}
				p.traceCount++
				return p, nil
			},
			logger: logr.Discard(),
		}
	})

	It("injects, updates, recovers, and re-injects both symbols within a single ptrace session each", func() {
		Expect(skew.Inject(pid)).To(Succeed())
		Expect(proc.traceCount).To(Equal(1))
		Expect(proc.detachCount).To(Equal(1))
		Expect(proc.mmapCount).To(Equal(2))
		Expect(proc.jumpCount).To(Equal(2))
		Expect(proc.mem[clockAddr]).NotTo(Equal(origClock))
		Expect(proc.mem[todAddr]).NotTo(Equal(origTOD))
		Expect(proc.readVar(clockImg, externVarClockIDsMask)).To(Equal(uint64(5)))
		Expect(proc.readVar(clockImg, externVarTvSecDelta)).To(Equal(uint64(0xfffffffffffffffe)))
		Expect(proc.readVar(clockImg, externVarTvNsecDelta)).To(Equal(uint64(123)))
		Expect(proc.readVar(todImg, externVarTvSecDelta)).To(Equal(uint64(0xfffffffffffffffe)))
		Expect(proc.readVar(todImg, externVarTvNsecDelta)).To(Equal(uint64(123)))

		// Updating an already-injected process reuses both mappings in one trace session.
		skew.SkewConfig = NewConfig(7, 456, 3)
		Expect(skew.Inject(pid)).To(Succeed())
		Expect(proc.traceCount).To(Equal(2))
		Expect(proc.detachCount).To(Equal(2))
		Expect(proc.mmapCount).To(Equal(2))
		Expect(proc.jumpCount).To(Equal(2))
		Expect(proc.readVar(clockImg, externVarClockIDsMask)).To(Equal(uint64(3)))
		Expect(proc.readVar(clockImg, externVarTvSecDelta)).To(Equal(uint64(7)))
		Expect(proc.readVar(todImg, externVarTvSecDelta)).To(Equal(uint64(7)))

		// Recover restores both vDSO symbols in one trace session and clears FakeImage state.
		Expect(skew.Recover(pid)).To(Succeed())
		Expect(proc.traceCount).To(Equal(3))
		Expect(proc.detachCount).To(Equal(3))
		Expect(proc.mem[clockAddr]).To(Equal(origClock))
		Expect(proc.mem[todAddr]).To(Equal(origTOD))
		Expect(clockImg.OriginFuncCode).To(BeNil())
		Expect(clockImg.fakeEntry).To(BeNil())
		Expect(todImg.OriginFuncCode).To(BeNil())
		Expect(todImg.fakeEntry).To(BeNil())

		// A redundant Recover skips tracing altogether.
		Expect(skew.Recover(pid)).To(Succeed())
		Expect(proc.traceCount).To(Equal(3))

		// Re-injecting the same Skew after Recover actually re-patches both vDSO symbols.
		Expect(skew.Inject(pid)).To(Succeed())
		Expect(proc.traceCount).To(Equal(4))
		Expect(proc.jumpCount).To(Equal(4))
		Expect(proc.mem[clockAddr]).NotTo(Equal(origClock))
		Expect(proc.mem[todAddr]).NotTo(Equal(origTOD))
	})

	It("leaves both vDSO symbols untouched when gettimeofday mmap fails during prepare", func() {
		proc.mmapErrOnCall = 2
		proc.mmapErr = errors.New("bad address")

		err := skew.Inject(pid)
		Expect(err).To(MatchError(ContainSubstring("mmap fake image")))
		Expect(err).To(MatchError(ContainSubstring("bad address")))
		Expect(proc.traceCount).To(Equal(1))
		Expect(proc.detachCount).To(Equal(1))
		Expect(proc.jumpCount).To(BeZero())
		Expect(proc.mem[clockAddr]).To(Equal(origClock))
		Expect(proc.mem[todAddr]).To(Equal(origTOD))
		Expect(clockImg.OriginFuncCode).To(BeNil())
		Expect(clockImg.fakeEntry).To(BeNil())
	})

	It("rolls back clock_gettime vDSO jump in-session when gettimeofday jump fails", func() {
		proc.jumpErrOnAddr = todAddr
		proc.jumpErr = errors.New("jump write failed")

		err := skew.Inject(pid)
		Expect(err).To(MatchError(ContainSubstring("jump write failed")))
		Expect(proc.traceCount).To(Equal(1))
		Expect(proc.detachCount).To(Equal(1))
		Expect(proc.mem[clockAddr]).To(Equal(origClock))
		Expect(proc.mem[todAddr]).To(Equal(origTOD))
		Expect(clockImg.OriginFuncCode).To(BeNil())
		Expect(clockImg.fakeEntry).To(BeNil())
		Expect(todImg.OriginFuncCode).To(BeNil())
		Expect(todImg.fakeEntry).To(BeNil())

		// If rollback itself fails, both the primary and rollback errors are preserved.
		proc.rewriteErrAddr = clockAddr
		proc.rewriteErr = errors.New("restore failed")
		err = skew.Inject(pid)
		Expect(err).To(MatchError(ContainSubstring("jump write failed")))
		Expect(err).To(MatchError(ContainSubstring("restore failed")))
	})

	It("rolls back live variable updates in-session if the second image update fails", func() {
		Expect(skew.Inject(pid)).To(Succeed())

		skew.SkewConfig = NewConfig(10, 999, 7)
		proc.writeVarErrAddr = todImg.fakeEntry.StartAddress
		proc.writeVarErr = errors.New("var write failed")

		Expect(skew.Inject(pid)).To(MatchError(ContainSubstring("var write failed")))
		Expect(proc.traceCount).To(Equal(2))
		Expect(proc.detachCount).To(Equal(2))
		Expect(proc.mem[clockAddr]).NotTo(Equal(origClock))
		Expect(proc.readVar(clockImg, externVarClockIDsMask)).To(Equal(uint64(5)))
		Expect(proc.readVar(clockImg, externVarTvSecDelta)).To(Equal(uint64(0xfffffffffffffffe)))
		Expect(proc.readVar(clockImg, externVarTvNsecDelta)).To(Equal(uint64(123)))
		Expect(proc.readVar(todImg, externVarTvSecDelta)).To(Equal(uint64(0xfffffffffffffffe)))
		Expect(proc.readVar(todImg, externVarTvNsecDelta)).To(Equal(uint64(123)))
	})

	It("handles a new PID after container restart without leaving partial patches on failure", func() {
		Expect(skew.Inject(pid)).To(Succeed())

		restartedPID := tasks.SysPID(99)
		restarted := newFakeProcessMemory(int(restartedPID))
		procs[int(restartedPID)] = restarted

		// Recover on an uninjected restarted PID skips tracing altogether.
		Expect(skew.Recover(restartedPID)).To(Succeed())
		Expect(restarted.traceCount).To(BeZero())

		restarted.mmapErrOnCall = 2
		restarted.mmapErr = errors.New("bad address")

		Expect(skew.Inject(restartedPID)).To(MatchError(ContainSubstring("bad address")))
		Expect(restarted.jumpCount).To(BeZero())
		Expect(restarted.mem[clockAddr]).To(Equal(origClock))
		Expect(restarted.mem[todAddr]).To(Equal(origTOD))

		restarted.mmapErr = nil
		Expect(skew.Inject(restartedPID)).To(Succeed())
		Expect(restarted.mem[clockAddr]).NotTo(Equal(origClock))
		Expect(restarted.mem[todAddr]).NotTo(Equal(origTOD))
	})

	It("attempts both recoveries in one session, merges errors, and propagates detach errors", func() {
		Expect(skew.Inject(pid)).To(Succeed())

		// Failing both symbols merges both errors in a single trace session.
		proc.rewriteErr = errors.New("rewrite failed")
		Expect(skew.Recover(pid)).To(MatchError(ContainSubstring("time skew all failed")))
		Expect(proc.traceCount).To(Equal(2))

		// Partial failure still recovers the other symbol.
		proc.rewriteErrAddr = clockAddr
		proc.rewriteErr = errors.New("clock recover failed")
		Expect(skew.Recover(pid)).To(MatchError(ContainSubstring("clock recover failed")))
		Expect(proc.mem[clockAddr]).NotTo(Equal(origClock))
		Expect(proc.mem[todAddr]).To(Equal(origTOD))

		// Retry recovers the remaining symbol and surfaces a detach error if detach fails.
		proc.rewriteErr = nil
		proc.detachErr = errors.New("detach failed")
		Expect(skew.Recover(pid)).To(MatchError(ContainSubstring("detach failed")))
		Expect(proc.mem[clockAddr]).To(Equal(origClock))
		Expect(clockImg.OriginFuncCode).To(BeNil())
	})

	It("rejects invalid identifiers and variable mismatches before tracing", func() {
		id := tasks.PodContainerName("app")
		Expect(skew.Inject(id)).To(MatchError(ContainSubstring("SysPID")))
		Expect(skew.Recover(id)).To(MatchError(ContainSubstring("SysPID")))
		Expect(proc.traceCount).To(BeZero())

		badImg := newTestFakeImage(clockGettime, "FAKE_CLOCK_CODE!", externVarTvSecDelta)
		Expect(attachImages(int(pid), logr.Discard(), func(int, logr.Logger) (tracedProgram, error) {
			proc.traceCount++
			return proc, nil
		}, []imageAttachment{
			{image: badImg, variables: map[string]uint64{externVarTvSecDelta: 1, externVarTvNsecDelta: 2}},
		})).To(MatchError(ContainSubstring("extern variable number not match")))
		Expect(proc.traceCount).To(BeZero())
	})
})

var _ = Describe("Time skew task configuration", func() {
	It("combines overlapping experiments without changing the original configuration", func() {
		original := NewConfig(2, 300, 0b001)
		other := NewConfig(-4, 500, 0b101)
		cloned := original.DeepCopy().(*Config)
		Expect(cloned.Merge(&other)).To(Succeed())
		Expect(*cloned).To(Equal(NewConfig(-2, 800, 0b101)))
		Expect(original).To(Equal(NewConfig(2, 300, 0b001)))
	})

	It("updates the existing handler's configuration and copies it when forking", func() {
		config := NewConfig(2, 30, 5)
		processes := tasks.NewPodProcessMap()
		handler, err := config.New(ConfigCreatorParas{Logger: logr.Discard(), Config: config, PodProcessMap: &processes})
		Expect(err).NotTo(HaveOccurred())
		podHandler := handler.(*tasks.PodHandler)
		group := podHandler.SubProcess.(*tasks.ProcessGroupHandler)
		skew := group.LeaderProcess.(*Skew)
		Expect(skew.SkewConfig).To(Equal(config))

		next := NewConfig(-1, 0, 2)
		Expect(next.Assign(handler)).To(Succeed())
		Expect(skew.SkewConfig).To(Equal(next))
		fork, err := skew.Fork()
		Expect(err).NotTo(HaveOccurred())
		Expect(fork.(*Skew).SkewConfig).To(Equal(next))
		Expect(fork).NotTo(BeIdenticalTo(skew))

		last := NewConfig(1, 20, 4)
		Expect(last.Assign(handler)).To(Succeed())
		Expect(fork.(*Skew).SkewConfig).To(Equal(next))
		Expect(skew.Assign(fork)).To(Succeed())
		Expect(fork.(*Skew).SkewConfig).To(Equal(last))
	})
})
