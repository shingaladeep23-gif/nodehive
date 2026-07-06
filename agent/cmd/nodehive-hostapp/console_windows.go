//go:build windows

package main

import (
	"os"
	"syscall"
)

// attachParentConsole lets a GUI-subsystem build (-H windowsgui, so no console
// window flashes on double-click) still print to the terminal it was launched
// from — needed for `--json`. It is redirect-safe: if stdout/stderr are already
// redirected to a file or pipe, those are kept; otherwise they are pointed at the
// parent console. A no-op when there is no parent console (double-click launch).
func attachParentConsole() {
	const attachParentProcess = ^uintptr(0) // (DWORD)-1 = ATTACH_PARENT_PROCESS
	k := syscall.NewLazyDLL("kernel32.dll")
	if r, _, _ := k.NewProc("AttachConsole").Call(attachParentProcess); r == 0 {
		return // no parent console to attach to
	}
	os.Stdout = consoleOr(os.Stdout, syscall.STD_OUTPUT_HANDLE)
	os.Stderr = consoleOr(os.Stderr, syscall.STD_ERROR_HANDLE)
}

// consoleOr returns a *File writing to the console (CONOUT$), unless the given
// std handle is already a valid file/pipe (redirected), in which case cur is kept.
func consoleOr(cur *os.File, stdHandle int) *os.File {
	if h, err := syscall.GetStdHandle(stdHandle); err == nil && h != 0 && h != syscall.InvalidHandle {
		if ft, err := syscall.GetFileType(h); err == nil && ft != 0 { // 0 = FILE_TYPE_UNKNOWN
			return cur // already redirected to a file/pipe — don't override
		}
	}
	name, err := syscall.UTF16PtrFromString("CONOUT$")
	if err != nil {
		return cur
	}
	fh, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return cur
	}
	return os.NewFile(uintptr(fh), "CONOUT$")
}
