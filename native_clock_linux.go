package main

import (
	"syscall"
	"unsafe"
)

func monotonicMS() int64 {
	var t syscall.Timespec
	_, _, err := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&t)), 0)
	if err != 0 {
		return 0
	}
	return int64(t.Sec)*1000 + int64(t.Nsec)/1000000
}
