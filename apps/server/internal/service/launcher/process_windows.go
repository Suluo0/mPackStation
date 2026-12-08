//go:build windows

package launcher

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processTree struct {
	mu  sync.Mutex
	job windows.Handle
}

func startProcessTree(cmd *exec.Cmd) (*processTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_SUSPENDED}
	if err = cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}
	// Keep the initial thread suspended until the process belongs to the job.
	// Otherwise the launcher can create a descendant in the gap between Start
	// and AssignProcessToJobObject.
	cleanup := func(cause error) (*processTree, error) {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, cause
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		return cleanup(err)
	}
	defer windows.CloseHandle(process)
	if err = windows.AssignProcessToJobObject(job, process); err != nil {
		return cleanup(err)
	}
	thread, err := suspendedInitialThread(uint32(cmd.Process.Pid))
	if err != nil {
		return cleanup(err)
	}
	previous, resumeErr := windows.ResumeThread(thread)
	_ = windows.CloseHandle(thread)
	if resumeErr != nil {
		return cleanup(fmt.Errorf("resume suspended launcher thread: %w", resumeErr))
	}
	// ResumeThread returns the prior suspend count. Exactly one means this call
	// resumed the only suspension we intentionally introduced. Zero means an
	// outside actor resumed it early; values above one still leave it suspended.
	if previous != 1 {
		return cleanup(fmt.Errorf("unexpected suspended launcher thread count: %d", previous))
	}
	return &processTree{job: job}, nil
}

func suspendedInitialThread(pid uint32) (windows.Handle, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return 0, fmt.Errorf("snapshot launcher threads: %w", err)
	}
	defer windows.CloseHandle(snapshot)

	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	if err := windows.Thread32First(snapshot, &entry); err != nil {
		return 0, fmt.Errorf("enumerate launcher threads: %w", err)
	}
	var threadIDs []uint32
	for {
		if entry.OwnerProcessID == pid {
			threadIDs = append(threadIDs, entry.ThreadID)
		}
		err := windows.Thread32Next(snapshot, &entry)
		if err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			return 0, fmt.Errorf("enumerate launcher threads: %w", err)
		}
	}
	if len(threadIDs) != 1 {
		return 0, fmt.Errorf("expected one suspended initial launcher thread, found %d", len(threadIDs))
	}
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, threadIDs[0])
	if err != nil {
		return 0, fmt.Errorf("open suspended launcher thread: %w", err)
	}
	return thread, nil
}

func (p *processTree) terminate() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job != 0 {
		_ = windows.TerminateJobObject(p.job, 1)
		_ = windows.CloseHandle(p.job)
		p.job = 0
	}
}

func (p *processTree) close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job != 0 {
		_ = windows.CloseHandle(p.job)
		p.job = 0
	}
}
