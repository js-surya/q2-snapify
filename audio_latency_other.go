//go:build !linux

package main

import "os"

func queuedPCMBytes(file *os.File) int { return 0 }
