package main

import (
	"os"
	"syscall"
	"unsafe"
)

func queuedPCMBytes(file *os.File) int {
	var queued int32
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), syscall.TIOCINQ, uintptr(unsafe.Pointer(&queued)))
	if err != 0 || queued < 0 {
		return 0
	}
	return int(queued)
}
