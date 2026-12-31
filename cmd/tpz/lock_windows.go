//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// lockFile locks one byte of the file, or answers errLocked at once. The byte
// lies far beyond the file's end, because a locked one cannot be read, and the
// location can be copied while a server runs over it.
func lockFile(f *os.File) error {
	const (
		failImmediately = 0x1
		exclusive       = 0x2
		lockViolation   = syscall.Errno(33)
	)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	at := syscall.Overlapped{Offset: 1 << 30}
	r, _, e := proc.Call(f.Fd(), exclusive|failImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&at)))
	if r != 0 {
		return nil
	}
	if e == lockViolation {
		return errLocked
	}
	return e
}
