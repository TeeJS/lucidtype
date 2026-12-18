//go:build windows

// claude_keep_windows.go: the Windows side of the kept-open Claude process
// (claude_keep.go).
package main

import (
	"log"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// keepClaudeOpenSupported: Windows keeps one Claude open between requests.
const keepClaudeOpenSupported = true

// A Windows "job object" is a group of processes with shared rules. Ours has
// one rule: when the last handle to the job closes, every process in it is
// ended. LucidType holds the only handle and never closes it, so Windows
// closes it for us when LucidType exits, however it exits (Quit, a crash,
// End Task). That is what guarantees no claude.exe is left running.
var (
	claudeJobOnce sync.Once
	claudeJob     windows.Handle
)

// tieChildToUs puts a started child process into that job. Failure is only
// logged: the process still works, it just isn't cleaned up after a crash.
func tieChildToUs(cmd *exec.Cmd) {
	claudeJobOnce.Do(func() {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			log.Printf("claude (open): couldn't create a job object: %v", err)
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
			BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
				LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
			},
		}
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			log.Printf("claude (open): couldn't set up the job object: %v", err)
			windows.CloseHandle(job)
			return
		}
		claudeJob = job
	})
	if claudeJob == 0 || cmd.Process == nil {
		return
	}
	// A process handle with just the rights AssignProcessToJobObject needs.
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		log.Printf("claude (open): couldn't open the child process: %v", err)
		return
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(claudeJob, h); err != nil {
		log.Printf("claude (open): couldn't add the child to the job object: %v", err)
	}
}
