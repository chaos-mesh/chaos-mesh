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

package time

import (
	"bytes"
	"maps"
	"runtime"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"

	"github.com/chaos-mesh/chaos-mesh/pkg/cerr"
	"github.com/chaos-mesh/chaos-mesh/pkg/mapreader"
	"github.com/chaos-mesh/chaos-mesh/pkg/ptrace"
)

// vdsoEntryName is the name of the vDSO entry
const vdsoEntryName = "[vdso]"

type tracedProgram interface {
	Pid() int
	Detach() error
	MemoryEntries() []mapreader.Entry
	ReadSlice(addr uint64, size uint64) (*[]byte, error)
	WriteSlice(addr uint64, buffer []byte) error
	PtraceWriteSlice(addr uint64, buffer []byte) error
	MmapSlice(slice []byte) (*mapreader.Entry, error)
	FindSymbolInEntry(symbolName string, entry *mapreader.Entry) (uint64, uint64, error)
	WriteUint64ToAddr(addr uint64, value uint64) error
	JumpToFakeFunc(originAddr uint64, targetAddr uint64) error
}

type ptraceProgram struct {
	*ptrace.TracedProgram
}

func (p *ptraceProgram) MemoryEntries() []mapreader.Entry {
	return p.Entries
}

type traceProcessFunc func(pid int, logger logr.Logger) (tracedProgram, error)

func defaultTraceProcess(pid int, logger logr.Logger) (tracedProgram, error) {
	program, err := ptrace.Trace(pid, logger)
	if err != nil {
		return nil, err
	}
	return &ptraceProgram{TracedProgram: program}, nil
}

type imageAttachment struct {
	image     *FakeImage
	variables map[string]uint64
}

type preparedAttachment struct {
	image          *FakeImage
	variables      map[string]uint64
	fakeEntry      *mapreader.Entry
	originAddr     uint64
	originFuncCode []byte
	prevVarOffset  int
	prevVarBytes   []byte
	isNew          bool
}

// FakeImage introduce the replacement of VDSO ELF entry and customizable variables.
// FakeImage could be constructed by LoadFakeImageFromEmbedFs(), and then used by FakeClockInjector.
type FakeImage struct {
	// symbolName is the name of the symbol to be replaced.
	symbolName string
	// content presents .text section which has been "manually relocation", the address of extern variables have been calculated manually
	content []byte
	// offset stores the table with variable name, and it's address in content.
	// the key presents extern variable name, ths value is the address/offset within the content.
	offset map[string]int
	// OriginFuncCode stores the raw func code like getTimeOfDay & ClockGetTime.
	OriginFuncCode []byte
	// OriginAddress stores the origin address of OriginFuncCode.
	OriginAddress uint64
	// fakeEntry stores the fake entry
	fakeEntry *mapreader.Entry
	// injectedPID records the address space that OriginAddress and fakeEntry belong to.
	injectedPID int

	logger logr.Logger
}

func NewFakeImage(symbolName string, content []byte, offset map[string]int, logger logr.Logger) *FakeImage {
	return &FakeImage{symbolName: symbolName, content: content, offset: offset, logger: logger}
}

func (it *FakeImage) clearInjectedState() {
	it.OriginFuncCode = nil
	it.OriginAddress = 0
	it.fakeEntry = nil
	it.injectedPID = 0
}

func (it *FakeImage) validateVars(pid int, variables map[string]uint64) error {
	if len(variables) != len(it.offset) {
		return errors.New("fake image: extern variable number not match")
	}
	if len(variables)*varLength > len(it.content) {
		return errors.New("variable num bigger than content num")
	}
	for _, k := range slices.Sorted(maps.Keys(variables)) {
		if _, ok := it.offset[k]; !ok {
			return errors.Wrapf(errors.New("symbol not found"), "set %s for time skew, pid: %d", k, pid)
		}
	}
	return nil
}

func (it *FakeImage) setVars(program tracedProgram, entry *mapreader.Entry, pid int, variables map[string]uint64) error {
	for _, k := range slices.Sorted(maps.Keys(variables)) {
		if err := it.setVarUint64(program, entry, k, variables[k]); err != nil {
			return errors.Wrapf(err, "set %s for time skew, pid: %d", k, pid)
		}
	}
	return nil
}

// AttachToProcess would use ptrace to replace the VDSO ELF entry with FakeImage.
// Each item in parameter "variables" needs a corresponding entry in FakeImage.offset.
func (it *FakeImage) AttachToProcess(pid int, variables map[string]uint64) error {
	return attachImages(pid, it.logger, defaultTraceProcess, []imageAttachment{
		{image: it, variables: variables},
	})
}

func withTracedProcess(pid int, logger logr.Logger, trace traceProcessFunc, fn func(tracedProgram) error) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	program, err := trace(pid, logger.WithName("ptrace").WithValues("pid", pid))
	if err != nil {
		return errors.Wrapf(err, "ptrace on target process, pid: %d", pid)
	}
	defer func() {
		if detachErr := program.Detach(); detachErr != nil {
			logger.Error(detachErr, "fail to detach program", "pid", program.Pid())
			if err == nil {
				err = detachErr
			}
		}
	}()

	return fn(program)
}

// attachImages applies one or more FakeImages inside a single ptrace session
// using a two-phase commit (prepare then commit) so the traced process never
// observes a half-patched state.
func attachImages(pid int, logger logr.Logger, trace traceProcessFunc, attachments []imageAttachment) error {
	for _, att := range attachments {
		if err := att.image.validateVars(pid, att.variables); err != nil {
			return err
		}
	}

	return withTracedProcess(pid, logger, trace, func(program tracedProgram) error {
		vdsoEntry, err := findVDSOEntry(program.MemoryEntries())
		if err != nil {
			return errors.Wrapf(err, "PID : %d", pid)
		}

		// Phase 1 (prepare): perform all fallible allocations, symbol lookups, and
		// new-page variable writes without mutating vDSO or live variables.
		prepared := make([]preparedAttachment, 0, len(attachments))
		for _, att := range attachments {
			fakeEntry, prevContent, err := att.image.findInjectedImage(program, len(att.variables))
			if err != nil {
				return errors.Wrapf(err, "PID : %d", pid)
			}

			if fakeEntry == nil {
				mappedEntry, originAddr, originFuncCode, err := att.image.prepareNewImage(program, vdsoEntry)
				if err != nil {
					return errors.Wrapf(err, "injecting fake image , PID : %d", pid)
				}
				if err := att.image.setVars(program, mappedEntry, pid, att.variables); err != nil {
					return err
				}
				prepared = append(prepared, preparedAttachment{
					image:          att.image,
					variables:      att.variables,
					fakeEntry:      mappedEntry,
					originAddr:     originAddr,
					originFuncCode: originFuncCode,
					isNew:          true,
				})
				continue
			}

			varStart := len(att.image.content) - len(att.variables)*varLength
			prevVarBytes := append([]byte(nil), prevContent[varStart:len(att.image.content)]...)
			prepared = append(prepared, preparedAttachment{
				image:         att.image,
				variables:     att.variables,
				fakeEntry:     fakeEntry,
				prevVarOffset: varStart,
				prevVarBytes:  prevVarBytes,
				isNew:         false,
			})
		}

		// Phase 2 (commit): switch vDSO jumps and update live variables while all
		// threads remain stopped. Roll back any partial writes before detaching.
		for i, p := range prepared {
			var commitErr error
			if p.isNew {
				if jumpErr := program.JumpToFakeFunc(p.originAddr, p.fakeEntry.StartAddress); jumpErr != nil {
					commitErr = errors.Wrapf(errors.Wrapf(jumpErr, "override origin %s", p.image.symbolName), "injecting fake image , PID : %d", pid)
				}
			} else {
				commitErr = p.image.setVars(program, p.fakeEntry, pid, p.variables)
			}

			if commitErr != nil {
				return rollbackCommit(program, logger, prepared[:i+1], commitErr)
			}
		}

		for _, p := range prepared {
			if p.isNew {
				p.image.OriginFuncCode = p.originFuncCode
				p.image.OriginAddress = p.originAddr
				p.image.fakeEntry = p.fakeEntry
				p.image.injectedPID = pid
			}
		}

		return nil
	})
}

func rollbackCommit(program tracedProgram, logger logr.Logger, toRollback []preparedAttachment, commitErr error) error {
	var rollbackErrs []string
	for i := len(toRollback) - 1; i >= 0; i-- {
		if rbErr := rollbackPrepared(program, logger, toRollback[i]); rbErr != nil {
			rollbackErrs = append(rollbackErrs, rbErr.Error())
		}
	}
	if len(rollbackErrs) > 0 {
		return errors.Wrapf(commitErr, "rollback failed: %s", strings.Join(rollbackErrs, "; "))
	}
	return commitErr
}

func rollbackPrepared(program tracedProgram, logger logr.Logger, p preparedAttachment) error {
	if p.isNew {
		if err := program.PtraceWriteSlice(p.originAddr, p.originFuncCode); err != nil {
			logger.Error(err, "failed to roll back vDSO jump", "symbol", p.image.symbolName, "pid", program.Pid())
			return errors.Wrapf(err, "rollback %s", p.image.symbolName)
		}
		return nil
	}
	if len(p.prevVarBytes) > 0 {
		if err := program.WriteSlice(p.fakeEntry.StartAddress+uint64(p.prevVarOffset), p.prevVarBytes); err != nil {
			logger.Error(err, "failed to roll back time skew variables", "symbol", p.image.symbolName, "pid", program.Pid())
			return errors.Wrapf(err, "rollback %s variables", p.image.symbolName)
		}
	}
	return nil
}

func FindVDSOEntry(program *ptrace.TracedProgram) (*mapreader.Entry, error) {
	return findVDSOEntry(program.Entries)
}

func findVDSOEntry(entries []mapreader.Entry) (*mapreader.Entry, error) {
	var vdsoEntry *mapreader.Entry
	for index := range entries {
		// reverse loop is faster
		e := entries[len(entries)-index-1]
		if e.Path == vdsoEntryName {
			vdsoEntry = &e
			break
		}
	}
	if vdsoEntry == nil {
		return nil, cerr.NotFound("VDSOEntry").Err()
	}
	return vdsoEntry, nil
}

// FindInjectedImage find injected image to avoid redundant inject.
func (it *FakeImage) FindInjectedImage(program *ptrace.TracedProgram, varNum int) (*mapreader.Entry, error) {
	entry, _, err := it.findInjectedImage(&ptraceProgram{TracedProgram: program}, varNum)
	return entry, err
}

func (it *FakeImage) findInjectedImage(program tracedProgram, varNum int) (*mapreader.Entry, []byte, error) {
	it.logger.Info("finding injected image")

	if it.fakeEntry != nil && it.injectedPID == program.Pid() {
		if varNum*varLength > len(it.content) {
			return nil, nil, errors.New("variable num bigger than content num")
		}
		content, err := program.ReadSlice(it.fakeEntry.StartAddress, it.fakeEntry.EndAddress-it.fakeEntry.StartAddress)
		if err != nil {
			it.logger.Info("ReadSlice fail")
			return nil, nil, nil
		}
		if len(*content) < len(it.content) {
			it.logger.Info("slice length mismatch")
			return nil, nil, nil
		}
		codeLen := len(it.content) - varNum*varLength
		contentWithoutVariable := (*content)[:codeLen]
		expectedContentWithoutVariable := it.content[:codeLen]
		it.logger.Info("successfully read slice", "content", contentWithoutVariable, "expected content", expectedContentWithoutVariable)

		if bytes.Equal(contentWithoutVariable, expectedContentWithoutVariable) {
			it.logger.Info("slice found")
			return it.fakeEntry, *content, nil
		}
		it.logger.Info("slice not found")
	}
	return nil, nil, nil
}

func (it *FakeImage) prepareNewImage(program tracedProgram, vdsoEntry *mapreader.Entry) (*mapreader.Entry, uint64, []byte, error) {
	fakeEntry, err := program.MmapSlice(it.content)
	if err != nil {
		return nil, 0, nil, errors.Wrapf(err, "mmap fake image")
	}
	originAddr, size, err := program.FindSymbolInEntry(it.symbolName, vdsoEntry)
	if err != nil {
		return nil, 0, nil, errors.Wrapf(err, "find origin %s in vdso", it.symbolName)
	}
	funcBytes, err := program.ReadSlice(originAddr, size)
	if err != nil {
		return nil, 0, nil, errors.Wrapf(err, "ReadSlice failed")
	}
	return fakeEntry, originAddr, *funcBytes, nil
}

// InjectFakeImage Usage CheckList:
// When error : TryReWriteFakeImage after InjectFakeImage.
func (it *FakeImage) InjectFakeImage(program *ptrace.TracedProgram,
	vdsoEntry *mapreader.Entry) (*mapreader.Entry, error) {
	wrapped := &ptraceProgram{TracedProgram: program}
	fakeEntry, originAddr, originFuncCode, err := it.prepareNewImage(wrapped, vdsoEntry)
	if err != nil {
		return nil, err
	}
	err = program.JumpToFakeFunc(originAddr, fakeEntry.StartAddress)
	if err != nil {
		if errIn := program.PtraceWriteSlice(originAddr, originFuncCode); errIn != nil {
			it.logger.Error(errIn, "rewrite fail, recover fail")
		}
		return nil, errors.Wrapf(err, "override origin %s", it.symbolName)
	}

	it.OriginFuncCode = originFuncCode
	it.OriginAddress = originAddr
	it.fakeEntry = fakeEntry
	it.injectedPID = program.Pid()
	return fakeEntry, nil
}

func (it *FakeImage) TryReWriteFakeImage(program *ptrace.TracedProgram) error {
	return it.tryReWriteFakeImage(&ptraceProgram{TracedProgram: program})
}

func (it *FakeImage) tryReWriteFakeImage(program tracedProgram) error {
	if it.OriginFuncCode != nil {
		err := program.PtraceWriteSlice(it.OriginAddress, it.OriginFuncCode)
		if err != nil {
			return err
		}
		it.clearInjectedState()
	}
	return nil
}

// Recover the injected image. If injected image not found ,
// Recover will not return error.
func (it *FakeImage) Recover(pid int, vars map[string]uint64) error {
	return recoverImages(pid, it.logger, defaultTraceProcess, []imageAttachment{
		{image: it, variables: vars},
	})
}

// recoverImages restores one or more injected FakeImages inside a single ptrace
// session, attempting every image even if an earlier recovery fails.
func recoverImages(pid int, logger logr.Logger, trace traceProcessFunc, attachments []imageAttachment) error {
	needRecover := false
	for _, att := range attachments {
		if att.image.OriginFuncCode != nil && att.image.injectedPID == pid {
			needRecover = true
			break
		}
	}
	if !needRecover {
		return nil
	}

	return withTracedProcess(pid, logger, trace, func(program tracedProgram) error {
		var firstErr error
		for _, att := range attachments {
			if att.image.OriginFuncCode == nil || att.image.injectedPID != pid {
				continue
			}
			fakeEntry, _, findErr := att.image.findInjectedImage(program, len(att.variables))
			if findErr != nil {
				firstErr = mergeRecoverErrors(firstErr, errors.Wrapf(findErr, "FindInjectedImage , pid: %d", pid))
				continue
			}
			if fakeEntry == nil {
				att.image.clearInjectedState()
				continue
			}
			if writeErr := att.image.tryReWriteFakeImage(program); writeErr != nil {
				firstErr = mergeRecoverErrors(firstErr, writeErr)
			}
		}
		return firstErr
	})
}

func mergeRecoverErrors(first, next error) error {
	if first == nil {
		return next
	}
	return errors.Wrapf(first, "time skew all failed %v", next)
}
